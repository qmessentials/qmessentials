package services

import (
	"context"
	"net/http"
	"strings"
	"sync/atomic"
	"time"
)

// AvailabilityStatus tells result producers whether Intake can decide a
// submission. Reason is safe to display to a Technician.
type AvailabilityStatus struct {
	Ready  bool   `json:"ready"`
	Reason string `json:"reason,omitempty"`
}

// AvailabilityChecker checks dependencies and provides the latest result.
type AvailabilityChecker interface {
	Check(context.Context) AvailabilityStatus
	Current() AvailabilityStatus
}

type databasePinger interface {
	Ping(context.Context) error
}

// Availability checks the dependencies needed to process submissions.
type Availability struct {
	db        databasePinger
	client    *http.Client
	configURL string
	consuming func() bool
	current   atomic.Pointer[AvailabilityStatus]
}

func NewAvailability(db databasePinger, client *http.Client, configURL string, consuming func() bool) *Availability {
	a := &Availability{db: db, client: client, configURL: strings.TrimRight(configURL, "/"), consuming: consuming}
	a.current.Store(&AvailabilityStatus{Reason: "Checking result entry availability"})
	return a
}

// Current returns the last observed state without waiting for a dependency.
func (a *Availability) Current() AvailabilityStatus { return *a.current.Load() }

// Check probes current dependencies before accepting a new submission.
func (a *Availability) Check(ctx context.Context) AvailabilityStatus {
	return a.probe(ctx)
}

func (a *Availability) refresh(ctx context.Context) {
	status := a.probe(ctx)
	a.current.Store(&status)
}

func (a *Availability) probe(ctx context.Context) AvailabilityStatus {
	if !a.consuming() {
		return AvailabilityStatus{Reason: "Result processing is unavailable"}
	}
	checkCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := a.db.Ping(checkCtx); err != nil {
		return AvailabilityStatus{Reason: "Intake database is unavailable"}
	}
	request, err := http.NewRequestWithContext(checkCtx, http.MethodGet, a.configURL+"/health", nil)
	if err != nil {
		return AvailabilityStatus{Reason: "Configuration service is unavailable"}
	}
	response, err := a.client.Do(request)
	if err != nil {
		return AvailabilityStatus{Reason: "Configuration service is unavailable"}
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return AvailabilityStatus{Reason: "Configuration service is unavailable"}
	}
	return AvailabilityStatus{Ready: true}
}

// Start refreshes status for open outcome streams, including recovery. POST
// requests also call Check so they need not wait for this polling interval.
func (a *Availability) Start(ctx context.Context) {
	go func() {
		a.refresh(ctx)
		ticker := time.NewTicker(2 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				a.refresh(ctx)
			}
		}
	}()
}
