package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/qmessentials/qmessentials/intake/clients"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/models/auth"
	"github.com/qmessentials/qmessentials/intake/repositories"
	"github.com/qmessentials/qmessentials/intake/serialparser"
)

// Errors returned by the services. Callers translate them for their transport.
var (
	ErrForbidden            = errors.New("user is not permitted to do this")
	ErrInvalidSample        = errors.New("serial number and product are required")
	ErrUnknownProduct       = errors.New("product does not exist")
	ErrProductUnverified    = errors.New("product could not be validated")
	ErrTransitionNotAllowed = errors.New("status transition is not allowed for this user")
	ErrSampleUnavailable    = errors.New("sample could not be read")
	ErrInvalidVoidReason    = errors.New("void reason is not one of the configured reasons")
	ErrReasonsUnverified    = errors.New("void reason could not be validated")
	ErrNotIndependent       = errors.New("user submitted a result for this sample")
	ErrUnattributedResult   = errors.New("sample has a result with no recorded submitter")

	ErrParserUnusable = errors.New("the product's serial-number parser cannot be used")
	ErrUnparseable    = serialparser.ErrUnparseable

	ErrSampleNotFound     = repositories.ErrSampleNotFound
	ErrDuplicateSerial    = repositories.ErrDuplicateSerial
	ErrTransitionConflict = repositories.ErrTransitionConflict
	ErrSampleIntegrity    = repositories.ErrSampleIntegrity
	ErrSampleNotTesting   = repositories.ErrSampleNotTesting
)

const statusInvalidated = "INVALIDATED"

// SampleService registers samples and manages their testing availability.
type SampleService struct {
	samples       repositories.SampleRepository
	configuration clients.ConfigurationClient
	keys          digest.Keys
	chain         repositories.ResultChainVerifier
	integrity     *IntegrityService
	voidReasons   clients.VoidReasonClient
	onVoid        func()
}

// EnableVoiding lets the service void samples for the reasons that reasons
// lists. It calls onVoid after each void.
func (s *SampleService) EnableVoiding(reasons clients.VoidReasonClient, onVoid func()) {
	s.voidReasons, s.onVoid = reasons, onVoid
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

// List returns all samples without their test results. Each says whether it
// passed verification.
func (s *SampleService) List(ctx context.Context) ([]models.Sample, error) {
	samples, err := s.samples.Get(ctx)
	if err != nil {
		return nil, err
	}
	for i := range samples {
		s.verify(&samples[i])
	}
	return samples, nil
}

func (s *SampleService) verify(sample *models.Sample) {
	status := s.keys.VerifySample(*sample)
	sample.Integrity = string(status)
	if status != digest.Verified {
		slog.Warn("sample failed verification", "sampleId", sample.ID, "integrity", status)
	}
}

// Get returns a sample and its test results, or ErrSampleNotFound. The sample
// and each result say whether they passed verification. A voided sample has no
// results to show.
func (s *SampleService) Get(ctx context.Context, serialNumber string) (*models.Sample, error) {
	sample, err := s.samples.GetBySerialNumber(ctx, serialNumber)
	if err != nil {
		return nil, err
	}
	s.verify(sample)
	if sample.Status == statusInvalidated {
		sample.TestResults = &[]models.TestResult{}
	}
	if sample.TestResults == nil {
		return sample, nil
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

// Register creates a sample of an existing product, available for testing. If
// the product has a parser, the serial number must satisfy it.
func (s *SampleService) Register(ctx context.Context, user auth.User,
	serialNumber, partNumber string) (*models.Sample, error) {
	if !user.HasRole(auth.TechnicianRole) && !user.HasRole(auth.QualityManagerRole) {
		return nil, ErrForbidden
	}
	serialNumber, partNumber = strings.TrimSpace(serialNumber), strings.TrimSpace(partNumber)
	if serialNumber == "" || partNumber == "" {
		return nil, ErrInvalidSample
	}
	product, err := s.configuration.GetProductMetadata(ctx, partNumber)
	if err != nil {
		if errors.Is(err, clients.ErrProductNotFound) {
			return nil, ErrUnknownProduct
		}
		return nil, errors.Join(ErrProductUnverified, err)
	}
	metadata, err := parseMetadata(product, serialNumber)
	if err != nil {
		return nil, err
	}
	sample, err := s.samples.Create(ctx, serialNumber, partNumber, metadata)
	if err != nil {
		return nil, err
	}
	s.verify(sample)
	return sample, nil
}

// CheckSerial returns the metadata that registering a sample would store,
// without creating one.
func (s *SampleService) CheckSerial(ctx context.Context, user auth.User,
	serialNumber, partNumber string) (json.RawMessage, error) {
	if !user.HasRole(auth.TechnicianRole) && !user.HasRole(auth.QualityManagerRole) {
		return nil, ErrForbidden
	}
	serialNumber, partNumber = strings.TrimSpace(serialNumber), strings.TrimSpace(partNumber)
	if serialNumber == "" || partNumber == "" {
		return nil, ErrInvalidSample
	}
	product, err := s.configuration.GetProductMetadata(ctx, partNumber)
	if errors.Is(err, clients.ErrProductNotFound) {
		return nil, ErrUnknownProduct
	}
	if err != nil {
		return nil, errors.Join(ErrProductUnverified, err)
	}
	return parseMetadata(product, serialNumber)
}

// parseMetadata returns the metadata in a serial number, or nil if the product
// has no parser.
func parseMetadata(product *models.ProductMetadata, serialNumber string) (json.RawMessage, error) {
	if product.MetadataType == nil {
		return nil, nil
	}
	if *product.MetadataType != "regex" || product.MetadataSelector == nil {
		return nil, fmt.Errorf("%w: unsupported parser type %q", ErrParserUnusable, *product.MetadataType)
	}
	parser, err := serialparser.NewRegex(*product.MetadataSelector, product.MetadataSchema)
	if err != nil {
		return nil, fmt.Errorf("%w: %w", ErrParserUnusable, err)
	}
	values, err := parser.Parse(serialNumber)
	if err != nil {
		return nil, err
	}
	return json.Marshal(values)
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
	sample, err := s.samples.Transition(ctx, current.SerialNumber, current.Status, status)
	if err != nil {
		return nil, err
	}
	s.verify(sample)
	return sample, nil
}

// Void invalidates a sample as an exception for input errors. Only a Quality
// Manager who submitted none of its results may do so.
func (s *SampleService) Void(ctx context.Context, user auth.User,
	serialNumber, reason, comment string) (*models.Sample, error) {
	if user.UserID == "" || !user.HasRole(auth.QualityManagerRole) {
		return nil, ErrForbidden
	}
	if s.voidReasons == nil {
		return nil, ErrReasonsUnverified
	}
	reasons, err := s.voidReasons.GetVoidReasons(ctx)
	if err != nil {
		return nil, errors.Join(ErrReasonsUnverified, err)
	}
	if !slices.Contains(reasons, reason) {
		return nil, ErrInvalidVoidReason
	}
	void := repositories.Void{By: user.UserID, At: time.Now(), Reason: reason}
	if comment = strings.TrimSpace(comment); comment != "" {
		void.Comment = &comment
	}
	sample, err := s.samples.Void(ctx, serialNumber, void, func(submitters []*string) error {
		for _, submitter := range submitters {
			if submitter == nil || *submitter == "" {
				return ErrUnattributedResult
			}
			if *submitter == user.UserID {
				return ErrNotIndependent
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if s.onVoid != nil {
		s.onVoid()
	}
	s.verify(sample)
	return sample, nil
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
