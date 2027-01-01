//go:build integration

package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/repositories"
)

// newDatabase creates a database with the real migrations. POSTGRES_TEST_URL
// must point to a server whose user may create databases.
func newDatabase(ctx context.Context, t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("POSTGRES_TEST_URL")
	if url == "" {
		t.Skip("POSTGRES_TEST_URL is not set")
	}
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	name := "digest_test_" + uuid.New().String()[:8]
	if _, err = admin.Exec(ctx, "create database "+name); err != nil {
		t.Fatal(err)
	}
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	config.ConnConfig.Database = name
	db, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		db.Close()
		_, _ = admin.Exec(context.Background(), "drop database "+name)
		_ = admin.Close(context.Background())
	})
	// Intake's tables refer to configuration's, so those come first.
	for _, domain := range []string{"configuration", "intake"} {
		files, err := filepath.Glob("../../../db-migrations/" + domain + "/*.sql")
		if err != nil || len(files) == 0 {
			t.Fatalf("%s migrations: %v", domain, err)
		}
		slices.Sort(files)
		for _, file := range files {
			script, err := os.ReadFile(file)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = db.Exec(ctx, string(script)); err != nil {
				t.Fatalf("%s: %v", file, err)
			}
		}
	}
	return db
}

func TestStoredDigests(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := newDatabase(ctx, t)
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	samples := repositories.NewSampleRepositoryPG(db)
	results := repositories.NewTestResultRepositoryPG(db)
	if _, err := samples.Create(ctx, "S1", "P1", nil); err != nil {
		t.Fatal(err)
	}
	var unit string
	if err := db.QueryRow(ctx, "select unit from test_units order by unit limit 1").Scan(&unit); err != nil {
		t.Fatal(err)
	}
	add := func(keys digest.Keys, test string, modifiers []string, value float64) uuid.UUID {
		t.Helper()
		submittedBy, submissionID := "tech", uuid.New()
		now := time.Now().UTC().Truncate(time.Microsecond)
		result := models.TestResult{
			ID: uuid.Must(uuid.NewV7()), SerialNumber: "S1", PartNumber: "P1", CanonicalTestName: test,
			Modifiers: modifiers, TestResult: value, Unit: unit, DecimalPlaces: 3, MaxValue: &value,
			SubmittedBy: &submittedBy, SubmissionID: &submissionID, CreatedAt: now, UpdatedAt: now,
		}
		var err error
		if result.HashValue, err = keys.SignTestResult(result); err != nil {
			t.Fatal(err)
		}
		_, err = db.Exec(ctx, `insert into test_results
			(id, serial_number, part_number, canonical_test_name, modifiers, test_result, unit,
			decimal_places, min_value, max_value, hash_value, submitted_by, submission_id, created_at, updated_at)
			values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15)`,
			result.ID, result.SerialNumber, result.PartNumber, result.CanonicalTestName,
			result.Modifiers, result.TestResult, result.Unit, result.DecimalPlaces,
			result.MinValue, result.MaxValue, result.HashValue, result.SubmittedBy,
			result.SubmissionID, result.CreatedAt, result.UpdatedAt)
		if err != nil {
			t.Fatal(err)
		}
		return result.ID
	}
	check := func(keys digest.Keys, id uuid.UUID, want digest.Status) {
		t.Helper()
		result, err := results.GetOne(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if got := keys.VerifyTestResult(*result); got != want {
			t.Fatalf("%s: %s, want %s", result.CanonicalTestName, got, want)
		}
		sample, err := samples.GetBySerialNumber(ctx, "S1")
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(*sample.TestResults, func(r models.TestResult) bool { return r.ID == id })
		if got := keys.VerifyTestResult((*sample.TestResults)[i]); got != want {
			t.Fatalf("%s through its sample: %s, want %s", result.CanonicalTestName, got, want)
		}
	}
	rewrite := func(keys digest.Keys, resign bool, want int) {
		t.Helper()
		got, err := results.RewriteDigests(ctx, rewriter(keys, resign))
		if err != nil || got != want {
			t.Fatalf("rewrote %d, want %d: %v", got, want, err)
		}
	}

	// What is inserted verifies when read back, whatever its values.
	plain := add(digest.Keys{}, "width", []string{}, 0.1+0.2)
	check(digest.Keys{}, plain, digest.Verified)
	check(digest.Keys{}, add(digest.Keys{}, "height", []string{"left", "top"}, -1.5e-300), digest.Verified)
	exec("set timezone = 'Asia/Kathmandu'")
	check(digest.Keys{}, plain, digest.Verified)

	// A change in the database shows.
	changed := add(digest.Keys{}, "depth", []string{}, 2)
	exec("update test_results set test_result = 3 where canonical_test_name = 'depth'")
	check(digest.Keys{}, changed, digest.Mismatched)

	// Seed data is unsigned until the command signs it, and only it is signed.
	exec(`insert into test_results (serial_number, part_number, canonical_test_name, test_result, unit,
		decimal_places, hash_value) values ('S1', 'P1', 'length', 1, '` + unit + `', 0, 'unsigned')`)
	var seeded uuid.UUID
	if err := db.QueryRow(ctx, "select id from test_results where hash_value = 'unsigned'").Scan(&seeded); err != nil {
		t.Fatal(err)
	}
	check(digest.Keys{}, seeded, digest.Missing)
	rewrite(digest.Keys{}, false, 1)
	check(digest.Keys{}, seeded, digest.Verified)
	check(digest.Keys{}, changed, digest.Mismatched)

	// A first key re-signs what verified, and never what did not.
	keyed := digest.NewKeys("secret")
	check(keyed, plain, digest.Mismatched)
	rewrite(keyed, true, 3)
	check(keyed, plain, digest.Verified)
	check(keyed, changed, digest.Mismatched)
	check(digest.NewKeys("next", "secret"), plain, digest.Verified)

	// A result cannot be stored without a digest.
	_, err := db.Exec(ctx, `insert into test_results (serial_number, part_number, canonical_test_name, test_result,
		unit, decimal_places, hash_value) values ('S1', 'P1', 'mass', 1, $1, 0, '')`, unit)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.ConstraintName != "test_results_digest_present" {
		t.Fatalf("empty digest: %v", err)
	}
}
