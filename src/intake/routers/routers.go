package routers

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/middleware"
	"github.com/qmessentials/qmessentials/intake/models/auth"
	"github.com/qmessentials/qmessentials/intake/repositories"
	"github.com/qmessentials/qmessentials/intake/services"
)

// Setup builds Intake's HTTP routes. Health and liveness do not require
// the shared secret.
func Setup(samples *services.SampleService, results *services.TestResultService, apiSharedSecret string,
	consuming func() bool, integrity ...*services.IntegrityService) *gin.Engine {
	r := gin.New()
	r.Use(middleware.Logging())
	r.Use(gin.Recovery())

	r.GET("/health", func(c *gin.Context) {
		if !consuming() {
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
	r.POST("/serial-checks", checkSerial(samples))
	r.PATCH("/samples/:serialNumber/status", changeSampleStatus(samples))

	r.POST("/samples/:serialNumber/void", voidSample(samples))

	r.POST("/test-results", submitTestResult(results))
	r.GET("/test-result-outcomes", streamOutcomes(results))
	if len(integrity) > 0 {
		r.GET("/integrity", func(c *gin.Context) {
			status, events, err := integrity[0].Status(c.Request.Context(), currentUser(c))
			switch {
			case err == services.ErrForbidden:
				abort(c, http.StatusForbidden, "Quality Manager permission required")
			case err != nil:
				fail(c, http.StatusInternalServerError, err, "Failed to read integrity status")
			default:
				c.JSON(http.StatusOK, gin.H{"status": status, "events": events})
			}
		})
		r.POST("/integrity/epochs", func(c *gin.Context) {
			var input struct {
				Reason string `json:"reason"`
			}
			if err := c.ShouldBindJSON(&input); err != nil {
				abort(c, http.StatusBadRequest, "A recovery reason is required")
				return
			}
			err := integrity[0].StartEpoch(c.Request.Context(), currentUser(c), input.Reason)
			integrityActionResult(c, err)
		})
		r.POST("/integrity/incidents/:incidentId/resolve", func(c *gin.Context) {
			var input struct {
				Reason string `json:"reason"`
			}
			if err := c.ShouldBindJSON(&input); err != nil {
				abort(c, http.StatusBadRequest, "A resolution reason is required")
				return
			}
			id, err := uuid.Parse(c.Param("incidentId"))
			if err != nil {
				abort(c, http.StatusBadRequest, "Invalid incident ID")
				return
			}
			integrityActionResult(c, integrity[0].ResolveIncident(c.Request.Context(), currentUser(c), id, input.Reason))
		})
	}
	return r
}

func integrityActionResult(c *gin.Context, err error) {
	switch {
	case errors.Is(err, services.ErrForbidden):
		abort(c, http.StatusForbidden, "Quality Manager permission required")
	case errors.Is(err, repositories.ErrIncidentNotFound):
		abort(c, http.StatusNotFound, "Integrity incident not found")
	case errors.Is(err, repositories.ErrChainBroken):
		abort(c, http.StatusConflict, "The chain still has an unresolved break")
	case err != nil:
		fail(c, http.StatusInternalServerError, err, "Could not record integrity action")
	default:
		c.Status(http.StatusNoContent)
	}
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
