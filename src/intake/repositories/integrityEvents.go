package repositories

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// ErrIncidentNotFound means the requested break has no detection record.
var ErrIncidentNotFound = errors.New("integrity incident not found")

// IncidentID groups repeated observations of the same broken position.
func IncidentID(failure ChainFailure) uuid.UUID {
	key := fmt.Sprintf("%s:%d:%s", failure.Kind, failure.Sequence, failure.ResultID)
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(key))
}

// IntegrityEvent is one durable observation or action on an integrity incident.
type IntegrityEvent struct {
	ID             int64      `json:"id"`
	IncidentID     uuid.UUID  `json:"incidentId"`
	EventType      string     `json:"eventType"`
	OccurredAt     time.Time  `json:"occurredAt"`
	ActorID        *string    `json:"actorId,omitempty"`
	ChainEpoch     *int       `json:"chainEpoch,omitempty"`
	ChainSequence  *int64     `json:"chainSequence,omitempty"`
	ResultID       *uuid.UUID `json:"resultId,omitempty"`
	SerialNumber   *string    `json:"serialNumber,omitempty"`
	ResponsePolicy *string    `json:"responsePolicy,omitempty"`
	Details        string     `json:"details"`
}

// RecordChainFailures keeps the first detection and any later recurrence of a
// break. Repeated scans of the same unresolved break do not flood history.
func (r *TestResultRepositoryPG) RecordChainFailures(ctx context.Context, failures []ChainFailure, policy string) error {
	for _, failure := range failures {
		incidentID := IncidentID(failure)
		var latest string
		err := r.db.QueryRow(ctx, `select event_type from result_integrity_events
			where incident_id = $1 order by id desc limit 1`, incidentID).Scan(&latest)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return err
		}
		if latest == "detected" || latest == "epoch_started" {
			continue
		}
		var resultID *uuid.UUID
		if failure.ResultID != uuid.Nil {
			resultID = &failure.ResultID
		}
		var serial *string
		if failure.SerialNumber != "" {
			serial = &failure.SerialNumber
		}
		_, err = r.db.Exec(ctx, `insert into result_integrity_events
			(incident_id, event_type, chain_epoch, chain_sequence, result_id, serial_number,
			response_policy, details) values ($1, 'detected', $2, $3, $4, $5, $6, $7)`,
			incidentID, failure.Epoch, failure.Sequence, resultID, serial, policy, failure.Detail)
		if err != nil {
			return err
		}
	}
	return nil
}

