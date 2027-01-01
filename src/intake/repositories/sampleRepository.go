package repositories

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/qmessentials/qmessentials/intake/digest"
	"github.com/qmessentials/qmessentials/intake/models"
)

// SampleRepository stores samples. It signs every sample it writes, and never
// re-signs one that fails verification. It does not verify samples it returns.
type SampleRepository interface {
	// Get returns all samples without their test results.
	Get(ctx context.Context) ([]models.Sample, error)
	// Find returns a sample without its test results, or ErrSampleNotFound.
	Find(ctx context.Context, serialNumber string) (*models.Sample, error)
	// GetBySerialNumber returns a sample and its test results, or ErrSampleNotFound.
	GetBySerialNumber(ctx context.Context, serialNumber string) (*models.Sample, error)
	// Create adds a sample in TESTING with its metadata, which may be nil, or
	// returns ErrDuplicateSerial.
	Create(ctx context.Context, serialNumber, partNumber string,
		metadata json.RawMessage) (*models.Sample, error)
	// Transition changes status only if the sample is still in from, and otherwise
	// returns ErrTransitionConflict, or ErrSampleIntegrity if the sample fails
	// verification. It does not decide whether the change is allowed.
	Transition(ctx context.Context, serialNumber, from, to string) (*models.Sample, error)
	// Void records void on a sample in TESTING. While the sample is locked, permit
	// is given the submitter of each of its results, and its error stops the void.
	// It returns ErrSampleNotFound, ErrSampleIntegrity, or ErrSampleNotTesting.
	Void(ctx context.Context, serialNumber string, void Void,
		permit func(submitters []*string) error) (*models.Sample, error)
}

// Void is who voided a sample, when, and why.
type Void struct {
	By      string
	At      time.Time
	Reason  string
	Comment *string
}

// Errors returned by a SampleRepository.
var (
	ErrSampleNotFound     = errors.New("sample not found")
	ErrDuplicateSerial    = errors.New("serial number already exists")
	ErrTransitionConflict = errors.New("sample status has changed")
	ErrSampleIntegrity    = errors.New("sample failed its integrity check")
)

// SampleRepositoryPG is a SampleRepository backed by PostgreSQL.
type SampleRepositoryPG struct {
	db   *pgxpool.Pool
	keys digest.Keys
}

// NewSampleRepositoryPG returns a repository using db.
func NewSampleRepositoryPG(db *pgxpool.Pool, keys ...digest.Keys) *SampleRepositoryPG {
	r := &SampleRepositoryPG{db: db}
	if len(keys) > 0 {
		r.keys = keys[0]
	}
	return r
}

const selectSample = `select id, serial_number, part_number, status, voided_by, voided_at,
	void_reason, void_comment, coalesce(hash_value, ''), created_at, updated_at, metadata from samples`

func scanSample(row pgx.Row) (*models.Sample, error) {
	var s models.Sample
	err := row.Scan(&s.ID, &s.SerialNumber, &s.PartNumber, &s.Status, &s.VoidedBy, &s.VoidedAt,
		&s.VoidReason, &s.VoidComment, &s.HashValue, &s.CreatedAt, &s.UpdatedAt,
		&s.Metadata)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrSampleNotFound
	}
	if err != nil {
		return nil, err
	}
	return &s, nil
}

func collectSamples(rows pgx.Rows) ([]models.Sample, error) {
	return pgx.CollectRows(rows, func(row pgx.CollectableRow) (models.Sample, error) {
		sample, err := scanSample(row)
		if err != nil {
			return models.Sample{}, err
		}
		return *sample, nil
	})
}

// Get implements SampleRepository.
func (r *SampleRepositoryPG) Get(ctx context.Context) ([]models.Sample, error) {
	rows, err := r.db.Query(ctx, selectSample)
	if err != nil {
		return nil, err
	}
	return collectSamples(rows)
}

