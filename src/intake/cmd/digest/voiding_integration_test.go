//go:build integration

package main

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/repositories"
)

func TestSampleDigestsAndVoiding(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := newDatabase(ctx, t)
	keys := digest.NewKeys("key")
	samples := repositories.NewSampleRepositoryPG(db, keys)
	results := repositories.NewTestResultRepositoryPG(db, keys)
	exec := func(sql string) {
		t.Helper()
		if _, err := db.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	check := func(serial string, want digest.Status) {
		t.Helper()
		sample, err := samples.Find(ctx, serial)
		if err != nil {
			t.Fatal(err)
		}
		if got := keys.VerifySample(*sample); got != want {
			t.Fatalf("%s: %s, want %s", serial, got, want)
		}
	}

	// A sample that predates digests is signed once, and never again.
	exec(`insert into samples (serial_number, part_number, status) values ('OLD', 'P1', 'TESTING')`)
	if err := samples.EstablishDigests(ctx); err != nil {
		t.Fatal(err)
	}
	check("OLD", digest.Verified)
	exec(`update samples set hash_value = null where serial_number = 'OLD'`)
	if err := samples.EstablishDigests(ctx); err != nil {
		t.Fatal(err)
	}
	check("OLD", digest.Missing)

	if _, err := samples.Create(ctx, "S1", "P1", nil); err != nil {
		t.Fatal(err)
	}
	check("S1", digest.Verified)
	// Metadata still verifies after the database has reformatted it.
	if _, err := samples.Create(ctx, "M1", "P1",
		json.RawMessage(`{"line":"KE","julian":25012,"ratio":7.50}`)); err != nil {
		t.Fatal(err)
	}
	check("M1", digest.Verified)
	if _, err := samples.Transition(ctx, "M1", "TESTING", "COMPLETED"); err != nil {
		t.Fatal(err)
	}
	check("M1", digest.Verified)
	for _, status := range [][2]string{{"TESTING", "COMPLETED"}, {"COMPLETED", "TESTING"}} {
		if _, err := samples.Transition(ctx, "S1", status[0], status[1]); err != nil {
			t.Fatal(err)
		}
		check("S1", digest.Verified)
	}

	var unit string
	if err := db.QueryRow(ctx, `select unit from test_units order by unit limit 1`).Scan(&unit); err != nil {
		t.Fatal(err)
	}
	add := func(serial, test string) error {
		result := chainResult(t, unit, test)
		result.SerialNumber = serial
		var err error
		if result.HashValue, err = keys.SignTestResult(result); err != nil {
			t.Fatal(err)
		}
		_, err = results.Add(ctx, &result)
		return err
	}
	if err := add("S1", "width"); err != nil {
		t.Fatal(err)
	}

	void := repositories.Void{By: "manager", At: time.Now(), Reason: "OTHER"}
	permit := func([]*string) error { return nil }
	refused := errors.New("refused")
	if _, err := samples.Void(ctx, "S1", void, func(submitters []*string) error {
		if len(submitters) != 1 {
			t.Fatalf("submitters: %d", len(submitters))
		}
		return refused
	}); !errors.Is(err, refused) {
		t.Fatal(err)
	}
	check("S1", digest.Verified)

	// A sample that fails verification is neither changed nor re-signed.
	if _, err := samples.Void(ctx, "OLD", void, permit); !errors.Is(err, repositories.ErrSampleIntegrity) {
		t.Fatalf("void unsigned: %v", err)
	}
	if _, err := samples.Transition(ctx, "OLD", "TESTING", "COMPLETED"); !errors.Is(err, repositories.ErrSampleIntegrity) {
		t.Fatalf("transition unsigned: %v", err)
	}
	if err := add("OLD", "height"); !errors.Is(err, repositories.ErrSampleIntegrity) {
		t.Fatalf("result for unsigned: %v", err)
	}
	check("OLD", digest.Missing)

	if _, err := samples.Void(ctx, "S1", void, permit); err != nil {
		t.Fatal(err)
	}
	// Verified after a round trip through the database, times included.
	check("S1", digest.Verified)
	if err := add("S1", "height"); !errors.Is(err, repositories.ErrSampleNotTesting) {
		t.Fatalf("result for voided: %v", err)
	}
	if _, err := samples.Void(ctx, "S1", void, permit); !errors.Is(err, repositories.ErrSampleNotTesting) {
		t.Fatalf("void twice: %v", err)
	}
	var stored int
	if err := db.QueryRow(ctx, `select count(*) from test_results where serial_number = 'S1'`).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored != 1 {
		t.Fatalf("results after void: %d", stored)
	}

	pending, err := samples.PendingInvalidations(ctx)
	if err != nil || len(pending) != 1 || pending[0].SerialNumber != "S1" {
		t.Fatalf("pending: %+v, %v", pending, err)
	}
	if err = samples.MarkInvalidationPublished(ctx, pending[0].SampleID); err != nil {
		t.Fatal(err)
	}
	if pending, err = samples.PendingInvalidations(ctx); err != nil || len(pending) != 0 {
		t.Fatalf("still pending: %+v, %v", pending, err)
	}

	exec(`update samples set status = 'TESTING' where serial_number = 'S1'`)
	check("S1", digest.Mismatched)
}
