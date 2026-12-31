package consumers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/messaging"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/services"
)

// Limits one attempt, so that an unresponsive dependency does not leave the
// submitter waiting.
const attemptTimeout = 5 * time.Second

const temporaryFailureReason = "The result could not be processed. Submit it again."

// TestResultConsumer processes queued test result submissions.
type TestResultConsumer struct {
	subscriber messaging.Subscriber
	results    *services.TestResultService
	outcomes   messaging.OutcomePublisher
}

// NewTestResultConsumer returns a consumer of queued submissions.
func NewTestResultConsumer(subscriber messaging.Subscriber, results *services.TestResultService,
	outcomes messaging.OutcomePublisher) *TestResultConsumer {
	return &TestResultConsumer{subscriber: subscriber, results: results, outcomes: outcomes}
}

// Subscribe starts processing submissions in the background until ctx ends.
func (c *TestResultConsumer) Subscribe(ctx context.Context) error {
	return c.subscriber.Subscribe(ctx, messaging.SubmissionStream, messaging.SubmissionSubject, c.handle)
}

func (c *TestResultConsumer) handle(ctx context.Context, data []byte, lastAttempt bool) error {
	var submission models.TestResultSubmission
	if err := json.Unmarshal(data, &submission); err != nil {
		return messaging.NewUnmarshalError(err)
	}
	// Without these there is nothing to record and nobody to tell.
	if submission.SubmissionID == uuid.Nil || submission.SubmittedBy == "" || submission.TestResult == nil {
		return messaging.NewUnmarshalError(errors.New("submission is incomplete"))
	}

	// The outcome is published with ctx, which outlives a timed-out attempt.
	attempt, cancel := context.WithTimeout(ctx, attemptTimeout)
	defer cancel()
	err := c.results.Record(attempt, submission)
	var rejected services.Rejection
	switch {
	case err == nil:
		return c.report(ctx, submission, models.OutcomeAccepted, "")
	case errors.As(err, &rejected):
		return c.report(ctx, submission, models.OutcomeRejected, rejected.Error())
	case lastAttempt:
		slog.Error("giving up on test result", "submissionId", submission.SubmissionID, "error", err)
		return c.report(ctx, submission, models.OutcomeFailed, temporaryFailureReason)
	default:
		return err
	}
}

func (c *TestResultConsumer) report(ctx context.Context, submission models.TestResultSubmission,
	status, reason string) error {
	submission.Modifiers = services.NormalizeModifiers(submission.Modifiers)
	err := c.outcomes.PublishOutcome(ctx, models.TestResultOutcome{
		TestResultSubmission: submission,
		Status:               status,
		Reason:               reason,
		OccurredAt:           time.Now().UTC(),
	})
	if err != nil {
		return fmt.Errorf("publish outcome: %w", err)
	}
	return nil
}
