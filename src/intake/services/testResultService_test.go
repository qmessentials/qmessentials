package services

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/clients"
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
	clients.ConfigurationClient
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

func submission(serial, test string, value float64, modifiers ...string) models.TestResultSubmission {
	return models.TestResultSubmission{
		SubmissionID: uuid.MustParse("0192f0c4-0000-7000-8000-000000000001"), SerialNumber: serial,
		CanonicalTestName: test, Modifiers: modifiers, TestResult: &value, SubmittedBy: "tech",
	}
}

func newService(status string, results *consumerResults, configurationError error) *TestResultService {
	return NewTestResultService(consumerSamples{status: status}, results,
		consumerConfiguration{err: configurationError}, nil, nil, nil, nil)
}

func TestRecordDecisions(t *testing.T) {
	stored := &models.TestResult{SerialNumber: "S1", CanonicalTestName: "depth", TestResult: 1.25}
	cases := []struct {
		name    string
		input   models.TestResultSubmission
		status  string
		results consumerResults
		reason  string // empty when accepted
		added   int
	}{
		{name: "accepted", input: submission("S1", "depth", 1.25), added: 1},
		{name: "allowed modifier", input: submission("S1", "depth", 1, "inner"), added: 1},
		{name: "specific modifiers in any order", input: submission("S1", "width", 1, "left", "top"),
			added: 1},
		{name: "unknown sample", input: submission("S2", "depth", 1), reason: "Sample not found"},
		{name: "closed sample", input: submission("S1", "depth", 1), status: "COMPLETED",
			reason: "Sample is not available for testing"},
		{name: "unconfigured test", input: submission("S1", "height", 1),
			reason: "Test is not configured for this product"},
		{name: "missing modifier", input: submission("S1", "width", 1, "top"),
			reason: "Modifiers are not valid for this test"},
		{name: "disallowed modifier", input: submission("S1", "depth", 1, "outer"),
			reason: "Modifiers are not valid for this test"},
		{name: "too precise", input: submission("S1", "depth", 1.234),
			reason: "Value has too many decimal places (maximum 2)"},
		{name: "duplicate", input: submission("S1", "depth", 1),
			results: consumerResults{addError: repositories.ErrDuplicateResult},
			reason:  "A result is already recorded for this test"},
		{name: "redelivery", input: submission("S1", "depth", 1.25), status: "COMPLETED",
			results: consumerResults{existing: stored}},
		{name: "reused submission id", input: submission("S1", "depth", 2),
			results: consumerResults{existing: stored},
			reason:  "Submission ID was already used for a different result"},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			status := test.status
			if status == "" {
				status = "TESTING"
			}
			results := test.results
			err := newService(status, &results, nil).Record(context.Background(), test.input)
			var rejected Rejection
			if err != nil && !errors.As(err, &rejected) {
				t.Fatal(err)
			}
			if string(rejected) != test.reason || len(results.added) != test.added {
				t.Fatalf("reason %q, added %d", rejected, len(results.added))
			}
		})
	}
}

func TestRecordStoresConfiguredSpecification(t *testing.T) {
	results := &consumerResults{}
	if err := newService("TESTING", results, nil).Record(context.Background(), submission("S1", "depth", 3)); err != nil {
		t.Fatal(err)
	}
	got := results.added[0]
	if got.PartNumber != "P1" || got.Unit != "cm" || got.DecimalPlaces != 2 || got.MinValue != nil ||
		got.MaxValue == nil || *got.MaxValue != 10 || *got.SubmittedBy != "tech" || got.HashValue == "" {
		t.Fatalf("unexpected result: %+v", got)
	}
}

func TestRecordReportsTemporaryFailures(t *testing.T) {
	err := newService("TESTING", &consumerResults{}, errors.New("configuration is down")).
		Record(context.Background(), submission("S1", "depth", 1))
	var rejected Rejection
	if err == nil || errors.As(err, &rejected) {
		t.Fatalf("expected a temporary error, got %v", err)
	}
}
