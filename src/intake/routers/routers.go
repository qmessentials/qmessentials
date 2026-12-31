package routers

import (
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/qmessentials/qmessentials/intake/middleware"
	"github.com/qmessentials/qmessentials/intake/models/auth"
	"github.com/qmessentials/qmessentials/intake/services"
)

// Setup builds Intake's HTTP routes. Health and liveness do not require
// the shared secret.
func Setup(samples *services.SampleService, results *services.TestResultService, apiSharedSecret string, availability services.AvailabilityChecker) *gin.Engine {
	r := gin.New()
	r.Use(middleware.Logging())
	r.Use(gin.Recovery())

	r.GET("/health", func(c *gin.Context) {
		if !availability.Check(c.Request.Context()).Ready {
			c.JSON(http.StatusServiceUnavailable, gin.H{"status": "DOWN"})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"status": "UP",
		})
	})
	r.GET("/live", func(c *gin.Context) {
		c.JSON(http.StatusOK, gin.H{"status": "UP"})
	})

	r.Use(middleware.SharedSecret(apiSharedSecret))

	r.GET("/samples", listSamples(samples))
	r.GET("/samples/:serialNumber", getSample(samples))
	r.POST("/samples", registerSample(samples))
	r.PATCH("/samples/:serialNumber/status", changeSampleStatus(samples))

	r.POST("/test-results", submitTestResult(results))
	r.GET("/test-result-outcomes", streamOutcomes(results, availability))
	return r
}

// currentUser is the identity the gateway forwarded with the request.
func currentUser(c *gin.Context) auth.User {
	user := auth.User{UserID: c.GetHeader("X-User-Id")}
	for _, role := range strings.Split(c.GetHeader("X-User-Roles"), ",") {
		user.Roles = append(user.Roles, strings.TrimSpace(role))
	}
	return user
}

func abort(c *gin.Context, status int, message string) {
	c.AbortWithStatusJSON(status, gin.H{"error": message})
}

// fail records an unexpected error for the request log and hides it from the client.
func fail(c *gin.Context, status int, err error, message string) {
	_ = c.Error(err)
	abort(c, status, message)
}
