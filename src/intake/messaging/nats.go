// Package messaging contains messaging-related functionality
package messaging

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

type NatsPublisher struct {
	js jetstream.JetStream
}

func NewNatsPublisher(js jetstream.JetStream) *NatsPublisher {
	return &NatsPublisher{js: js}
}

func (p *NatsPublisher) Publish(ctx context.Context, subject string, data []byte) error {
	_, err := p.js.Publish(ctx, subject, data)
	return err
}

type NatsSubscriber struct {
	js jetstream.JetStream
}

func NewNatsSubscriber(js jetstream.JetStream) *NatsSubscriber {
	return &NatsSubscriber{js: js}
}

const maxDeliveries = 5

var retryDelays = []time.Duration{5 * time.Second, 30 * time.Second, 2 * time.Minute, 10 * time.Minute}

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
