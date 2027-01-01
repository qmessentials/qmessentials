package models

import (
	"time"

	"github.com/google/uuid"
)

// TestResult is a recorded measurement, with a snapshot of the specification in
// effect when it was recorded. MinValue and MaxValue are nil when unlimited.
type TestResult struct {
	ID                uuid.UUID  `json:"id"`
	SerialNumber      string     `json:"serialNumber"`
	PartNumber        string     `json:"partNumber"`
	CanonicalTestName string     `json:"canonicalTestName"`
	Modifiers         []string   `json:"modifiers"`
	TestResult        float64    `json:"testResult"`
	Unit              string     `json:"unit"`
	DecimalPlaces     int        `json:"decimalPlaces"`
	MinValue          *float64   `json:"minValue"`
	MaxValue          *float64   `json:"maxValue"`
	SubmittedBy       *string    `json:"submittedBy"`
	SubmissionID      *uuid.UUID `json:"submissionId"`
	HashValue         string     `json:"hashValue"`
	ChainSequence     *int64     `json:"chainSequence,omitempty"`
	ChainEpoch        *int       `json:"chainEpoch,omitempty"`
	PreviousChainHash *string    `json:"previousChainHash,omitempty"`
	ChainHash         *string    `json:"chainHash,omitempty"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
	// Integrity is what verifying HashValue found. It is set on reads that
	// report it, and is not stored.
	Integrity string `json:"integrity,omitempty"`
}

// TestResultSubmission is a proposed TestResult awaiting validation. It carries
// what the producer chooses; Intake derives the rest of the TestResult.
// SubmittedBy is set from the authenticated user, never taken from the producer.
type TestResultSubmission struct {
	SubmissionID      uuid.UUID `json:"submissionId"`
	SerialNumber      string    `json:"serialNumber"`
	CanonicalTestName string    `json:"canonicalTestName"`
	Modifiers         []string  `json:"modifiers"`
	TestResult        *float64  `json:"testResult"` // nil when the producer omitted it
	SubmittedBy       string    `json:"submittedBy"`
}

// The statuses of a TestResultOutcome: saved, refused for good, or not
// processed because of a fault.
const (
	OutcomeAccepted = "accepted"
	OutcomeRejected = "rejected"
	OutcomeFailed   = "failed"
)

// TestResultOutcome tells the submitter what happened to a submission.
type TestResultOutcome struct {
	TestResultSubmission
	Status     string    `json:"status"`
	Reason     string    `json:"reason,omitempty"`
	OccurredAt time.Time `json:"occurredAt"`
}
