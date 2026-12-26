package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"platform-api/internal/domain"
)

// AccessRepo stores administrators and approver keys set in the Portal
// (DEC-038).
type AccessRepo struct {
	pool *pgxpool.Pool
}

func NewAccessRepo(pool *pgxpool.Pool) *AccessRepo { return &AccessRepo{pool: pool} }

func (r *AccessRepo) Admins(ctx context.Context) ([]domain.StoredAdmin, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT u.id::text, u.email, u.full_name, g.email, a.granted_at
		FROM platform_admins a
		JOIN users u ON u.id = a.user_id
		JOIN users g ON g.id = a.granted_by
		ORDER BY lower(u.email)`)
	if err != nil {
		return nil, fmt.Errorf("list admins: %w", err)
	}
	defer rows.Close()
	out := []domain.StoredAdmin{}
	for rows.Next() {
		var a domain.StoredAdmin
		if err := rows.Scan(&a.UserID, &a.Email, &a.FullName, &a.GrantedBy, &a.GrantedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GrantAdmin returns false if the account already was one.
func (r *AccessRepo) GrantAdmin(ctx context.Context, userID, grantedBy string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO platform_admins (user_id, granted_by) VALUES ($1, $2)
		ON CONFLICT (user_id) DO NOTHING`, userID, grantedBy)
	if err != nil {
		return false, fmt.Errorf("grant admin: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// RevokeAdmin returns false if the account wasn't one.
func (r *AccessRepo) RevokeAdmin(ctx context.Context, userID string) (bool, error) {
	tag, err := r.pool.Exec(ctx, `DELETE FROM platform_admins WHERE user_id = $1`, userID)
	if err != nil {
		return false, fmt.Errorf("revoke admin: %w", err)
	}
	return tag.RowsAffected() == 1, nil
}

// ApproverKeys are the active keys added in the Portal.
func (r *AccessRepo) ApproverKeys(ctx context.Context) ([]domain.StoredApproverKey, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT k.id::text, u.id::text, u.email, u.full_name, k.public_key, k.label, a.email, k.added_at
		FROM approver_keys k
		JOIN users u ON u.id = k.user_id
		JOIN users a ON a.id = k.added_by
		WHERE k.revoked_at IS NULL
		ORDER BY lower(u.email), k.added_at`)
	if err != nil {
		return nil, fmt.Errorf("list approver keys: %w", err)
	}
	defer rows.Close()
	out := []domain.StoredApproverKey{}
	for rows.Next() {
		var k domain.StoredApproverKey
		var pub []byte
		if err := rows.Scan(&k.ID, &k.UserID, &k.Email, &k.FullName, &pub, &k.Label, &k.AddedBy, &k.AddedAt); err != nil {
			return nil, err
		}
		k.PublicKey = pub
		out = append(out, k)
	}
	return out, rows.Err()
}

func (r *AccessRepo) AddApproverKey(ctx context.Context, userID string, pub []byte, fingerprint, label, addedBy string) (string, error) {
	var id string
	err := r.pool.QueryRow(ctx, `
		INSERT INTO approver_keys (user_id, public_key, fingerprint, label, added_by)
		VALUES ($1, $2, $3, $4, $5) RETURNING id::text`,
		userID, pub, fingerprint, label, addedBy).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return "", domain.ErrApproverKeyExists
	}
	if err != nil {
		return "", fmt.Errorf("add approver key: %w", err)
	}
	return id, nil
}

// RevokeApproverKey marks an active key removed and returns it.
func (r *AccessRepo) RevokeApproverKey(ctx context.Context, id, revokedBy string) (domain.StoredApproverKey, error) {
	var k domain.StoredApproverKey
	var pub []byte
	err := r.pool.QueryRow(ctx, `
		UPDATE approver_keys k SET revoked_at = now(), revoked_by = $2
		FROM users u
		WHERE k.id::text = $1 AND k.revoked_at IS NULL AND u.id = k.user_id
		RETURNING k.id::text, u.id::text, u.email, k.public_key, k.label`, id, revokedBy).
		Scan(&k.ID, &k.UserID, &k.Email, &pub, &k.Label)
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StoredApproverKey{}, domain.ErrApproverKeyUnknown
	}
	if err != nil {
		return domain.StoredApproverKey{}, fmt.Errorf("revoke approver key: %w", err)
	}
	k.PublicKey = pub
	return k, nil
}
