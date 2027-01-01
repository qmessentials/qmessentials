// Package digest computes and verifies the digests that reveal changes to
// stored records.
package digest

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
)

// Unsigned marks a record stored without a digest, such as seed data.
const Unsigned = "unsigned"

// A stored digest names the version of the encoding it covers.
const (
	v1Prefix = "v1:"
	v2Prefix = "v2:"
)

// versioned is a canonical form that is not v1.
type versioned interface{ prefix() string }

// twoVersions is a canonical form of a record that has another one.
type twoVersions interface{ otherPrefix() string }

func prefixOf(record any) string {
	if v, ok := record.(versioned); ok {
		return v.prefix()
	}
	return v1Prefix
}

// Status is what verifying a record's digest found.
type Status string

// The statuses of a verified record.
const (
	// Verified means the record matches its digest.
	Verified Status = "verified"
	// Missing means the record has no digest.
	Missing Status = "missing"
	// Mismatched means the record or digest changed, or its key is not configured.
	Mismatched Status = "mismatched"
	// Unverifiable means the digest is of a kind that cannot be checked.
	Unverifiable Status = "unverifiable"
)

// Keys selects how digests are computed. With an active key they are
// HMAC-SHA-256, and without one SHA-256. The zero value has no keys.
type Keys struct {
	active  string
	retired []string
}

// NewKeys returns keys that sign with active, if it is not empty, and also
// verify records signed with any retired key.
func NewKeys(active string, retired ...string) Keys {
	keys := Keys{active: active}
	for _, key := range retired {
		if key != "" {
			keys.retired = append(keys.retired, key)
		}
	}
	return keys
}

// ParseKeys reads the keys from HASH_KEY and the comma-separated
// HASH_RETIRED_KEYS, using lookup to get them.
func ParseKeys(lookup func(string) string) Keys {
	return NewKeys(lookup("HASH_KEY"), strings.Split(lookup("HASH_RETIRED_KEYS"), ",")...)
}

// Keyed reports whether there is an active key.
func (k Keys) Keyed() bool { return k.active != "" }

// sign returns the digest of the canonical form of record.
func (k Keys) sign(record any) (string, error) {
	data, err := json.Marshal(record)
	if err != nil {
		return "", fmt.Errorf("encode record: %w", err)
	}
	return prefixOf(record) + compute(data, k.active), nil
}

// verify compares a stored digest with the canonical form of record. When there
// is an active key, an unkeyed digest does not verify: otherwise anyone able to
// change a record could give it a new one.
func (k Keys) verify(record any, stored string) Status {
	if stored == "" || stored == Unsigned {
		return Missing
	}
	sum, found := strings.CutPrefix(stored, prefixOf(record))
	if !found {
		// A digest of the record's other version means that it has gained or
		// lost what that version covers.
		if v, ok := record.(twoVersions); ok && strings.HasPrefix(stored, v.otherPrefix()) {
			return Mismatched
		}
		return Unverifiable
	}
	data, err := json.Marshal(record)
	if err != nil {
		return Unverifiable
	}
	// Without an active key, the first candidate is plain SHA-256.
	for _, key := range append([]string{k.active}, k.retired...) {
		if hmac.Equal([]byte(sum), []byte(compute(data, key))) {
			return Verified
		}
	}
	return Mismatched
}

func compute(data []byte, key string) string {
	if key == "" {
		sum := sha256.Sum256(data)
		return hex.EncodeToString(sum[:])
	}
	mac := hmac.New(sha256.New, []byte(key))
	mac.Write(data)
	return hex.EncodeToString(mac.Sum(nil))
}
