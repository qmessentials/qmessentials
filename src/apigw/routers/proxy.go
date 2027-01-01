package routers

import (
	"errors"
	"log/slog"
	"net/http"
	"net/http/httputil"
	"net/url"
	"path"
	"slices"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/qmessentials/qmessentials/apigw/internal/auth"
)

const authenticatedRolesKey = "roles"

func registerProxyRoutes(r *gin.RouterGroup, sessions auth.Sessions, users auth.Users, apiSharedSecret string, intakeUrl, configUrl, subscriptionUrl *url.URL) {
	r.Any("/intake/*proxyPath", authenticateSession(sessions), authorizeProxy(users, "intake"), func(c *gin.Context) {
		proxyRequest(c, apiSharedSecret, intakeUrl)
	})
	r.Any("/config/*proxyPath", authenticateSession(sessions), authorizeProxy(users, "config"), func(c *gin.Context) {
		proxyRequest(c, apiSharedSecret, configUrl)
	})
	r.Any("/subscription/*proxyPath", authenticateSession(sessions), authorizeProxy(users, "subscription"), func(c *gin.Context) {
		proxyRequest(c, apiSharedSecret, subscriptionUrl)
	})
}

func authorizeProxy(users auth.Users, service string) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetString(authenticatedUserIDKey)
		user, err := users.Get(c.Request.Context(), userID)
		if errors.Is(err, auth.ErrUserNotFound) {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			return
		}
		if err != nil {
			slog.Error("Failed to load user roles", "error", err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Internal Server Error"})
			return
		}
		if user.Disabled {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"error": "Unauthorized"})
			return
		}
		if user.PasswordChangeRequired {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Password change required"})
			return
		}
		if !hasPermission(user.Roles, c.Request.Method, service, c.Param("proxyPath")) {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Forbidden"})
			return
		}
		c.Set(authenticatedRolesKey, user.Roles)
		c.Next()
	}
}

// hasPermission covers only the browser-facing routes currently exposed by the
// services. New routes must be classified before the gateway forwards them.
func hasPermission(roles []string, method, service, route string) bool {
	if path.Clean(route) != route {
		return false
	}
	parts := strings.Split(strings.TrimPrefix(route, "/"), "/")
	validID := func(id string) bool { return id != "" && id != "." && id != ".." }
	hasRole := func(role string) bool { return slices.Contains(roles, role) }

	switch service {
	case "config":
		if method == http.MethodGet && len(parts) == 1 && parts[0] == "void-reasons" {
			return hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodGet && len(parts) == 1 && parts[0] == "products" {
			return hasRole(auth.TechnicianRole) || hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodGet && len(parts) == 2 && parts[0] == "products" && validID(parts[1]) {
			return hasRole(auth.TechnicianRole) || hasRole(auth.QualityManagerRole)
		}
		// Editing products and their serial-number parsers.
		if method == http.MethodPut && len(parts) == 2 && parts[0] == "products" && validID(parts[1]) {
			return hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodGet && len(parts) == 3 && parts[0] == "products" && validID(parts[1]) && parts[2] == "parser" {
			return hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodPost && len(parts) == 1 && parts[0] == "parser-tests" {
			return hasRole(auth.QualityManagerRole)
		}
	case "intake":
		if method == http.MethodPost && len(parts) == 1 && parts[0] == "serial-checks" {
			return hasRole(auth.TechnicianRole) || hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodGet && len(parts) == 1 && parts[0] == "integrity" {
			return hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodPost && len(parts) == 2 && parts[0] == "integrity" && parts[1] == "epochs" {
			return hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodPost && len(parts) == 4 && parts[0] == "integrity" &&
			parts[1] == "incidents" && validID(parts[2]) && parts[3] == "resolve" {
			return hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodGet && len(parts) == 1 && parts[0] == "samples" {
			return hasRole(auth.TechnicianRole) || hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodGet && len(parts) == 2 && parts[0] == "samples" && validID(parts[1]) {
			return hasRole(auth.TechnicianRole) || hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodPost && len(parts) == 1 && parts[0] == "samples" {
			return hasRole(auth.TechnicianRole) || hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodPatch && len(parts) == 3 && parts[0] == "samples" && validID(parts[1]) && parts[2] == "status" {
			return hasRole(auth.TechnicianRole) || hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodPost && len(parts) == 3 && parts[0] == "samples" && validID(parts[1]) && parts[2] == "void" {
			return hasRole(auth.QualityManagerRole)
		}
		if method == http.MethodGet && len(parts) == 1 && parts[0] == "test-result-outcomes" {
			return hasRole(auth.TechnicianRole)
		}
		if method == http.MethodPost && len(parts) == 1 && parts[0] == "test-results" {
			return hasRole(auth.TechnicianRole)
		}
	case "subscription":
		// Subscription management has no role assignment yet; retain its
		// existing authenticated-user behavior for these known routes.
		if len(parts) == 1 && parts[0] == "subscriptions" {
			return method == http.MethodGet || method == http.MethodPost
		}
		if len(parts) == 2 && parts[0] == "subscriptions" && validID(parts[1]) && parts[1] != "active" {
			return method == http.MethodGet || method == http.MethodPut || method == http.MethodDelete
		}
	}
	return false
}

func proxyRequest(c *gin.Context, apiSharedSecret string, apiUrl *url.URL) {
	userID := c.GetString(authenticatedUserIDKey)
	roles := c.GetStringSlice(authenticatedRolesKey)
	proxyPath := c.Param("proxyPath")

	slog.Info("proxying request", "path", proxyPath, "user", userID, "dest", apiUrl.Host)
	proxy := &httputil.ReverseProxy{
		Rewrite: func(req *httputil.ProxyRequest) {
			req.SetXForwarded()
			req.Out.URL.Scheme = apiUrl.Scheme
			req.Out.URL.Host = apiUrl.Host
			req.Out.URL.Path = path.Join(apiUrl.Path, proxyPath)
			req.Out.URL.RawQuery = c.Request.URL.RawQuery
			req.Out.Header.Del("Cookie")
			req.Out.Header.Del("Authorization")
			req.Out.Header.Set("X-Internal-Token", apiSharedSecret)
			req.Out.Header.Set("X-User-Id", userID)
			req.Out.Header.Set("X-User-Roles", strings.Join(roles, ","))
		},
	}
	proxy.ServeHTTP(c.Writer, c.Request)
}
