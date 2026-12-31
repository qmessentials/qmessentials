//go:build integration

package messaging

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
	"github.com/qmessentials/qmessentials/intake/models"
)

type outcomeFixture struct {
	t        *testing.T
	ctx      context.Context
	js       jetstream.JetStream
	outcomes *NatsOutcomes
}

// NATS_TEST_URL must point to a disposable JetStream server: these tests
// create and delete the outcome stream.
func newOutcomeFixture(t *testing.T) *outcomeFixture {
	t.Helper()
	url := os.Getenv("NATS_TEST_URL")
	if url == "" {
		t.Skip("NATS_TEST_URL is not set")
	}
	nc, err := nats.Connect(url, nats.MaxReconnects(-1), nats.ReconnectWait(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(nc.Close)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	t.Cleanup(cancel)
	if _, err := js.Stream(ctx, OutcomeStream); err == nil {
		t.Fatalf("%s already exists; use a disposable server", OutcomeStream)
	}
	f := &outcomeFixture{t: t, ctx: ctx, js: js, outcomes: NewNatsOutcomes(js, NewNatsPublisher(js))}
	f.createStream()
	t.Cleanup(func() { _ = js.DeleteStream(context.Background(), OutcomeStream) })
	return f
}

func (f *outcomeFixture) createStream() {
	f.t.Helper()
	if _, err := f.js.CreateStream(f.ctx, jetstream.StreamConfig{
		Name: OutcomeStream, Subjects: []string{"test-outcomes.>"}, Storage: jetstream.FileStorage,
	}); err != nil {
		f.t.Fatal(err)
	}
}

func (f *outcomeFixture) recreateStream() {
	f.t.Helper()
	if err := f.js.DeleteStream(f.ctx, OutcomeStream); err != nil {
		f.t.Fatal(err)
	}
	f.createStream()
}

func (f *outcomeFixture) publish(ids ...string) {
	f.t.Helper()
	for _, id := range ids {
		err := f.outcomes.PublishOutcome(f.ctx, models.TestResultOutcome{
			TestResultSubmission: models.TestResultSubmission{SubmittedBy: "tech", SerialNumber: id},
		})
		if err != nil {
			f.t.Fatal(err)
		}
	}
}

// read starts reading and returns the channel and a function that stops it.
func (f *outcomeFixture) read(after Position) (<-chan StoredOutcome, context.CancelFunc) {
	f.t.Helper()
	ctx, cancel := context.WithCancel(f.ctx)
	f.t.Cleanup(cancel)
	outcomes, err := f.outcomes.Read(ctx, "tech", after)
	if err != nil {
		f.t.Fatal(err)
	}
	return outcomes, cancel
}

// expect receives exactly the named outcomes and returns the last position.
func (f *outcomeFixture) expect(outcomes <-chan StoredOutcome, ids ...string) Position {
	f.t.Helper()
	var got []string
	var last Position
	for len(got) < len(ids) {
		select {
		case stored, open := <-outcomes:
			if !open {
				f.t.Fatalf("reading ended after %v, want %v", got, ids)
			}
			got = append(got, stored.Outcome.SerialNumber)
			last = stored.Position
		case <-time.After(20 * time.Second):
			f.t.Fatalf("received %v, want %v", got, ids)
		}
	}
	if !slices.Equal(got, ids) {
		f.t.Fatalf("received %v, want %v", got, ids)
	}
	select {
	case stored, open := <-outcomes:
		if open {
			f.t.Fatalf("unexpected outcome %q", stored.Outcome.SerialNumber)
		}
		f.t.Fatal("reading ended")
	case <-time.After(300 * time.Millisecond):
	}
	return last
}

// expectEnd waits for reading to end without receiving anything more.
func (f *outcomeFixture) expectEnd(outcomes <-chan StoredOutcome) {
	f.t.Helper()
	select {
	case stored, open := <-outcomes:
		if open {
			f.t.Fatalf("received %q instead of ending", stored.Outcome.SerialNumber)
		}
	case <-time.After(20 * time.Second):
		f.t.Fatal("reading did not end")
	}
}

func TestReadResumesAfterPositionInSameStream(t *testing.T) {
	f := newOutcomeFixture(t)
	f.publish("a", "b")
	outcomes, stop := f.read(Position{})
	last := f.expect(outcomes, "a", "b")
	stop()
	f.publish("c")
	outcomes, _ = f.read(ParsePosition(last.String()))
	f.expect(outcomes, "c")
	f.publish("d")
	f.expect(outcomes, "d")
}

func TestReadAfterStreamRecreated(t *testing.T) {
	for name, replacements := range map[string][]string{
		"behind the old position": {"new-1"},
		"at the old position":     {"new-1", "new-2"},
		"past the old position":   {"new-1", "new-2", "new-3", "new-4"},
		"with nothing published":  {},
	} {
		t.Run(name, func(t *testing.T) {
			f := newOutcomeFixture(t)
			f.publish("old-1", "old-2")
			open, _ := f.read(Position{})
			last := f.expect(open, "old-1", "old-2")

			f.recreateStream()
			f.publish(replacements...)

			// The open read ends without delivering from the new stream.
			f.expectEnd(open)
			outcomes, _ := f.read(last)
			f.expect(outcomes, replacements...)
			f.publish("later")
			f.expect(outcomes, "later")
		})
	}
}

// NATS_TEST_CONTAINER is the disposable server's Docker container.
func TestReadResumesAfterServerRestart(t *testing.T) {
	container := os.Getenv("NATS_TEST_CONTAINER")
	if container == "" {
		t.Skip("NATS_TEST_CONTAINER is not set")
	}
	f := newOutcomeFixture(t)
	f.publish("a", "b")
	open, _ := f.read(Position{})
	last := f.expect(open, "a", "b")

	if output, err := exec.Command("docker", "restart", container).CombinedOutput(); err != nil {
		t.Fatal(fmt.Errorf("docker restart: %w: %s", err, output))
	}
	// The server kept the stream but not the consumer, so the open read ends.
	f.expectEnd(open)
	f.publish("c")
	outcomes, _ := f.read(last)
	f.expect(outcomes, "c")
}
