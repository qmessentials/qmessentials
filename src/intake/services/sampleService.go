package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/qmessentials/qmessentials/intake/clients"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/models/auth"
	"github.com/qmessentials/qmessentials/intake/repositories"
)

// Errors returned by the services. Callers translate them for their transport.
var (
	ErrForbidden            = errors.New("user is not permitted to do this")
	ErrInvalidSample        = errors.New("serial number and product are required")
	ErrUnknownProduct       = errors.New("product does not exist")
	ErrProductUnverified    = errors.New("product could not be validated")
	ErrTransitionNotAllowed = errors.New("status transition is not allowed for this user")
	ErrSampleUnavailable    = errors.New("sample could not be read")

	ErrSampleNotFound     = repositories.ErrSampleNotFound
	ErrDuplicateSerial    = repositories.ErrDuplicateSerial
	ErrTransitionConflict = repositories.ErrTransitionConflict
)

// SampleService registers samples and manages their testing availability.
type SampleService struct {
	samples       repositories.SampleRepository
	configuration clients.ConfigurationClient
	keys          digest.Keys
	chain         repositories.ResultChainVerifier
	integrity     *IntegrityService
}

// SetIntegrityService records read-time failures as visible incidents.
func (s *SampleService) SetIntegrityService(integrity *IntegrityService) {
	s.integrity = integrity
}

// NewSampleService returns a sample service that verifies results with keys.
func NewSampleService(samples repositories.SampleRepository,
	configuration clients.ConfigurationClient, keys digest.Keys,
	chain ...repositories.ResultChainVerifier) *SampleService {
	s := &SampleService{samples: samples, configuration: configuration, keys: keys}
	if len(chain) > 0 {
		s.chain = chain[0]
	}
	return s
}

// List returns all samples without their test results.
func (s *SampleService) List(ctx context.Context) ([]models.Sample, error) {
	return s.samples.Get(ctx)
}

// Get returns a sample and its test results, or ErrSampleNotFound. Each result
// says whether it passed verification.
func (s *SampleService) Get(ctx context.Context, serialNumber string) (*models.Sample, error) {
	sample, err := s.samples.GetBySerialNumber(ctx, serialNumber)
	if err != nil || sample.TestResults == nil {
		return sample, err
	}
	results := *sample.TestResults
	for i := range results {
		status := s.keys.VerifyTestResult(results[i])
		if status == digest.Verified && s.chain != nil {
			status, err = s.chain.VerifyNeighbors(ctx, results[i])
			if err != nil {
				return nil, fmt.Errorf("verify result chain: %w", err)
			}
		}
		results[i].Integrity = string(status)
		if status != digest.Verified {
			slog.Warn("test result failed verification", "resultId", results[i].ID, "integrity", status)
			if s.integrity != nil {
				if err := s.integrity.Observe(ctx, results[i], status); err != nil {
					return nil, fmt.Errorf("record integrity incident: %w", err)
				}
			}
		}
	}
	return sample, nil
}

// Register creates a sample of an existing product, available for testing.
func (s *SampleService) Register(ctx context.Context, user auth.User,
	serialNumber, partNumber string) (*models.Sample, error) {
	if !user.HasRole(auth.TechnicianRole) && !user.HasRole(auth.QualityManagerRole) {
		return nil, ErrForbidden
	}
	serialNumber, partNumber = strings.TrimSpace(serialNumber), strings.TrimSpace(partNumber)
	if serialNumber == "" || partNumber == "" {
		return nil, ErrInvalidSample
	}
	if _, err := s.configuration.GetProductMetadata(ctx, partNumber); err != nil {
		if errors.Is(err, clients.ErrProductNotFound) {
			return nil, ErrUnknownProduct
		}
		return nil, errors.Join(ErrProductUnverified, err)
	}
	return s.samples.Create(ctx, serialNumber, partNumber)
}

// ChangeStatus moves a sample to a new status if the transition is allowed for
// the user.
func (s *SampleService) ChangeStatus(ctx context.Context, user auth.User,
	serialNumber, status string) (*models.Sample, error) {
	current, err := s.samples.GetBySerialNumber(ctx, serialNumber)
	if errors.Is(err, ErrSampleNotFound) {
		return nil, err
	}
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrSampleUnavailable, err)
	}
	if !mayTransition(user, current.Status, status) {
		return nil, ErrTransitionNotAllowed
	}
	return s.samples.Transition(ctx, current.SerialNumber, current.Status, status)
}

func mayTransition(user auth.User, from, to string) bool {
	manager := user.HasRole(auth.QualityManagerRole)
	switch from {
	case "TESTING":
		return to == "COMPLETED" && (manager || user.HasRole(auth.TechnicianRole))
	case "COMPLETED":
		return (to == "TESTING" || to == "ARCHIVED") && manager
	}
	return false
}
