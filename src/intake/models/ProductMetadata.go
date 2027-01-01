package models

import "encoding/json"

// ProductMetadata describes how to read metadata from a product's serial numbers.
// It is a copy of an entity owned by the configuration service.
type ProductMetadata struct {
	PartNumber       string                      `json:"partNumber"`
	MetadataType     *string                     `json:"metadataType"`
	MetadataSelector *string                     `json:"metadataSelector"`
	MetadataSchema   json.RawMessage             `json:"metadataSchema"`
	Definitions      []ProductMetadataDefinition `json:"definitions"`
}

// ProductMetadataDefinition names one value expected from a serial number. It is
// owned by the configuration service.
type ProductMetadataDefinition struct {
	MetadataKey string `json:"metadataKey"`
	ValueType   string `json:"valueType"`
}
