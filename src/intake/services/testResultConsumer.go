// Package services contains business logic and orchestration
package services

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/messaging"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/models/configuration"
	"github.com/qmessentials/qmessentials/intake/repositories"
)

type TestResultConsumer interface {
	Subscribe(ctx context.Context, stream, subject string) error
}

type TestResultConsumerNATS struct {
	subscriber     messaging.Subscriber
	publisher      messaging.Publisher
	samples        repositories.SampleRepository
	results        repositories.TestResultRepository
	configurations ConfigurationService
	hashKey        *string
}

func NewTestResultConsumer(subscriber messaging.Subscriber, publisher messaging.Publisher,
	samples repositories.SampleRepository, results repositories.TestResultRepository,
	configurations ConfigurationService, hashKey *string) *TestResultConsumerNATS {
	return &TestResultConsumerNATS{
		subscriber:     subscriber,
		publisher:      publisher,
		samples:        samples,
		results:        results,
		configurations: configurations,
		hashKey:        hashKey,
	}
}

func (c *TestResultConsumerNATS) Subscribe(ctx context.Context, stream, subject string) error {
	return c.subscriber.Subscribe(ctx, stream, subject, c.handleResult)
}

// rejection is a final decision about a submission. Any other error is treated
// as temporary and retried.
type rejection string

func (r rejection) Error() string { return string(r) }

const temporaryFailureReason = "The result could not be processed. Submit it again."

func (c *TestResultConsumerNATS) handleResult(ctx context.Context, data []byte, lastAttempt bool) error {
	var submission models.TestResultSubmission
	if err := json.Unmarshal(data, &submission); err != nil {
		return messaging.NewUnmarshalError(err)
	}
	if submission.SubmissionID == uuid.Nil || submission.SubmittedBy == "" || submission.TestResult == nil {
		return messaging.NewUnmarshalError(errors.New("submission is incomplete"))
	}

	err := c.record(ctx, submission)
	var rejected rejection
	switch {
	case err == nil:
		return c.report(ctx, submission, models.OutcomeAccepted, "")
	case errors.As(err, &rejected):
		return c.report(ctx, submission, models.OutcomeRejected, rejected.Error())
	case lastAttempt:
		slog.Error("giving up on test result", "submissionId", submission.SubmissionID, "error", err)
		return c.report(ctx, submission, models.OutcomeFailed, temporaryFailureReason)
	default:
		return err
	}
}

func (c *TestResultConsumerNATS) record(ctx context.Context, submission models.TestResultSubmission) error {
	// A redelivered submission that was already saved is accepted, not a duplicate.
	if recorded, err := c.alreadyRecorded(ctx, submission); recorded || err != nil {
		return err
	}

	sample, err := c.samples.GetBySerialNumber(ctx, submission.SerialNumber)
	if errors.Is(err, repositories.ErrSampleNotFound) {
		return rejection("Sample not found")
	}
	if err != nil {
		return fmt.Errorf("get sample: %w", err)
	}
	if sample.Status != "TESTING" {
		return rejection("Sample is not available for testing")
	}

	productTests, err := c.configurations.GetProductTestConfigurations(ctx, sample.PartNumber)
	if errors.Is(err, ErrProductNotFound) {
		return rejection("Product does not exist")
	}
	if err != nil {
		return fmt.Errorf("get product test configurations: %w", err)
	}

	modifiers := normalizeModifiers(submission.Modifiers)
	matched, err := matchConfiguration(productTests, submission.CanonicalTestName, modifiers)
	if err != nil {
		return err
	}
	value := *submission.TestResult
	if !hasPrecision(value, matched.DecimalPlaces) {
		return rejection(fmt.Sprintf("Value has too many decimal places (maximum %d)", matched.DecimalPlaces))
	}

	result := models.TestResult{
		SerialNumber:      sample.SerialNumber,
		PartNumber:        sample.PartNumber,
		CanonicalTestName: matched.Test.CanonicalTestName,
		Modifiers:         modifiers,
		TestResult:        value,
		Unit:              matched.Unit,
		DecimalPlaces:     matched.DecimalPlaces,
		MinValue:          matched.MinValue,
		MaxValue:          matched.MaxValue,
		SubmittedBy:       &submission.SubmittedBy,
		SubmissionID:      &submission.SubmissionID,
	}
	// The digest covers the stored record, before the database assigns identity and timestamps.
	canonical, err := json.Marshal(result)
	if err != nil {
		return fmt.Errorf("encode test result: %w", err)
	}
	result.HashValue = HashPayload(canonical, c.hashKey)

	_, err = c.results.Add(ctx, &result)
	switch {
	case errors.Is(err, repositories.ErrSampleNotFound):
		return rejection("Sample not found")
	case errors.Is(err, repositories.ErrSampleNotTesting):
		return rejection("Sample is not available for testing")
	case errors.Is(err, repositories.ErrDuplicateResult):
		return rejection("A result is already recorded for this test")
	case errors.Is(err, repositories.ErrDuplicateSubmission):
		_, err = c.alreadyRecorded(ctx, submission)
		return err
	case err != nil:
		return fmt.Errorf("save test result: %w", err)
	}
	return nil
}

