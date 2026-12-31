package messaging

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/qmessentials/qmessentials/intake/models"
)

// The stream and subject that queue submitted test results.
const (
	SubmissionStream  = "TEST_RESULTS"
	SubmissionSubject = "test-results"
)

// SubmissionQueue holds test result submissions until they are decided.
type SubmissionQueue interface {
	// Enqueue stores a submission for later processing.
	Enqueue(ctx context.Context, submission models.TestResultSubmission) error
}

// NatsSubmissionQueue is a SubmissionQueue backed by JetStream.
type NatsSubmissionQueue struct {
	publisher Publisher
}

// NewNatsSubmissionQueue returns a queue that sends through publisher.
func NewNatsSubmissionQueue(publisher Publisher) *NatsSubmissionQueue {
	return &NatsSubmissionQueue{publisher: publisher}
}

// Enqueue implements SubmissionQueue.
func (q *NatsSubmissionQueue) Enqueue(ctx context.Context, submission models.TestResultSubmission) error {
	data, err := json.Marshal(submission)
	if err != nil {
		return fmt.Errorf("encode submission: %w", err)
	}
	return q.publisher.Publish(ctx, SubmissionSubject, data)
}
