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
)

type memoryUserRepository struct {
	users       map[string]models.User
	credentials *memoryCredentialRepository
	sessions    *memorySessionRepository
}

func copyUsers(source map[string]models.User) map[string]models.User {
	copy := make(map[string]models.User, len(source))
	for id, user := range source {
		user.Roles = slices.Clone(user.Roles)
		copy[id] = user
	}
	return copy
}

func (r *memoryUserRepository) Users() repository.UserRepository { return r }
func (r *memoryUserRepository) Sessions() repository.SessionRepository {
	if r.sessions == nil {
		return newMemorySessionRepository()
	}
	return r.sessions
}
func (r *memoryUserRepository) InTx(ctx context.Context, fn func(repository.Tx) error) error {
	users := copyUsers(r.users)
	var credentials map[string]models.User
	if r.credentials != nil {
		credentials = copyUsers(r.credentials.records)
	}
	var sessions map[string]memorySession
	if r.sessions != nil {
		sessions = make(map[string]memorySession, len(r.sessions.sessions))
		for key, session := range r.sessions.sessions {
			sessions[key] = session
		}
	}
	if err := fn(r); err != nil {
		r.users = users
		if r.credentials != nil {
			r.credentials.records = credentials
		}
		if r.sessions != nil {
			r.sessions.sessions = sessions
		}
		return err
	}
	return nil
}
func (r *memoryUserRepository) Lock(context.Context, repository.LockScope) error { return nil }
func (r *memoryUserRepository) Query(_ context.Context, query repository.UserQuery) ([]models.User, error) {
	list := []models.User{}
	for id := range r.users {
		u, _ := r.Get(context.Background(), id)
		if query.Role == "" || slices.Contains(u.Roles, query.Role) {
			list = append(list, u)
		}
	}
	return list, nil
}
func (r *memoryUserRepository) Get(_ context.Context, id string) (models.User, error) {
	u, ok := r.users[id]
	if !ok {
		return models.User{}, auth.ErrUserNotFound
	}
	if r.credentials != nil {
		record := r.credentials.records[id]
		u.PasswordHash = record.PasswordHash
		u.PasswordChangeRequired = record.PasswordChangeRequired
		u.Disabled = record.Disabled
	}
	return u, nil
}
func (r *memoryUserRepository) GetForUpdate(ctx context.Context, id string) (models.User, error) {
	return r.Get(ctx, id)
}
func (r *memoryUserRepository) Create(_ context.Context, u models.User) error {
	if _, exists := r.users[u.UserID]; exists {
		return auth.ErrUserExists
	}
	r.users[u.UserID] = u
	if r.credentials != nil {
		r.credentials.records[u.UserID] = u
	}
	return nil
}
func (r *memoryUserRepository) Update(_ context.Context, id string, patch repository.UserUpdate) error {
	u, ok := r.users[id]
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
	r.users[id] = u
	if r.credentials != nil {
		record := r.credentials.records[id]
		record.PasswordHash = u.PasswordHash
		record.PasswordChangeRequired = u.PasswordChangeRequired
		record.Disabled = u.Disabled
		r.credentials.records[id] = record
	}
	return nil
}

func testUsers(ids ...string) auth.Users {
	repository := &memoryUserRepository{users: map[string]models.User{}}
	for _, id := range ids {
		repository.users[id] = models.User{UserID: id, Roles: []string{}}
	}
	return auth.NewUsers(repository)
}

func TestUserRoleValidation(t *testing.T) {
	repository := &memoryUserRepository{users: map[string]models.User{}}
	service := auth.NewUsers(repository)
	for _, roles := range [][]string{nil, {"Owner"}, {auth.AdministratorRole, auth.AdministratorRole}} {
		if err := service.Create(context.Background(), "person", "valid-password-123", roles); !errors.Is(err, auth.ErrInvalidRoles) {
			t.Fatalf("expected invalid roles for %v, got %v", roles, err)
		}
	}
	if err := service.Create(context.Background(), "unassigned", "valid-password-123", []string{}); err != nil {
		t.Fatal(err)
	}
	if len(repository.users["unassigned"].Roles) != 0 {
		t.Fatal("explicit empty role list was rejected")
	}
	roles := []string{auth.TechnicianRole, auth.AdministratorRole}
	if err := service.Create(context.Background(), "person", "valid-password-123", roles); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(repository.users["person"].Roles, roles) {
		t.Fatalf("create changed role order: %v", repository.users["person"].Roles)
	}
}

