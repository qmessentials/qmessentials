package models

import (
	"encoding/json"
	"time"
)

// Sample is an instance of a product, identified by serial number. Only a sample
// whose status is TESTING accepts results. TestResults is nil unless loaded.
// The void fields are set only on a voided sample.
type Sample struct {
	ID           int    `json:"id"`
	SerialNumber string `json:"serialNumber"`
	PartNumber   string `json:"partNumber"`
	Status       string `json:"status"`
	// Metadata is parsed from the serial number when the sample is created. It
	// is nil if the product had no parser.
	Metadata    json.RawMessage `json:"metadata,omitempty"`
	VoidedBy    *string         `json:"voidedBy,omitempty"`
	VoidedAt    *time.Time      `json:"voidedAt,omitempty"`
	VoidReason  *string         `json:"voidReason,omitempty"`
	VoidComment *string         `json:"voidComment,omitempty"`
	HashValue   string          `json:"-"`
	CreatedAt   time.Time       `json:"createdAt"`
	UpdatedAt   time.Time       `json:"updatedAt"`
	TestResults *[]TestResult   `json:"testResults"`
	// Integrity is what verifying HashValue found. It is set on reads that
	// report it, and is not stored.
	Integrity string `json:"integrity,omitempty"`
}
