package models

import "time"

// SampleInvalidation tells downstream consumers that a sample was voided, so
// they must rebuild state without its readings.
type SampleInvalidation struct {
	SampleID     int       `json:"sampleId"`
	SerialNumber string    `json:"serialNumber"`
	VoidedAt     time.Time `json:"voidedAt"`
}
