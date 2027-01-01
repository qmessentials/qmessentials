package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/qmessentials/qmessentials/intake/clients"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/models/auth"
	"github.com/qmessentials/qmessentials/intake/repositories"
)

type createRecorder struct {
	repositories.SampleRepository
	created  int
	metadata json.RawMessage
}

func (r *createRecorder) Create(_ context.Context, serial, part string,
	metadata json.RawMessage) (*models.Sample, error) {
	r.created++
	r.metadata = metadata
	return &models.Sample{SerialNumber: serial, PartNumber: part, Metadata: metadata}, nil
}

// Get returns the sample as it was created.
func (r *createRecorder) GetBySerialNumber(context.Context, string) (*models.Sample, error) {
	return &models.Sample{SerialNumber: "KE-25012", Status: "TESTING", Metadata: r.metadata}, nil
}

type parserLookup struct {
	clients.ConfigurationClient
	product models.ProductMetadata
}

func (l parserLookup) GetProductMetadata(context.Context, string) (*models.ProductMetadata, error) {
	return &l.product, nil
}

func TestRegisterParsesSerialNumber(t *testing.T) {
	regex, lua, selector := "regex", "lua", `(?P<line>[A-Z]{2})-(?P<julian>\d{5})`
	schema := json.RawMessage(`{"properties": {"line": {"type": "string"}, "julian": {"type": "integer"}}}`)
	parser := models.ProductMetadata{MetadataType: &regex, MetadataSelector: &selector, MetadataSchema: schema}
	technician := auth.User{UserID: "t", Roles: []string{auth.TechnicianRole}}

	for name, test := range map[string]struct {
		product models.ProductMetadata
		serial  string
		want    string
		err     error
	}{
		"parsed":        {parser, "KE-25012", `{"julian":25012,"line":"KE"}`, nil},
		"no parser":     {models.ProductMetadata{}, "anything", "", nil},
		"unparseable":   {parser, "anything", "", ErrUnparseable},
		"unknown type":  {models.ProductMetadata{MetadataType: &lua, MetadataSelector: &selector}, "KE-25012", "", ErrParserUnusable},
		"broken schema": {models.ProductMetadata{MetadataType: &regex, MetadataSelector: &selector}, "KE-25012", "", ErrParserUnusable},
	} {
		samples := &createRecorder{}
		service := NewSampleService(samples, parserLookup{product: test.product}, digest.Keys{})
		_, err := service.Register(context.Background(), technician, test.serial, "P1")
		if !errors.Is(err, test.err) {
			t.Errorf("%s: error = %v, want %v", name, err, test.err)
		}
		if (samples.created == 1) != (test.err == nil) {
			t.Errorf("%s: created %d samples", name, samples.created)
		}
		if got := string(samples.metadata); got != test.want {
			t.Errorf("%s: metadata = %s, want %s", name, got, test.want)
		}
	}
}

func TestStoredMetadataSurvivesParserChange(t *testing.T) {
	regex, selector := "regex", `(?P<line>[A-Z]{2})-\d+`
	schema := json.RawMessage(`{"properties": {"line": {}}}`)
	lookup := &parserLookup{product: models.ProductMetadata{
		MetadataType: &regex, MetadataSelector: &selector, MetadataSchema: schema}}
	technician := auth.User{UserID: "t", Roles: []string{auth.TechnicianRole}}
	service := NewSampleService(&createRecorder{}, lookup, digest.Keys{})
	ctx := context.Background()
	if _, err := service.Register(ctx, technician, "KE-25012", "P1"); err != nil {
		t.Fatal(err)
	}
	changed := `(?P<line>\d+)`
	lookup.product.MetadataSelector = &changed
	sample, err := service.Get(ctx, "KE-25012")
	if err != nil {
		t.Fatal(err)
	}
	if got := string(sample.Metadata); got != `{"line":"KE"}` {
		t.Errorf("metadata = %s", got)
	}
}