func (c *TestResultConsumerNATS) alreadyRecorded(ctx context.Context, submission models.TestResultSubmission) (bool, error) {
	existing, err := c.results.GetBySubmissionID(ctx, submission.SubmissionID)
	if errors.Is(err, repositories.ErrTestResultNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get submission: %w", err)
	}
	if existing.SerialNumber != submission.SerialNumber ||
		existing.CanonicalTestName != submission.CanonicalTestName ||
		existing.TestResult != *submission.TestResult ||
		!slices.Equal(normalizeModifiers(existing.Modifiers), normalizeModifiers(submission.Modifiers)) {
		return false, rejection("Submission ID was already used for a different result")
	}
	return true, nil
}

func (c *TestResultConsumerNATS) report(ctx context.Context, submission models.TestResultSubmission, status, reason string) error {
	submission.Modifiers = normalizeModifiers(submission.Modifiers)
	data, err := json.Marshal(models.TestResultOutcome{
		TestResultSubmission: submission,
		Status:               status,
		Reason:               reason,
		OccurredAt:           time.Now().UTC(),
	})
	if err != nil {
		return fmt.Errorf("encode outcome: %w", err)
	}
	if err = c.publisher.Publish(ctx, messaging.OutcomeSubject(submission.SubmittedBy), data); err != nil {
		return fmt.Errorf("publish outcome: %w", err)
	}
	return nil
}

// matchConfiguration prefers a configuration for exactly these modifiers, then
// one that is not limited to particular modifiers.
func matchConfiguration(configurations []configuration.ProductTestConfiguration, testName string,
	modifiers []string) (*configuration.ProductTestConfiguration, error) {
	var exact, general *configuration.ProductTestConfiguration
	configured := false
	for i := range configurations {
		candidate := &configurations[i]
		if candidate.Test.CanonicalTestName != testName {
			continue
		}
		configured = true
		specific := normalizeModifiers(candidate.SpecificModifiers)
		if exact == nil && slices.Equal(specific, modifiers) {
			exact = candidate
		}
		if general == nil && len(specific) == 0 && !slices.ContainsFunc(modifiers, func(m string) bool {
			return !slices.Contains(candidate.Test.AllowedModifiers, m)
		}) {
			general = candidate
		}
	}
	switch {
	case !configured:
		return nil, rejection("Test is not configured for this product")
	case exact != nil:
		return exact, nil
	case general != nil:
		return general, nil
	}
	return nil, rejection("Modifiers are not valid for this test")
}

// normalizeModifiers sorts and deduplicates, and never returns nil.
func normalizeModifiers(modifiers []string) []string {
	normalized := append([]string{}, modifiers...)
	slices.Sort(normalized)
	return slices.Compact(normalized)
}

func hasPrecision(value float64, decimalPlaces int) bool {
	scaled := value * math.Pow(10, float64(decimalPlaces))
	return math.Abs(scaled-math.Round(scaled)) <= 1e-9*math.Max(1, math.Abs(scaled))
}

func HashPayload(data []byte, key *string) string {
	if key == nil {
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	mac := hmac.New(sha256.New, []byte(*key))
	mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}
