package repository

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/qmessentials/qmessentials/apigw/internal/models"
)

type UserQuery struct{ Role string }

type UserUpdate struct {
	PasswordHash           *string
	PasswordChangeRequired *bool
	Disabled               *bool
	Roles                  *[]string
}

type UserRepository interface {
	Create(context.Context, models.User) error
	Get(context.Context, string) (models.User, error)
	GetForUpdate(context.Context, string) (models.User, error)
	Query(context.Context, UserQuery) ([]models.User, error)
	Update(context.Context, string, UserUpdate) error
}

type SQLUserRepository struct{ db sqlExecutor }

const listUsersSQL = `select u.user_id, u.password_hash, u.disabled, u.password_change_required, ur.role
    from users u left join user_roles ur on ur.user_id = u.user_id
    order by u.user_id, ur.role`

const usersByRoleSQL = `select u.user_id, u.password_hash, u.disabled, u.password_change_required, ur.role
    from users u left join user_roles ur on ur.user_id = u.user_id
    where exists (select 1 from user_roles r where r.user_id = u.user_id and r.role = $1)
    order by u.user_id, ur.role`

const getUserSQL = `select u.user_id, u.password_hash, u.disabled, u.password_change_required, ur.role
    from users u left join user_roles ur on ur.user_id = u.user_id
    where u.user_id = $1 order by ur.role`

const getUserForUpdateSQL = `select u.user_id, u.password_hash, u.disabled, u.password_change_required, ur.role
    from users u left join user_roles ur on ur.user_id = u.user_id
    where u.user_id = $1 order by ur.role for update of u`

func (r SQLUserRepository) Query(ctx context.Context, criteria UserQuery) ([]models.User, error) {
	var rows *sql.Rows
	var err error
	if criteria.Role == "" {
		rows, err = r.db.QueryContext(ctx, listUsersSQL)
	} else {
		rows, err = r.db.QueryContext(ctx, usersByRoleSQL, criteria.Role)
	}
	if err != nil {
		return nil, err
	}
	return scanUsers(rows)
}

func (r SQLUserRepository) Get(ctx context.Context, id string) (models.User, error) {
	return r.get(ctx, id, getUserSQL)
}

// GetForUpdate locks the user row until the surrounding transaction ends.
func (r SQLUserRepository) GetForUpdate(ctx context.Context, id string) (models.User, error) {
	return r.get(ctx, id, getUserForUpdateSQL)
}

func (r SQLUserRepository) get(ctx context.Context, id, query string) (models.User, error) {
	rows, err := r.db.QueryContext(ctx, query, id)
	if err != nil {
		return models.User{}, err
	}
	users, err := scanUsers(rows)
	if err != nil {
		return models.User{}, err
	}
	if len(users) == 0 {
		return models.User{}, ErrUserNotFound
	}
	return users[0], nil
}

func scanUsers(rows *sql.Rows) ([]models.User, error) {
	defer rows.Close()
	users := []models.User{}
	for rows.Next() {
		var u models.User
		var role sql.NullString
		if err := rows.Scan(&u.UserID, &u.PasswordHash, &u.Disabled, &u.PasswordChangeRequired, &role); err != nil {
			return nil, err
		}
		if len(users) == 0 || users[len(users)-1].UserID != u.UserID {
			u.Roles = []string{}
			users = append(users, u)
		}
		if role.Valid {
			users[len(users)-1].Roles = append(users[len(users)-1].Roles, role.String)
		}
	}
	return users, rows.Err()
}

func (r SQLUserRepository) Create(ctx context.Context, u models.User) error {
	// Callers that supply roles must use a transaction, so both inserts commit together.
	_, err := r.db.ExecContext(ctx, `insert into users (user_id, password_hash, password_change_required, disabled) values ($1, $2, $3, $4)`, u.UserID, u.PasswordHash, u.PasswordChangeRequired, u.Disabled)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrUserExists
	}
	if err != nil {
		return err
	}
	for _, role := range u.Roles {
		if _, err := r.db.ExecContext(ctx, `insert into user_roles (user_id, role) values ($1, $2)`, u.UserID, role); err != nil {
			return err
		}
	}
	return nil
}
func (r SQLUserRepository) Update(ctx context.Context, id string, patch UserUpdate) error {
	result, err := r.db.ExecContext(ctx, `update users set
        password_hash = coalesce($2, password_hash),
        password_change_required = coalesce($3, password_change_required),
        disabled = coalesce($4, disabled), updated_at = now()
        where user_id = $1`, id, patch.PasswordHash, patch.PasswordChangeRequired, patch.Disabled)
	if err := affectedUser(result, err); err != nil {
		return err
	}
	if patch.Roles != nil {
		if _, err := r.db.ExecContext(ctx, `delete from user_roles where user_id = $1`, id); err != nil {
			return err
		}
		for _, role := range *patch.Roles {
			if _, err := r.db.ExecContext(ctx, `insert into user_roles (user_id, role) values ($1, $2)`, id, role); err != nil {
				return err
			}
		}
	}
	return nil
}
func affectedUser(result sql.Result, err error) error {
	if err != nil {
		return err
	}
	count, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if count == 0 {
		return ErrUserNotFound
	}
	return nil
}