func TestUserManagementHTTP(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "test-secret")
	usersRepo := &memoryUserRepository{users: map[string]models.User{}}
	users := auth.NewUsers(usersRepo)
	if err := users.Bootstrap(context.Background(), "admin", "valid-password-123"); err != nil {
		t.Fatal(err)
	}
	if err := users.Bootstrap(context.Background(), "other", "valid-password-123"); err != nil {
		t.Fatal(err)
	}
	if len(usersRepo.users) != 1 {
		t.Fatal("bootstrap created a second account")
	}
	credentialsRepo := &memoryCredentialRepository{records: map[string]models.User{}}
	credentials := auth.NewCredentials(credentialsRepo)
	for _, id := range []string{"admin", "technician"} {
		if err := credentials.Create(context.Background(), id, "valid-password-123"); err != nil {
			t.Fatal(err)
		}
	}
	usersRepo.users["technician"] = models.User{UserID: "technician", Roles: []string{auth.TechnicianRole}}
	router := routers.Setup(credentials, auth.NewSessions(credentialsRepo), users)
	call := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	login := func(id string) *http.Cookie {
		response := call("POST", "/api/login", `{"userId":"`+id+`","password":"valid-password-123"}`, nil)
		if response.Code != 200 {
			t.Fatalf("login %s: %d", id, response.Code)
		}
		return response.Result().Cookies()[0]
	}
	admin, technician := login("admin"), login("technician")
	if response := call("GET", "/api/admin/users", "", nil); response.Code != 401 {
		t.Fatalf("anonymous: %d", response.Code)
	}
	if response := call("GET", "/api/admin/users", "", technician); response.Code != 403 {
		t.Fatalf("nonadmin: %d", response.Code)
	}
	if response := call("POST", "/api/admin/users", `{"userId":"newuser","password":"valid-password-123","roles":["Technician"]}`, technician); response.Code != 403 {
		t.Fatalf("nonadmin create: %d", response.Code)
	}
	if response := call("POST", "/api/admin/users", `{"userId":"newuser","password":"valid-password-123","roles":["Technician"]}`, admin); response.Code != 201 {
		t.Fatalf("create: %d %s", response.Code, response.Body.String())
	}
	if response := call("PUT", "/api/admin/users/technician/roles", `{"roles":["Administrator","Technician"]}`, admin); response.Code != 204 {
		t.Fatalf("assign: %d", response.Code)
	}
	if response := call("GET", "/api/admin/users", "", technician); response.Code != 200 {
		t.Fatalf("role not effective: %d", response.Code)
	}
	if response := call("PUT", "/api/admin/users/technician/roles", `{"roles":["Technician"]}`, admin); response.Code != 204 {
		t.Fatalf("remove: %d", response.Code)
	}
	if response := call("GET", "/api/admin/users", "", technician); response.Code != 403 {
		t.Fatalf("removed role still effective: %d", response.Code)
	}
	if response := call("PUT", "/api/admin/users/admin/disabled", `{"disabled":true}`, admin); response.Code != 409 {
		t.Fatalf("last admin disabled: %d", response.Code)
	}
	if response := call("PUT", "/api/admin/users/admin/roles", `{"roles":[]}`, admin); response.Code != 409 {
		t.Fatalf("last admin role removed: %d", response.Code)
	}
	if response := call("POST", "/api/admin/users", `{"userId":"baduser","password":"valid-password-123","roles":["Owner"]}`, admin); response.Code != 400 {
		t.Fatalf("unknown role: %d", response.Code)
	}
	if err := users.SetDisabled(context.Background(), "missing", true); !errors.Is(err, auth.ErrUserNotFound) {
		t.Fatal(err)
	}
}

