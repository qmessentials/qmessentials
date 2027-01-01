package repositories

import (
	"context"
	"errors"
	"log/slog"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/models"
)

// Errors returned by a TestResultRepository.
var (
	ErrSampleNotTesting    = errors.New("sample is not available for testing")
	ErrDuplicateResult     = errors.New("a result is already recorded for this test")
	ErrDuplicateSubmission = errors.New("submission is already recorded")
	ErrTestResultNotFound  = errors.New("test result not found")
	ErrChainUninitialized  = errors.New("result chain has unverified results")
	ErrChainBroken         = errors.New("result chain integrity check failed")
)

// TestResultRepository stores test results. It does not verify digests.
type TestResultRepository interface {
	// Add saves a result, including its identity and times, if its sample is in TESTING. It returns ErrSampleNotFound,
	// ErrSampleNotTesting, ErrDuplicateResult, or ErrDuplicateSubmission otherwise.
	Add(ctx context.Context, item *models.TestResult) (uuid.UUID, error)
	// GetOne returns a result by identity, or ErrTestResultNotFound.
	GetOne(ctx context.Context, id uuid.UUID) (*models.TestResult, error)
	// GetBySubmissionID returns the result saved for a submission, or
	// ErrTestResultNotFound.
	GetBySubmissionID(ctx context.Context, submissionID uuid.UUID) (*models.TestResult, error)
}

// TestResultRepositoryPG is a TestResultRepository backed by PostgreSQL.
type TestResultRepositoryPG struct {
	db               *pgxpool.Pool
	keys             digest.Keys
	brokenHeadPolicy func(context.Context, string) error
}

// SetBrokenHeadPolicy checks and records a newly discovered break before
// deciding whether this sample may continue from the retained head.
func (r *TestResultRepositoryPG) SetBrokenHeadPolicy(policy func(context.Context, string) error) {
	r.brokenHeadPolicy = policy
}

// NewTestResultRepositoryPG returns a repository using db.
func NewTestResultRepositoryPG(db *pgxpool.Pool, keys ...digest.Keys) *TestResultRepositoryPG {
	r := &TestResultRepositoryPG{db: db}
	if len(keys) > 0 {
		r.keys = keys[0]
	}
	return r
}

const selectTestResult = `select id, serial_number, part_number, canonical_test_name,
	coalesce(modifiers, '{}'::text[]), test_result, unit, decimal_places, min_value, max_value, hash_value,
	submitted_by, submission_id, created_at, updated_at,
	chain_sequence, chain_epoch, previous_chain_hash, chain_hash from test_results`

// GetOne implements TestResultRepository.
func (r *TestResultRepositoryPG) GetOne(ctx context.Context, id uuid.UUID) (*models.TestResult, error) {
	return scanTestResult(r.db.QueryRow(ctx, selectTestResult+` where id = $1`, id))
}

// GetBySubmissionID implements TestResultRepository.
func (r *TestResultRepositoryPG) GetBySubmissionID(ctx context.Context, submissionID uuid.UUID) (*models.TestResult, error) {
	return scanTestResult(r.db.QueryRow(ctx, selectTestResult+` where submission_id = $1`, submissionID))
}

