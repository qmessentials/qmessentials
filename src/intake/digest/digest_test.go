package digest

import (
	"encoding/json"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/models"
)

func example() models.TestResult {
	submittedBy, submissionID := "tech", uuid.MustParse("0192f0c4-0000-7000-8000-000000000002")
	low := 0.1
	// A time away from UTC, with more precision than the database keeps.
	at := time.Date(2026, 3, 4, 7, 6, 7, 120000999, time.FixedZone("west", -2*60*60))
	return models.TestResult{
		ID: uuid.MustParse("0192F0C4-0000-7000-8000-000000000001"), SerialNumber: "S1", PartNumber: "P1",
		CanonicalTestName: "width", Modifiers: []string{"left", "top"}, TestResult: 290.5, Unit: "millimeters",
		DecimalPlaces: 1, MinValue: &low, SubmittedBy: &submittedBy, SubmissionID: &submissionID,
		CreatedAt: at, UpdatedAt: at,
	}
}

// Stored digests depend on these bytes. A failure here means that existing
// results would no longer verify.
func TestCanonicalTestResultBytes(t *testing.T) {
	bare := example()
	bare.Modifiers, bare.MinValue, bare.SubmittedBy, bare.SubmissionID = nil, nil, nil, nil
	bare.TestResult = 1e21
	for name, test := range map[string]struct {
		result models.TestResult
		want   string
	}{
		"full": {example(), `{"type":"testResult","id":"0192f0c4-0000-7000-8000-000000000001","serialNumber":"S1",` +
			`"partNumber":"P1","canonicalTestName":"width","modifiers":["left","top"],"testResult":290.5,` +
			`"unit":"millimeters","decimalPlaces":1,"minValue":0.1,"maxValue":null,"submittedBy":"tech",` +
			`"submissionId":"0192f0c4-0000-7000-8000-000000000002",` +
			`"createdAt":"2026-03-04T09:06:07.120000Z","updatedAt":"2026-03-04T09:06:07.120000Z"}`},
		"nulls": {bare, `{"type":"testResult","id":"0192f0c4-0000-7000-8000-000000000001","serialNumber":"S1",` +
			`"partNumber":"P1","canonicalTestName":"width","modifiers":[],"testResult":1e+21,` +
			`"unit":"millimeters","decimalPlaces":1,"minValue":null,"maxValue":null,"submittedBy":null,` +
			`"submissionId":null,` +
			`"createdAt":"2026-03-04T09:06:07.120000Z","updatedAt":"2026-03-04T09:06:07.120000Z"}`},
	} {
		got, err := json.Marshal(canonicalTestResult(test.result))
		if err != nil || string(got) != test.want {
			t.Errorf("%s: %v\ngot  %s\nwant %s", name, err, got, test.want)
		}
	}
}

func TestTestResultDigests(t *testing.T) {
	sign := func(keys Keys) models.TestResult {
		t.Helper()
		result := example()
		var err error
		if result.HashValue, err = keys.SignTestResult(result); err != nil {
			t.Fatal(err)
		}
		return result
	}
	unkeyed, old, current := sign(Keys{}), sign(NewKeys("old")), sign(NewKeys("new"))
	// An unkeyed digest is the plain SHA-256 of the canonical bytes.
	if unkeyed.HashValue != "v1:"+compute(mustJSON(t, unkeyed), "") || unkeyed.HashValue == old.HashValue {
		t.Fatalf("unexpected digests: %s, %s", unkeyed.HashValue, old.HashValue)
	}

	rotated := NewKeys("new", "old")
	for name, test := range map[string]struct {
		keys   Keys
		result models.TestResult
		want   Status
	}{
		"unkeyed":                    {Keys{}, unkeyed, Verified},
		"active key":                 {rotated, current, Verified},
		"retired key":                {rotated, old, Verified},
		"key turned off but kept":    {NewKeys("", "old"), old, Verified},
		"unkeyed when a key is set":  {rotated, unkeyed, Mismatched},
		"key not configured":         {NewKeys("new"), old, Mismatched},
		"keyed with no key":          {Keys{}, current, Mismatched},
		"no digest":                  {rotated, withDigest(current, ""), Missing},
		"unsigned":                   {rotated, withDigest(current, Unsigned), Missing},
		"unknown version":            {rotated, withDigest(current, "v2:abc"), Unverifiable},
		"digest without a version":   {Keys{}, withDigest(unkeyed, unkeyed.HashValue[3:]), Unverifiable},
		"value that cannot be coded": {Keys{}, withValue(unkeyed, math.NaN()), Unverifiable},
		"changed value":              {rotated, withValue(current, 290.6), Mismatched},
	} {
		if got := test.keys.VerifyTestResult(test.result); got != test.want {
			t.Errorf("%s: %s, want %s", name, got, test.want)
		}
	}
}

func TestParseKeys(t *testing.T) {
	values := map[string]string{"HASH_KEY": "new", "HASH_RETIRED_KEYS": "old,,older"}
	keys := ParseKeys(func(name string) string { return values[name] })
	if keys.active != "new" || len(keys.retired) != 2 || keys.retired[1] != "older" {
		t.Fatalf("%+v", keys)
	}
	if ParseKeys(func(string) string { return "" }).Keyed() {
		t.Fatal("keyed without a key")
	}
}

func mustJSON(t *testing.T, r models.TestResult) []byte {
	t.Helper()
	data, err := json.Marshal(canonicalTestResult(r))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func withDigest(r models.TestResult, digest string) models.TestResult {
	r.HashValue = digest
	return r
}

func withValue(r models.TestResult, value float64) models.TestResult {
	r.TestResult = value
	return r
}
