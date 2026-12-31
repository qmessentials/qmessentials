package messaging

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync/atomic"
	"time"

	"github.com/nats-io/nats.go"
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
	// Prepare, if set, runs before each attempt to consume, so that a stream
	// lost with the server's data is restored.
	Prepare     func(context.Context) error
	js          jetstream.JetStream
	conn        *nats.Conn
	ready       atomic.Bool
	interrupt   chan struct{}
	stalled     chan error
	retryEvery  time.Duration
	giveUpAfter time.Duration
}

// NewNatsSubscriber returns a subscriber using js and its NATS connection.
func NewNatsSubscriber(js jetstream.JetStream, conn *nats.Conn) *NatsSubscriber {
	return &NatsSubscriber{js: js, conn: conn, interrupt: make(chan struct{}, 1),
		stalled: make(chan error, 1), retryEvery: retryInterval, giveUpAfter: consumerRecoveryTimeout}
}

const (
	maxDeliveries = 3
	// How long a delivery may go unanswered before it is sent again. It must
	// exceed the time a handler can take, so that attempts do not overlap.
	ackWait       = 30 * time.Second
	retryInterval = 2 * time.Second
	// A connected NATS server that cannot provide a working consumer is a
	// persistent configuration failure. Let the supervisor restart Intake.
	consumerRecoveryTimeout = 2 * time.Minute
)

// Retries are few and quick because submitters are waiting for the outcome.
var retryDelays = []time.Duration{time.Second, 3 * time.Second}

// Ready reports whether Intake has an active consumer and NATS is connected.
func (s *NatsSubscriber) Ready() bool {
	return s.conn.IsConnected() && s.ready.Load()
}

// Stalled receives a fatal recovery error. The caller should exit so its
// supervisor can restart Intake, stopping HTTP acceptance too.
func (s *NatsSubscriber) Stalled() <-chan error { return s.stalled }

// Interrupt stops the current iterator after a NATS disconnect. The next
// connection gets a fresh consumer and iterator.
func (s *NatsSubscriber) Interrupt(err error) {
	s.setReady(false)
	slog.Warn("NATS connection lost", "error", err)
	select {
	case s.interrupt <- struct{}{}:
	default:
	}
}

func (s *NatsSubscriber) setReady(ready bool) {
	if s.ready.Swap(ready) == ready {
		return
	}
	if ready {
		slog.Info("test result consumption recovered")
	} else {
		slog.Warn("test result consumption lost")
	}
}

// Subscribe implements Subscriber.
func (s *NatsSubscriber) Subscribe(ctx context.Context, stream string, subject string, handler Handler) error {
	go s.run(ctx, stream, subject, handler)
	return nil
}

func (s *NatsSubscriber) run(ctx context.Context, stream, subject string, handler Handler) {
	var failedSince time.Time
	for ctx.Err() == nil {
		if !s.conn.IsConnected() {
			failedSince = time.Time{}
			s.setReady(false)
		} else {
			startedAt := time.Now()
			err := s.consume(ctx, stream, subject, handler)
			if ctx.Err() != nil {
				break
			}
			s.setReady(false)
			slog.Error("test result consumer stopped", "error", err)
			// A paused or half-open connection can still look connected to
			// the client. Only count time when the server answers a flush.
			if s.conn.IsConnected() && s.conn.FlushTimeout(3*time.Second) == nil {
				if time.Since(startedAt) >= s.giveUpAfter {
					failedSince = time.Time{}
				}
				if failedSince.IsZero() {
					failedSince = time.Now()
				} else if time.Since(failedSince) >= s.giveUpAfter {
					select {
					case s.stalled <- fmt.Errorf("test result consumer unavailable for %s while NATS is connected: %w", s.giveUpAfter, err):
					default:
					}
					return
				}
			} else {
				failedSince = time.Time{}
			}
		}
		select {
		case <-ctx.Done():
		case <-time.After(s.retryEvery):
		}
	}
	s.setReady(false)
}

func (s *NatsSubscriber) consume(ctx context.Context, stream, subject string, handler Handler) error {
	setupCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	if s.Prepare != nil {
		if err := s.Prepare(setupCtx); err != nil {
			cancel()
			return err
		}
	}
	consumer, err := s.js.CreateOrUpdateConsumer(setupCtx, stream, jetstream.ConsumerConfig{
		Durable:       "workers",
		FilterSubject: subject,
		AckPolicy:     jetstream.AckExplicitPolicy,
		MaxDeliver:    maxDeliveries,
		AckWait:       ackWait,
	})
	cancel()
	if err != nil {
		return err
	}
	// Fetching one at a time keeps the acknowledgement wait from running while
	// a message waits its turn.
	iter, err := consumer.Messages(jetstream.PullMaxMessages(1))
	if err != nil {
		return err
	}
	// A disconnect during consumer creation belongs to the old connection.
	select {
	case <-s.interrupt:
	default:
	}
	defer iter.Stop()
	stop := make(chan struct{})
	go func() {
		select {
		case <-ctx.Done():
			iter.Stop()
		case <-s.interrupt:
			iter.Stop()
		case <-stop:
		}
	}()
	defer close(stop)
	if !s.conn.IsConnected() {
		return errors.New("NATS disconnected before consumption started")
	}
	s.setReady(true)
	for {
		msg, err := iter.Next()
		if err != nil {
			return err
		}
		handleMessage(ctx, msg, handler)
	}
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
