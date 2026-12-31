package digest

import (
	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/models"
)

// Times are encoded in UTC to the microsecond, which is what the database keeps.
const timeFormat = "2006-01-02T15:04:05.000000Z"

// testResultV1 is the canonical form of a test result. Its fields, their names
// and their order are what v1 digests cover, so none of them may change: a
// different form needs a new version.
type testResultV1 struct {
	Type              string     `json:"type"`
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
	CreatedAt         string     `json:"createdAt"`
	UpdatedAt         string     `json:"updatedAt"`
}

func canonicalTestResult(r models.TestResult) testResultV1 {
	modifiers := r.Modifiers
	if modifiers == nil {
		modifiers = []string{}
	}
	return testResultV1{
		Type:              "testResult",
		ID:                r.ID,
		SerialNumber:      r.SerialNumber,
		PartNumber:        r.PartNumber,
		CanonicalTestName: r.CanonicalTestName,
		Modifiers:         modifiers,
		TestResult:        r.TestResult,
		Unit:              r.Unit,
		DecimalPlaces:     r.DecimalPlaces,
		MinValue:          r.MinValue,
		MaxValue:          r.MaxValue,
		SubmittedBy:       r.SubmittedBy,
		SubmissionID:      r.SubmissionID,
		CreatedAt:         r.CreatedAt.UTC().Format(timeFormat),
		UpdatedAt:         r.UpdatedAt.UTC().Format(timeFormat),
	}
}

// SignTestResult returns the digest of a result as it will be stored, with its
// identity and times already set.
func (k Keys) SignTestResult(r models.TestResult) (string, error) {
	return k.sign(canonicalTestResult(r))
}

// VerifyTestResult checks a stored result against its digest.
func (k Keys) VerifyTestResult(r models.TestResult) Status {
	return k.verify(canonicalTestResult(r), r.HashValue)
}
