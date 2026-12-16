package messaging

import (
	"context"
	"encoding/base64"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go/jetstream"
)

const OutcomeStream = "TEST_OUTCOMES"

// OutcomeSubject is the subject holding one user's outcomes. The user ID is
// encoded because it may contain characters that are special in a subject.
func OutcomeSubject(userID string) string {
	return "test-outcomes." + base64.RawURLEncoding.EncodeToString([]byte(userID))
}

type StoredOutcome struct {
	Sequence uint64
	Data     []byte
}

type OutcomeReader interface {
	// Read sends a user's retained outcomes after the given sequence, then new
	// ones as they arrive. The channel closes when ctx ends or reading fails.
	Read(ctx context.Context, userID string, after uint64) (<-chan StoredOutcome, error)
}

type NatsOutcomeReader struct {
	js jetstream.JetStream
}

func NewNatsOutcomeReader(js jetstream.JetStream) *NatsOutcomeReader {
	return &NatsOutcomeReader{js: js}
}

func (r *NatsOutcomeReader) Read(ctx context.Context, userID string, after uint64) (<-chan StoredOutcome, error) {
	config := jetstream.OrderedConsumerConfig{FilterSubjects: []string{OutcomeSubject(userID)}}
	if after > 0 {
		config.DeliverPolicy = jetstream.DeliverByStartSequencePolicy
		config.OptStartSeq = after + 1
	}
	consumer, err := r.js.OrderedConsumer(ctx, OutcomeStream, config)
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
			select {
			case outcomes <- StoredOutcome{Sequence: metadata.Sequence.Stream, Data: msg.Data()}:
			case <-ctx.Done():
				return
			}
		}
	}()
	return outcomes, nil
}
