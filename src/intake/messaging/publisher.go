package messaging

import (
	"context"

	"github.com/nats-io/nats.go/jetstream"
)

// Publisher sends raw messages to a subject.
type Publisher interface {
	// Publish returns once the message is stored by the stream.
	Publish(ctx context.Context, subject string, data []byte) error
}

// NatsPublisher is a Publisher backed by JetStream.
type NatsPublisher struct {
	js jetstream.JetStream
}

// NewNatsPublisher returns a publisher using js.
func NewNatsPublisher(js jetstream.JetStream) *NatsPublisher {
	return &NatsPublisher{js: js}
}

// Publish implements Publisher.
func (p *NatsPublisher) Publish(ctx context.Context, subject string, data []byte) error {
	_, err := p.js.Publish(ctx, subject, data)
	return err
}