func TestAdministratorCreatedUserMustChangeInitialPassword(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "test-secret")
	credentialsRepo := &memoryCredentialRepository{records: map[string]models.User{}}
	usersRepo := &memoryUserRepository{users: map[string]models.User{}, credentials: credentialsRepo}
	users := auth.NewUsers(usersRepo)
	credentials := auth.NewCredentials(credentialsRepo)
	if err := users.Bootstrap(context.Background(), "admin", "admin-password-123"); err != nil {
		t.Fatal(err)
	}

	router := routers.Setup(credentials, auth.NewSessions(credentialsRepo), users)
	call := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	adminLogin := call("POST", "/api/login", `{"userId":"admin","password":"admin-password-123"}`, nil)
	if adminLogin.Code != 200 {
		t.Fatalf("admin login: %d %s", adminLogin.Code, adminLogin.Body.String())
	}
	adminCookie := adminLogin.Result().Cookies()[0]
	created := call("POST", "/api/admin/users", `{"userId":"newuser","password":"initial-password-123","roles":["Administrator","Technician"]}`, adminCookie)
	if created.Code != 201 {
		t.Fatalf("create: %d %s", created.Code, created.Body.String())
	}
	login := call("POST", "/api/login", `{"userId":"newuser","password":"initial-password-123"}`, nil)
	if login.Code != 200 || !bytes.Contains(login.Body.Bytes(), []byte(`"passwordChangeRequired":true`)) {
		t.Fatalf("initial login: %d %s", login.Code, login.Body.String())
	}
	cookie := login.Result().Cookies()[0]
	for _, path := range []string{"/api/admin/users", "/api/intake/samples", "/api/subscription/subscriptions"} {
		response := call("GET", path, "", cookie)
		if response.Code != 403 {
			t.Fatalf("initial password accessed %s: %d %s", path, response.Code, response.Body.String())
		}
	}
	session := call("GET", "/api/session", "", cookie)
	if session.Code != 200 || !bytes.Contains(session.Body.Bytes(), []byte(`"passwordChangeRequired":true`)) {
		t.Fatalf("session: %d %s", session.Code, session.Body.String())
	}
	changed := call("POST", "/api/change-password", `{"userId":"newuser","oldPassword":"initial-password-123","newPassword":"replacement-password-123"}`, cookie)
	if changed.Code != 204 {
		t.Fatalf("change: %d %s", changed.Code, changed.Body.String())
	}
	if response := call("POST", "/api/login", `{"userId":"newuser","password":"initial-password-123"}`, nil); response.Code != 401 {
		t.Fatalf("initial password reused: %d", response.Code)
	}
	login = call("POST", "/api/login", `{"userId":"newuser","password":"replacement-password-123"}`, nil)
	if login.Code != 200 || !bytes.Contains(login.Body.Bytes(), []byte(`"passwordChangeRequired":false`)) {
		t.Fatalf("new password login: %d %s", login.Code, login.Body.String())
	}
	if response := call("GET", "/api/admin/users", "", cookie); response.Code != 200 {
		t.Fatalf("existing session after change: %d %s", response.Code, response.Body.String())
	}
}

func TestPasswordResetRollsBackWhenSessionRevocationFails(t *testing.T) {
	ctx := context.Background()
	credentials := &memoryCredentialRepository{records: map[string]models.User{}}
	sessions := newMemorySessionRepository()
	store := &memoryUserRepository{users: map[string]models.User{}, credentials: credentials, sessions: sessions}
	users := auth.NewUsers(store)
	if err := users.Create(ctx, "alice", "original-password-123", []string{auth.TechnicianRole}); err != nil {
		t.Fatal(err)
	}
	sentinel := errors.New("session update failed")
	sessions.updateErr = sentinel
	if err := users.ResetPassword(ctx, "alice", "temporary-password-123"); !errors.Is(err, sentinel) {
		t.Fatalf("expected revocation failure: %v", err)
	}
	service := auth.NewCredentials(credentials)
	if _, err := service.Authenticate(ctx, "alice", "original-password-123"); err != nil {
		t.Fatalf("original password was not restored: %v", err)
	}
	if _, err := service.Authenticate(ctx, "alice", "temporary-password-123"); !errors.Is(err, auth.ErrInvalidCredentials) {
		t.Fatalf("temporary password survived failed reset: %v", err)
	}
}

