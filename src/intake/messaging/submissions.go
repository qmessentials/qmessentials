package messaging

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/qmessentials/qmessentials/intake/models"
)

// The stream and subject that queue submitted test results.
const (
	SubmissionStream  = "TEST_RESULTS"
	SubmissionSubject = "test-results"
)

// ErrSubmissionQueueFull means the queue has reached its limit and did not
// accept the submission.
var ErrSubmissionQueueFull = errors.New("submission queue is full")

// The server reports a full stream as a failure to store, told apart from
// other failures only by its description.
const jsErrCodeStreamStoreFailed jetstream.ErrorCode = 10077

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
	err = q.publisher.Publish(ctx, SubmissionSubject, data)
	var apiErr *jetstream.APIError
	if errors.As(err, &apiErr) && apiErr.ErrorCode == jsErrCodeStreamStoreFailed &&
		strings.Contains(apiErr.Description, "maximum bytes exceeded") {
		return fmt.Errorf("%w: %w", ErrSubmissionQueueFull, err)
	}
	return err
}
