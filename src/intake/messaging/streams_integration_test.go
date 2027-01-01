//go:build integration

package messaging

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/qmessentials/qmessentials/intake/models"
)

type streamFixture struct {
	t   *testing.T
	ctx context.Context
	nc  *nats.Conn
	js  jetstream.JetStream
}

// NATS_TEST_URL must point to a disposable JetStream server without Intake's
// streams: these tests create and delete them.
func newStreamFixture(t *testing.T) *streamFixture {
	t.Helper()
	url := os.Getenv("NATS_TEST_URL")
	if url == "" {
		t.Skip("NATS_TEST_URL is not set")
	}
	nc, err := nats.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	t.Cleanup(cancel)
	for _, name := range []string{SubmissionStream, OutcomeStream, SampleEventStream} {
		if _, err := js.Stream(ctx, name); !errors.Is(err, jetstream.ErrStreamNotFound) {
			t.Fatalf("%s: use an empty disposable server (%v)", name, err)
		}
		t.Cleanup(func() { _ = js.DeleteStream(context.Background(), name) })
	}
	return &streamFixture{t: t, ctx: ctx, nc: nc, js: js}
}

func (f *streamFixture) ensure(change func(*StreamSettings)) *Streams {
	f.t.Helper()
	settings, err := ParseStreamSettings(func(string) string { return "" })
	if err != nil {
		f.t.Fatal(err)
	}
	if change != nil {
		change(&settings)
	}
	streams := NewStreams(f.js, settings)
	if err := streams.Ensure(f.ctx); err != nil {
		f.t.Fatal(err)
	}
	return streams
}

func (f *streamFixture) info(name string) *jetstream.StreamInfo {
	f.t.Helper()
	stream, err := f.js.Stream(f.ctx, name)
	if err != nil {
		f.t.Fatal(err)
	}
	return stream.CachedInfo()
}

func (f *streamFixture) enqueue() error {
	value := 1.0
	return NewNatsSubmissionQueue(NewNatsPublisher(f.js)).Enqueue(f.ctx, models.TestResultSubmission{
		SubmissionID: uuid.New(), SerialNumber: "S1", CanonicalTestName: "width",
		TestResult: &value, SubmittedBy: "tech",
	})
}

// fill enqueues until the queue refuses, and returns how many it accepted.
func (f *streamFixture) fill() uint64 {
	f.t.Helper()
	for accepted := range uint64(1000) {
		if err := f.enqueue(); err != nil {
			if !errors.Is(err, ErrSubmissionQueueFull) {
				f.t.Fatal(err)
			}
			return accepted
		}
	}
	f.t.Fatal("the queue never filled")
	return 0
}

func (f *streamFixture) publishOutcomes(outcomes *NatsOutcomes, count int) {
	f.t.Helper()
	for i := range count {
		err := outcomes.PublishOutcome(f.ctx, models.TestResultOutcome{
			TestResultSubmission: models.TestResultSubmission{SubmittedBy: "tech", SerialNumber: fmt.Sprint(i)},
		})
		if err != nil {
			f.t.Fatal(err)
		}
	}
}

func (f *streamFixture) checkDefinitions(submissionBytes, outcomeBytes int64, outcomeAge time.Duration) {
	f.t.Helper()
	got := f.info(SubmissionStream).Config
	if got.Retention != jetstream.WorkQueuePolicy || got.Discard != jetstream.DiscardNew ||
		got.MaxBytes != submissionBytes || got.MaxAge != 0 || got.MaxMsgs != -1 ||
		got.MaxMsgsPerSubject != -1 || got.Storage != jetstream.FileStorage {
		f.t.Fatalf("%s: %+v", SubmissionStream, got)
	}
	got = f.info(OutcomeStream).Config
	if got.Retention != jetstream.LimitsPolicy || got.Discard != jetstream.DiscardOld ||
		got.MaxBytes != outcomeBytes || got.MaxAge != outcomeAge || got.Storage != jetstream.FileStorage {
		f.t.Fatalf("%s: %+v", OutcomeStream, got)
	}
}

func TestEnsureCreatesStreamsOnEmptyServer(t *testing.T) {
	f := newStreamFixture(t)
	f.ensure(nil)
	f.checkDefinitions(256<<20, 64<<20, 10*time.Minute)
	created := f.info(OutcomeStream).Created
	f.ensure(nil) // Unchanged settings are not an error.
	if !f.info(OutcomeStream).Created.Equal(created) {
		t.Fatal("the outcome stream was recreated")
	}
}

// The definitions the Compose setup script used to create.
func TestEnsureUpdatesExistingStreamsWithoutLosingMessages(t *testing.T) {
	f := newStreamFixture(t)
	for _, config := range []jetstream.StreamConfig{
		{Name: SubmissionStream, Subjects: []string{SubmissionSubject}, Retention: jetstream.WorkQueuePolicy,
			Description: "set by an operator"},
		{Name: OutcomeStream, Subjects: []string{"test-outcomes.>"}, MaxAge: 24 * time.Hour},
	} {
		if _, err := f.js.CreateStream(f.ctx, config); err != nil {
			t.Fatal(err)
		}
	}
	for range 5 {
		if err := f.enqueue(); err != nil {
			t.Fatal(err)
		}
	}
	f.publishOutcomes(NewNatsOutcomes(f.js, NewNatsPublisher(f.js)), 5)
	created := f.info(OutcomeStream).Created

	f.ensure(nil)

	f.checkDefinitions(256<<20, 64<<20, 10*time.Minute)
	for _, name := range []string{SubmissionStream, OutcomeStream} {
		if got := f.info(name).State.Msgs; got != 5 {
			t.Fatalf("%s holds %d messages", name, got)
		}
	}
	if got := f.info(SubmissionStream).Config.Description; got != "set by an operator" {
		t.Fatalf("operator's description: %q", got)
	}
	// Resuming browsers rely on an update not counting as a new stream.
	if !f.info(OutcomeStream).Created.Equal(created) {
		t.Fatal("the outcome stream was recreated")
	}
}

