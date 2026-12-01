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
	"slices"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

type memoryCredentialRepository struct {
	records  map[string]models.User
	beforeTx func()
	sessions *memorySessionRepository
}

func (r *memoryCredentialRepository) Users() repository.UserRepository { return r }
func (r *memoryCredentialRepository) Sessions() repository.SessionRepository {
	if r.sessions == nil {
		r.sessions = newMemorySessionRepository()
	}
	return r.sessions
}
func (r *memoryCredentialRepository) InTx(ctx context.Context, fn func(repository.Tx) error) error {
	if r.beforeTx != nil {
		r.beforeTx()
	}
	return fn(r)
}
func (r *memoryCredentialRepository) Lock(context.Context, repository.LockScope) error { return nil }
func (r *memoryCredentialRepository) Get(_ context.Context, id string) (models.User, error) {
	u, ok := r.records[id]
	if !ok {
		return models.User{}, auth.ErrUserNotFound
	}
	return u, nil
}
func (r *memoryCredentialRepository) GetForUpdate(ctx context.Context, id string) (models.User, error) {
	return r.Get(ctx, id)
}
func (r *memoryCredentialRepository) Query(_ context.Context, query repository.UserQuery) ([]models.User, error) {
	list := []models.User{}
	for _, u := range r.records {
		if query.Role == "" || slices.Contains(u.Roles, query.Role) {
			list = append(list, u)
		}
	}
	return list, nil
}
func (r *memoryCredentialRepository) Create(_ context.Context, u models.User) error {
	if _, ok := r.records[u.UserID]; ok {
		return auth.ErrUserExists
	}
	r.records[u.UserID] = u
	return nil
}
func (r *memoryCredentialRepository) Update(_ context.Context, id string, patch repository.UserUpdate) error {
	u, ok := r.records[id]
	if !ok {
		return auth.ErrUserNotFound
	}
	if patch.PasswordHash != nil {
		u.PasswordHash = *patch.PasswordHash
	}
	if patch.PasswordChangeRequired != nil {
		u.PasswordChangeRequired = *patch.PasswordChangeRequired
	}
	if patch.Disabled != nil {
		u.Disabled = *patch.Disabled
	}
	if patch.Roles != nil {
		u.Roles = *patch.Roles
	}
	r.records[id] = u
	return nil
}

func TestCredentialLifecycle(t *testing.T) {
	ctx := context.Background()
	repository := &memoryCredentialRepository{records: map[string]models.User{}}
	service := auth.NewCredentials(repository)
	if err := service.Create(ctx, "Alice", "first-password-123"); err != nil {
		t.Fatal(err)
	}
	if repository.records["alice"].PasswordHash == "first-password-123" {
		t.Fatal("plaintext password stored")
	}
	storedCost, err := bcrypt.Cost([]byte(repository.records["alice"].PasswordHash))
	if err != nil || storedCost != 12 {
		t.Fatalf("stored bcrypt cost: %d, %v", storedCost, err)
	}
	if err := service.Create(ctx, "ALICE", "another-password-123"); !errors.Is(err, auth.ErrUserExists) {
		t.Fatalf("duplicate: %v", err)
	}
	if id, err := service.Authenticate(ctx, "ALICE", "first-password-123"); err != nil || id != "alice" {
		t.Fatalf("valid login: %q, %v", id, err)
	}
	for _, tc := range []struct{ id, password string }{
		{"alice", "wrong-password"}, {"unknown", "first-password-123"}, {"bad id", "first-password-123"},
	} {
		if _, err := service.Authenticate(ctx, tc.id, tc.password); !errors.Is(err, auth.ErrInvalidCredentials) {
			t.Fatalf("failed login %+v: %v", tc, err)
		}
	}
	if err := service.ChangePassword(ctx, "alice", "wrong-password", "second-password-123"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("wrong current password: %v", err)
	}
	if err := service.ChangePassword(ctx, "alice", "first-password-123", "second-password-123"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, "alice", "first-password-123"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("old password: %v", err)
	}
	if err := service.ResetPassword(ctx, "alice", "reset-password-123"); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, "alice", "reset-password-123"); err != nil {
		t.Fatal(err)
	}
	if err := service.SetDisabled(ctx, "alice", true); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, "alice", "reset-password-123"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("disabled: %v", err)
	}
	if err := service.SetDisabled(ctx, "alice", false); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Authenticate(ctx, "alice", "reset-password-123"); err != nil {
		t.Fatal(err)
	}
}

