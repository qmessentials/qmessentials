package serialparser

import (
	"encoding/json"
	"errors"
	"testing"
)

const selector = `(?P<line>[A-Z]{2})-(?P<julian>\d{5})-(?P<sequence>\d{5})(?:-(?P<plant>[A-Z]{3}))?`

const schema = `{
  "type": "object",
  "properties": {
    "line": {"type": "string"},
    "julian": {"type": "integer", "minimum": 1},
    "sequence": {"type": "string"},
    "plant": {"type": ["string", "null"]},
    "shift": {"type": "string"}
  },
  "required": ["line", "julian"]
}`

func parse(t *testing.T, selector, schema, serial string) (string, error) {
	t.Helper()
	parser, err := NewRegex(selector, []byte(schema))
	if err != nil {
		t.Fatalf("NewRegex: %v", err)
	}
	metadata, err := parser.Parse(serial)
	if err != nil {
		return "", err
	}
	encoded, err := json.Marshal(metadata)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}
	return string(encoded), nil
}

func TestParse(t *testing.T) {
	for serial, want := range map[string]string{
		"KE-25012-00001-CHA": `{"julian":25012,"line":"KE","plant":"CHA","sequence":"00001"}`,
		"KE-00012-00001":     `{"julian":12,"line":"KE","sequence":"00001"}`,
	} {
		got, err := parse(t, selector, schema, serial)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %s, %v; want %s", serial, got, err, want)
		}
	}
}

func TestParseRejects(t *testing.T) {
	for name, serial := range map[string]string{
		"no match":         "nonsense",
		"extra prefix":     "XKE-25012-00001",
		"extra suffix":     "KE-25012-00001-CHAX",
		"trailing newline": "KE-25012-00001\n",
		"schema violation": "KE-00000-00001",
	} {
		if _, err := parse(t, selector, schema, serial); !errors.Is(err, ErrUnparseable) {
			t.Errorf("%s: Parse(%q) error = %v; want ErrUnparseable", name, serial, err)
		}
	}
}

func TestSchemaFailureNamesTheField(t *testing.T) {
	_, err := parse(t, selector, schema, "KE-00000-00001")
	const want = "serial number cannot be parsed: julian: minimum: got 0, want 1"
	if err == nil || err.Error() != want {
		t.Errorf("error = %v; want %q", err, want)
	}
}

func TestParseAnchorsEveryAlternative(t *testing.T) {
	schema := `{"properties": {"a": {}, "b": {}}}`
	if _, err := parse(t, `(?P<a>A)|(?P<b>B)`, schema, "AX"); !errors.Is(err, ErrUnparseable) {
		t.Errorf("error = %v; want ErrUnparseable", err)
	}
}

func TestParseConvertsTypes(t *testing.T) {
	schema := `{"properties": {"v": {"type": "number"}}}`
	for serial, want := range map[string]string{
		"007.50": `{"v":7.50}`,
		"-0.5":   `{"v":-0.5}`,
		"+000":   `{"v":0}`,
		"-0.00":  `{"v":0.00}`,
	} {
		if got, err := parse(t, `(?P<v>.+)`, schema, serial); err != nil || got != want {
			t.Errorf("Parse(%q) = %s, %v; want %s", serial, got, err, want)
		}
	}
	for _, serial := range []string{"NaN", "Inf", "0x1F", "1e9", "1_000"} {
		if _, err := parse(t, `(?P<v>.+)`, schema, serial); !errors.Is(err, ErrUnparseable) {
			t.Errorf("Parse(%q) error = %v; want ErrUnparseable", serial, err)
		}
	}
	boolean := `{"properties": {"v": {"type": "boolean"}}}`
	if got, err := parse(t, `(?P<v>.+)`, boolean, "true"); err != nil || got != `{"v":true}` {
		t.Errorf("boolean = %s, %v", got, err)
	}
}

func TestNewRegexRejects(t *testing.T) {
	const declared = `{"properties": {"a": {"type": "string"}}}`
	for name, test := range map[string]struct{ selector, schema string }{
		"bad regex":              {`(?P<a>`, declared},
		"closes the anchor":      {`(?P<a>x))|((?:y`, declared},
		"no named group":         {`\d+`, declared},
		"unnamed group":          {`(?P<a>x)(y)`, declared},
		"repeated group":         {`(?P<a>x)(?P<a>y)`, declared},
		"undeclared group":       {`(?P<b>x)`, declared},
		"no properties":          {`(?P<a>x)`, `{}`},
		"required without group": {`(?P<a>x)`, `{"properties": {"a": {}, "b": {}}, "required": ["b"]}`},
		"object field":           {`(?P<a>x)`, `{"properties": {"a": {"type": "object"}}}`},
		"ambiguous type":         {`(?P<a>x)`, `{"properties": {"a": {"type": ["string", "integer"]}}}`},
		"bad schema":             {`(?P<a>x)`, `{"properties": {"a": {"type": "nope"}}}`},
		"not JSON":               {`(?P<a>x)`, `{`},
		"file reference":         {`(?P<a>x)`, `{"properties": {"a": {"$ref": "file:///etc/passwd"}}}`},
	} {
		if _, err := NewRegex(test.selector, []byte(test.schema)); !errors.Is(err, ErrInvalidParser) {
			t.Errorf("%s: error = %v; want ErrInvalidParser", name, err)
		}
	}
}
