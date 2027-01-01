package messaging

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

const (
	defaultSubmissionMaxBytes = 256 << 20
	defaultOutcomeMaxBytes    = 64 << 20
	defaultOutcomeMaxAge      = 10 * time.Minute
	defaultSampleEventBytes   = 64 << 20
	// The server's usual window for recognizing a repeated publish. It may not
	// exceed a stream's maximum age.
	duplicateWindow = 2 * time.Minute
)

// StreamSettings are the configurable limits of Intake's streams.
type StreamSettings struct {
	// SubmissionMaxBytes limits the queue of submissions. A full queue refuses
	// new submissions.
	SubmissionMaxBytes int64
	// OutcomeMaxBytes limits retained outcomes. A full stream discards the oldest.
	OutcomeMaxBytes int64
	// OutcomeMaxAge is how long an outcome is retained.
	OutcomeMaxAge time.Duration
	// SampleEventMaxBytes limits retained sample events. A full stream discards
	// the oldest.
	SampleEventMaxBytes int64
}

// ParseStreamSettings reads the settings from environment variables, using
// lookup to get them. An unset or empty variable takes its default.
func ParseStreamSettings(lookup func(string) string) (StreamSettings, error) {
	settings := StreamSettings{
		SubmissionMaxBytes: defaultSubmissionMaxBytes,
		OutcomeMaxBytes:    defaultOutcomeMaxBytes,
		OutcomeMaxAge:      defaultOutcomeMaxAge,

		SampleEventMaxBytes: defaultSampleEventBytes,
	}
	for name, limit := range map[string]*int64{
		"TEST_RESULTS_MAX_BYTES":  &settings.SubmissionMaxBytes,
		"TEST_OUTCOMES_MAX_BYTES": &settings.OutcomeMaxBytes,
		"SAMPLE_EVENTS_MAX_BYTES": &settings.SampleEventMaxBytes,
	} {
		if value := lookup(name); value != "" {
			parsed, err := strconv.ParseInt(value, 10, 64)
			if err != nil || parsed <= 0 {
				return StreamSettings{}, fmt.Errorf("%s must be a positive number of bytes, not %q", name, value)
			}
			*limit = parsed
		}
	}
	if value := lookup("TEST_OUTCOMES_MAX_AGE"); value != "" {
		parsed, err := time.ParseDuration(value)
		if err != nil || parsed < time.Second {
			return StreamSettings{}, fmt.Errorf("TEST_OUTCOMES_MAX_AGE must be a duration of at least 1s, such as 10m, not %q", value)
		}
		settings.OutcomeMaxAge = parsed
	}
	return settings, nil
}

// Streams creates and updates the streams Intake owns.
type Streams struct {
	js       jetstream.JetStream
	settings StreamSettings
}

// NewStreams returns the streams reached through js, with the given limits.
func NewStreams(js jetstream.JetStream, settings StreamSettings) *Streams {
	return &Streams{js: js, settings: settings}
}

// Ensure creates each missing stream and applies the settings to existing ones.
func (s *Streams) Ensure(ctx context.Context) error {
	// Submissions have no maximum age: an unprocessed one is never discarded.
	err := s.ensure(ctx, SubmissionStream, func(config *jetstream.StreamConfig) {
		config.Subjects = []string{SubmissionSubject}
		config.Retention = jetstream.WorkQueuePolicy
		config.Discard = jetstream.DiscardNew
		config.MaxBytes = s.settings.SubmissionMaxBytes
		config.MaxAge = 0
		config.Duplicates = duplicateWindow
	})
	if err != nil {
		return err
	}
	// Events have no maximum age, so a consumer added or restored later can
	// still read them.
	err = s.ensure(ctx, SampleEventStream, func(config *jetstream.StreamConfig) {
		config.Subjects = []string{InvalidationSubject}
		config.Retention = jetstream.LimitsPolicy
		config.Discard = jetstream.DiscardOld
		config.MaxBytes = s.settings.SampleEventMaxBytes
		config.MaxAge = 0
		config.Duplicates = duplicateWindow
	})
	if err != nil {
		return err
	}
	return s.ensure(ctx, OutcomeStream, func(config *jetstream.StreamConfig) {
		config.Subjects = []string{"test-outcomes.>"}
		config.Retention = jetstream.LimitsPolicy
		config.Discard = jetstream.DiscardOld
		config.MaxBytes = s.settings.OutcomeMaxBytes
		config.MaxAge = s.settings.OutcomeMaxAge
		config.Duplicates = min(duplicateWindow, s.settings.OutcomeMaxAge)
	})
}

// ensure sets only what Intake depends on, so that an operator's choices, such
// as the number of replicas, survive an update.
func (s *Streams) ensure(ctx context.Context, name string, apply func(*jetstream.StreamConfig)) error {
	config := jetstream.StreamConfig{Name: name, Storage: jetstream.FileStorage}
	write := s.js.CreateStream
	existing, err := s.js.Stream(ctx, name)
	switch {
	case err == nil:
		config = existing.CachedInfo().Config
		write = s.js.UpdateStream
	case !errors.Is(err, jetstream.ErrStreamNotFound):
		return fmt.Errorf("look up stream %s: %w", name, err)
	}
	// A count limit would discard or refuse messages before the byte limit.
	config.MaxMsgs = -1
	config.MaxMsgsPerSubject = -1
	apply(&config)
	if _, err = write(ctx, config); err != nil {
		return fmt.Errorf("configure stream %s: %w", name, err)
	}
	return nil
}
