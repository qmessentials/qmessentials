package messaging

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/nats-io/nats.go/jetstream"
	"github.com/qmessentials/qmessentials/intake/models"
)

// OutcomeStream is the stream that retains test result outcomes.
const OutcomeStream = "TEST_OUTCOMES"

const (
	// How often the server confirms an idle read. A lost consumer is noticed
	// within two of these.
	outcomePullHeartbeat = 5 * time.Second
	// How long the server keeps a consumer nobody is reading.
	outcomeConsumerIdle = 5 * time.Minute
)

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

// Position is a place in the outcome stream. Sequence numbers restart when the
// stream is recreated, so a position also says which stream it belongs to.
type Position struct {
	// Stream identifies one creation of the outcome stream.
	Stream   int64
	Sequence uint64
}

// String formats a position for ParsePosition.
func (p Position) String() string {
	return fmt.Sprintf("%d-%d", p.Stream, p.Sequence)
}

// ParsePosition reads a formatted position. Anything else gives the zero
// Position, which is before every outcome.
func ParsePosition(value string) Position {
	stream, sequence, _ := strings.Cut(value, "-")
	var p Position
	var streamErr, sequenceErr error
	p.Stream, streamErr = strconv.ParseInt(stream, 10, 64)
	p.Sequence, sequenceErr = strconv.ParseUint(sequence, 10, 64)
	if streamErr != nil || sequenceErr != nil {
		return Position{}
	}
	return p
}

// StoredOutcome is an outcome and its position in the outcome stream.
type StoredOutcome struct {
	Position Position
	Outcome  models.TestResultOutcome
}

// OutcomeReader reads one user's outcomes.
type OutcomeReader interface {
	// Read sends a user's retained outcomes after the given position, then new
	// ones as they arrive. A position from an earlier creation of the stream
	// reads everything retained. The channel closes when ctx ends or reading
	// fails, including when the stream is deleted.
	Read(ctx context.Context, userID string, after Position) (<-chan StoredOutcome, error)
}

// NatsOutcomes is an OutcomePublisher and OutcomeReader backed by JetStream.
type NatsOutcomes struct {
	js        jetstream.JetStream
	publisher Publisher
	// Prepare, if set, recreates a missing outcome stream before publishing
	// again.
	Prepare func(context.Context) error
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
	subject := outcomeSubject(outcome.SubmittedBy)
	err = o.publisher.Publish(ctx, subject, data)
	if o.Prepare == nil || !errors.Is(err, jetstream.ErrNoStreamResponse) {
		return err
	}
	if err = o.Prepare(ctx); err != nil {
		return err
	}
	return o.publisher.Publish(ctx, subject, data)
}

// Read implements OutcomeReader.
//
// It does not use an ordered consumer: that replaces a lost consumer at the old
// sequence, even on a recreated stream, which skips outcomes. The consumer here
// is deleted with its stream, so reading ends and the caller starts again.
func (o *NatsOutcomes) Read(ctx context.Context, userID string, after Position) (<-chan StoredOutcome, error) {
	stream, err := o.streamID(ctx)
	if err != nil {
		return nil, err
	}
	config := jetstream.ConsumerConfig{
		FilterSubject:     outcomeSubject(userID),
		AckPolicy:         jetstream.AckNonePolicy,
		MemoryStorage:     true,
		InactiveThreshold: outcomeConsumerIdle,
	}
	if after.Stream == stream && after.Sequence > 0 {
		config.DeliverPolicy = jetstream.DeliverByStartSequencePolicy
		config.OptStartSeq = after.Sequence + 1
	}
	consumer, err := o.js.CreateConsumer(ctx, OutcomeStream, config)
	if err != nil {
		return nil, fmt.Errorf("create outcome consumer: %w", err)
	}
	// The stream may have been recreated while the consumer was being created.
	current, err := o.streamID(ctx)
	if err != nil {
		return nil, err
	}
	if current != stream {
		return nil, errors.New("outcome stream was recreated while starting to read it")
	}
	iter, err := consumer.Messages(
		jetstream.PullExpiry(2*outcomePullHeartbeat), jetstream.PullHeartbeat(outcomePullHeartbeat))
	if err != nil {
		return nil, fmt.Errorf("read outcomes: %w", err)
	}
	outcomes := make(chan StoredOutcome)
	stop := context.AfterFunc(ctx, iter.Stop)
	go func() {
		defer close(outcomes)
		defer iter.Stop()
		defer stop()
		var delivered uint64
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
			// Nothing is redelivered, so stop on a gap and let the caller
			// resume from the last outcome it received.
			delivered++
			if metadata.Sequence.Consumer != delivered {
				slog.Error("outcome delivery gap", "expected", delivered, "got", metadata.Sequence.Consumer)
				return
			}
			stored := StoredOutcome{Position: Position{Stream: stream, Sequence: metadata.Sequence.Stream}}
			if err = json.Unmarshal(msg.Data(), &stored.Outcome); err != nil {
				slog.Error("skipping unreadable outcome", "sequence", stored.Position.Sequence, "error", err)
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

// streamID identifies the current creation of the outcome stream.
func (o *NatsOutcomes) streamID(ctx context.Context) (int64, error) {
	stream, err := o.js.Stream(ctx, OutcomeStream)
	if err != nil {
		return 0, fmt.Errorf("look up outcome stream: %w", err)
	}
	return stream.CachedInfo().Created.UnixNano(), nil
}
