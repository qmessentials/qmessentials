package digest

import (
	"bytes"
	"encoding/json"

	"github.com/qmessentials/qmessentials/intake/models"
)

// sampleV1 is the canonical form of a sample. As with testResultV1, none of its
// fields, names, or order may change.
type sampleV1 struct {
	Type         string  `json:"type"`
	ID           int     `json:"id"`
	SerialNumber string  `json:"serialNumber"`
	PartNumber   string  `json:"partNumber"`
	Status       string  `json:"status"`
	VoidedBy     *string `json:"voidedBy"`
	VoidedAt     *string `json:"voidedAt"`
	VoidReason   *string `json:"voidReason"`
	VoidComment  *string `json:"voidComment"`
}

func (sampleV1) otherPrefix() string { return v2Prefix }

// sampleV2 is the canonical form of a sample with metadata. One without keeps
// the v1 form.
type sampleV2 struct {
	sampleV1
	Metadata any `json:"metadata"`
}

func (sampleV2) prefix() string      { return v2Prefix }
func (sampleV2) otherPrefix() string { return v1Prefix }

// canonicalMetadata re-encodes metadata with sorted keys and its numbers as
// written, because the database does not keep the text it was given. Text that
// is not JSON is covered as a string.
func canonicalMetadata(metadata json.RawMessage) any {
	decoder := json.NewDecoder(bytes.NewReader(metadata))
	decoder.UseNumber()
	var value any
	if err := decoder.Decode(&value); err != nil {
		return string(metadata)
	}
	return value
}

func canonicalSample(s models.Sample) any {
	var voidedAt *string
	if s.VoidedAt != nil {
		formatted := s.VoidedAt.UTC().Format(timeFormat)
		voidedAt = &formatted
	}
	v1 := sampleV1{
		Type:         "sample",
		ID:           s.ID,
		SerialNumber: s.SerialNumber,
		PartNumber:   s.PartNumber,
		Status:       s.Status,
		VoidedBy:     s.VoidedBy,
		VoidedAt:     voidedAt,
		VoidReason:   s.VoidReason,
		VoidComment:  s.VoidComment,
	}
	if s.Metadata == nil {
		return v1
	}
	return sampleV2{sampleV1: v1, Metadata: canonicalMetadata(s.Metadata)}
}

// SignSample returns the digest of a sample as it will be stored.
func (k Keys) SignSample(s models.Sample) (string, error) {
	return k.sign(canonicalSample(s))
}

// VerifySample checks a stored sample against its digest.
func (k Keys) VerifySample(s models.Sample) Status {
	return k.verify(canonicalSample(s), s.HashValue)
}
