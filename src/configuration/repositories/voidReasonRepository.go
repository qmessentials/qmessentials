package repositories

import (
	"context"
	"database/sql"
)

// VoidReasonRepository reads the reasons a sample may be voided for.
type VoidReasonRepository interface {
	ListActiveVoidReasons(ctx context.Context) ([]string, error)
}

// VoidReasonRepositoryPG is a VoidReasonRepository backed by PostgreSQL.
type VoidReasonRepositoryPG struct{ db *sql.DB }

// NewVoidReasonRepositoryPG returns a repository using db.
func NewVoidReasonRepositoryPG(db *sql.DB) *VoidReasonRepositoryPG {
	return &VoidReasonRepositoryPG{db}
}

// ListActiveVoidReasons implements VoidReasonRepository.
func (r *VoidReasonRepositoryPG) ListActiveVoidReasons(ctx context.Context) ([]string, error) {
	rows, err := r.db.QueryContext(ctx, `select reason from void_reasons where is_active order by reason`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	reasons := make([]string, 0)
	for rows.Next() {
		var reason string
		if err := rows.Scan(&reason); err != nil {
			return nil, err
		}
		reasons = append(reasons, reason)
	}
	return reasons, rows.Err()
}
