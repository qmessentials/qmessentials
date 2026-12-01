package repository

import (
	"context"
	"database/sql"
)

type Store interface {
	Users() UserRepository
	Sessions() SessionRepository
	InTx(context.Context, func(Tx) error) error
}

type Tx interface {
	Users() UserRepository
	Sessions() SessionRepository
	Lock(context.Context, LockScope) error
}

type LockScope int

const UserManagementLock LockScope = iota + 1

type sqlExecutor interface {
	ExecContext(context.Context, string, ...any) (sql.Result, error)
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

// SQLStore supplies repositories sharing one transaction when a workflow needs it.
type SQLStore struct{ db *sql.DB }

func NewSQLStore(db *sql.DB) SQLStore          { return SQLStore{db: db} }
func (s SQLStore) Users() UserRepository       { return SQLUserRepository{db: s.db} }
func (s SQLStore) Sessions() SessionRepository { return SQLSessionRepository{db: s.db} }
func (s SQLStore) InTx(ctx context.Context, fn func(Tx) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	scope := sqlAuthTx{tx: tx}
	if err := fn(scope); err != nil {
		return err
	}
	return tx.Commit()
}

type sqlAuthTx struct{ tx *sql.Tx }

func (s sqlAuthTx) Users() UserRepository       { return SQLUserRepository{db: s.tx} }
func (s sqlAuthTx) Sessions() SessionRepository { return SQLSessionRepository{db: s.tx} }
func (s sqlAuthTx) Lock(ctx context.Context, scope LockScope) error {
	if scope != UserManagementLock {
		return ErrInvalidLockScope
	}
	_, err := s.tx.ExecContext(ctx, `select pg_advisory_xact_lock(325)`)
	return err
}
