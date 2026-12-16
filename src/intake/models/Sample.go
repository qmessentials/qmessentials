package models

import "time"

// Sample is an instance of a product, identified by serial number. Only a sample
// whose status is TESTING accepts results. TestResults is nil unless loaded.
type Sample struct {
	ID           int           `json:"id"`
	SerialNumber string        `json:"serialNumber"`
	PartNumber   string        `json:"partNumber"`
	Status       string        `json:"status"`
	CreatedAt    time.Time     `json:"createdAt"`
	UpdatedAt    time.Time     `json:"updatedAt"`
	TestResults  *[]TestResult `json:"testResults"`
}
