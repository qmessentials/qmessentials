package services

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/models/auth"
	"github.com/qmessentials/qmessentials/intake/repositories"
)

// ErrIntegrityHold means Intake is temporarily refusing result submissions.
var ErrIntegrityHold = errors.New("result intake is paused by an integrity incident")

type resultChainStore interface {
	ScanChain(context.Context, func(repositories.ChainProgress)) ([]repositories.ChainFailure, error)
	RecordChainFailures(context.Context, []repositories.ChainFailure, string) error
	RecordVerifiedRestorations(context.Context, []repositories.ChainFailure) error
	ListIntegrityEvents(context.Context, int) ([]repositories.IntegrityEvent, error)
	UnacknowledgedFailures(context.Context, []repositories.ChainFailure) ([]repositories.ChainFailure, error)
	StartChainEpoch(context.Context, []uuid.UUID, string, string) error
	ResolveIntegrityIncident(context.Context, uuid.UUID, string, string) error
}

// IntegrityStatus shows the last scan and the policy currently in force.
type IntegrityStatus struct {
	Policy     string                      `json:"policy"`
	Scanning   bool                        `json:"scanning"`
	Progress   repositories.ChainProgress  `json:"progress"`
	LastScan   *time.Time                  `json:"lastScan,omitempty"`
	Failures   []repositories.ChainFailure `json:"failures"`
	Unresolved []repositories.ChainFailure `json:"unresolved"`
	ScanError  string                      `json:"scanError,omitempty"`
}

// IntegrityService scans the chain, records incidents, and gates new results.
type IntegrityService struct {
	store  resultChainStore
	policy string
	mu     sync.RWMutex
	scanMu sync.Mutex
	status IntegrityStatus
}

// NewIntegrityService selects warn, quarantine, or halt; quarantine is default.
func NewIntegrityService(store resultChainStore, policy string) (*IntegrityService, error) {
	if policy == "" {
		policy = "quarantine"
	}
	if !slices.Contains([]string{"warn", "quarantine", "halt"}, policy) {
		return nil, fmt.Errorf("invalid result integrity policy %q", policy)
	}
	return &IntegrityService{store: store, policy: policy,
		status: IntegrityStatus{Policy: policy, Failures: []repositories.ChainFailure{},
			Unresolved: []repositories.ChainFailure{},
			Scanning:   true}}, nil
}

// Scan verifies the full chain. A failed scan keeps intake closed until the
// next successful scan, except under the explicit warn policy.
func (s *IntegrityService) Scan(ctx context.Context) error {
	s.scanMu.Lock()
	defer s.scanMu.Unlock()
	s.mu.Lock()
	s.status.Scanning = true
	s.status.Progress = repositories.ChainProgress{}
	s.mu.Unlock()
	failures, err := s.store.ScanChain(ctx, func(progress repositories.ChainProgress) {
		s.mu.Lock()
		s.status.Progress = progress
		s.mu.Unlock()
		slog.Info("result chain scan progress", "checked", progress.Checked, "total", progress.Total)
	})
	if err == nil {
		err = s.store.RecordChainFailures(ctx, failures, s.policy)
	}
	if err == nil {
		err = s.store.RecordVerifiedRestorations(ctx, failures)
	}
	var unresolved []repositories.ChainFailure
	if err == nil {
		unresolved, err = s.store.UnacknowledgedFailures(ctx, failures)
	}
	now := time.Now().UTC()
	s.mu.Lock()
	s.status.Scanning = false
	s.status.LastScan = &now
	if err != nil {
		s.status.ScanError = err.Error()
	} else {
		s.status.ScanError = ""
		s.status.Failures = append([]repositories.ChainFailure{}, failures...)
		s.status.Unresolved = append([]repositories.ChainFailure{}, unresolved...)
	}
	s.mu.Unlock()
	if err != nil {
		return err
	}
	if len(failures) > 0 {
		slog.Error("result chain scan found integrity failures", "failures", failures)
	}
	return nil
}

// Run scans at least every 24 hours while Intake is running.
func (s *IntegrityService) Run(ctx context.Context) {
	ticker := time.NewTicker(24 * time.Hour)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if err := s.Scan(ctx); err != nil {
				slog.Error("scheduled result chain scan failed", "error", err)
			}
		}
	}
}

