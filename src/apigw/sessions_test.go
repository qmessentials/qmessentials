package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/qmessentials/qmessentials/apigw/internal/auth"
	"github.com/qmessentials/qmessentials/apigw/internal/models"
	"github.com/qmessentials/qmessentials/apigw/internal/repository"
	"github.com/qmessentials/qmessentials/apigw/routers"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type memorySession struct {
	userID  string
	expires time.Time
	revoked bool
}
type memorySessionRepository struct {
	mu           sync.Mutex
	sessions     map[string]memorySession
	disabled     map[string]bool
	updateErr    error
	beforeUpdate func()
}

func newMemorySessionRepository() *memorySessionRepository {
	return &memorySessionRepository{sessions: make(map[string]memorySession), disabled: make(map[string]bool)}
}
func (r *memorySessionRepository) Users() repository.UserRepository {
	return &memoryCredentialRepository{records: map[string]models.User{}}
}
func (r *memorySessionRepository) Sessions() repository.SessionRepository { return r }
func (r *memorySessionRepository) InTx(ctx context.Context, fn func(repository.Tx) error) error {
	return fn(r)
}
func (r *memorySessionRepository) Lock(context.Context, repository.LockScope) error { return nil }
func (r *memorySessionRepository) Create(_ context.Context, s models.Session) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sessions[string(s.TokenHash)] = memorySession{userID: s.UserID, expires: s.ExpiresAt}
	return nil
}
func (r *memorySessionRepository) matches(key string, s memorySession, c repository.SessionCriteria) bool {
	if c.TokenHash != nil && key != string(c.TokenHash) {
		return false
	}
	if c.UserID != "" && s.userID != c.UserID {
		return false
	}
	if c.ActiveAt != nil && (s.revoked || !s.expires.After(*c.ActiveAt)) {
		return false
	}
	if c.Unrevoked && s.revoked {
		return false
	}
	if c.UserEnabled && r.disabled[s.userID] {
		return false
	}
	return true
}
func (r *memorySessionRepository) Get(_ context.Context, c repository.SessionCriteria) (models.Session, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, session := range r.sessions {
		if r.matches(key, session, c) {
			return models.Session{TokenHash: []byte(key), UserID: session.userID, ExpiresAt: session.expires}, nil
		}
	}
	return models.Session{}, auth.ErrInvalidSession
}

func (r *memorySessionRepository) update(c repository.SessionCriteria, p repository.SessionUpdate) int64 {
	var count int64
	keys := []string{}
	for key, session := range r.sessions {
		if r.matches(key, session, c) {
			keys = append(keys, key)
		}
	}
	for _, key := range keys {
		session := r.sessions[key]
		delete(r.sessions, key)
		if p.ExpiresAt != nil {
			session.expires = *p.ExpiresAt
		}
		if p.RevokedAt != nil {
			session.revoked = true
		}
		if p.TokenHash != nil {
			key = string(p.TokenHash)
		}
		r.sessions[key] = session
		count++
	}
	return count
}
func (r *memorySessionRepository) Update(_ context.Context, c repository.SessionCriteria, p repository.SessionUpdate) (int64, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.beforeUpdate != nil {
		hook := r.beforeUpdate
		r.beforeUpdate = nil
		hook()
	}
	if r.updateErr != nil {
		return 0, r.updateErr
	}
	return r.update(c, p), nil
}

func TestSessionLifecycle(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 11, 27, 12, 0, 0, 0, time.UTC)
	repository := newMemorySessionRepository()
	sessions := auth.NewSessions(repository).WithClock(func() time.Time { return now })
	token, expires, err := sessions.Create(ctx, "alice")
	if err != nil || !expires.Equal(now.Add((12 * time.Hour))) {
		t.Fatalf("create: %v, %v", expires, err)
	}
	if _, ok := repository.sessions[token]; ok {
		t.Fatal("raw token stored")
	}
	if user, err := sessions.Validate(ctx, token); err != nil || user != "alice" {
		t.Fatalf("validate: %q, %v", user, err)
	}
	repository.disabled["alice"] = true
	if _, err := sessions.Validate(ctx, token); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("disabled user session accepted: %v", err)
	}
	repository.disabled["alice"] = false
	for _, invalid := range []string{"", "garbage", token + "x"} {
		if _, err := sessions.Validate(ctx, invalid); !errors.Is(err, auth.ErrInvalidSession) {
			t.Fatalf("invalid token %q: %v", invalid, err)
		}
	}
	now = now.Add(time.Hour)
	_, renewedToken, renewedExpiry, err := sessions.Renew(ctx, token)
	if err != nil || !renewedExpiry.Equal(now.Add((12 * time.Hour))) || renewedToken == token {
		t.Fatalf("renew: %v, %v", renewedExpiry, err)
	}
	if _, err := sessions.Validate(ctx, token); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("old token still accepted: %v", err)
	}
	if err := sessions.Revoke(ctx, renewedToken); err != nil {
		t.Fatal(err)
	}
	if _, err := sessions.Validate(ctx, renewedToken); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("revoked token accepted: %v", err)
	}
	expiringToken, _, err := sessions.Create(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	now = now.Add((12 * time.Hour))
	if _, err := sessions.Validate(ctx, expiringToken); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("expired token accepted: %v", err)
	}
}

