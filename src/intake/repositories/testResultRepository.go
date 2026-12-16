package repositories

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/qmessentials/qmessentials/intake/models"
)

var ErrSampleNotTesting = errors.New("sample is not available for testing")
var ErrDuplicateResult = errors.New("a result is already recorded for this test")
var ErrDuplicateSubmission = errors.New("submission is already recorded")
var ErrTestResultNotFound = errors.New("test result not found")

type TestResultRepository interface {
	Add(ctx context.Context, item *models.TestResult) (uuid.UUID, error)
	GetOne(ctx context.Context, id uuid.UUID) (*models.TestResult, error)
	GetBySubmissionID(ctx context.Context, submissionID uuid.UUID) (*models.TestResult, error)
	Update(ctx context.Context, props TestResultUpdateProps) error
}

type TestResultRepositoryPG struct {
	db *pgxpool.Pool
}

func NewTestResultRepositoryPG(db *pgxpool.Pool) *TestResultRepositoryPG {
	return &TestResultRepositoryPG{db}
}

const selectTestResult = `select id, serial_number, part_number, canonical_test_name, modifiers, test_result, unit,
	decimal_places, min_value, max_value, hash_value, submitted_by, submission_id, voided_at, voided_by,
	voided_reason, void_comment, created_at, updated_at from test_results`

func (r *TestResultRepositoryPG) GetOne(ctx context.Context, id uuid.UUID) (*models.TestResult, error) {
	return scanTestResult(r.db.QueryRow(ctx, selectTestResult+` where id = $1`, id))
}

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
		&result.VoidedAt,
		&result.VoidedBy,
		&result.VoidedReason,
		&result.VoidComment,
		&result.CreatedAt,
		&result.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrTestResultNotFound
	}
	if err != nil {
		return nil, err
	}
	return &result, nil
}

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
	err = tx.QueryRow(ctx,
		`insert into test_results
		(serial_number, part_number, canonical_test_name, modifiers, test_result, unit, decimal_places, min_value, max_value,
			hash_value, submitted_by, submission_id)
		values ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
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
	if err = tx.Commit(ctx); err != nil {
		return uuid.Nil, err
	}
	return id, nil
}

type TestResultUpdateProps struct {
	Id           uuid.UUID
	VoidedAt     *time.Time
	VoidedBy     *string
	VoidedReason *string
	VoidComment  *string
}

func (r *TestResultRepositoryPG) Update(ctx context.Context, props TestResultUpdateProps) error {
	_, err := r.db.Exec(ctx,
		`update test_results
		set voided_at = $1, voided_by = $2, voided_reason = $3, void_comment = $4
		where id = $5`,
		props.VoidedAt,
		props.VoidedBy,
		props.VoidedReason,
		props.VoidComment,
		props.Id,
	)
	if err != nil {
		slog.Error("failed to update test result", "error", err)
		return err
	}
	return nil
}
