package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"math"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/clients"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/messaging"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/models/auth"
	"github.com/qmessentials/qmessentials/intake/models/configuration"
	"github.com/qmessentials/qmessentials/intake/repositories"
)

// ErrIncompleteSubmission means a submission lacks something needed to decide it.
var ErrIncompleteSubmission = errors.New("submission ID, serial number, test, and value are required")

// Rejection is a final decision that a submission cannot be recorded. Its text
// is shown to the submitter.
type Rejection string

// Error implements error.
func (r Rejection) Error() string { return string(r) }

// TestResultService accepts test result submissions, decides them, and gives
// submitters their outcomes.
type TestResultService struct {
	samples       repositories.SampleRepository
	results       repositories.TestResultRepository
	configuration clients.ConfigurationClient
	queue         messaging.SubmissionQueue
	outcomes      messaging.OutcomeReader
	keys          digest.Keys
	integrity     *IntegrityService
}

// SetIntegrityService gates result entry using the most recent chain scan.
func (s *TestResultService) SetIntegrityService(integrity *IntegrityService) {
	s.integrity = integrity
}

// NewTestResultService returns a test result service that signs and verifies
// results with keys.
func NewTestResultService(samples repositories.SampleRepository, results repositories.TestResultRepository,
	configuration clients.ConfigurationClient, queue messaging.SubmissionQueue,
	outcomes messaging.OutcomeReader, keys digest.Keys) *TestResultService {
	return &TestResultService{
		samples:       samples,
		results:       results,
		configuration: configuration,
		queue:         queue,
		outcomes:      outcomes,
		keys:          keys,
	}
}

// CanSubmit reports whether the user may submit results and read outcomes.
func (s *TestResultService) CanSubmit(user auth.User) bool {
	return user.HasRole(auth.TechnicianRole)
}

// Submit queues a submission in the user's name. It rejects only what is wrong
// with the submission itself; Record decides the rest.
func (s *TestResultService) Submit(ctx context.Context, user auth.User,
	submission models.TestResultSubmission) error {
	if !s.CanSubmit(user) {
		return ErrForbidden
	}
	if submission.SubmissionID == uuid.Nil || strings.TrimSpace(submission.SerialNumber) == "" ||
		strings.TrimSpace(submission.CanonicalTestName) == "" || submission.TestResult == nil {
		return ErrIncompleteSubmission
	}
	submission.SubmittedBy = user.UserID
	if s.integrity != nil {
		if err := s.integrity.CheckEntry(submission.SerialNumber); err != nil {
			return err
		}
	}
	return s.queue.Enqueue(ctx, submission)
}

// Outcomes returns the user's own outcomes after the given stream position.
func (s *TestResultService) Outcomes(ctx context.Context, user auth.User,
	after messaging.Position) (<-chan messaging.StoredOutcome, error) {
	if !s.CanSubmit(user) {
		return nil, ErrForbidden
	}
	ctx, cancel := context.WithCancel(ctx)
	stored, err := s.outcomes.Read(ctx, user.UserID, after)
	if err != nil {
		cancel()
		return nil, err
	}
	return s.withoutVoided(ctx, cancel, stored), nil
}

// withoutVoided drops the accepted outcomes of voided samples. It ends the
// stream if it cannot tell, so that the reader resumes where it left off.
func (s *TestResultService) withoutVoided(ctx context.Context, cancel context.CancelFunc,
	stored <-chan messaging.StoredOutcome) <-chan messaging.StoredOutcome {
	current := make(chan messaging.StoredOutcome)
	go func() {
		defer close(current)
		defer cancel()
		for outcome := range stored {
			if outcome.Outcome.Status == models.OutcomeAccepted {
				sample, err := s.samples.Find(ctx, outcome.Outcome.SerialNumber)
				if err != nil && !errors.Is(err, repositories.ErrSampleNotFound) {
					slog.Error("could not check the sample of an outcome", "error", err)
					return
				}
				if err == nil && sample.Status == statusInvalidated {
					continue
				}
			}
			select {
			case current <- outcome:
			case <-ctx.Done():
				return
			}
		}
	}()
	return current
}

