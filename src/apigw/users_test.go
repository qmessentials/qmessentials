package main

import (
	"bytes"
	"context"
	"errors"
	"github.com/qmessentials/qmessentials/apigw/internal/auth"
	"github.com/qmessentials/qmessentials/apigw/routers"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"golang.org/x/crypto/bcrypt"
)

type memoryUserRepository struct {
	users       map[string]auth.User
	credentials *memoryCredentialRepository
	sessions    *memorySessionRepository
}

func (r *memoryUserRepository) List(_ context.Context) ([]auth.User, error) {
	list := []auth.User{}
	for _, u := range r.users {
		list = append(list, u)
	}
	return list, nil
}
func (r *memoryUserRepository) Get(_ context.Context, id string) (auth.User, error) {
	u, ok := r.users[id]
	if !ok {
		return auth.User{}, auth.ErrUserNotFound
	}
	if r.credentials != nil {
		u.PasswordChangeRequired = r.credentials.records[id].PasswordChangeRequired
	}
	return u, nil
}
func (r *memoryUserRepository) Create(_ context.Context, id, hash string, roles []string) error {
	if _, exists := r.users[id]; exists {
		return auth.ErrUserExists
	}
	r.users[id] = auth.User{UserID: id, Roles: roles, PasswordChangeRequired: true}
	if r.credentials != nil {
		r.credentials.records[id] = auth.CredentialRecord{UserID: id, PasswordHash: hash, PasswordChangeRequired: true}
	}
	return nil
}
func (r *memoryUserRepository) SetDisabled(_ context.Context, id string, disabled bool) error {
	u, ok := r.users[id]
	if !ok {
		return auth.ErrUserNotFound
	}
	if disabled && slices.Contains(u.Roles, auth.AdministratorRole) && r.enabledAdministratorCount(id) == 0 {
		return auth.ErrLastAdministrator
	}
	u.Disabled = disabled
	r.users[id] = u
	return nil
}
func (r *memoryUserRepository) SetRoles(_ context.Context, id string, roles []string) error {
	u, ok := r.users[id]
	if !ok {
		return auth.ErrUserNotFound
	}
	if !u.Disabled && slices.Contains(u.Roles, auth.AdministratorRole) && !slices.Contains(roles, auth.AdministratorRole) && r.enabledAdministratorCount(id) == 0 {
		return auth.ErrLastAdministrator
	}
	u.Roles = roles
	r.users[id] = u
	return nil
}
func (r *memoryUserRepository) ResetPassword(_ context.Context, id, password, hash string) error {
	if _, ok := r.users[id]; !ok {
		return auth.ErrUserNotFound
	}
	record := r.credentials.records[id]
	if bcrypt.CompareHashAndPassword([]byte(record.PasswordHash), []byte(password)) == nil {
		return auth.ErrPasswordUnchanged
	}
	record.PasswordHash = hash
	record.PasswordChangeRequired = true
	r.credentials.records[id] = record
	if r.sessions != nil {
		r.sessions.mu.Lock()
		defer r.sessions.mu.Unlock()
		for key, session := range r.sessions.sessions {
			if session.userID == id {
				session.revoked = true
				r.sessions.sessions[key] = session
			}
		}
	}
	return nil
}
func (r *memoryUserRepository) enabledAdministratorCount(exclude string) int {
	count := 0
	for id, u := range r.users {
		if id != exclude && !u.Disabled && slices.Contains(u.Roles, auth.AdministratorRole) {
			count++
		}
	}
	return count
}
func (r *memoryUserRepository) Bootstrap(_ context.Context, id, _ string) error {
	for _, u := range r.users {
		if slices.Contains(u.Roles, auth.AdministratorRole) {
			return nil
		}
	}
	if _, exists := r.users[id]; exists {
		return auth.ErrUserExists
	}
	r.users[id] = auth.User{UserID: id, Roles: []string{auth.AdministratorRole}}
	return nil
}

func testUsers(ids ...string) auth.Users {
	repository := &memoryUserRepository{users: map[string]auth.User{}}
	for _, id := range ids {
		repository.users[id] = auth.User{UserID: id, Roles: []string{}}
	}
	return auth.NewUsers(repository)
}

func TestUserRoleValidation(t *testing.T) {
	repository := &memoryUserRepository{users: map[string]auth.User{}}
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
	usersRepo := &memoryUserRepository{users: map[string]auth.User{}}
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
	credentialsRepo := &memoryCredentialRepository{records: map[string]auth.CredentialRecord{}}
	credentials := auth.NewCredentials(credentialsRepo)
	for _, id := range []string{"admin", "technician"} {
		if err := credentials.Create(context.Background(), id, "valid-password-123"); err != nil {
			t.Fatal(err)
		}
	}
	usersRepo.users["technician"] = auth.User{UserID: "technician", Roles: []string{auth.TechnicianRole}}
	router := routers.Setup(credentials, auth.NewSessions(newMemorySessionRepository()), users)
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
	credentialsRepo := &memoryCredentialRepository{records: map[string]auth.CredentialRecord{}}
	usersRepo := &memoryUserRepository{users: map[string]auth.User{}, credentials: credentialsRepo}
	users := auth.NewUsers(usersRepo)
	credentials := auth.NewCredentials(credentialsRepo)
	if err := users.Bootstrap(context.Background(), "admin", "admin-password-123"); err != nil {
		t.Fatal(err)
	}
	if err := credentials.Create(context.Background(), "admin", "admin-password-123"); err != nil {
		t.Fatal(err)
	}
	router := routers.Setup(credentials, auth.NewSessions(newMemorySessionRepository()), users)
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

func TestAdministratorPasswordReset(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "test-secret")
	credentialsRepo := &memoryCredentialRepository{records: map[string]auth.CredentialRecord{}}
	sessionsRepo := newMemorySessionRepository()
	usersRepo := &memoryUserRepository{users: map[string]auth.User{}, credentials: credentialsRepo, sessions: sessionsRepo}
	users := auth.NewUsers(usersRepo)
	credentials := auth.NewCredentials(credentialsRepo)
	if err := users.Bootstrap(context.Background(), "admin", "admin-password-123"); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"admin", "technician"} {
		if err := credentials.Create(context.Background(), id, "old-password-123"); err != nil {
			t.Fatal(err)
		}
	}
	usersRepo.users["technician"] = auth.User{UserID: "technician", Roles: []string{auth.TechnicianRole}}
	router := routers.Setup(credentials, auth.NewSessions(sessionsRepo), users)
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