// Find implements SampleRepository.
func (r *SampleRepositoryPG) Find(ctx context.Context, serialNumber string) (*models.Sample, error) {
	return scanSample(r.db.QueryRow(ctx, selectSample+` where serial_number = $1`, serialNumber))
}

// GetBySerialNumber implements SampleRepository.
func (r *SampleRepositoryPG) GetBySerialNumber(ctx context.Context, serialNumber string) (*models.Sample, error) {
	sample, err := r.Find(ctx, serialNumber)
	if err != nil {
		return nil, err
	}
	testResults, err := r.getTestResultsForSample(ctx, sample.SerialNumber)
	if err != nil {
		return nil, err
	}
	sample.TestResults = &testResults
	return sample, nil
}

// Create implements SampleRepository.
func (r *SampleRepositoryPG) Create(ctx context.Context, serialNumber, partNumber string,
	metadata json.RawMessage) (*models.Sample, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// The digest covers the identity, which the insert assigns.
	sample, err := scanSample(tx.QueryRow(ctx, `insert into samples (serial_number, part_number, status, metadata)
		values ($1, $2, 'TESTING', $3) returning id, serial_number, part_number, status, voided_by, voided_at,
		void_reason, void_comment, '', created_at, updated_at, metadata`, serialNumber, partNumber, metadata))
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return nil, ErrDuplicateSerial
	}
	if err != nil {
		return nil, err
	}
	if err = r.sign(ctx, tx, sample); err != nil {
		return nil, err
	}
	return sample, tx.Commit(ctx)
}

// Transition implements SampleRepository.
func (r *SampleRepositoryPG) Transition(ctx context.Context, serialNumber, from, to string) (*models.Sample, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	sample, err := r.lockVerified(ctx, tx, serialNumber, "for update")
	if errors.Is(err, ErrSampleNotFound) {
		return nil, ErrTransitionConflict
	}
	if err != nil {
		return nil, err
	}
	if sample.Status != from {
		return nil, ErrTransitionConflict
	}
	sample.Status = to
	if err = tx.QueryRow(ctx, `update samples set status = $2, updated_at = now() where id = $1
		returning updated_at`, sample.ID, to).Scan(&sample.UpdatedAt); err != nil {
		return nil, err
	}
	if err = r.sign(ctx, tx, sample); err != nil {
		return nil, err
	}
	return sample, tx.Commit(ctx)
}

// Void implements SampleRepository.
func (r *SampleRepositoryPG) Void(ctx context.Context, serialNumber string, void Void,
	permit func([]*string) error) (*models.Sample, error) {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback(ctx)
	// Result inserts share-lock the sample, so none can arrive during the check.
	sample, err := r.lockVerified(ctx, tx, serialNumber, "for update")
	if err != nil {
		return nil, err
	}
	if sample.Status != "TESTING" {
		return nil, ErrSampleNotTesting
	}
	rows, err := tx.Query(ctx, `select submitted_by from test_results where serial_number = $1`, serialNumber)
	if err != nil {
		return nil, err
	}
	submitters, err := pgx.CollectRows(rows, pgx.RowTo[*string])
	if err != nil {
		return nil, err
	}
	if err = permit(submitters); err != nil {
		return nil, err
	}
	at := void.At.UTC().Truncate(time.Microsecond)
	sample.Status, sample.VoidedBy, sample.VoidedAt = "INVALIDATED", &void.By, &at
	sample.VoidReason, sample.VoidComment = &void.Reason, void.Comment
	if err = tx.QueryRow(ctx, `update samples set status = $2, voided_by = $3, voided_at = $4,
		void_reason = $5, void_comment = $6, updated_at = now() where id = $1 returning updated_at`,
		sample.ID, sample.Status, sample.VoidedBy, sample.VoidedAt, sample.VoidReason, sample.VoidComment).
		Scan(&sample.UpdatedAt); err != nil {
		return nil, err
	}
	if err = r.sign(ctx, tx, sample); err != nil {
		return nil, err
	}
	return sample, tx.Commit(ctx)
}

