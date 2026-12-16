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

const maxDeliveries = 5

var retryDelays = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute}

// Subscribe implements Subscriber.
func (s *NatsSubscriber) Subscribe(ctx context.Context, stream string, subject string, handler Handler) error {
	consumer, err := s.js.CreateOrUpdateConsumer(ctx, stream, jetstream.ConsumerConfig{
		Durable:       "workers",
		FilterSubject: subject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		MaxDeliver:    maxDeliveries,
		BackOff:       retryDelays,
	})
	if err != nil {
		return err
	}

	iter, err := consumer.Messages()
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
