package repository

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/qmessentials/qmessentials/apigw/internal/models"
)

type SessionCriteria struct {
	TokenHash   []byte
	UserID      string
	ActiveAt    *time.Time
	Unrevoked   bool
	UserEnabled bool
}

type SessionUpdate struct {
	TokenHash []byte
	ExpiresAt *time.Time
	RevokedAt *time.Time
}

type SessionRepository interface {
	Create(context.Context, models.Session) error
	Get(context.Context, SessionCriteria) (models.Session, error)
	Update(context.Context, SessionCriteria, SessionUpdate) (int64, error)
}

type SQLSessionRepository struct{ db sqlExecutor }

func (r SQLSessionRepository) Create(ctx context.Context, s models.Session) error {
	_, err := r.db.ExecContext(ctx, `insert into sessions (token_hash, user_id, expires_at) values ($1, $2, $3)`, s.TokenHash, s.UserID, s.ExpiresAt)
	return err
}

func (r SQLSessionRepository) Get(ctx context.Context, c SessionCriteria) (models.Session, error) {
	if c.TokenHash == nil || c.ActiveAt == nil || !c.UserEnabled || c.UserID != "" || c.Unrevoked {
		return models.Session{}, ErrUnsupportedSessionCriteria
	}
	var s models.Session
	err := r.db.QueryRowContext(ctx, `select s.token_hash, s.user_id, s.expires_at
		from sessions s join users u on u.user_id = s.user_id
		where s.token_hash = $1 and s.expires_at > $2 and s.revoked_at is null and not u.disabled`,
		c.TokenHash, *c.ActiveAt).Scan(&s.TokenHash, &s.UserID, &s.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return models.Session{}, ErrInvalidSession
	}
	return s, err
}

func (r SQLSessionRepository) Update(ctx context.Context, c SessionCriteria, p SessionUpdate) (int64, error) {
	var result sql.Result
	var err error
	switch {
	case c.TokenHash != nil && c.ActiveAt != nil && c.UserEnabled && c.UserID == "" && !c.Unrevoked &&
		p.TokenHash != nil && p.ExpiresAt != nil && p.RevokedAt == nil:
		result, err = r.db.ExecContext(ctx, `update sessions s set token_hash = $1, expires_at = $2
			where s.token_hash = $3 and s.expires_at > $4 and s.revoked_at is null
			and exists (select 1 from users u where u.user_id = s.user_id and not u.disabled)`,
			p.TokenHash, *p.ExpiresAt, c.TokenHash, *c.ActiveAt)
	case c.TokenHash != nil && c.ActiveAt != nil && !c.UserEnabled && c.UserID == "" && !c.Unrevoked &&
		p.TokenHash == nil && p.ExpiresAt == nil && p.RevokedAt != nil:
		result, err = r.db.ExecContext(ctx, `update sessions set revoked_at = $1
			where token_hash = $2 and expires_at > $3 and revoked_at is null`,
			*p.RevokedAt, c.TokenHash, *c.ActiveAt)
	case c.TokenHash == nil && c.ActiveAt == nil && !c.UserEnabled && c.UserID != "" && c.Unrevoked &&
		p.TokenHash == nil && p.ExpiresAt == nil && p.RevokedAt != nil:
		result, err = r.db.ExecContext(ctx, `update sessions set revoked_at = $1
			where user_id = $2 and revoked_at is null`, *p.RevokedAt, c.UserID)
	default:
		return 0, ErrUnsupportedSessionCriteria
	}
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}
