package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"github.com/qmessentials/qmessentials/apigw/internal/auth"
	"github.com/qmessentials/qmessentials/apigw/internal/models"
	"github.com/qmessentials/qmessentials/apigw/routers"
)

func TestProxyPermissions(t *testing.T) {
	t.Setenv("API_SHARED_SECRET", "test-secret")
	var forwarded atomic.Int32
	expectedRoles := map[string]string{
		"admin": "Administrator", "manager": "Quality Manager", "technician": "Technician",
		"both": "Technician,Quality Manager", "disabled": "Technician",
	}
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		forwarded.Add(1)
		if r.Header.Get("X-Internal-Token") != "test-secret" || r.Header.Get("X-User-Id") == "" {
			t.Errorf("missing trusted proxy headers: %v", r.Header)
		}
		if got, want := r.Header.Get("X-User-Roles"), expectedRoles[r.Header.Get("X-User-Id")]; got != want {
			t.Errorf("forwarded roles = %q, want %q", got, want)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	defer backend.Close()
	for _, name := range []string{"CONFIG_URL", "INTAKE_URL", "SUBSCRIPTION_URL"} {
		t.Setenv(name, backend.URL)
	}

	usersRepo := &memoryUserRepository{users: map[string]models.User{
		"admin":      {UserID: "admin", Roles: []string{auth.AdministratorRole}},
		"manager":    {UserID: "manager", Roles: []string{auth.QualityManagerRole}},
		"technician": {UserID: "technician", Roles: []string{auth.TechnicianRole}},
		"unassigned": {UserID: "unassigned", Roles: []string{}},
		"disabled":   {UserID: "disabled", Disabled: true, Roles: []string{auth.TechnicianRole}},
		"both":       {UserID: "both", Roles: []string{auth.TechnicianRole, auth.QualityManagerRole}},
	}}
	sessions := auth.NewSessions(newMemorySessionRepository())
	router := routers.Setup(auth.NewCredentials(&memoryCredentialRepository{}), sessions, auth.NewUsers(usersRepo))
	gateway := httptest.NewServer(router)
	defer gateway.Close()
	cookies := map[string]*http.Cookie{}
	for id := range usersRepo.users {
		token, _, err := sessions.Create(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		cookies[id] = &http.Cookie{Name: "session", Value: token}
	}

	tests := []struct {
		name, user, method, route string
		want                      int
	}{
		{"anonymous", "", "GET", "/api/intake/samples", http.StatusUnauthorized},
		{"invalid session", "invalid", "GET", "/api/intake/samples", http.StatusUnauthorized},
		{"disabled account", "disabled", "GET", "/api/intake/samples", http.StatusUnauthorized},
		{"technician product read", "technician", "GET", "/api/config/products/widget", http.StatusNoContent},
		{"manager product read", "manager", "GET", "/api/config/products/widget", http.StatusNoContent},
		{"technician product list", "technician", "GET", "/api/config/products?activeOnly=true", http.StatusNoContent},
		{"manager product list", "manager", "GET", "/api/config/products?activeOnly=true", http.StatusNoContent},
		{"user with both roles reads product", "both", "GET", "/api/config/products/widget", http.StatusNoContent},
		{"administrator does not inherit product read", "admin", "GET", "/api/config/products/widget", http.StatusForbidden},
		{"unassigned product read", "unassigned", "GET", "/api/config/products/widget", http.StatusForbidden},
		{"manager product update", "manager", "PUT", "/api/config/products/widget", http.StatusNoContent},
		{"technician product update", "technician", "PUT", "/api/config/products/widget", http.StatusForbidden},
		{"manager parser read", "manager", "GET", "/api/config/products/widget/parser", http.StatusNoContent},
		{"technician parser read", "technician", "GET", "/api/config/products/widget/parser", http.StatusForbidden},
		{"manager parser test", "manager", "POST", "/api/config/parser-tests", http.StatusNoContent},
		{"technician parser test", "technician", "POST", "/api/config/parser-tests", http.StatusForbidden},
		{"technician serial check", "technician", "POST", "/api/intake/serial-checks", http.StatusNoContent},
		{"administrator serial check", "admin", "POST", "/api/intake/serial-checks", http.StatusForbidden},
		{"anonymous product update", "", "PUT", "/api/config/products/widget", http.StatusUnauthorized},
		{"anonymous parser test", "", "POST", "/api/config/parser-tests", http.StatusUnauthorized},
		{"anonymous serial check", "", "POST", "/api/intake/serial-checks", http.StatusUnauthorized},
		{"configuration write is not exposed", "manager", "POST", "/api/config/products", http.StatusForbidden},
		{"internal metadata is not browser facing", "technician", "GET", "/api/config/products/widget/metadata", http.StatusForbidden},
		{"technician sample list", "technician", "GET", "/api/intake/samples", http.StatusNoContent},
		{"user with both roles reads samples", "both", "GET", "/api/intake/samples", http.StatusNoContent},
		{"technician sample detail", "technician", "GET", "/api/intake/samples/ABC", http.StatusNoContent},
		{"manager sample list", "manager", "GET", "/api/intake/samples", http.StatusNoContent},
		{"manager sample detail", "manager", "GET", "/api/intake/samples/ABC", http.StatusNoContent},
		{"manager integrity status", "manager", "GET", "/api/intake/integrity", http.StatusNoContent},
		{"technician integrity status", "technician", "GET", "/api/intake/integrity", http.StatusForbidden},
		{"manager starts integrity epoch", "manager", "POST", "/api/intake/integrity/epochs", http.StatusNoContent},
		{"technician cannot start integrity epoch", "technician", "POST", "/api/intake/integrity/epochs", http.StatusForbidden},
		{"manager resolves integrity incident", "manager", "POST", "/api/intake/integrity/incidents/123/resolve", http.StatusNoContent},
		{"technician sample create", "technician", "POST", "/api/intake/samples", http.StatusNoContent},
		{"manager sample create", "manager", "POST", "/api/intake/samples", http.StatusNoContent},
		{"technician status change", "technician", "PATCH", "/api/intake/samples/ABC/status", http.StatusNoContent},
		{"manager status change", "manager", "PATCH", "/api/intake/samples/ABC/status", http.StatusNoContent},
		{"unassigned sample create", "unassigned", "POST", "/api/intake/samples", http.StatusForbidden},
		{"technician result submission", "technician", "POST", "/api/intake/test-results", http.StatusNoContent},
		{"user with both roles submits result", "both", "POST", "/api/intake/test-results", http.StatusNoContent},
		{"manager does not inherit result submission", "manager", "POST", "/api/intake/test-results", http.StatusForbidden},
		{"technician outcome stream", "technician", "GET", "/api/intake/test-result-outcomes", http.StatusNoContent},
		{"manager outcome stream", "manager", "GET", "/api/intake/test-result-outcomes", http.StatusForbidden},
		{"internal test configurations are not browser facing", "technician", "GET", "/api/config/products/widget/test-configurations", http.StatusForbidden},
		{"legacy result patch is not authorized", "technician", "PATCH", "/api/intake/test-results/123", http.StatusForbidden},
		{"unknown intake route", "technician", "GET", "/api/intake/other", http.StatusForbidden},
		{"subscription list stays authenticated", "unassigned", "GET", "/api/subscription/subscriptions", http.StatusNoContent},
		{"subscription create stays authenticated", "unassigned", "POST", "/api/subscription/subscriptions", http.StatusNoContent},
		{"subscription detail stays authenticated", "unassigned", "GET", "/api/subscription/subscriptions/1", http.StatusNoContent},
		{"subscription update stays authenticated", "unassigned", "PUT", "/api/subscription/subscriptions/1", http.StatusNoContent},
		{"subscription delete stays authenticated", "unassigned", "DELETE", "/api/subscription/subscriptions/1", http.StatusNoContent},
		{"internal active subscriptions are not browser facing", "unassigned", "GET", "/api/subscription/subscriptions/active", http.StatusForbidden},
		{"unknown subscription route", "unassigned", "PATCH", "/api/subscription/subscriptions/1", http.StatusForbidden},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			before := forwarded.Load()
			req, err := http.NewRequest(test.method, gateway.URL+test.route, nil)
			if err != nil {
				t.Fatal(err)
			}
			if cookie := cookies[test.user]; cookie != nil {
				req.AddCookie(cookie)
			} else if test.user == "invalid" {
				req.AddCookie(&http.Cookie{Name: "session", Value: "invalid"})
			}
			req.Header.Set("X-User-Roles", "Administrator")
			response, err := gateway.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer response.Body.Close()
			if response.StatusCode != test.want {
				t.Fatalf("got %d, want %d", response.StatusCode, test.want)
			}
			if forwarded.Load() != before+boolToInt32(test.want == http.StatusNoContent) {
				t.Fatalf("unexpected backend forwarding for %s %s", test.method, test.route)
			}
		})
	}

	// Roles are read on each decision, so changes affect an existing session.
	usersRepo.users["technician"] = models.User{UserID: "technician", Roles: []string{auth.QualityManagerRole}}
	expectedRoles["technician"] = auth.QualityManagerRole
	for _, test := range []struct {
		route string
		want  int
	}{
		{"/api/intake/samples", http.StatusNoContent},
		{"/api/config/products/widget", http.StatusNoContent},
	} {
		req, err := http.NewRequest(http.MethodGet, gateway.URL+test.route, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.AddCookie(cookies["technician"])
		response, err := gateway.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer response.Body.Close()
		if response.StatusCode != test.want {
			t.Fatalf("role change: %s got %d, want %d", test.route, response.StatusCode, test.want)
		}
	}
}

func boolToInt32(value bool) int32 {
	if value {
		return 1
	}
	return 0
}
