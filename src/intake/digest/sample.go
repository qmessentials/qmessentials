package digest

import "github.com/qmessentials/qmessentials/intake/models"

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

func canonicalSample(s models.Sample) sampleV1 {
	var voidedAt *string
	if s.VoidedAt != nil {
		formatted := s.VoidedAt.UTC().Format(timeFormat)
		voidedAt = &formatted
	}
	return sampleV1{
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
}

// SignSample returns the digest of a sample as it will be stored.
func (k Keys) SignSample(s models.Sample) (string, error) {
	return k.sign(canonicalSample(s))
}

// VerifySample checks a stored sample against its digest.
func (k Keys) VerifySample(s models.Sample) Status {
	return k.verify(canonicalSample(s), s.HashValue)
}
