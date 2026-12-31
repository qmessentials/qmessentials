package routers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/qmessentials/qmessentials/intake/messaging"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/services"
)

const (
	outcomeHeartbeat = 15 * time.Second
	// Ending the stream periodically makes the browser reconnect, so the gateway
	// checks the session and roles again.
	outcomeStreamLifetime = 5 * time.Minute
)

func submitTestResult(results *services.TestResultService) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := currentUser(c)
		var submission models.TestResultSubmission
		if err := c.ShouldBindJSON(&submission); err != nil && results.CanSubmit(user) {
			abort(c, http.StatusBadRequest, "Test result is not valid")
			return
		}
		err := results.Submit(c.Request.Context(), user, submission)
		var unavailable services.Unavailable
		switch {
		case errors.Is(err, services.ErrForbidden):
			abort(c, http.StatusForbidden, "Technician permission required")
		case errors.Is(err, services.ErrIncompleteSubmission):
			abort(c, http.StatusBadRequest, "Submission ID, serial number, test, and value are required")
		case errors.As(err, &unavailable):
			abort(c, http.StatusServiceUnavailable, unavailable.Reason)
		case err != nil:
			fail(c, http.StatusInternalServerError, err, "Failed to publish test result")
		default:
			c.JSON(http.StatusAccepted, gin.H{"submissionId": submission.SubmissionID})
		}
	}
}

// streamOutcomes sends the signed-in user's outcomes as server-sent events.
func streamOutcomes(results *services.TestResultService, availability services.AvailabilityChecker) gin.HandlerFunc {
	return func(c *gin.Context) {
		user := currentUser(c)
		if !results.CanSubmit(user) {
			abort(c, http.StatusForbidden, "Technician permission required")
			return
		}
		serialNumber := c.Query("serialNumber")
		// An absent or unreadable Last-Event-ID replays everything retained.
		after := messaging.ParsePosition(c.GetHeader("Last-Event-ID"))
		outcomes, err := results.Outcomes(c.Request.Context(), user, after)
		if err != nil {
			fail(c, http.StatusInternalServerError, err, "Failed to read outcomes")
			return
		}

		c.Header("Content-Type", "text/event-stream")
		c.Header("Cache-Control", "no-cache")
		c.Header("X-Accel-Buffering", "no")
		c.Status(http.StatusOK)
		send := func(event string) bool {
			if _, err := c.Writer.WriteString(event); err != nil {
				return false
			}
			c.Writer.Flush()
			return true
		}
		if !send("retry: 3000\n\n") {
			return
		}
		sendStatus := func(status services.AvailabilityStatus) bool {
			data, err := json.Marshal(status)
			if err != nil {
				_ = c.Error(err)
				return false
			}
			return send(fmt.Sprintf("event: intake-status\ndata: %s\n\n", data))
		}
		lastStatus := availability.Current()
		if !sendStatus(lastStatus) {
			return
		}

		heartbeat := time.NewTicker(outcomeHeartbeat)
		defer heartbeat.Stop()
		statusTick := time.NewTicker(2 * time.Second)
		defer statusTick.Stop()
		lifetime := time.After(outcomeStreamLifetime)
		for {
			select {
			case <-c.Request.Context().Done():
				return
			case <-lifetime:
				return
			case <-heartbeat.C:
				if !send(": heartbeat\n\n") {
					return
				}
			case <-statusTick.C:
				if status := availability.Current(); status != lastStatus {
					if !sendStatus(status) {
						return
					}
					lastStatus = status
				}
			case stored, open := <-outcomes:
				if !open {
					return
				}
				if serialNumber != "" && stored.Outcome.SerialNumber != serialNumber {
					continue
				}
				data, err := json.Marshal(stored.Outcome)
				if err != nil {
					_ = c.Error(err)
					continue
				}
				if !send(fmt.Sprintf("id: %s\ndata: %s\n\n", stored.Position, data)) {
					return
				}
			}
		}
	}
}
