package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/models/configuration"
	"github.com/qmessentials/qmessentials/intake/repositories"
)

type consumerSamples struct {
	repositories.SampleRepository
	status string
}

func (s consumerSamples) GetBySerialNumber(_ context.Context, serial string) (*models.Sample, error) {
	if serial != "S1" {
		return nil, repositories.ErrSampleNotFound
	}
	return &models.Sample{SerialNumber: "S1", PartNumber: "P1", Status: s.status}, nil
}

type consumerResults struct {
	repositories.TestResultRepository
	existing *models.TestResult
	added    []models.TestResult
	addError error
}

func (r *consumerResults) GetBySubmissionID(context.Context, uuid.UUID) (*models.TestResult, error) {
	if r.existing == nil {
		return nil, repositories.ErrTestResultNotFound
	}
	return r.existing, nil
}

func (r *consumerResults) Add(_ context.Context, item *models.TestResult) (uuid.UUID, error) {
	if r.addError != nil {
		return uuid.Nil, r.addError
	}
	r.added = append(r.added, *item)
	return uuid.New(), nil
}

type consumerConfiguration struct {
	ConfigurationService
	err error
}

func (c consumerConfiguration) GetProductTestConfigurations(context.Context, string) ([]configuration.ProductTestConfiguration, error) {
	maximum := 10.0
	depth := configuration.Test{CanonicalTestName: "depth", AllowedModifiers: []string{"inner"}}
	return []configuration.ProductTestConfiguration{
		{Test: configuration.Test{CanonicalTestName: "width"}, SpecificModifiers: []string{"top", "left"},
			Unit: "mm", DecimalPlaces: 2},
		{Test: depth, Unit: "cm", DecimalPlaces: 2, MaxValue: &maximum},
	}, c.err
}

type outcomePublisher struct{ outcomes []models.TestResultOutcome }

func (p *outcomePublisher) Publish(_ context.Context, _ string, data []byte) error {
	var outcome models.TestResultOutcome
	if err := json.Unmarshal(data, &outcome); err != nil {
		return err
	}
	p.outcomes = append(p.outcomes, outcome)
	return nil
}

func submission(serial, test string, value float64, modifiers ...string) []byte {
	data, _ := json.Marshal(models.TestResultSubmission{
		SubmissionID: uuid.MustParse("0192f0c4-0000-7000-8000-000000000001"), SerialNumber: serial,
		CanonicalTestName: test, Modifiers: modifiers, TestResult: &value, SubmittedBy: "tech",
	})
	return data
}

func TestConsumerDecisions(t *testing.T) {
	stored := &models.TestResult{SerialNumber: "S1", CanonicalTestName: "depth", TestResult: 1.25}
	cases := []struct {
		name    string
		data    []byte
		status  string
		results consumerResults
		config  error
		outcome string
		reason  string
		added   int
	}{
		{name: "accepted", data: submission("S1", "depth", 1.25), outcome: "accepted", added: 1},
		{name: "allowed modifier", data: submission("S1", "depth", 1, "inner"), outcome: "accepted", added: 1},
		{name: "specific modifiers in any order", data: submission("S1", "width", 1, "left", "top"),
			outcome: "accepted", added: 1},
		{name: "unknown sample", data: submission("S2", "depth", 1), outcome: "rejected", reason: "Sample not found"},
		{name: "closed sample", data: submission("S1", "depth", 1), status: "COMPLETED", outcome: "rejected",
			reason: "Sample is not available for testing"},
		{name: "unconfigured test", data: submission("S1", "height", 1), outcome: "rejected",
			reason: "Test is not configured for this product"},
		{name: "missing modifier", data: submission("S1", "width", 1, "top"), outcome: "rejected",
			reason: "Modifiers are not valid for this test"},
		{name: "disallowed modifier", data: submission("S1", "depth", 1, "outer"), outcome: "rejected",
			reason: "Modifiers are not valid for this test"},
		{name: "too precise", data: submission("S1", "depth", 1.234), outcome: "rejected",
			reason: "Value has too many decimal places (maximum 2)"},
		{name: "duplicate", data: submission("S1", "depth", 1),
			results: consumerResults{addError: repositories.ErrDuplicateResult}, outcome: "rejected",
			reason: "A result is already recorded for this test"},
		{name: "redelivery", data: submission("S1", "depth", 1.25), status: "COMPLETED",
			results: consumerResults{existing: stored}, outcome: "accepted"},
		{name: "reused submission id", data: submission("S1", "depth", 2),
			results: consumerResults{existing: stored}, outcome: "rejected",
			reason: "Submission ID was already used for a different result"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			status := test.status
			if status == "" {
				status = "TESTING"
			}
			results := test.results
			publisher := &outcomePublisher{}
			consumer := NewTestResultConsumer(nil, publisher, consumerSamples{status: status}, &results,
				consumerConfiguration{err: test.config}, nil)
			if err := consumer.handleResult(context.Background(), test.data, false); err != nil {
				t.Fatal(err)
			}
			got := publisher.outcomes[0]
			if got.Status != test.outcome || got.Reason != test.reason || len(results.added) != test.added {
				t.Fatalf("outcome %q %q, added %d", got.Status, got.Reason, len(results.added))
			}
		})
	}
}

func TestConsumerStoresConfiguredSpecification(t *testing.T) {
	results := &consumerResults{}
	consumer := NewTestResultConsumer(nil, &outcomePublisher{}, consumerSamples{status: "TESTING"}, results,
		consumerConfiguration{}, nil)
	data := []byte(`{"submissionId":"0192f0c4-0000-7000-8000-000000000001","serialNumber":"S1",
		"canonicalTestName":"depth","testResult":3,"submittedBy":"tech","unit":"km","maxValue":999,"partNumber":"X"}`)
	if err := consumer.handleResult(context.Background(), data, false); err != nil {
		t.Fatal(err)
	}
	got := results.added[0]
	if got.PartNumber != "P1" || got.Unit != "cm" || got.DecimalPlaces != 2 || got.MinValue != nil ||
		got.MaxValue == nil || *got.MaxValue != 10 || *got.SubmittedBy != "tech" || got.HashValue == "" {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestConsumerRetriesTemporaryFailures(t *testing.T) {
	publisher := &outcomePublisher{}
	consumer := NewTestResultConsumer(nil, publisher, consumerSamples{status: "TESTING"}, &consumerResults{},
		consumerConfiguration{err: errors.New("configuration is down")}, nil)
	data := submission("S1", "depth", 1)
	if err := consumer.handleResult(context.Background(), data, false); err == nil || len(publisher.outcomes) != 0 {
		t.Fatalf("expected a retry without an outcome, got %v and %d", err, len(publisher.outcomes))
	}
	if err := consumer.handleResult(context.Background(), data, true); err != nil {
		t.Fatal(err)
	}
	if publisher.outcomes[0].Status != models.OutcomeFailed {
		t.Fatalf("status: %s", publisher.outcomes[0].Status)
	}
}
