//go:build integration

package main

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/models"
	"github.com/qmessentials/qmessentials/intake/models/auth"
	"github.com/qmessentials/qmessentials/intake/repositories"
	"github.com/qmessentials/qmessentials/intake/services"
)

func chainResult(t *testing.T, unit, test string) models.TestResult {
	t.Helper()
	now := time.Now().UTC().Truncate(time.Microsecond)
	result := models.TestResult{
		ID: uuid.Must(uuid.NewV7()), SerialNumber: "CHAIN", PartNumber: "P1",
		CanonicalTestName: test, TestResult: 1, Unit: unit, DecimalPlaces: 0,
		CreatedAt: now, UpdatedAt: now,
	}
	var err error
	result.HashValue, err = (digest.Keys{}).SignTestResult(result)
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func TestResultChainTransactionsAndRecovery(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	db := newDatabase(ctx, t)
	repo := repositories.NewTestResultRepositoryPG(db)
	samples := repositories.NewSampleRepositoryPG(db)
	if _, err := samples.Create(ctx, "CHAIN", "P1", nil); err != nil {
		t.Fatal(err)
	}
	var unit string
	if err := db.QueryRow(ctx, `select unit from test_units order by unit limit 1`).Scan(&unit); err != nil {
		t.Fatal(err)
	}
	if err := repo.EstablishBaseline(ctx); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2)
	for _, name := range []string{"width", "height"} {
		result := chainResult(t, unit, name)
		wg.Add(1)
		go func(result models.TestResult) {
			defer wg.Done()
			_, err := repo.Add(ctx, &result)
			errs <- err
		}(result)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	var sequences []int64
	rows, err := db.Query(ctx, `select chain_sequence from test_results order by chain_sequence`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var sequence int64
		if err = rows.Scan(&sequence); err != nil {
			t.Fatal(err)
		}
		sequences = append(sequences, sequence)
	}
	rows.Close()
	if !slices.Equal(sequences, []int64{1, 2}) {
		t.Fatalf("concurrent sequences: %v", sequences)
	}
	duplicate := chainResult(t, unit, "width")
	if _, err := repo.Add(ctx, &duplicate); !errors.Is(err, repositories.ErrDuplicateResult) {
		t.Fatalf("duplicate result: %v", err)
	}
	next := chainResult(t, unit, "depth")
	if _, err := repo.Add(ctx, &next); err != nil || *next.ChainSequence != 3 {
		t.Fatalf("next sequence after rollback: %v, %v", next.ChainSequence, err)
	}
	if failures, err := repo.ScanChain(ctx, nil); err != nil || len(failures) != 0 {
		t.Fatalf("intact chain: %v, %v", failures, err)
	}
	if _, err := db.Exec(ctx, `update test_results set test_result = 2 where chain_sequence = 2`); err != nil {
		t.Fatal(err)
	}
	if failures, err := repo.ScanChain(ctx, nil); err != nil || len(failures) == 0 {
		t.Fatalf("changed row not found: %v, %v", failures, err)
	}
	if _, err := db.Exec(ctx, `update test_results set test_result = 1 where chain_sequence = 2`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `delete from test_results where chain_sequence = 2`); err != nil {
		t.Fatal(err)
	}
	failures, err := repo.ScanChain(ctx, nil)
	if err != nil || !slices.ContainsFunc(failures, func(f repositories.ChainFailure) bool {
		return f.Kind == "missing" && f.Sequence == 2
	}) {
		t.Fatalf("missing row not found: %v, %v", failures, err)
	}
	if err := repo.RecordChainFailures(ctx, failures, "quarantine"); err != nil {
		t.Fatal(err)
	}
	incidentIDs := make([]uuid.UUID, 0, len(failures))
	for _, failure := range failures {
		incidentIDs = append(incidentIDs, repositories.IncidentID(failure))
	}
	if err := repo.StartChainEpoch(ctx, incidentIDs, "manager", "Original result cannot be restored"); err != nil {
		t.Fatal(err)
	}
	continued := chainResult(t, unit, "length")
	if _, err := repo.Add(ctx, &continued); err != nil || *continued.ChainEpoch != 2 {
		t.Fatalf("new epoch: %v, %v", continued.ChainEpoch, err)
	}
	failures, err = repo.ScanChain(ctx, nil)
	if err != nil || len(failures) == 0 {
		t.Fatalf("broken history vanished: %v, %v", failures, err)
	}
	active, err := repo.UnacknowledgedFailures(ctx, failures)
	if err != nil || len(active) != 0 {
		t.Fatalf("acknowledged history still gates intake: %v, %v", active, err)
	}
}

func TestIntegrityPolicyAndAuthenticRestoration(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := newDatabase(ctx, t)
	repo := repositories.NewTestResultRepositoryPG(db)
	samples := repositories.NewSampleRepositoryPG(db)
	for _, serial := range []string{"CHAIN", "OTHER"} {
		if _, err := samples.Create(ctx, serial, "P1", nil); err != nil {
			t.Fatal(err)
		}
	}
	var unit string
	if err := db.QueryRow(ctx, `select unit from test_units order by unit limit 1`).Scan(&unit); err != nil {
		t.Fatal(err)
	}
	result := chainResult(t, unit, "width")
	if _, err := repo.Add(ctx, &result); err != nil {
		t.Fatal(err)
	}
	monitor, err := services.NewIntegrityService(repo, "")
	if err != nil {
		t.Fatal(err)
	}
	repo.SetBrokenHeadPolicy(func(ctx context.Context, serial string) error {
		if err := monitor.Scan(ctx); err != nil {
			return err
		}
		return monitor.CheckEntry(serial)
	})
	if err := monitor.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if err := monitor.CheckEntry("CHAIN"); err != nil {
		t.Fatalf("intact chain held: %v", err)
	}
	if _, err := db.Exec(ctx, `update test_results set test_result = 2 where id = $1`, result.ID); err != nil {
		t.Fatal(err)
	}
	changed, err := repo.GetOne(ctx, result.ID)
	if err != nil {
		t.Fatal(err)
	}
	check, err := repo.VerifyNeighbors(ctx, *changed)
	if err != nil || check != digest.Mismatched {
		t.Fatalf("read-time verification: %s, %v", check, err)
	}
	if err := monitor.Observe(ctx, *changed, check); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(monitor.CheckEntry("CHAIN"), services.ErrIntegrityHold) {
		t.Fatal("read-time failure did not quarantine the sample")
	}
	if err := monitor.Scan(ctx); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(monitor.CheckEntry("CHAIN"), services.ErrIntegrityHold) {
		t.Fatal("affected sample was not quarantined")
	}
	if err := monitor.CheckEntry("OTHER"); err != nil {
		t.Fatalf("unaffected sample quarantined: %v", err)
	}
	other := chainResult(t, unit, "height")
	other.SerialNumber = "OTHER"
	other.HashValue, err = (digest.Keys{}).SignTestResult(other)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := repo.Add(ctx, &other); err != nil {
		t.Fatalf("unaffected sample could not continue from broken head: %v", err)
	}
	warn, err := services.NewIntegrityService(repo, "warn")
	if err != nil {
		t.Fatal(err)
	}
	if err := warn.Scan(ctx); err != nil || warn.CheckEntry("CHAIN") != nil {
		t.Fatalf("warn policy blocked entry: %v", err)
	}
	halt, err := services.NewIntegrityService(repo, "halt")
	if err != nil {
		t.Fatal(err)
	}
	if err := halt.Scan(ctx); err != nil || !errors.Is(halt.CheckEntry("OTHER"), services.ErrIntegrityHold) {
		t.Fatalf("halt policy did not stop all entry: %v", err)
	}
	manager := auth.User{UserID: "manager", Roles: []string{auth.QualityManagerRole}}
	status, events, err := monitor.Status(ctx, manager)
	if err != nil || len(status.Unresolved) == 0 || len(events) == 0 {
		t.Fatalf("incident not visible: %v, %v, %v", status, events, err)
	}
	if _, err := db.Exec(ctx, `update test_results set test_result = 1 where id = $1`, result.ID); err != nil {
		t.Fatal(err)
	}
	if err := monitor.ResolveIncident(ctx, manager, events[0].IncidentID, "Restored authentic row from backup"); err != nil {
		t.Fatal(err)
	}
	if err := monitor.CheckEntry("CHAIN"); err != nil {
		t.Fatalf("restored sample still quarantined: %v", err)
	}
	events, err = repo.ListIntegrityEvents(ctx, 10)
	if err != nil || events[0].EventType != "resolved" {
		t.Fatalf("resolution not retained: %v, %v", events, err)
	}
	if _, err := db.Exec(ctx, `update test_results set test_result = 2 where id = $1`, result.ID); err != nil {
		t.Fatal(err)
	}
	if err := monitor.Scan(ctx); err != nil || !errors.Is(monitor.CheckEntry("CHAIN"), services.ErrIntegrityHold) {
		t.Fatalf("repeated break was not reported anew: %v", err)
	}
}

func TestNewestResultDeletionIsDetected(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := newDatabase(ctx, t)
	repo := repositories.NewTestResultRepositoryPG(db)
	samples := repositories.NewSampleRepositoryPG(db)
	if _, err := samples.Create(ctx, "CHAIN", "P1", nil); err != nil {
		t.Fatal(err)
	}
	var unit string
	if err := db.QueryRow(ctx, `select unit from test_units order by unit limit 1`).Scan(&unit); err != nil {
		t.Fatal(err)
	}
	result := chainResult(t, unit, "width")
	if _, err := repo.Add(ctx, &result); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `delete from test_results where id = $1`, result.ID); err != nil {
		t.Fatal(err)
	}
	failures, err := repo.ScanChain(ctx, nil)
	if err != nil || !slices.ContainsFunc(failures, func(f repositories.ChainFailure) bool {
		return f.Kind == "missing" && f.Sequence == 1
	}) {
		t.Fatalf("newest deletion not detected: %v, %v", failures, err)
	}
	monitor, err := services.NewIntegrityService(repo, "quarantine")
	if err != nil {
		t.Fatal(err)
	}
	if err := monitor.Scan(ctx); err != nil || !errors.Is(monitor.CheckEntry("unrelated"), services.ErrIntegrityHold) {
		t.Fatalf("unattributable gap did not halt entry: %v", err)
	}
	next := chainResult(t, unit, "height")
	if _, err := repo.Add(ctx, &next); !errors.Is(err, repositories.ErrChainBroken) {
		t.Fatalf("write after tail deletion: %v", err)
	}
}

