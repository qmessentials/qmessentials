// Package serialparser extracts named metadata from sample serial numbers.
//
// It is a copy of Intake's package of the same name, which parses the serial
// numbers. Change both together, so that a saved parser is one Intake accepts.
package serialparser

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"regexp"
	"slices"
	"strings"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"golang.org/x/text/language"
	"golang.org/x/text/message"
)

var (
	// ErrInvalidParser means a product's selector or schema cannot be used.
	ErrInvalidParser = errors.New("invalid serial-number parser")
	// ErrUnparseable means a serial number does not satisfy its parser.
	ErrUnparseable = errors.New("serial number cannot be parsed")
)

const schemaURL = "urn:qmessentials:metadata-schema"

var decimalPattern = regexp.MustCompile(`^[+-]?[0-9]+(\.[0-9]+)?$`)

// Regex parses serial numbers with a regular expression whose named capture
// groups are the metadata fields.
type Regex struct {
	pattern *regexp.Regexp
	schema  *jsonschema.Schema
	// types holds the JSON type that each capture group converts to.
	types map[string]string
}

// noLoader stops a schema from reading files or URLs through $ref.
type noLoader struct{}

func (noLoader) Load(url string) (any, error) {
	return nil, fmt.Errorf("external schema references are not allowed: %s", url)
}

// NewRegex checks a selector and its JSON Schema, and returns their parser. The
// selector must match a whole serial number. Errors wrap ErrInvalidParser.
func NewRegex(selector string, schema []byte) (*Regex, error) {
	invalid := func(format string, args ...any) (*Regex, error) {
		return nil, fmt.Errorf("%w: "+format, append([]any{ErrInvalidParser}, args...)...)
	}

	// Compiled alone first, so that a selector cannot close the group that
	// anchors it.
	if _, err := regexp.Compile(selector); err != nil {
		return invalid("%w", err)
	}
	pattern, err := regexp.Compile(`\A(?:` + selector + `)\z`)
	if err != nil {
		return invalid("%w", err)
	}

	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(schema))
	if err != nil {
		return invalid("schema: %w", err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.UseLoader(noLoader{})
	if err = compiler.AddResource(schemaURL, document); err != nil {
		return invalid("schema: %w", err)
	}
	compiled, err := compiler.Compile(schemaURL)
	if err != nil {
		return invalid("schema: %w", err)
	}

	root, _ := document.(map[string]any)
	properties, _ := root["properties"].(map[string]any)

	types := make(map[string]string)
	for _, name := range pattern.SubexpNames()[1:] {
		if name == "" {
			return invalid("unnamed capture groups are not allowed; use (?:...) to group")
		}
		if _, seen := types[name]; seen {
			return invalid("capture group %q is repeated", name)
		}
		property, declared := properties[name]
		if !declared {
			return invalid("the schema does not declare capture group %q", name)
		}
		if types[name], err = captureType(property); err != nil {
			return invalid("field %q: %w", name, err)
		}
	}
	if len(types) == 0 {
		return invalid("at least one named capture group is required")
	}
	required, _ := root["required"].([]any)
	for _, field := range required {
		name, _ := field.(string)
		if _, captured := types[name]; !captured {
			return invalid("required field %q has no capture group", name)
		}
	}
	return &Regex{pattern: pattern, schema: compiled, types: types}, nil
}

// captureType returns the type that captured text converts to: the property's
// declared type, ignoring "null", or "string" if it declares none.
func captureType(property any) (string, error) {
	object, _ := property.(map[string]any)
	var declared []any
	switch value := object["type"].(type) {
	case string:
		declared = []any{value}
	case []any:
		declared = slices.DeleteFunc(slices.Clone(value), func(t any) bool { return t == "null" })
	case nil:
		return "string", nil
	}
	if len(declared) == 1 {
		switch declared[0] {
		case "string", "integer", "number", "boolean":
			return declared[0].(string), nil
		}
	}
	return "", errors.New("type must be one of string, integer, number or boolean")
}

// Parse returns the metadata in a serial number. A group that captures nothing
// is left out. Errors wrap ErrUnparseable.
func (r *Regex) Parse(serialNumber string) (map[string]any, error) {
	match := r.pattern.FindStringSubmatch(serialNumber)
	if match == nil {
		return nil, fmt.Errorf("%w: it does not match the product's pattern", ErrUnparseable)
	}
	metadata := make(map[string]any)
	for i, name := range r.pattern.SubexpNames() {
		if name == "" || match[i] == "" {
			continue
		}
		value, err := convert(match[i], r.types[name])
		if err != nil {
			return nil, fmt.Errorf("%w: %s %w", ErrUnparseable, name, err)
		}
		metadata[name] = value
	}
	if err := r.schema.Validate(metadata); err != nil {
		return nil, fmt.Errorf("%w: %s", ErrUnparseable, describe(err))
	}
	return metadata, nil
}

// describe lists what a schema rejected, without naming the schema itself.
func describe(err error) string {
	var failure *jsonschema.ValidationError
	if !errors.As(err, &failure) {
		return err.Error()
	}
	printer := message.NewPrinter(language.English)
	var problems []string
	var walk func(*jsonschema.ValidationError)
	walk = func(e *jsonschema.ValidationError) {
		if len(e.Causes) == 0 {
			problem := e.ErrorKind.LocalizedString(printer)
			if field := strings.Join(e.InstanceLocation, "."); field != "" {
				problem = field + ": " + problem
			}
			problems = append(problems, problem)
		}
		for _, cause := range e.Causes {
			walk(cause)
		}
	}
	walk(failure)
	slices.Sort(problems)
	return strings.Join(problems, "; ")
}

// convert turns captured text into a value of a JSON type. Numbers keep all of
// their digits.
func convert(text, jsonType string) (any, error) {
	switch jsonType {
	case "integer":
		if value, ok := new(big.Int).SetString(text, 10); ok {
			return json.Number(value.String()), nil
		}
		return nil, fmt.Errorf("value %q is not an integer", text)
	case "number":
		if !decimalPattern.MatchString(text) {
			return nil, fmt.Errorf("value %q is not a number", text)
		}
		// JSON allows neither a plus sign nor leading zeros.
		sign := ""
		if strings.HasPrefix(text, "-") && strings.Trim(text, "-0.") != "" {
			sign = "-"
		}
		digits := strings.TrimLeft(strings.TrimLeft(text, "+-"), "0")
		if digits == "" || strings.HasPrefix(digits, ".") {
			digits = "0" + digits
		}
		return json.Number(sign + digits), nil
	case "boolean":
		if text == "true" || text == "false" {
			return text == "true", nil
		}
		return nil, fmt.Errorf("value %q is not true or false", text)
	}
	return text, nil
}
