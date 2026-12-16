package models

import (
	"time"

	"github.com/google/uuid"
)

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
	VoidedAt          *time.Time `json:"voidedAt"`
	VoidedBy          *string    `json:"voidedBy"`
	VoidedReason      *string    `json:"voidedReason"`
	VoidComment       *string    `json:"voidComment"`
	CreatedAt         time.Time  `json:"createdAt"`
	UpdatedAt         time.Time  `json:"updatedAt"`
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