func TestExistingResultsRequireVerifiedBaseline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	db := newDatabase(ctx, t)
	repo := repositories.NewTestResultRepositoryPG(db)
	samples := repositories.NewSampleRepositoryPG(db)
	if _, err := samples.Create(ctx, "CHAIN", "P1", nil); err != nil {
		t.Fatal(err)
	}
	var unit string
	if err := db.QueryRow(ctx, `select unit from test_units order by unit limit 1`).Scan(&unit); err != nil {
		t.Fatal(err)
	}
	result := chainResult(t, unit, "width")
	if _, err := db.Exec(ctx, `insert into test_results
		(id, serial_number, part_number, canonical_test_name, test_result, unit,
		decimal_places, hash_value, created_at, updated_at)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		result.ID, result.SerialNumber, result.PartNumber, result.CanonicalTestName,
		result.TestResult, result.Unit, result.DecimalPlaces, result.HashValue,
		result.CreatedAt, result.UpdatedAt); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(ctx, `update test_results set test_result = 2 where id = $1`, result.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.EstablishBaseline(ctx); !errors.Is(err, repositories.ErrChainBroken) {
		t.Fatalf("accepted tampered result as baseline: %v", err)
	}
	var chained bool
	if err := db.QueryRow(ctx, `select chain_sequence is not null from test_results where id = $1`,
		result.ID).Scan(&chained); err != nil || chained {
		t.Fatalf("partial baseline committed: %v, %v", chained, err)
	}
	if _, err := db.Exec(ctx, `update test_results set test_result = 1 where id = $1`, result.ID); err != nil {
		t.Fatal(err)
	}
	if err := repo.EstablishBaseline(ctx); err != nil {
		t.Fatal(err)
	}
	if failures, err := repo.ScanChain(ctx, nil); err != nil || len(failures) != 0 {
		t.Fatalf("verified baseline failed: %v, %v", failures, err)
	}
}
