package auth

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/qmessentials/qmessentials/apigw/internal/models"
	"github.com/qmessentials/qmessentials/apigw/internal/repository"
	"golang.org/x/crypto/bcrypt"
)

const (
	AdministratorRole  = "Administrator"
	QualityManagerRole = "Quality Manager"
	TechnicianRole     = "Technician"
)

var (
	ErrInvalidRoles      = errors.New("roles must be Administrator, Quality Manager, or Technician")
	ErrLastAdministrator = errors.New("cannot remove or disable the last Administrator")
)

type Users struct{ store repository.Store }

func NewUsers(store repository.Store) Users { return Users{store: store} }
func (s Users) List(ctx context.Context) ([]models.User, error) {
	users, err := s.store.Users().Query(ctx, repository.UserQuery{})
	if err != nil {
		return nil, err
	}
	// The existing user-list response does not expose credential state.
	for i := range users {
		users[i].PasswordChangeRequired = false
	}
	return users, nil
}
func (s Users) Get(ctx context.Context, id string) (models.User, error) {
	return s.store.Users().Get(ctx, id)
}

func validateRoles(roles []string) error {
	if roles == nil {
		return ErrInvalidRoles
	}
	seen := map[string]bool{}
	for _, role := range roles {
		switch role {
		case AdministratorRole, QualityManagerRole, TechnicianRole:
		default:
			return ErrInvalidRoles
		}
		if seen[role] {
			return ErrInvalidRoles
		}
		seen[role] = true
	}
	return nil
}
func (s Users) Create(ctx context.Context, id, password string, roles []string) error {
	id, err := canonicalUserID(id)
	if err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	if err := validateRoles(roles); err != nil {
		return err
	}
	return s.store.InTx(ctx, func(tx repository.Tx) error {
		if slices.Contains(roles, AdministratorRole) {
			if err := tx.Lock(ctx, repository.UserManagementLock); err != nil {
				return err
			}
		}
		return tx.Users().Create(ctx, models.User{UserID: id, PasswordHash: hash, PasswordChangeRequired: true, Roles: roles})
	})
}
func (s Users) SetRoles(ctx context.Context, id string, roles []string) error {
	id, err := canonicalUserID(id)
	if err != nil {
		return err
	}
	if err := validateRoles(roles); err != nil {
		return err
	}
	return s.store.InTx(ctx, func(tx repository.Tx) error {
		if err := tx.Lock(ctx, repository.UserManagementLock); err != nil {
			return err
		}
		u, err := tx.Users().Get(ctx, id)
		if err != nil {
			return err
		}
		if !u.Disabled && slices.Contains(u.Roles, AdministratorRole) && !slices.Contains(roles, AdministratorRole) {
			if err := requireAnotherAdministrator(ctx, tx.Users(), id); err != nil {
				return err
			}
		}
		return tx.Users().Update(ctx, id, repository.UserUpdate{Roles: &roles})
	})
}
func (s Users) SetDisabled(ctx context.Context, id string, disabled bool) error {
	id, err := canonicalUserID(id)
	if err != nil {
		return err
	}
	return s.store.InTx(ctx, func(tx repository.Tx) error {
		if err := tx.Lock(ctx, repository.UserManagementLock); err != nil {
			return err
		}
		u, err := tx.Users().Get(ctx, id)
		if err != nil {
			return err
		}
		if disabled && slices.Contains(u.Roles, AdministratorRole) {
			if err := requireAnotherAdministrator(ctx, tx.Users(), id); err != nil {
				return err
			}
		}
		return tx.Users().Update(ctx, id, repository.UserUpdate{Disabled: &disabled})
	})
}
func requireAnotherAdministrator(ctx context.Context, repo repository.UserRepository, excluded string) error {
	admins, err := repo.Query(ctx, repository.UserQuery{Role: AdministratorRole})
	if err != nil {
		return err
	}
	for _, u := range admins {
		if u.UserID != excluded && !u.Disabled {
			return nil
		}
	}
	return ErrLastAdministrator
}
func (s Users) ResetPassword(ctx context.Context, id, password string) error {
	id, err := canonicalUserID(id)
	if err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return s.store.InTx(ctx, func(tx repository.Tx) error {
		u, err := tx.Users().GetForUpdate(ctx, id)
		if err != nil {
			return err
		}
		if bcrypt.CompareHashAndPassword([]byte(u.PasswordHash), []byte(password)) == nil {
			return ErrPasswordUnchanged
		}
		required := true
		if err := tx.Users().Update(ctx, id, repository.UserUpdate{PasswordHash: &hash, PasswordChangeRequired: &required}); err != nil {
			return err
		}
		now := time.Now().UTC()
		_, err = tx.Sessions().Update(ctx, repository.SessionCriteria{UserID: id, Unrevoked: true}, repository.SessionUpdate{RevokedAt: &now})
		return err
	})
}
func (s Users) Bootstrap(ctx context.Context, id, password string) error {
	id, err := canonicalUserID(id)
	if err != nil {
		return err
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return s.store.InTx(ctx, func(tx repository.Tx) error {
		if err := tx.Lock(ctx, repository.UserManagementLock); err != nil {
			return err
		}
		admins, err := tx.Users().Query(ctx, repository.UserQuery{Role: AdministratorRole})
		if err != nil {
			return err
		}
		if len(admins) != 0 {
			return nil
		}
		return tx.Users().Create(ctx, models.User{UserID: id, PasswordHash: hash, Roles: []string{AdministratorRole}})
	})
}
func (s Users) IsAdministrator(ctx context.Context, id string) (bool, error) {
	u, err := s.store.Users().Get(ctx, id)
	if err != nil {
		return false, err
	}
	return !u.Disabled && !u.PasswordChangeRequired && slices.Contains(u.Roles, AdministratorRole), nil
}
