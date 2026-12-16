package routers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/messaging"
	"github.com/qmessentials/qmessentials/intake/models"
)

const (
	outcomeHeartbeat = 15 * time.Second
	// Ending the stream periodically makes the browser reconnect, so the gateway
	// checks the session and roles again.
	outcomeStreamLifetime = 5 * time.Minute
)

// submitTestResult rejects only malformed requests. Everything that depends on
// stored data is decided by the consumer and reported as an outcome.
func submitTestResult(publisher messaging.Publisher) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !hasRole(c, "Technician") {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Technician permission required"})
			return
		}
		var submission models.TestResultSubmission
		if err := c.ShouldBindJSON(&submission); err != nil {
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "Test result is not valid"})
			return
		}
		if submission.SubmissionID == uuid.Nil || strings.TrimSpace(submission.SerialNumber) == "" ||
			strings.TrimSpace(submission.CanonicalTestName) == "" || submission.TestResult == nil {
			c.AbortWithStatusJSON(http.StatusBadRequest,
				gin.H{"error": "Submission ID, serial number, test, and value are required"})
			return
		}
		submission.SubmittedBy = c.GetHeader("X-User-Id")
		data, err := json.Marshal(submission)
		if err == nil {
			err = publisher.Publish(c.Request.Context(), "test-results", data)
		}
		if err != nil {
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Failed to publish test result"})
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"submissionId": submission.SubmissionID})
	}
}

// streamOutcomes sends the signed-in user's outcomes as server-sent events.
func streamOutcomes(reader messaging.OutcomeReader) gin.HandlerFunc {
	return func(c *gin.Context) {
		if !hasRole(c, "Technician") {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"error": "Technician permission required"})
			return
		}
		serialNumber := c.Query("serialNumber")
		// An absent or unreadable Last-Event-ID replays everything retained.
		after, err := strconv.ParseUint(c.GetHeader("Last-Event-ID"), 10, 64)
		if err != nil {
			after = 0
		}
		outcomes, err := reader.Read(c.Request.Context(), c.GetHeader("X-User-Id"), after)
		if err != nil {
			_ = c.Error(err)
			c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "Failed to read outcomes"})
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

		heartbeat := time.NewTicker(outcomeHeartbeat)
		defer heartbeat.Stop()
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
			case stored, open := <-outcomes:
				if !open {
					return
				}
				var outcome models.TestResultOutcome
				if err := json.Unmarshal(stored.Data, &outcome); err != nil {
					_ = c.Error(err)
					continue
				}
				if serialNumber != "" && outcome.SerialNumber != serialNumber {
					continue
				}
				if !send(fmt.Sprintf("id: %d\ndata: %s\n\n", stored.Sequence, stored.Data)) {
					return
				}
			}
		}
	}
}