// CheckEntry reports whether a result may be queued or recorded now.
func (s *IntegrityService) CheckEntry(serialNumber string) error {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.status.Scanning || s.status.LastScan == nil || s.status.ScanError != "" {
		return ErrIntegrityHold
	}
	if s.policy == "warn" {
		return nil
	}
	if s.policy == "halt" && len(s.status.Unresolved) > 0 {
		return ErrIntegrityHold
	}
	for _, failure := range s.status.Unresolved {
		if failure.SerialNumber == "" || failure.SerialNumber == serialNumber {
			return ErrIntegrityHold
		}
	}
	return nil
}

// Status returns the current scan state and recent incident events to managers.
func (s *IntegrityService) Status(ctx context.Context, user auth.User) (IntegrityStatus, []repositories.IntegrityEvent, error) {
	if !user.HasRole(auth.QualityManagerRole) {
		return IntegrityStatus{}, nil, ErrForbidden
	}
	s.mu.RLock()
	status := s.status
	status.Failures = slices.Clone(s.status.Failures)
	status.Unresolved = slices.Clone(s.status.Unresolved)
	s.mu.RUnlock()
	events, err := s.store.ListIntegrityEvents(ctx, 200)
	return status, events, err
}

// StartEpoch records a manager's reason for accepting the currently detected
// broken history and begins a fresh segment for future results.
func (s *IntegrityService) StartEpoch(ctx context.Context, user auth.User, reason string) error {
	if !user.HasRole(auth.QualityManagerRole) {
		return ErrForbidden
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return errors.New("a recovery reason is required")
	}
	if err := s.Scan(ctx); err != nil {
		return err
	}
	s.mu.RLock()
	failures := slices.Clone(s.status.Unresolved)
	s.mu.RUnlock()
	ids := make([]uuid.UUID, 0, len(failures))
	for _, failure := range failures {
		id := repositories.IncidentID(failure)
		if !slices.Contains(ids, id) {
			ids = append(ids, id)
		}
	}
	if err := s.store.StartChainEpoch(ctx, ids, user.UserID, reason); err != nil {
		return err
	}
	return s.Scan(ctx)
}

// Observe records a failed result-read verification immediately, rather than
// waiting for the next whole-chain scan to report it.
func (s *IntegrityService) Observe(ctx context.Context, result models.TestResult, status digest.Status) error {
	failure := repositories.ChainFailure{
		Kind: string(status), ResultID: result.ID, SerialNumber: result.SerialNumber,
		Detail: "result read failed its integrity check",
	}
	if result.ChainSequence != nil {
		failure.Sequence = *result.ChainSequence
	}
	if result.ChainEpoch != nil {
		failure.Epoch = *result.ChainEpoch
	}
	if err := s.store.RecordChainFailures(ctx, []repositories.ChainFailure{failure}, s.policy); err != nil {
		return err
	}
	unresolved, err := s.store.UnacknowledgedFailures(ctx, []repositories.ChainFailure{failure})
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if !slices.ContainsFunc(s.status.Failures, func(f repositories.ChainFailure) bool {
		return repositories.IncidentID(f) == repositories.IncidentID(failure)
	}) {
		s.status.Failures = append(s.status.Failures, failure)
		if len(unresolved) > 0 {
			s.status.Unresolved = append(s.status.Unresolved, failure)
		}
	}
	return nil
}

// ResolveIncident records authentic restoration after a new scan confirms the
// reported break is no longer present.
func (s *IntegrityService) ResolveIncident(ctx context.Context, user auth.User,
	incidentID uuid.UUID, reason string) error {
	if !user.HasRole(auth.QualityManagerRole) {
		return ErrForbidden
	}
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return errors.New("a resolution reason is required")
	}
	if err := s.Scan(ctx); err != nil {
		return err
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, failure := range s.status.Failures {
		if repositories.IncidentID(failure) == incidentID {
			return repositories.ErrChainBroken
		}
	}
	return s.store.ResolveIntegrityIncident(ctx, incidentID, user.UserID, reason)
}

// IntegrityPolicyFromEnv reads the installation's response policy.
func IntegrityPolicyFromEnv() string { return os.Getenv("RESULT_INTEGRITY_POLICY") }
