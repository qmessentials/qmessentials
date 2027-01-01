package models

import "encoding/json"

// Parser extracts metadata from a product's serial numbers.
type Parser struct {
	Type     string          `json:"type"`
	Selector string          `json:"selector"`
	Schema   json.RawMessage `json:"schema"`
}
