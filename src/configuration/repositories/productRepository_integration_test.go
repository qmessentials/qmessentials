//go:build integration

package repositories

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/qmessentials/qmessentials/configuration/models"
)

// newDatabase creates a migrated database, and drops it after the test.
func newDatabase(t *testing.T) *sql.DB {
	t.Helper()
	address := os.Getenv("POSTGRES_TEST_URL")
	if address == "" {
		t.Skip("POSTGRES_TEST_URL is not set")
	}
	admin, err := sql.Open("pgx", address)
	if err != nil {
		t.Fatal(err)
	}
	name := "configuration_test_" + strconv.FormatInt(time.Now().UnixNano(), 36)
	if _, err = admin.Exec("create database " + name); err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	parsed.Path = "/" + name
	db, err := sql.Open("pgx", parsed.String())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = db.Close()
		_, _ = admin.Exec("drop database " + name)
		_ = admin.Close()
	})
	files, err := filepath.Glob("../../db-migrations/configuration/*.sql")
	if err != nil || len(files) == 0 {
		t.Fatalf("no migrations: %v", err)
	}
	for _, file := range files {
		script, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = db.Exec(string(script)); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
	}
	return db
}

func TestProductParser(t *testing.T) {
	ctx := context.Background()
	db := newDatabase(t)
	repo := NewProductRepositoryPG(db)
	if _, err := db.Exec(`insert into products (part_number, product_name) values ('P1', 'Old')`); err != nil {
		t.Fatal(err)
	}
	read := func() *models.ProductMetadata {
		t.Helper()
		metadata, err := repo.GetMetadataByPartNumber(ctx, "P1")
		if err != nil {
			t.Fatal(err)
		}
		return metadata
	}
	if got := read(); got.MetadataType != nil || got.MetadataSchema != nil {
		t.Fatalf("new product: %+v", got)
	}
	parser := &models.Parser{Type: "regex", Selector: `(?<a>\d)`,
		Schema: json.RawMessage(`{"properties":{"a":{}}}`)}
	if err := repo.UpdateProduct(ctx, "P1", "New", parser); err != nil {
		t.Fatal(err)
	}
	got := read()
	if got.MetadataType == nil || *got.MetadataSelector != parser.Selector || !json.Valid(got.MetadataSchema) {
		t.Fatalf("saved: %+v", got)
	}
	if err := repo.UpdateProduct(ctx, "P1", "New", nil); err != nil {
		t.Fatal(err)
	}
	if got := read(); got.MetadataType != nil || got.MetadataSchema != nil {
		t.Fatalf("removed: %+v", got)
	}
	if err := repo.UpdateProduct(ctx, "none", "New", nil); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("unknown product: %v", err)
	}
}
