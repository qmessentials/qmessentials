//go:build integration

package messaging

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"testing"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// NATS_TEST_URL must point to a disposable JetStream server.
func TestSubscriberRecoversDeletedConsumerAndStream(t *testing.T) {
	url := os.Getenv("NATS_TEST_URL")
	if url == "" {
		t.Skip("NATS_TEST_URL is not set")
	}
	nc, err := nats.Connect(url, nats.MaxReconnects(-1))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	const stream, subject = "INTAKE_RECOVERY_TEST", "intake-recovery-test"
	create := func() {
		t.Helper()
		_, err := js.CreateStream(ctx, jetstream.StreamConfig{
			Name: stream, Subjects: []string{subject}, Storage: jetstream.MemoryStorage,
			Retention: jetstream.WorkQueuePolicy,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	create()
	defer js.DeleteStream(context.Background(), stream)
	subscriber := NewNatsSubscriber(js, nc)
	nc.SetDisconnectErrHandler(func(_ *nats.Conn, err error) { subscriber.Interrupt(err) })
	received := make(chan string, 4)
	if err := subscriber.Subscribe(ctx, stream, subject, func(_ context.Context, data []byte, _ bool) error {
		received <- string(data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	waitReady := func() {
		t.Helper()
		until := time.After(30 * time.Second)
		for !subscriber.Ready() {
			select {
			case <-until:
				t.Fatal("consumer did not become ready")
			case <-time.After(100 * time.Millisecond):
			}
		}
	}
	publishAndReceive := func(value string) {
		t.Helper()
		if _, err := js.Publish(ctx, subject, []byte(value)); err != nil {
			t.Fatal(err)
		}
		select {
		case got := <-received:
			if got != value {
				t.Fatalf("got %q, want %q", got, value)
			}
		case <-time.After(30 * time.Second):
			t.Fatal(fmt.Sprintf("did not consume %q", value))
		}
		// Let the acknowledgement remove the message before deleting the
		// consumer; otherwise a redelivery can race the next assertion.
		until := time.After(5 * time.Second)
		for {
			current, err := js.Stream(ctx, stream)
			if err != nil {
				t.Fatal(err)
			}
			info, err := current.Info(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if info.State.Msgs == 0 {
				break
			}
			select {
			case <-until:
				t.Fatal("message was not acknowledged")
			case <-time.After(20 * time.Millisecond):
			}
		}
	}
	waitReady()
	publishAndReceive("before")
	if err := js.DeleteConsumer(ctx, stream, "workers"); err != nil {
		t.Fatal(err)
	}
	publishAndReceive("after consumer deletion")
	if err := js.DeleteStream(ctx, stream); err != nil {
		t.Fatal(err)
	}
	create()
	publishAndReceive("after stream recreation")
}

// NATS_TEST_CONTAINER is a disposable Docker container. This verifies a
// pause longer than the client's usual reconnect window.
func TestSubscriberRecoversAfterFiveMinutePause(t *testing.T) {
	url, container := os.Getenv("NATS_TEST_URL"), os.Getenv("NATS_TEST_CONTAINER")
	if url == "" || container == "" {
		t.Skip("NATS_TEST_URL and NATS_TEST_CONTAINER are required")
	}
	nc, err := nats.Connect(url,
		nats.RetryOnFailedConnect(true), nats.MaxReconnects(-1),
		nats.ReconnectWait(time.Second), nats.PingInterval(5*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 7*time.Minute)
	defer cancel()
	const stream, subject = "INTAKE_LONG_PAUSE_TEST", "intake-long-pause-test"
	if _, err := js.CreateStream(ctx, jetstream.StreamConfig{
		Name: stream, Subjects: []string{subject}, Storage: jetstream.MemoryStorage,
		Retention: jetstream.WorkQueuePolicy,
	}); err != nil {
		t.Fatal(err)
	}
	defer js.DeleteStream(context.Background(), stream)
	subscriber := NewNatsSubscriber(js, nc)
	nc.SetDisconnectErrHandler(func(_ *nats.Conn, err error) { subscriber.Interrupt(err) })
	received := make(chan string, 1)
	if err := subscriber.Subscribe(ctx, stream, subject, func(_ context.Context, data []byte, _ bool) error {
		received <- string(data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	until := time.After(30 * time.Second)
	for !subscriber.Ready() {
		select {
		case <-until:
			t.Fatal("consumer did not start")
		case <-time.After(100 * time.Millisecond):
		}
	}
	docker := func(action string) error {
		output, err := exec.Command("docker", action, container).CombinedOutput()
		if err != nil {
			return fmt.Errorf("docker %s: %w: %s", action, err, output)
		}
		return nil
	}
	if err := docker("pause"); err != nil {
		t.Fatal(err)
	}
	defer docker("unpause")
	time.Sleep(5*time.Minute + 5*time.Second)
	if subscriber.Ready() {
		t.Fatal("consumer reported ready while NATS was paused")
	}
	if err := docker("unpause"); err != nil {
		t.Fatal(err)
	}
	until = time.After(30 * time.Second)
	for !subscriber.Ready() {
		select {
		case err := <-subscriber.Stalled():
			t.Fatalf("consumer stalled during outage: %v", err)
		case <-until:
			t.Fatal("consumer did not recover")
		case <-time.After(100 * time.Millisecond):
		}
	}
	if _, err := js.Publish(ctx, subject, []byte("after pause")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-received:
		if got != "after pause" {
			t.Fatalf("got %q", got)
		}
	case <-time.After(30 * time.Second):
		t.Fatal("did not consume after NATS recovered")
	}
}

func TestSubscriberSignalsUnrecoverableConsumerFailure(t *testing.T) {
	url := os.Getenv("NATS_TEST_URL")
	if url == "" {
		t.Skip("NATS_TEST_URL is not set")
	}
	nc, err := nats.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	subscriber := NewNatsSubscriber(js, nc)
	subscriber.retryEvery = 100 * time.Millisecond
	subscriber.giveUpAfter = time.Second
	if err := subscriber.Subscribe(ctx, "MISSING_INTAKE_TEST_STREAM", "missing-intake-test", func(context.Context, []byte, bool) error {
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-subscriber.Stalled():
		if err == nil || subscriber.Ready() {
			t.Fatalf("unexpected stalled state: %v", err)
		}
	case <-ctx.Done():
		t.Fatal("subscriber did not signal stalled state")
	}
}

func TestSubscriberStartsWhileNATSUnavailable(t *testing.T) {
	url, container := os.Getenv("NATS_TEST_URL"), os.Getenv("NATS_TEST_CONTAINER")
	if url == "" || container == "" {
		t.Skip("NATS_TEST_URL and NATS_TEST_CONTAINER are required")
	}
	setupConn, err := nats.Connect(url)
	if err != nil {
		t.Fatal(err)
	}
	setupJS, err := jetstream.New(setupConn)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	const stream, subject = "INTAKE_STARTUP_TEST", "intake-startup-test"
	if _, err := setupJS.CreateStream(ctx, jetstream.StreamConfig{
		Name: stream, Subjects: []string{subject}, Storage: jetstream.MemoryStorage,
		Retention: jetstream.WorkQueuePolicy,
	}); err != nil {
		t.Fatal(err)
	}
	setupConn.Close()
	docker := func(action string) error {
		output, err := exec.Command("docker", action, container).CombinedOutput()
		if err != nil {
			return fmt.Errorf("docker %s: %w: %s", action, err, output)
		}
		return nil
	}
	if err := docker("pause"); err != nil {
		t.Fatal(err)
	}
	defer docker("unpause")
	nc, err := nats.Connect(url,
		nats.RetryOnFailedConnect(true), nats.MaxReconnects(-1),
		nats.ReconnectWait(time.Second), nats.Timeout(time.Second))
	if err != nil {
		t.Fatal(err)
	}
	defer nc.Close()
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatal(err)
	}
	defer js.DeleteStream(context.Background(), stream)
	subscriber := NewNatsSubscriber(js, nc)
	nc.SetDisconnectErrHandler(func(_ *nats.Conn, err error) { subscriber.Interrupt(err) })
	received := make(chan string, 1)
	if err := subscriber.Subscribe(ctx, stream, subject, func(_ context.Context, data []byte, _ bool) error {
		received <- string(data)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if subscriber.Ready() {
		t.Fatal("consumer reported ready before NATS was available")
	}
	if err := docker("unpause"); err != nil {
		t.Fatal(err)
	}
	until := time.After(30 * time.Second)
	for !subscriber.Ready() {
		select {
		case <-until:
			t.Fatal("consumer did not start after NATS recovered")
		case <-time.After(100 * time.Millisecond):
		}
	}
	if _, err := js.Publish(ctx, subject, []byte("started")); err != nil {
		t.Fatal(err)
	}
	select {
	case got := <-received:
		if got != "started" {
			t.Fatalf("got %q", got)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("did not consume after delayed startup")
	}
}
