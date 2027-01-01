package digest

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/qmessentials/qmessentials/intake/models"
)

func TestSampleDigestCoversIdentityStatusAndVoid(t *testing.T) {
	keys := NewKeys("key")
	by, reason, comment := "manager", "OTHER", "typo"
	at := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	sample := models.Sample{ID: 1, SerialNumber: "S1", PartNumber: "P1", Status: "INVALIDATED",
		VoidedBy: &by, VoidedAt: &at, VoidReason: &reason, VoidComment: &comment}
	var err error
	if sample.HashValue, err = keys.SignSample(sample); err != nil {
		t.Fatal(err)
	}
	if got := keys.VerifySample(sample); got != Verified {
		t.Fatalf("signed sample: %s", got)
	}
	other, later := "other", at.Add(time.Microsecond)
	for name, change := range map[string]func(*models.Sample){
		"id":      func(s *models.Sample) { s.ID = 2 },
		"serial":  func(s *models.Sample) { s.SerialNumber = "S2" },
		"product": func(s *models.Sample) { s.PartNumber = "P2" },
		"status":  func(s *models.Sample) { s.Status = "TESTING" },
		"by":      func(s *models.Sample) { s.VoidedBy = &other },
		"at":      func(s *models.Sample) { s.VoidedAt = &later },
		"reason":  func(s *models.Sample) { s.VoidReason = &other },
		"comment": func(s *models.Sample) { s.VoidComment = nil },
	} {
		changed := sample
		change(&changed)
		if got := keys.VerifySample(changed); got != Mismatched {
			t.Errorf("%s changed: %s", name, got)
		}
	}
	sample.HashValue = ""
	if got := keys.VerifySample(sample); got != Missing {
		t.Errorf("no digest: %s", got)
	}
}

func TestSampleDigestCoversMetadata(t *testing.T) {
	keys := NewKeys("key")
	sample := models.Sample{ID: 1, SerialNumber: "S1", PartNumber: "P1", Status: "TESTING"}
	plain, err := keys.SignSample(sample)
	if err != nil {
		t.Fatal(err)
	}
	sample.Metadata = json.RawMessage(`{"line":"KE","julian":25012}`)
	signed, err := keys.SignSample(sample)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(plain, "v1:") || !strings.HasPrefix(signed, "v2:") {
		t.Fatalf("versions: %s, %s", plain, signed)
	}
	for name, test := range map[string]struct {
		metadata, hash string
		want           Status
	}{
		"reformatted": {`{"julian": 25012, "line": "KE"}`, signed, Verified},
		"changed":     {`{"julian":25013,"line":"KE"}`, signed, Mismatched},
		"removed":     {"", signed, Mismatched},
		"added":       {`{"line":"KE"}`, plain, Mismatched},
	} {
		changed := sample
		changed.HashValue, changed.Metadata = test.hash, nil
		if test.metadata != "" {
			changed.Metadata = json.RawMessage(test.metadata)
		}
		if got := keys.VerifySample(changed); got != test.want {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
	}
}