// RecordVerifiedRestorations notes when a previously reported break no longer
// appears in a complete scan. This keeps a later recurrence from inheriting
// an earlier manager acknowledgement without being reported anew.
func (r *TestResultRepositoryPG) RecordVerifiedRestorations(ctx context.Context,
	current []ChainFailure) error {
	currentIDs := make(map[uuid.UUID]bool, len(current))
	for _, failure := range current {
		currentIDs[IncidentID(failure)] = true
	}
	rows, err := r.db.Query(ctx, `select distinct on (incident_id) incident_id, event_type
		from result_integrity_events order by incident_id, id desc`)
	if err != nil {
		return err
	}
	type latestEvent struct {
		id       uuid.UUID
		typeName string
	}
	latest := make([]latestEvent, 0)
	for rows.Next() {
		var event latestEvent
		if err = rows.Scan(&event.id, &event.typeName); err != nil {
			rows.Close()
			return err
		}
		latest = append(latest, event)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, event := range latest {
		if currentIDs[event.id] || (event.typeName != "detected" && event.typeName != "epoch_started") {
			continue
		}
		if _, err = r.db.Exec(ctx, `insert into result_integrity_events
			(incident_id, event_type, details) values ($1, 'verified', $2)`,
			event.id, "Previously reported break is absent from the full scan"); err != nil {
			return err
		}
	}
	return nil
}

// UnacknowledgedFailures excludes breaks that a Quality Manager explicitly
// carried into a new epoch. All detections remain in the event history.
func (r *TestResultRepositoryPG) UnacknowledgedFailures(ctx context.Context,
	failures []ChainFailure) ([]ChainFailure, error) {
	active := make([]ChainFailure, 0, len(failures))
	for _, failure := range failures {
		var latest string
		err := r.db.QueryRow(ctx, `select event_type from result_integrity_events
			where incident_id = $1 order by id desc limit 1`, IncidentID(failure)).Scan(&latest)
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		if latest != "epoch_started" && latest != "resolved" {
			active = append(active, failure)
		}
	}
	return active, nil
}

// StartChainEpoch records the manager's decision and resets the predecessor
// hash for the next result, without changing any historical result.
func (r *TestResultRepositoryPG) StartChainEpoch(ctx context.Context,
	incidentIDs []uuid.UUID, actorID, reason string) error {
	if len(incidentIDs) == 0 {
		return ErrIncidentNotFound
	}
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var head chainHead
	if err = head.lock(ctx, tx); err != nil {
		return err
	}
	if head.sequence == 0 {
		return ErrChainBroken
	}
	epoch := head.epoch + 1
	if head.hash == nil {
		// A segment was already opened but has no new results yet. Record the
		// newly identified breaks under that same explicit recovery decision.
		epoch = head.epoch
	}
	for _, incidentID := range incidentIDs {
		var latest string
		if err = tx.QueryRow(ctx, `select event_type from result_integrity_events
			where incident_id = $1 order by id desc limit 1`, incidentID).Scan(&latest); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrIncidentNotFound
			}
			return err
		}
		if latest != "detected" {
			return ErrChainBroken
		}
		if _, err = tx.Exec(ctx, `insert into result_integrity_events
			(incident_id, event_type, actor_id, chain_epoch, chain_sequence, details)
			values ($1, 'epoch_started', $2, $3, $4, $5)`,
			incidentID, actorID, epoch, head.sequence, reason); err != nil {
			return err
		}
	}
	if head.hash != nil {
		if _, err = tx.Exec(ctx, `update result_chain_head set current_epoch = $1, last_hash = null
			where id = true`, epoch); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// ResolveIntegrityIncident records a manager's confirmation that a restored
// chain now verifies. The caller must complete a clean scan first.
func (r *TestResultRepositoryPG) ResolveIntegrityIncident(ctx context.Context,
	incidentID uuid.UUID, actorID, reason string) error {
	var latest string
	if err := r.db.QueryRow(ctx, `select event_type from result_integrity_events
		where incident_id = $1 order by id desc limit 1`, incidentID).Scan(&latest); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrIncidentNotFound
		}
		return err
	}
	if latest != "detected" && latest != "verified" {
		return ErrChainBroken
	}
	_, err := r.db.Exec(ctx, `insert into result_integrity_events
		(incident_id, event_type, actor_id, details) values ($1, 'resolved', $2, $3)`,
		incidentID, actorID, reason)
	return err
}

// ListIntegrityEvents returns the audit history most recent first.
func (r *TestResultRepositoryPG) ListIntegrityEvents(ctx context.Context, limit int) ([]IntegrityEvent, error) {
	rows, err := r.db.Query(ctx, `select id, incident_id, event_type, occurred_at, actor_id,
		chain_epoch, chain_sequence, result_id, serial_number, response_policy, details
		from result_integrity_events order by id desc limit $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := make([]IntegrityEvent, 0)
	for rows.Next() {
		var event IntegrityEvent
		if err = rows.Scan(&event.ID, &event.IncidentID, &event.EventType, &event.OccurredAt,
			&event.ActorID, &event.ChainEpoch, &event.ChainSequence, &event.ResultID,
			&event.SerialNumber, &event.ResponsePolicy, &event.Details); err != nil {
			return nil, err
		}
		events = append(events, event)
	}
	return events, rows.Err()
}