func scanTestResult(row pgx.Row) (*models.TestResult, error) {
	var result models.TestResult
	err := row.Scan(
		&result.ID,
		&result.SerialNumber,
		&result.PartNumber,
		&result.CanonicalTestName,
		&result.Modifiers,
		&result.TestResult,
		&result.Unit,
		&result.DecimalPlaces,
		&result.MinValue,
		&result.MaxValue,
		&result.HashValue,
		&result.SubmittedBy,
		&result.SubmissionID,
		&result.CreatedAt,
		&result.UpdatedAt,
		&result.ChainSequence,
		&result.ChainEpoch,
		&result.PreviousChainHash,
		&result.ChainHash,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTestResultNotFound
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}

// Add implements TestResultRepository.
func (r *TestResultRepositoryPG) Add(ctx context.Context, item *models.TestResult) (uuid.UUID, error) {
	var id uuid.UUID
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return uuid.Nil, err
	}
	defer tx.Rollback(ctx)
	var status string
	err = tx.QueryRow(ctx, `select status from samples where serial_number = $1 for share`, item.SerialNumber).Scan(&status)
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, ErrSampleNotFound
	}
	if err != nil {
		return uuid.Nil, err
	}
	if status != "TESTING" {
		return uuid.Nil, ErrSampleNotTesting
	}
	var head chainHead
	if err = head.lock(ctx, tx); err != nil {
		return uuid.Nil, err
	}
	if err = r.verifyHead(ctx, tx, head); err != nil {
		if !errors.Is(err, ErrChainBroken) || r.brokenHeadPolicy == nil {
			return uuid.Nil, err
		}
		if err = r.brokenHeadPolicy(ctx, item.SerialNumber); err != nil {
			return uuid.Nil, err
		}
		slog.Warn("continuing result chain from a broken head under the configured integrity policy",
			"sequence", head.sequence)
	}
	sequence := head.sequence + 1
	link := digest.ChainLinkV1{
		Epoch: head.epoch, Sequence: sequence, ResultDigest: item.HashValue,
		PreviousHash: head.hash,
	}
	chainHash, err := r.keys.SignChainLink(link)
	if err != nil {
		return uuid.Nil, err
	}
	item.ChainSequence = &sequence
	item.ChainEpoch = &head.epoch
	item.PreviousChainHash = head.hash
	item.ChainHash = &chainHash
	err = tx.QueryRow(ctx,
		`insert into test_results
		(serial_number, part_number, canonical_test_name, modifiers, test_result, unit, decimal_places, min_value, max_value,
			hash_value, submitted_by, submission_id, id, created_at, updated_at,
			chain_sequence, chain_epoch, previous_chain_hash, chain_hash)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
		returning id`,
		item.SerialNumber,
		item.PartNumber,
		item.CanonicalTestName,
		item.Modifiers,
		item.TestResult,
		item.Unit,
		item.DecimalPlaces,
		item.MinValue,
		item.MaxValue,
		item.HashValue,
		item.SubmittedBy,
		item.SubmissionID,
		item.ID,
		item.CreatedAt,
		item.UpdatedAt,
		item.ChainSequence,
		item.ChainEpoch,
		item.PreviousChainHash,
		item.ChainHash,
	).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "test_results_submission_id_unique":
			return uuid.Nil, ErrDuplicateSubmission
		case "test_results_active_identity_unique":
			return uuid.Nil, ErrDuplicateResult
		}
	}
	if err != nil {
		slog.Error("failed to insert test result", "error", err)
		return uuid.Nil, err
	}
	if _, err = tx.Exec(ctx, `update result_chain_head set last_sequence = $1, last_hash = $2 where id = true`,
		sequence, chainHash); err != nil {
		return uuid.Nil, err
	}
	if err = tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

// RewriteDigests replaces the digest of every result for which rewrite returns
// true, all in one transaction, and returns how many it replaced. It serves
// maintenance commands: Intake itself never changes a stored result.
func (r *TestResultRepositoryPG) RewriteDigests(ctx context.Context,
	rewrite func(models.TestResult) (string, bool, error)) (int, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, err
	}
	defer tx.Rollback(ctx)
	var head chainHead
	if err = head.lock(ctx, tx); err != nil {
		return 0, err
	}
	if head.sequence > 0 {
		return 0, errors.New("cannot rewrite result digests after the chain baseline")
	}
	rows, err := tx.Query(ctx, selectTestResult+` for update`)
	if err != nil {
		return 0, err
	}
	results, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.TestResult, error) {
		result, err := scanTestResult(row)
		if err != nil {
			return models.TestResult{}, err
		}
		return *result, nil
	})
	if err != nil {
		return 0, err
	}
	count := 0
	for _, result := range results {
		digest, replace, err := rewrite(result)
		if err != nil {
			return 0, err
		}
		if !replace {
			continue
		}
		if _, err = tx.Exec(ctx, `update test_results set hash_value = $2 where id = $1`, result.ID, digest); err != nil {
			return 0, err
		}
		count++
	}
	return count, tx.Commit(ctx)
}
