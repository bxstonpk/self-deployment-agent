package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"platform-api/internal/domain"
)

// AdminConcernRepo keeps administrators' concerns (migration 0033).
type AdminConcernRepo struct {
	pool *pgxpool.Pool
}

func NewAdminConcernRepo(pool *pgxpool.Pool) *AdminConcernRepo {
	return &AdminConcernRepo{pool: pool}
}

const concernSelect = `
	SELECT c.id::text, c.application_id::text, a.name, c.severity, c.status, c.title, c.detail,
	       c.environment, c.service, c.method, c.route, c.evidence,
	       c.raised_by::text, rb.email, c.raised_at,
	       COALESCE(ab.email, ''), c.acknowledged_at,
	       COALESCE(fb.email, ''), c.fixed_at, c.fix_note,
	       COALESCE(cb.email, ''), c.closed_at, c.close_note, c.updated_at
	FROM admin_concerns c
	JOIN applications a ON a.id = c.application_id
	JOIN users rb ON rb.id = c.raised_by
	LEFT JOIN users ab ON ab.id = c.acknowledged_by
	LEFT JOIN users fb ON fb.id = c.fixed_by
	LEFT JOIN users cb ON cb.id = c.closed_by`

func scanConcern(row pgx.Row) (domain.AdminConcern, error) {
	var c domain.AdminConcern
	var severity, status string
	err := row.Scan(&c.ID, &c.ApplicationID, &c.ApplicationName, &severity, &status, &c.Title, &c.Detail,
		&c.Environment, &c.Service, &c.Method, &c.Route, &c.Evidence,
		&c.RaisedBy, &c.RaisedByEmail, &c.RaisedAt,
		&c.AcknowledgedByEmail, &c.AcknowledgedAt,
		&c.FixedByEmail, &c.FixedAt, &c.FixNote,
		&c.ClosedByEmail, &c.ClosedAt, &c.CloseNote, &c.UpdatedAt)
	c.Severity, c.Status = domain.ConcernSeverity(severity), domain.ConcernStatus(status)
	return c, err
}

func (r *AdminConcernRepo) queryConcerns(ctx context.Context, sql string, args ...any) ([]domain.AdminConcern, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list admin concerns: %w", err)
	}
	defer rows.Close()
	out := []domain.AdminConcern{}
	for rows.Next() {
		c, err := scanConcern(rows)
		if err != nil {
			return nil, fmt.Errorf("scan admin concern: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (r *AdminConcernRepo) Create(ctx context.Context, applicationID, raisedBy string, n domain.NewAdminConcern) (domain.AdminConcern, error) {
	var id string
	if err := r.pool.QueryRow(ctx, `
		INSERT INTO admin_concerns (application_id, severity, title, detail, environment, service, method, route, evidence, raised_by)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10) RETURNING id::text`,
		applicationID, string(n.Severity), n.Title, n.Detail, n.Environment, n.Service, n.Method, n.Route, n.Evidence, raisedBy,
	).Scan(&id); err != nil {
		return domain.AdminConcern{}, fmt.Errorf("raise admin concern: %w", err)
	}
	return r.Get(ctx, id)
}

func (r *AdminConcernRepo) Get(ctx context.Context, id string) (domain.AdminConcern, error) {
	c, err := scanConcern(r.pool.QueryRow(ctx, concernSelect+` WHERE c.id::text = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AdminConcern{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.AdminConcern{}, fmt.Errorf("get admin concern: %w", err)
	}
	return c, nil
}

func (r *AdminConcernRepo) ListForApplication(ctx context.Context, applicationID string, activeOnly bool) ([]domain.AdminConcern, error) {
	return r.queryConcerns(ctx, concernSelect+`
		WHERE c.application_id = $1 AND (NOT $2 OR c.status IN ('open', 'acknowledged'))
		ORDER BY c.raised_at DESC`, applicationID, activeOnly)
}

func (r *AdminConcernRepo) List(ctx context.Context, status domain.ConcernStatus, limit int) ([]domain.AdminConcern, error) {
	return r.queryConcerns(ctx, concernSelect+`
		WHERE $1 = '' OR c.status = $1
		ORDER BY c.updated_at DESC LIMIT $2`, string(status), limit)
}

// Transition moves the concern only if it is in one of `from`, in one
// statement, so two people acting at once can't both succeed.
func (r *AdminConcernRepo) Transition(ctx context.Context, id string, from []domain.ConcernStatus, to domain.ConcernStatus, actorID, note string) (domain.AdminConcern, error) {
	froms := make([]string, len(from))
	for i, f := range from {
		froms[i] = string(f)
	}
	// $1 id, $2 the new status, $3 the statuses it may move from; the
	// rest per transition.
	args := []any{id, string(to), froms}
	var set string
	switch to {
	case domain.ConcernAcknowledged:
		set, args = `acknowledged_by = $4, acknowledged_at = now()`, append(args, actorID)
	case domain.ConcernFixed:
		set, args = `fixed_by = $4, fixed_at = now(), fix_note = $5`, append(args, actorID, note)
	case domain.ConcernClosed:
		set, args = `closed_by = $4, closed_at = now(), close_note = $5`, append(args, actorID, note)
	case domain.ConcernOpen:
		// Reopened: who did what before stays in the audit log; the row
		// starts over, keeping the administrator's note on why.
		set = `acknowledged_by = NULL, acknowledged_at = NULL, fixed_by = NULL, fixed_at = NULL, fix_note = '',
		       closed_by = NULL, closed_at = NULL, close_note = $4`
		args = append(args, note)
	default:
		return domain.AdminConcern{}, domain.ErrConcernTransition
	}
	tag, err := r.pool.Exec(ctx, `
		UPDATE admin_concerns SET status = $2, updated_at = now(), `+set+`
		WHERE id::text = $1 AND status = ANY($3)`, args...)
	if err != nil {
		return domain.AdminConcern{}, fmt.Errorf("update admin concern: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := r.Get(ctx, id); err != nil {
			return domain.AdminConcern{}, err
		}
		return domain.AdminConcern{}, domain.ErrConcernTransition
	}
	return r.Get(ctx, id)
}
