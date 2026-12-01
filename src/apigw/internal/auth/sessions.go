package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"github.com/qmessentials/qmessentials/apigw/internal/models"
	"github.com/qmessentials/qmessentials/apigw/internal/repository"
	"time"
)

const sessionLifetime = 12 * time.Hour
const SessionCookieName = "session"

var ErrInvalidSession = repository.ErrInvalidSession

type Sessions struct {
	store repository.Store
	now   func() time.Time
}

func NewSessions(store repository.Store) Sessions          { return Sessions{store: store} }
func (s Sessions) WithClock(now func() time.Time) Sessions { s.now = now; return s }
func (s Sessions) clock() time.Time {
	if s.now != nil {
		return s.now().UTC()
	}
	return time.Now().UTC()
}
func newSessionToken() (string, []byte, error) {
	bytes := make([]byte, 32)
	if _, err := rand.Read(bytes); err != nil {
		return "", nil, err
	}
	token := base64.RawURLEncoding.EncodeToString(bytes)
	hash := sha256.Sum256(bytes)
	return token, hash[:], nil
}
func hashSessionToken(token string) ([]byte, error) {
	bytes, err := base64.RawURLEncoding.DecodeString(token)
	if err != nil || len(bytes) != 32 || base64.RawURLEncoding.EncodeToString(bytes) != token {
		return nil, ErrInvalidSession
	}
	hash := sha256.Sum256(bytes)
	return hash[:], nil
}
func (s Sessions) Create(ctx context.Context, userID string) (string, time.Time, error) {
	return s.createWithRepo(ctx, s.store.Sessions(), userID)
}

func (s Sessions) createWithRepo(ctx context.Context, repo repository.SessionRepository, userID string) (string, time.Time, error) {
	token, hash, err := newSessionToken()
	if err != nil {
		return "", time.Time{}, err
	}
	expires := s.clock().Add(sessionLifetime)
	if err := repo.Create(ctx, models.Session{TokenHash: hash, UserID: userID, ExpiresAt: expires}); err != nil {
		return "", time.Time{}, err
	}
	return token, expires, nil
}
func (s Sessions) Validate(ctx context.Context, token string) (string, error) {
	hash, err := hashSessionToken(token)
	if err != nil {
		return "", err
	}
	now := s.clock()
	session, err := s.store.Sessions().Get(ctx, repository.SessionCriteria{TokenHash: hash, ActiveAt: &now, UserEnabled: true})
	return session.UserID, err
}
func (s Sessions) Renew(ctx context.Context, token string) (string, string, time.Time, error) {
	oldHash, err := hashSessionToken(token)
	if err != nil {
		return "", "", time.Time{}, err
	}
	newToken, newHash, err := newSessionToken()
	if err != nil {
		return "", "", time.Time{}, err
	}
	now := s.clock()
	expires := now.Add(sessionLifetime)
	criteria := repository.SessionCriteria{TokenHash: oldHash, ActiveAt: &now, UserEnabled: true}
	session, err := s.store.Sessions().Get(ctx, criteria)
	if err != nil {
		return "", "", time.Time{}, err
	}
	updated, err := s.store.Sessions().Update(ctx, criteria, repository.SessionUpdate{TokenHash: newHash, ExpiresAt: &expires})
	if err != nil {
		return "", "", time.Time{}, err
	}
	if updated == 0 {
		return "", "", time.Time{}, ErrInvalidSession
	}
	return session.UserID, newToken, expires, nil
}
func (s Sessions) Revoke(ctx context.Context, token string) error {
	hash, err := hashSessionToken(token)
	if err != nil {
		return err
	}
	now := s.clock()
	updated, err := s.store.Sessions().Update(ctx, repository.SessionCriteria{TokenHash: hash, ActiveAt: &now}, repository.SessionUpdate{RevokedAt: &now})
	if err != nil {
		return err
	}
	if updated == 0 {
		return ErrInvalidSession
	}
	return nil
}
