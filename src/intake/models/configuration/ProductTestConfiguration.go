// Package configuration holds Intake's read-only copies of entities owned by
// the configuration service, limited to the fields Intake uses.
package configuration

// ProductTestConfiguration mirrors the configuration service's entity of the same name.
type ProductTestConfiguration struct {
	SpecificModifiers []string `json:"specificModifiers"`
	Unit              string   `json:"unit"`
	DecimalPlaces     int      `json:"decimalPlaces"`
	MinValue          *float64 `json:"minValue"`
	MaxValue          *float64 `json:"maxValue"`
	Test              Test     `json:"test"`
}

// Test mirrors the configuration service's entity of the same name.
type Test struct {
	CanonicalTestName string   `json:"canonicalTestName"`
	AllowedModifiers  []string `json:"allowedModifiers"`
}
