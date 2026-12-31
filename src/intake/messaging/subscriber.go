package messaging

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// UnmarshalError marks a message that can never be processed. It is discarded
// rather than redelivered.
var UnmarshalError = errors.New("failed to unmarshal message")

// NewUnmarshalError marks err as an UnmarshalError.
func NewUnmarshalError(err error) error {
	return errors.Join(UnmarshalError, err)
}

// Handler processes one message. An error other than UnmarshalError causes
// redelivery, except on the last attempt.
type Handler func(ctx context.Context, data []byte, lastAttempt bool) error

// Subscriber delivers a subject's messages to a handler.
type Subscriber interface {
	// Subscribe starts delivering in the background until ctx ends.
	Subscribe(ctx context.Context, stream string, subject string, handler Handler) error
}

// NatsSubscriber is a Subscriber backed by a durable JetStream consumer.
type NatsSubscriber struct {
	js jetstream.JetStream
}

// NewNatsSubscriber returns a subscriber using js.
func NewNatsSubscriber(js jetstream.JetStream) *NatsSubscriber {
	return &NatsSubscriber{js: js}
}

const (
	maxDeliveries = 3
	// How long a delivery may go unanswered before it is sent again. It must
	// exceed the time a handler can take, so that attempts do not overlap.
	ackWait = 30 * time.Second
)

// Retries are few and quick because submitters are waiting for the outcome.
var retryDelays = []time.Duration{time.Second, 3 * time.Second}

// Subscribe implements Subscriber.
func (s *NatsSubscriber) Subscribe(ctx context.Context, stream string, subject string, handler Handler) error {
	consumer, err := s.js.CreateOrUpdateConsumer(ctx, stream, jetstream.ConsumerConfig{
		Durable:       "workers",
		FilterSubject: subject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		MaxDeliver:    maxDeliveries,
		AckWait:       ackWait,
	})
	if err != nil {
		return err
	}

	// Fetching one at a time keeps the acknowledgement wait from running while
	// a message waits its turn.
	iter, err := consumer.Messages(jetstream.PullMaxMessages(1))
	if err != nil {
		return err
	}

	go func() {
		defer iter.Stop()
		for {
			msg, err := iter.Next()
			if err != nil {
				if ctx.Err() != nil {
					return
				}
				slog.Error("message iterator error", "error", err)
				return
			}
			handleMessage(ctx, msg, handler)
		}
	}()

	go func() {
		<-ctx.Done()
		iter.Stop()
	}()

	return nil
}

func handleMessage(ctx context.Context, msg jetstream.Msg, handler Handler) {
	metadata, err := msg.Metadata()
	if err != nil {
		slog.Error("message metadata error", "error", err)
		return
	}
	attempt := int(metadata.NumDelivered)
	err = handler(ctx, msg.Data(), attempt >= maxDeliveries)
	switch {
	case err == nil:
		err = msg.Ack()
	case errors.Is(err, UnmarshalError):
		slog.Error("discarding unreadable message", "error", err)
		err = msg.Term()
	default:
		slog.Error("message handler error", "attempt", attempt, "error", err)
		err = msg.NakWithDelay(retryDelays[min(attempt, len(retryDelays))-1])
	}
	if err != nil {
		slog.Error("message acknowledgement error", "error", err)
	}
}