// Record validates a queued submission and saves it as a test result. A
// Rejection is a final decision; any other error is temporary.
func (s *TestResultService) Record(ctx context.Context, submission models.TestResultSubmission) error {
	if s.integrity != nil {
		if err := s.integrity.CheckEntry(submission.SerialNumber); err != nil {
			return err
		}
	}
	// A redelivered submission that was already saved is accepted, not a duplicate.
	if recorded, err := s.alreadyRecorded(ctx, submission); recorded || err != nil {
		return err
	}

	sample, err := s.samples.GetBySerialNumber(ctx, submission.SerialNumber)
	if errors.Is(err, repositories.ErrSampleNotFound) {
		return Rejection("Sample not found")
	}
	if err != nil {
		return fmt.Errorf("get sample: %w", err)
	}
	if sample.Status != "TESTING" {
		return Rejection("Sample is not available for testing")
	}

	productTests, err := s.configuration.GetProductTestConfigurations(ctx, sample.PartNumber)
	if errors.Is(err, clients.ErrProductNotFound) {
		return Rejection("Product does not exist")
	}
	if err != nil {
		return fmt.Errorf("get product test configurations: %w", err)
	}

	modifiers := NormalizeModifiers(submission.Modifiers)
	matched, err := matchConfiguration(productTests, submission.CanonicalTestName, modifiers)
	if err != nil {
		return err
	}
	value := *submission.TestResult
	if !hasPrecision(value, matched.DecimalPlaces) {
		return Rejection(fmt.Sprintf("Value has too many decimal places (maximum %d)", matched.DecimalPlaces))
	}

	// Identity and times are set here so that the digest can cover them.
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("create result ID: %w", err)
	}
	now := time.Now().UTC().Truncate(time.Microsecond)
	result := models.TestResult{
		ID:                id,
		CreatedAt:         now,
		UpdatedAt:         now,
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
	if result.HashValue, err = s.keys.SignTestResult(result); err != nil {
		return fmt.Errorf("sign test result: %w", err)
	}

	_, err = s.results.Add(ctx, &result)
	switch {
	case errors.Is(err, repositories.ErrSampleNotFound):
		return Rejection("Sample not found")
	case errors.Is(err, repositories.ErrSampleNotTesting):
		return Rejection("Sample is not available for testing")
	case errors.Is(err, repositories.ErrSampleIntegrity):
		return Rejection("Sample failed its integrity check")
	case errors.Is(err, repositories.ErrDuplicateResult):
		return Rejection("A result is already recorded for this test")
	case errors.Is(err, repositories.ErrDuplicateSubmission):
		_, err = s.alreadyRecorded(ctx, submission)
		return err
	case errors.Is(err, repositories.ErrChainBroken), errors.Is(err, repositories.ErrChainUninitialized):
		if s.integrity != nil {
			if scanErr := s.integrity.Scan(ctx); scanErr != nil {
				slog.Error("result chain scan after rejected insert failed", "error", scanErr)
			}
		}
		return fmt.Errorf("save test result: %w", err)
	case err != nil:
		return fmt.Errorf("save test result: %w", err)
	}
	return nil
}

func (s *TestResultService) alreadyRecorded(ctx context.Context, submission models.TestResultSubmission) (bool, error) {
	existing, err := s.results.GetBySubmissionID(ctx, submission.SubmissionID)
	if errors.Is(err, repositories.ErrTestResultNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get submission: %w", err)
	}
	if status := s.keys.VerifyTestResult(*existing); status != digest.Verified {
		slog.Warn("test result failed verification", "resultId", existing.ID, "integrity", status)
		if s.integrity != nil {
			if err := s.integrity.Observe(ctx, *existing, status); err != nil {
				return false, fmt.Errorf("record integrity incident: %w", err)
			}
		}
		return false, Rejection("The result recorded for this submission failed its integrity check")
	}
	if chain, ok := s.results.(repositories.ResultChainVerifier); ok {
		status, err := chain.VerifyNeighbors(ctx, *existing)
		if err != nil {
			return false, fmt.Errorf("verify recorded submission chain: %w", err)
		}
		if status != digest.Verified {
			slog.Warn("test result chain failed verification", "resultId", existing.ID, "integrity", status)
			if s.integrity != nil {
				if err := s.integrity.Observe(ctx, *existing, status); err != nil {
					return false, fmt.Errorf("record integrity incident: %w", err)
				}
			}
			return false, Rejection("The result recorded for this submission failed its integrity check")
		}
	}
	if existing.SerialNumber != submission.SerialNumber ||
		existing.CanonicalTestName != submission.CanonicalTestName ||
		existing.TestResult != *submission.TestResult ||
		!slices.Equal(NormalizeModifiers(existing.Modifiers), NormalizeModifiers(submission.Modifiers)) {
		return false, Rejection("Submission ID was already used for a different result")
	}
	return true, nil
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
		specific := NormalizeModifiers(candidate.SpecificModifiers)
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
		return nil, Rejection("Test is not configured for this product")
	case exact != nil:
		return exact, nil
	case general != nil:
		return general, nil
	}
	return nil, Rejection("Modifiers are not valid for this test")
}

// NormalizeModifiers returns modifiers sorted and without duplicates, and never
// nil, so that their order does not affect a result's identity.
func NormalizeModifiers(modifiers []string) []string {
	normalized := append([]string{}, modifiers...)
	slices.Sort(normalized)
	return slices.Compact(normalized)
}

func hasPrecision(value float64, decimalPlaces int) bool {
	scaled := value * math.Pow(10, float64(decimalPlaces))
	return math.Abs(scaled-math.Round(scaled)) <= 1e-9*math.Max(1, math.Abs(scaled))
}
