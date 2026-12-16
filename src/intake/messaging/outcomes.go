package messaging

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/qmessentials/qmessentials/intake/models"
)

// OutcomeStream is the stream that retains test result outcomes.
const OutcomeStream = "TEST_OUTCOMES"

// outcomeSubject is the subject holding one user's outcomes. The user ID is
// encoded because it may contain characters that are special in a subject.
func outcomeSubject(userID string) string {
	return "test-outcomes." + base64.RawURLEncoding.EncodeToString([]byte(userID))
}

// OutcomePublisher announces what happened to submissions.
type OutcomePublisher interface {
	// PublishOutcome stores an outcome for the user who submitted it.
	PublishOutcome(ctx context.Context, outcome models.TestResultOutcome) error
}

// StoredOutcome is an outcome and its position in the outcome stream.
type StoredOutcome struct {
	Sequence uint64
	Outcome  models.TestResultOutcome
}

// OutcomeReader reads one user's outcomes.
type OutcomeReader interface {
	// Read sends a user's retained outcomes after the given sequence, then new
	// ones as they arrive. The channel closes when ctx ends or reading fails.
	Read(ctx context.Context, userID string, after uint64) (<-chan StoredOutcome, error)
}

// NatsOutcomes is an OutcomePublisher and OutcomeReader backed by JetStream.
type NatsOutcomes struct {
	js        jetstream.JetStream
	publisher Publisher
}

// NewNatsOutcomes returns outcome storage that sends through publisher and
// reads through js.
func NewNatsOutcomes(js jetstream.JetStream, publisher Publisher) *NatsOutcomes {
	return &NatsOutcomes{js: js, publisher: publisher}
}

// PublishOutcome implements OutcomePublisher.
func (o *NatsOutcomes) PublishOutcome(ctx context.Context, outcome models.TestResultOutcome) error {
	data, err := json.Marshal(outcome)
	if err != nil {
		return fmt.Errorf("encode outcome: %w", err)
	}
	return o.publisher.Publish(ctx, outcomeSubject(outcome.SubmittedBy), data)
}

// Read implements OutcomeReader.
func (o *NatsOutcomes) Read(ctx context.Context, userID string, after uint64) (<-chan StoredOutcome, error) {
	config := jetstream.OrderedConsumerConfig{FilterSubjects: []string{outcomeSubject(userID)}}
	if after > 0 {
		config.DeliverPolicy = jetstream.DeliverByStartSequencePolicy
		config.OptStartSeq = after + 1
	}
	consumer, err := o.js.OrderedConsumer(ctx, OutcomeStream, config)
	if err != nil {
		return nil, fmt.Errorf("create outcome consumer: %w", err)
	}
	iter, err := consumer.Messages()
	if err != nil {
		return nil, fmt.Errorf("read outcomes: %w", err)
	}
	outcomes := make(chan StoredOutcome)
	stop := context.AfterFunc(ctx, iter.Stop)
	go func() {
		defer close(outcomes)
		defer iter.Stop()
		defer stop()
		for {
			msg, err := iter.Next()
			if err != nil {
				if ctx.Err() == nil {
					slog.Error("outcome iterator error", "error", err)
				}
				return
			}
			metadata, err := msg.Metadata()
			if err != nil {
				slog.Error("outcome metadata error", "error", err)
				return
			}
			stored := StoredOutcome{Sequence: metadata.Sequence.Stream}
			if err = json.Unmarshal(msg.Data(), &stored.Outcome); err != nil {
				slog.Error("skipping unreadable outcome", "sequence", stored.Sequence, "error", err)
				continue
			}
			select {
			case outcomes <- stored:
			case <-ctx.Done():
				return
			}
		}
	}()
	return outcomes, nil
}