func TestChangePasswordRechecksCredentialInsideTransaction(t *testing.T) {
	ctx := context.Background()
	repository := &memoryCredentialRepository{records: map[string]models.User{}}
	service := auth.NewCredentials(repository)
	if err := service.Create(ctx, "alice", "original-password-123"); err != nil {
		t.Fatal(err)
	}
	repository.beforeTx = func() {
		repository.beforeTx = nil
		if err := service.ResetPassword(ctx, "alice", "temporary-password-123"); err != nil {
			t.Fatal(err)
		}
	}
	if err := service.ChangePassword(ctx, "alice", "original-password-123", "replacement-password-123"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("concurrent reset should prevent change: %v", err)
	}
	if _, err := service.Authenticate(ctx, "alice", "temporary-password-123"); err != nil {
		t.Fatalf("reset password was overwritten: %v", err)
	}
}

func TestLoginHTTP(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "test-secret")
	repository := &memoryCredentialRepository{records: map[string]models.User{}}
	service := auth.NewCredentials(repository)
	if err := service.Create(context.Background(), "alice", "valid-password-123"); err != nil {
		t.Fatal(err)
	}
	router := routers.Setup(service, auth.NewSessions(repository), testUsers("alice"))
	for _, tc := range []struct {
		body   string
		status int
		text   string
	}{
		{`{"userId":"alice","password":"valid-password-123"}`, 200, `"userId":"alice"`},
		{`{"userId":"alice","password":"wrong-password"}`, 401, "Invalid user ID or password"},
		{`{"userId":"missing","password":"valid-password-123"}`, 401, "Invalid user ID or password"},
		{`{}`, 400, "required"},
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/login", bytes.NewBufferString(tc.body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != tc.status || !bytes.Contains(response.Body.Bytes(), []byte(tc.text)) {
			t.Fatalf("%s: %d %s", tc.body, response.Code, response.Body.String())
		}
		if tc.status == http.StatusOK && !bytes.Contains([]byte(response.Header().Get("Set-Cookie")), []byte("HttpOnly")) {
			t.Fatal("login did not issue an HttpOnly session cookie")
		}
		if bytes.Contains(response.Body.Bytes(), []byte("valid-password-123")) {
			t.Fatal("password returned in response")
		}
	}
}

func TestChangePasswordHTTP(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "test-secret")
	repository := &memoryCredentialRepository{records: map[string]models.User{}}
	service := auth.NewCredentials(repository)
	if err := service.Create(context.Background(), "alice", "valid-password-123"); err != nil {
		t.Fatal(err)
	}
	router := routers.Setup(service, auth.NewSessions(repository), testUsers("alice"))
	for _, tc := range []struct {
		body   string
		status int
	}{
		{`{"userId":"alice","oldPassword":"wrong-password","newPassword":"another-password-123"}`, 401},
		{`{"userId":"alice","oldPassword":"valid-password-123","newPassword":"short"}`, 400},
		{`{"userId":"alice","oldPassword":"valid-password-123","newPassword":"another-password-123"}`, 204},
	} {
		request := httptest.NewRequest(http.MethodPost, "/api/change-password", bytes.NewBufferString(tc.body))
		request.Header.Set("Content-Type", "application/json")
		response := httptest.NewRecorder()
		router.ServeHTTP(response, request)
		if response.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.body, response.Code, response.Body.String())
		}
	}
	if _, err := service.Authenticate(context.Background(), "alice", "another-password-123"); err != nil {
		t.Fatal(err)
	}
}

func TestTemporaryTokenCannotAccessServices(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "test-secret")
	router := routers.Setup(auth.NewCredentials(&memoryCredentialRepository{records: map[string]models.User{}}), auth.NewSessions(newMemorySessionRepository()), testUsers())
	request := httptest.NewRequest(http.MethodGet, "/api/config/products/example", nil)
	request.AddCookie(&http.Cookie{Name: "token", Value: "temp-token"})
	response := httptest.NewRecorder()
	router.ServeHTTP(response, request)
	if response.Code != http.StatusUnauthorized {
		t.Fatalf("temporary token accepted: %d %s", response.Code, response.Body.String())
	}
}