func TestRenewRejectsSessionChangedAfterRead(t *testing.T) {
	ctx := context.Background()
	repository := newMemorySessionRepository()
	sessions := auth.NewSessions(repository)
	token, _, err := sessions.Create(ctx, "alice")
	if err != nil {
		t.Fatal(err)
	}
	repository.beforeUpdate = func() { clear(repository.sessions) }
	if _, _, _, err := sessions.Renew(ctx, token); !errors.Is(err, auth.ErrInvalidSession) {
		t.Fatalf("renewal after concurrent removal: %v", err)
	}
}

func TestSessionHTTPAndProxy(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "test-secret")
	credentials := &memoryCredentialRepository{records: map[string]models.User{}}
	if err := (auth.NewCredentials(credentials)).Create(context.Background(), "alice", "valid-password-123"); err != nil {
		t.Fatal(err)
	}
	repository := newMemorySessionRepository()
	credentials.sessions = repository
	sessions := auth.NewSessions(repository)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-User-Id") != "alice" || r.Header.Get("X-Internal-Token") != "test-secret" || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
			t.Errorf("unsafe proxy headers: %v", r.Header)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer backend.Close()
	t.Setenv("CONFIG_URL", backend.URL)
	usersRepo := &memoryUserRepository{users: map[string]models.User{
		"alice": {UserID: "alice", Roles: []string{auth.QualityManagerRole}},
	}}
	router := routers.Setup(auth.NewCredentials(credentials), sessions, auth.NewUsers(usersRepo))

	login := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewBufferString(`{"userId":"alice","password":"valid-password-123"}`))
	login.Header.Set("Content-Type", "application/json")
	loginResponse := httptest.NewRecorder()
	router.ServeHTTP(loginResponse, login)
	if loginResponse.Code != http.StatusOK || len(loginResponse.Result().Cookies()) != 1 {
		t.Fatalf("login: %d %s", loginResponse.Code, loginResponse.Body.String())
	}
	cookie := loginResponse.Result().Cookies()[0]
	request := func(method, path string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, nil)
		if cookie != nil {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	if response := request(http.MethodGet, "/api/session", cookie); response.Code != http.StatusOK || !bytes.Contains(response.Body.Bytes(), []byte(`"userId":"alice"`)) {
		t.Fatalf("session status: %d %s", response.Code, response.Body.String())
	}
	gateway := httptest.NewServer(router)
	defer gateway.Close()
	proxyReq, err := http.NewRequest(http.MethodGet, gateway.URL+"/api/config/products/example", nil)
	if err != nil {
		t.Fatal(err)
	}
	proxyReq.AddCookie(cookie)
	proxyReq.Header.Set("Authorization", "Bearer untrusted")
	proxyReq.Header.Set("X-User-Id", "mallory")
	proxyResponse, err := gateway.Client().Do(proxyReq)
	if err != nil {
		t.Fatal(err)
	}
	defer proxyResponse.Body.Close()
	if proxyResponse.StatusCode != http.StatusNoContent {
		t.Fatalf("proxy: %d", proxyResponse.StatusCode)
	}
	renewResponse := request(http.MethodPost, "/api/session/renew", cookie)
	if renewResponse.Code != http.StatusOK || len(renewResponse.Result().Cookies()) != 1 {
		t.Fatalf("renew: %d %s", renewResponse.Code, renewResponse.Body.String())
	}
	newCookie := renewResponse.Result().Cookies()[0]
	if response := request(http.MethodGet, "/api/session", cookie); response.Code != http.StatusUnauthorized {
		t.Fatalf("old token after renewal: %d", response.Code)
	}
	if response := request(http.MethodPost, "/api/logout", cookie); response.Code != http.StatusUnauthorized {
		t.Fatalf("old token after renewal: %d", response.Code)
	}
	if response := request(http.MethodPost, "/api/logout", newCookie); response.Code != http.StatusNoContent {
		t.Fatalf("logout: %d %s", response.Code, response.Body.String())
	}
	if response := request(http.MethodPost, "/api/session/renew", newCookie); response.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token renewed: %d", response.Code)
	}
	if response := request(http.MethodGet, "/api/config/products/example", newCookie); response.Code != http.StatusUnauthorized {
		t.Fatalf("revoked token accessed proxy: %d", response.Code)
	}
}