func TestAdministratorPasswordReset(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "test-secret")
	credentialsRepo := &memoryCredentialRepository{records: map[string]models.User{}}
	sessionsRepo := newMemorySessionRepository()
	credentialsRepo.sessions = sessionsRepo
	usersRepo := &memoryUserRepository{users: map[string]models.User{}, credentials: credentialsRepo, sessions: sessionsRepo}
	users := auth.NewUsers(usersRepo)
	credentials := auth.NewCredentials(credentialsRepo)
	if err := users.Bootstrap(context.Background(), "admin", "old-password-123"); err != nil {
		t.Fatal(err)
	}
	if err := credentials.Create(context.Background(), "technician", "old-password-123"); err != nil {
		t.Fatal(err)
	}
	usersRepo.users["technician"] = models.User{UserID: "technician", Roles: []string{auth.TechnicianRole}}
	router := routers.Setup(credentials, auth.NewSessions(credentialsRepo), users)
	call := func(method, path, body string, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if cookie != nil {
			req.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		router.ServeHTTP(response, req)
		return response
	}
	login := func(id, password string) *httptest.ResponseRecorder {
		return call("POST", "/api/login", `{"userId":"`+id+`","password":"`+password+`"}`, nil)
	}
	adminLogin := login("admin", "old-password-123")
	technicianLogin := login("technician", "old-password-123")
	if adminLogin.Code != 200 || technicianLogin.Code != 200 {
		t.Fatalf("setup logins: admin %d, technician %d", adminLogin.Code, technicianLogin.Code)
	}
	adminCookie := adminLogin.Result().Cookies()[0]
	technicianCookie := technicianLogin.Result().Cookies()[0]
	secondTechnicianLogin := login("technician", "old-password-123")
	if secondTechnicianLogin.Code != 200 {
		t.Fatalf("second technician login: %d", secondTechnicianLogin.Code)
	}
	secondTechnicianCookie := secondTechnicianLogin.Result().Cookies()[0]
	resetPath := "/api/admin/users/technician/password"
	resetBody := `{"password":"temporary-password-123"}`
	for _, tc := range []struct {
		name, path, body string
		cookie           *http.Cookie
		status           int
	}{
		{"anonymous", resetPath, resetBody, nil, 401},
		{"non-administrator", resetPath, resetBody, technicianCookie, 403},
		{"missing user", "/api/admin/users/missing/password", resetBody, adminCookie, 404},
		{"same password", resetPath, `{"password":"old-password-123"}`, adminCookie, 400},
		{"short password", resetPath, `{"password":"short"}`, adminCookie, 400},
		{"self reset", "/api/admin/users/admin/password", resetBody, adminCookie, 400},
	} {
		response := call("PUT", tc.path, tc.body, tc.cookie)
		if response.Code != tc.status {
			t.Fatalf("%s: %d %s", tc.name, response.Code, response.Body.String())
		}
	}
	if response := call("PUT", resetPath, resetBody, adminCookie); response.Code != 204 {
		t.Fatalf("reset: %d %s", response.Code, response.Body.String())
	}
	if response := call("GET", "/api/session", "", technicianCookie); response.Code != 401 {
		t.Fatalf("old session survived reset: %d", response.Code)
	}
	if response := call("GET", "/api/session", "", secondTechnicianCookie); response.Code != 401 {
		t.Fatalf("second session survived reset: %d", response.Code)
	}
	if response := call("GET", "/api/intake/samples", "", technicianCookie); response.Code != 401 {
		t.Fatalf("old session accessed protected API: %d", response.Code)
	}
	if response := login("technician", "old-password-123"); response.Code != 401 {
		t.Fatalf("old password survived reset: %d", response.Code)
	}
	temporaryLogin := login("technician", "temporary-password-123")
	if temporaryLogin.Code != 200 || !bytes.Contains(temporaryLogin.Body.Bytes(), []byte(`"passwordChangeRequired":true`)) {
		t.Fatalf("temporary login: %d %s", temporaryLogin.Code, temporaryLogin.Body.String())
	}
	temporaryCookie := temporaryLogin.Result().Cookies()[0]
	if response := call("GET", "/api/intake/samples", "", temporaryCookie); response.Code != 403 {
		t.Fatalf("temporary password accessed protected API: %d", response.Code)
	}
	if response := call("POST", "/api/change-password", `{"userId":"technician","oldPassword":"temporary-password-123","newPassword":"new-password-123"}`, temporaryCookie); response.Code != 204 {
		t.Fatalf("change temporary password: %d %s", response.Code, response.Body.String())
	}
	if response := login("technician", "temporary-password-123"); response.Code != 401 {
		t.Fatalf("temporary password reused: %d", response.Code)
	}
	if response := login("technician", "new-password-123"); response.Code != 200 || !bytes.Contains(response.Body.Bytes(), []byte(`"passwordChangeRequired":false`)) {
		t.Fatalf("new password login: %d %s", response.Code, response.Body.String())
	}
}