// lockVerified locks a sample and refuses one that fails verification, so that
// a change never gives altered data a valid digest.
func (r *SampleRepositoryPG) lockVerified(ctx context.Context, tx pgx.Tx,
	serialNumber, lock string) (*models.Sample, error) {
	sample, err := scanSample(tx.QueryRow(ctx, selectSample+` where serial_number = $1 `+lock, serialNumber))
	if err != nil {
		return nil, err
	}
	if status := r.keys.VerifySample(*sample); status != digest.Verified {
		slog.Warn("sample failed verification", "sampleId", sample.ID, "integrity", status)
		return nil, ErrSampleIntegrity
	}
	return sample, nil
}

func (r *SampleRepositoryPG) sign(ctx context.Context, tx pgx.Tx, sample *models.Sample) error {
	hash, err := r.keys.SignSample(*sample)
	if err != nil {
		return fmt.Errorf("sign sample: %w", err)
	}
	sample.HashValue = hash
	_, err = tx.Exec(ctx, `update samples set hash_value = $2 where id = $1`, sample.ID, hash)
	return err
}

// EstablishDigests signs the samples that predate sample digests. It does so
// once: afterwards a missing digest stays missing.
func (r *SampleRepositoryPG) EstablishDigests(ctx context.Context) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var done bool
	if err = tx.QueryRow(ctx, `select established_at is not null from sample_digest_baseline
		where id = true for update`).Scan(&done); err != nil {
		return err
	}
	if done {
		return nil
	}
	rows, err := tx.Query(ctx, selectSample+` where hash_value is null for update`)
	if err != nil {
		return err
	}
	samples, err := collectSamples(rows)
	if err != nil {
		return err
	}
	for i := range samples {
		if err = r.sign(ctx, tx, &samples[i]); err != nil {
			return err
		}
	}
	if _, err = tx.Exec(ctx, `update sample_digest_baseline set established_at = now() where id = true`); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// RewriteDigests replaces the digest of every sample for which choose returns
// true, and returns how many it replaced. It serves maintenance commands, and
// like result rewriting is refused once results are chained.
func (r *SampleRepositoryPG) RewriteDigests(ctx context.Context,
	choose func(models.Sample) bool) (int, error) {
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
		return 0, errors.New("cannot rewrite sample digests after the chain baseline")
	}
	rows, err := tx.Query(ctx, selectSample+` for update`)
	if err != nil {
		return 0, err
	}
	samples, err := collectSamples(rows)
	if err != nil {
		return 0, err
	}
	count := 0
	for i := range samples {
		if !choose(samples[i]) {
			continue
		}
		if err = r.sign(ctx, tx, &samples[i]); err != nil {
			return 0, err
		}
		count++
	}
	return count, tx.Commit(ctx)
}

// PendingInvalidations returns voided samples whose event is not yet published.
func (r *SampleRepositoryPG) PendingInvalidations(ctx context.Context) ([]models.SampleInvalidation, error) {
	rows, err := r.db.Query(ctx, `select id, serial_number, voided_at from samples
		where voided_at is not null and invalidation_published_at is null order by id`)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[models.SampleInvalidation])
}

// MarkInvalidationPublished records that a sample's event was published.
func (r *SampleRepositoryPG) MarkInvalidationPublished(ctx context.Context, sampleID int) error {
	_, err := r.db.Exec(ctx, `update samples set invalidation_published_at = now() where id = $1`, sampleID)
	return err
}

func (r *SampleRepositoryPG) getTestResultsForSample(ctx context.Context, serialNumber string) ([]models.TestResult, error) {
	results := make([]models.TestResult, 0)
	rows, err := r.db.Query(ctx, selectTestResult+` where serial_number = $1`, serialNumber)
	if err != nil {
		slog.Error("failed to query test results", "error", err)
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		result, err := scanTestResult(rows)
		if err != nil {
			slog.Error("failed to scan test result row", "error", err)
			return nil, err
		}
		results = append(results, *result)
	}
	return results, rows.Err()
}
