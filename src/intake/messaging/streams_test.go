package messaging

import (
	"testing"
	"time"
)

func TestParseStreamSettings(t *testing.T) {
	parse := func(values map[string]string) (StreamSettings, error) {
		return ParseStreamSettings(func(name string) string { return values[name] })
	}
	got, err := parse(nil)
	want := StreamSettings{SubmissionMaxBytes: 256 << 20, OutcomeMaxBytes: 64 << 20, OutcomeMaxAge: 10 * time.Minute,
		SampleEventMaxBytes: 64 << 20}
	if err != nil || got != want {
		t.Fatalf("defaults: %+v, %v", got, err)
	}
	got, err = parse(map[string]string{
		"TEST_RESULTS_MAX_BYTES": "1000", "TEST_OUTCOMES_MAX_BYTES": "2000", "TEST_OUTCOMES_MAX_AGE": "90s",
		"SAMPLE_EVENTS_MAX_BYTES": "3000",
	})
	want = StreamSettings{SubmissionMaxBytes: 1000, OutcomeMaxBytes: 2000, OutcomeMaxAge: 90 * time.Second,
		SampleEventMaxBytes: 3000}
	if err != nil || got != want {
		t.Fatalf("configured: %+v, %v", got, err)
	}
	for name, values := range map[string][]string{
		"TEST_RESULTS_MAX_BYTES":  {"0", "-1", "1MB"},
		"TEST_OUTCOMES_MAX_BYTES": {"0", "lots"},
		"SAMPLE_EVENTS_MAX_BYTES": {"0", "lots"},
		"TEST_OUTCOMES_MAX_AGE":   {"0", "10", "-5m", "1ms"},
	} {
		for _, value := range values {
			if _, err := parse(map[string]string{name: value}); err == nil {
				t.Errorf("%s=%q was accepted", name, value)
			}
		}
	}
}
