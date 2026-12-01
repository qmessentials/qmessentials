package auth

import (
	"context"
	"crypto/subtle"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/qmessentials/qmessentials/apigw/internal/models"
	"github.com/qmessentials/qmessentials/apigw/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

var (
	ErrInvalidCredentials = errors.New("invalid credentials")
	ErrInvalidUserID      = errors.New("user ID must be 3-64 characters using letters, digits, dots, underscores, or hyphens")
	ErrInvalidPassword    = errors.New("password must be 12-72 bytes")
	ErrUserExists         = repository.ErrUserExists
	ErrUserNotFound       = repository.ErrUserNotFound
	ErrPasswordUnchanged  = errors.New("new password must differ from current password")
	userIDPattern         = regexp.MustCompile(`^[a-z0-9._-]{3,64}$`)
	dummyHash             = []byte("$2a$12$C6UzMDM.H6dfI/f/IKcEeO/2vY.GDln.T7R1Gff7Gy15qVPnWE2ri")
)

const bcryptCost = 12

type Credentials struct{ store repository.Store }

func NewCredentials(store repository.Store) Credentials { return Credentials{store: store} }
func canonicalUserID(id string) (string, error) {
	id = strings.ToLower(id)
	if !userIDPattern.MatchString(id) {
		return "", ErrInvalidUserID
	}
	return id, nil
}
func hashPassword(password string) (string, error) {
	if len(password) < 12 || len(password) > 72 {
		return "", ErrInvalidPassword
	}
	hash, err := bcrypt.GenerateFromPassword([]byte(password), bcryptCost)
	return string(hash), err
}
func (s Credentials) Authenticate(ctx context.Context, id, password string) (string, error) {
	u, err := authenticateRecord(ctx, s.store.Users().Get, id, password)
	return u.UserID, err
}

func authenticateRecord(ctx context.Context, getUser func(context.Context, string) (models.User, error), id, password string) (models.User, error) {
	id, validationErr := canonicalUserID(id)
	if validationErr != nil {
		id = ""
	}
	u, lookupErr := getUser(ctx, id)
	if lookupErr != nil && !errors.Is(lookupErr, ErrUserNotFound) {
		return models.User{}, lookupErr
	}
	hash := []byte(u.PasswordHash)
	if lookupErr != nil || validationErr != nil {
		hash = dummyHash
	}
	passwordErr := bcrypt.CompareHashAndPassword(hash, []byte(password))
	if lookupErr != nil || validationErr != nil || u.Disabled || passwordErr != nil {
		return models.User{}, ErrInvalidCredentials
	}
	return u, nil
}

// SignIn checks the credential and inserts its session while holding the user
// row lock, so a concurrent reset cannot leave a session from an old password.
func (s Credentials) SignIn(ctx context.Context, id, password string) (string, string, time.Time, bool, error) {
	var userID, token string
	var expires time.Time
	var required bool
	err := s.store.InTx(ctx, func(tx repository.Tx) error {
		u, err := authenticateRecord(ctx, tx.Users().GetForUpdate, id, password)
		if err != nil {
			return err
		}
		userID, required = u.UserID, u.PasswordChangeRequired
		token, expires, err = NewSessions(s.store).createWithRepo(ctx, tx.Sessions(), userID)
		return err
	})
	if err != nil {
		return "", "", time.Time{}, false, err
	}
	return userID, token, expires, required, nil
}
func (s Credentials) Create(ctx context.Context, id, password string) error {
	id, err := canonicalUserID(id)
	if err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return s.store.Users().Create(ctx, models.User{UserID: id, PasswordHash: hash})
}
func (s Credentials) ChangePassword(ctx context.Context, id, oldPassword, newPassword string) error {
	id, err := canonicalUserID(id)
	if err != nil {
		return ErrInvalidCredentials
	}
	// Retain authentication before new-password validation for the HTTP error order.
	if _, err := s.Authenticate(ctx, id, oldPassword); err != nil {
		return err
	}
	if subtle.ConstantTimeCompare([]byte(oldPassword), []byte(newPassword)) == 1 {
		return ErrPasswordUnchanged
	}
	hash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	return s.store.InTx(ctx, func(tx repository.Tx) error {
		u, err := tx.Users().GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if u.Disabled || bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(oldPassword)) != nil {
			return ErrInvalidCredentials
		}
		required := false
		return tx.Users().Update(ctx, id, repository.UserUpdate{PasswordHash: &hash, PasswordChangeRequired: &required})
	})
}
func (s Credentials) ResetPassword(ctx context.Context, id, newPassword string) error {
	id, err := canonicalUserID(id)
	if err != nil {
		return err
	}
	hash, err := hashPassword(newPassword)
	if err != nil {
		return err
	}
	required := false
	return s.store.Users().Update(ctx, id, repository.UserUpdate{PasswordHash: &hash, PasswordChangeRequired: &required})
}
func (s Credentials) SetDisabled(ctx context.Context, id string, disabled bool) error {
	return NewUsers(s.store).SetDisabled(ctx, id, disabled)
}