func TestFullSubmissionQueueKeepsAcceptedSubmissions(t *testing.T) {
	f := newStreamFixture(t)
	f.ensure(func(s *StreamSettings) { s.SubmissionMaxBytes = 4096 })
	accepted := f.fill()
	if state := f.info(SubmissionStream).State; accepted == 0 || state.Msgs != accepted || state.FirstSeq != 1 {
		t.Fatalf("accepted %d, state %+v", accepted, state)
	}

	// Lowering the limit below the queue's size discards nothing.
	f.ensure(func(s *StreamSettings) { s.SubmissionMaxBytes = 1024 })
	if state := f.info(SubmissionStream).State; state.Msgs != accepted || state.FirstSeq != 1 {
		t.Fatalf("after lowering: %+v", state)
	}
	if err := f.enqueue(); !errors.Is(err, ErrSubmissionQueueFull) {
		t.Fatalf("enqueue over the limit: %v", err)
	}
	if state := f.info(SubmissionStream).State; state.Msgs != accepted || state.FirstSeq != 1 {
		t.Fatalf("after refusing: %+v", state)
	}

	// Raising it makes room, and so does processing what is queued.
	f.ensure(func(s *StreamSettings) { s.SubmissionMaxBytes = 8192 })
	more := f.fill()
	if more == 0 {
		t.Fatal("raising the limit made no room")
	}
	consumer, err := f.js.CreateConsumer(f.ctx, SubmissionStream,
		jetstream.ConsumerConfig{AckPolicy: jetstream.AckExplicitPolicy})
	if err != nil {
		t.Fatal(err)
	}
	msg, err := consumer.Next()
	if err != nil {
		t.Fatal(err)
	}
	if err := msg.DoubleAck(f.ctx); err != nil {
		t.Fatal(err)
	}
	if got := f.info(SubmissionStream).State.Msgs; got != accepted+more-1 {
		t.Fatalf("after processing one: %d messages", got)
	}
	if err := f.enqueue(); err != nil {
		t.Fatalf("enqueue after processing one: %v", err)
	}
}

func TestOutcomeLimits(t *testing.T) {
	f := newStreamFixture(t)
	f.ensure(func(s *StreamSettings) { s.OutcomeMaxBytes = 4096 })
	outcomes := NewNatsOutcomes(f.js, NewNatsPublisher(f.js))
	f.publishOutcomes(outcomes, 100)
	state := f.info(OutcomeStream).State
	if state.Bytes > 4096 || state.FirstSeq == 1 || state.LastSeq != 100 {
		t.Fatalf("full outcome stream: %+v", state)
	}

	// A maximum age under the usual duplicate window is accepted, and applies.
	f.ensure(func(s *StreamSettings) { s.OutcomeMaxAge = time.Second })
	until := time.After(10 * time.Second)
	for f.info(OutcomeStream).State.Msgs > 0 {
		select {
		case <-until:
			t.Fatal("outcomes did not expire")
		case <-time.After(100 * time.Millisecond):
		}
	}
}

func TestPublishOutcomeRecreatesDeletedStream(t *testing.T) {
	f := newStreamFixture(t)
	streams := f.ensure(nil)
	outcomes := NewNatsOutcomes(f.js, NewNatsPublisher(f.js))
	outcomes.Prepare = streams.Ensure
	if err := f.js.DeleteStream(f.ctx, OutcomeStream); err != nil {
		t.Fatal(err)
	}
	f.publishOutcomes(outcomes, 1)
	if got := f.info(OutcomeStream).State.Msgs; got != 1 {
		t.Fatalf("%d outcomes", got)
	}
}

// A new server, or one that lost its data, is made ready by consuming.
func TestSubscriberCreatesAndRestoresStreams(t *testing.T) {
	f := newStreamFixture(t)
	settings, err := ParseStreamSettings(func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	subscriber := NewNatsSubscriber(f.js, f.nc)
	subscriber.Prepare = NewStreams(f.js, settings).Ensure
	ctx, cancel := context.WithCancel(f.ctx)
	defer cancel()
	received := make(chan struct{}, 4)
	if err := subscriber.Subscribe(ctx, SubmissionStream, SubmissionSubject,
		func(context.Context, []byte, bool) error {
			received <- struct{}{}
			return nil
		}); err != nil {
		t.Fatal(err)
	}
	// A consumer with no request waiting notices a deleted stream only when
	// heartbeats stop, after about half a minute.
	process := func() {
		t.Helper()
		until := time.After(time.Minute)
		for !subscriber.Ready() || f.enqueue() != nil {
			select {
			case <-until:
				t.Fatal("could not enqueue")
			case <-time.After(100 * time.Millisecond):
			}
		}
		select {
		case <-received:
		case <-until:
			t.Fatal("did not consume")
		}
	}
	process()
	for _, name := range []string{SubmissionStream, OutcomeStream} {
		if err := f.js.DeleteStream(f.ctx, name); err != nil {
			t.Fatal(err)
		}
	}
	process()
	f.checkDefinitions(256<<20, 64<<20, 10*time.Minute)
}
