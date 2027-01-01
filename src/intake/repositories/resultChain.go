package repositories

import (
	"context"
	"errors"
	"fmt"
	"github.com/google/uuid"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/models"
)

// ChainFailure describes one break found by a full scan.
type ChainFailure struct {
	Kind         string
	Sequence     int64
	Epoch        int
	ResultID     uuid.UUID
	SerialNumber string
	Detail       string
}

// ChainProgress is a snapshot of a scan through the head captured at its start.
type ChainProgress struct {
	Checked int64
	Total   int64
}

// ResultChainVerifier checks one result's place in the persisted chain.
type ResultChainVerifier interface {
	VerifyNeighbors(context.Context, models.TestResult) (digest.Status, error)
}

type chainHead struct {
	epoch    int
	sequence int64
	hash     *string
}

func (h *chainHead) lock(ctx context.Context, tx pgx.Tx) error {
	return tx.QueryRow(ctx, `select current_epoch, last_sequence, last_hash
		from result_chain_head where id = true for update`).Scan(&h.epoch, &h.sequence, &h.hash)
}

// verifyHead checks the latest committed result while the head is locked.
// The full scanner checks the older links.
func (r *TestResultRepositoryPG) verifyHead(ctx context.Context, tx pgx.Tx, head chainHead) error {
	var unchained bool
	if err := tx.QueryRow(ctx, `select exists (
		select 1 from test_results where chain_sequence is null
	)`).Scan(&unchained); err != nil {
		return err
	}
	if unchained {
		return ErrChainUninitialized
	}
	if head.sequence == 0 {
		var anyResult bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from test_results)`).Scan(&anyResult); err != nil {
			return err
		}
		if anyResult {
			return ErrChainBroken
		}
		return nil
	}
	if head.hash == nil {
		var started bool
		if err := tx.QueryRow(ctx, `select exists (select 1 from result_integrity_events
			where event_type = 'epoch_started' and chain_epoch = $1)`, head.epoch).Scan(&started); err != nil {
			return err
		}
		if started {
			return nil
		}
		return ErrChainBroken
	}
	result, err := scanTestResult(tx.QueryRow(ctx, selectTestResult+` where chain_sequence = $1`, head.sequence))
	if errors.Is(err, ErrTestResultNotFound) {
		return ErrChainBroken
	}
	if err != nil {
		return err
	}
	if result.ChainEpoch == nil || *result.ChainEpoch != head.epoch ||
		result.ChainHash == nil || head.hash == nil || *result.ChainHash != *head.hash ||
		r.verifyLink(*result) != digest.Verified {
		return ErrChainBroken
	}
	return nil
}

func (r *TestResultRepositoryPG) verifyLink(result models.TestResult) digest.Status {
	if result.ChainSequence == nil || result.ChainEpoch == nil || result.ChainHash == nil {
		return digest.Missing
	}
	if status := r.keys.VerifyTestResult(result); status != digest.Verified {
		return status
	}
	return r.keys.VerifyChainLink(digest.ChainLinkV1{
		Epoch: *result.ChainEpoch, Sequence: *result.ChainSequence,
		ResultDigest: result.HashValue, PreviousHash: result.PreviousChainHash,
	}, *result.ChainHash)
}

// VerifyNeighbors checks a result and the links immediately before and after
// it. A full scan is still needed to find a gap far from a requested result.
func (r *TestResultRepositoryPG) VerifyNeighbors(ctx context.Context, result models.TestResult) (digest.Status, error) {
	if status := r.verifyLink(result); status != digest.Verified {
		return status, nil
	}
	sequence := *result.ChainSequence
	var head chainHead
	if err := r.db.QueryRow(ctx, `select current_epoch, last_sequence, last_hash
		from result_chain_head where id = true`).Scan(&head.epoch, &head.sequence, &head.hash); err != nil {
		return digest.Unverifiable, err
	}
	if sequence > head.sequence {
		return digest.Mismatched, nil
	}
	if sequence == head.sequence && head.hash != nil && *head.hash != *result.ChainHash {
		return digest.Mismatched, nil
	}
	if sequence == head.sequence && head.hash == nil && head.epoch <= *result.ChainEpoch {
		return digest.Mismatched, nil
	}
	if sequence > 1 {
		previous, err := scanTestResult(r.db.QueryRow(ctx, selectTestResult+` where chain_sequence = $1`, sequence-1))
		if errors.Is(err, ErrTestResultNotFound) {
			return digest.Mismatched, nil
		}
		if err != nil {
			return digest.Unverifiable, err
		}
		if status := r.verifyLink(*previous); status != digest.Verified {
			return status, nil
		}
		if previous.ChainEpoch == nil || *previous.ChainEpoch > *result.ChainEpoch ||
			*result.ChainEpoch-*previous.ChainEpoch > 1 ||
			(*previous.ChainEpoch == *result.ChainEpoch &&
				(previous.ChainHash == nil || result.PreviousChainHash == nil ||
					*previous.ChainHash != *result.PreviousChainHash)) ||
			(*previous.ChainEpoch != *result.ChainEpoch && result.PreviousChainHash != nil) {
			return digest.Mismatched, nil
		}
	} else if result.PreviousChainHash != nil || *result.ChainEpoch != 1 {
		return digest.Mismatched, nil
	}
	if sequence < head.sequence {
		next, err := scanTestResult(r.db.QueryRow(ctx, selectTestResult+` where chain_sequence = $1`, sequence+1))
		if errors.Is(err, ErrTestResultNotFound) {
			return digest.Mismatched, nil
		}
		if err != nil {
			return digest.Unverifiable, err
		}
		if status := r.verifyLink(*next); status != digest.Verified {
			return status, nil
		}
		if next.ChainEpoch == nil || *next.ChainEpoch < *result.ChainEpoch ||
			*next.ChainEpoch-*result.ChainEpoch > 1 ||
			(*next.ChainEpoch == *result.ChainEpoch &&
				(next.PreviousChainHash == nil || *next.PreviousChainHash != *result.ChainHash)) ||
			(*next.ChainEpoch != *result.ChainEpoch && next.PreviousChainHash != nil) {
			return digest.Mismatched, nil
		}
	}
	return digest.Verified, nil
}

// ScanChain checks all result digests and links up to a captured head. The
// keyset query and small pause between batches bound database work per query.
func (r *TestResultRepositoryPG) ScanChain(ctx context.Context, progress func(ChainProgress)) ([]ChainFailure, error) {
	var head chainHead
	if err := r.db.QueryRow(ctx, `select current_epoch, last_sequence, last_hash
		from result_chain_head where id = true`).Scan(&head.epoch, &head.sequence, &head.hash); err != nil {
		return nil, err
	}
	var failures []ChainFailure
	var cursor, checked int64
	var previousHash *string
	previousEpoch := 1
	for cursor < head.sequence {
		rows, err := r.db.Query(ctx, selectTestResult+`
			where chain_sequence > $1 and chain_sequence <= $2
			order by chain_sequence limit 256`, cursor, head.sequence)
		if err != nil {
			return nil, err
		}
		batch, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.TestResult, error) {
			result, err := scanTestResult(row)
			if err != nil {
				return models.TestResult{}, err
			}
			return *result, nil
		})
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			failures = append(failures, ChainFailure{Kind: "missing", Sequence: cursor + 1,
				Detail: "no result at the next chain sequence"})
			break
		}
		for _, result := range batch {
			sequence, epoch := *result.ChainSequence, *result.ChainEpoch
			if sequence != cursor+1 {
				failures = append(failures, ChainFailure{Kind: "missing", Sequence: cursor + 1,
					Detail: "gap before the next recorded result"})
			}
			if status := r.verifyLink(result); status != digest.Verified {
				failures = append(failures, ChainFailure{Kind: string(status), Sequence: sequence,
					Epoch: epoch, ResultID: result.ID, SerialNumber: result.SerialNumber,
					Detail: "result or chain hash failed verification"})
			}
			if (epoch == previousEpoch && !sameHash(result.PreviousChainHash, previousHash)) ||
				(epoch != previousEpoch && (epoch != previousEpoch+1 || result.PreviousChainHash != nil)) {
				failures = append(failures, ChainFailure{Kind: "broken_link", Sequence: sequence,
					Epoch: epoch, ResultID: result.ID, SerialNumber: result.SerialNumber,
					Detail: "previous chain hash does not match"})
			}
			cursor, previousEpoch, previousHash = sequence, epoch, result.ChainHash
			checked++
		}
		if progress != nil {
			progress(ChainProgress{Checked: checked, Total: head.sequence})
		}
		if err := waitForNextBatch(ctx); err != nil {
			return nil, err
		}
	}
	freshEpoch := head.hash == nil && head.epoch == previousEpoch+1
	if freshEpoch {
		var started bool
		if err := r.db.QueryRow(ctx, `select exists (select 1 from result_integrity_events
			where event_type = 'epoch_started' and chain_epoch = $1)`, head.epoch).Scan(&started); err != nil {
			return nil, err
		}
		freshEpoch = started
	}
	if !freshEpoch && (cursor != head.sequence ||
		!sameHash(previousHash, head.hash) || previousEpoch != head.epoch) {
		failures = append(failures, ChainFailure{Kind: "head_mismatch", Sequence: head.sequence,
			Detail: "stored head differs from the last chained result"})
	}
	var unchained bool
	if err := r.db.QueryRow(ctx, `select exists (select 1 from test_results where chain_sequence is null)`).Scan(&unchained); err != nil {
		return nil, err
	}
	if unchained {
		failures = append(failures, ChainFailure{Kind: "unchained", Detail: "results exist outside the chain"})
	}
	return failures, nil
}

func sameHash(a, b *string) bool {
	return (a == nil && b == nil) || (a != nil && b != nil && *a == *b)
}

func waitForNextBatch(ctx context.Context) error {
	timer := time.NewTimer(5 * time.Millisecond)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// EstablishBaseline chains previously signed results in creation order. It is
// safe to rerun after a completed baseline and refuses any unverifiable row.
func (r *TestResultRepositoryPG) EstablishBaseline(ctx context.Context) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var head chainHead
	if err = head.lock(ctx, tx); err != nil {
		return err
	}
	if head.sequence > 0 {
		return r.verifyHead(ctx, tx, head)
	}
	rows, err := tx.Query(ctx, selectTestResult+` order by created_at, id`)
	if err != nil {
		return err
	}
	results, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.TestResult, error) {
		result, err := scanTestResult(row)
		if err != nil {
			return models.TestResult{}, err
		}
		return *result, nil
	})
	if err != nil {
		return err
	}
	for _, result := range results {
		if result.ChainSequence != nil || result.ChainHash != nil || result.ChainEpoch != nil ||
			result.PreviousChainHash != nil {
			return ErrChainBroken
		}
		if status := r.keys.VerifyTestResult(result); status != digest.Verified {
			return fmt.Errorf("result %s digest is %s: %w", result.ID, status, ErrChainBroken)
		}
		sequence := head.sequence + 1
		link := digest.ChainLinkV1{
			Epoch: head.epoch, Sequence: sequence, ResultDigest: result.HashValue,
			PreviousHash: head.hash,
		}
		chainHash, err := r.keys.SignChainLink(link)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, `update test_results set chain_sequence = $2, chain_epoch = $3,
			previous_chain_hash = $4, chain_hash = $5 where id = $1`,
			result.ID, sequence, head.epoch, head.hash, chainHash); err != nil {
			return err
		}
		head.sequence, head.hash = sequence, &chainHash
	}
	if _, err = tx.Exec(ctx, `update result_chain_head set last_sequence = $1, last_hash = $2 where id = true`,
		head.sequence, head.hash); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
