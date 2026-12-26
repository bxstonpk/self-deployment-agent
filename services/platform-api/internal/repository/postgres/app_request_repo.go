package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"platform-api/internal/domain"
)

// AppRequestRepo keeps requests between co-workers (migration 0038).
type AppRequestRepo struct {
	pool *pgxpool.Pool
}

func NewAppRequestRepo(pool *pgxpool.Pool) *AppRequestRepo {
	return &AppRequestRepo{pool: pool}
}

const requestSelect = `
	SELECT r.id::text, r.application_id::text, a.name, r.status, r.title, r.detail, r.page,
	       r.raised_by::text, rb.email, r.raised_at,
	       COALESCE(r.assignee_id::text, ''), COALESCE(asg.email, ''),
	       COALESCE(sb.email, ''), r.started_at,
	       COALESCE(vb.email, ''), r.resolved_at, r.resolution_note, r.updated_at
	FROM app_requests r
	JOIN applications a ON a.id = r.application_id
	JOIN users rb ON rb.id = r.raised_by
	LEFT JOIN users asg ON asg.id = r.assignee_id
	LEFT JOIN users sb ON sb.id = r.started_by
	LEFT JOIN users vb ON vb.id = r.resolved_by`

func scanRequest(row pgx.Row) (domain.AppRequest, error) {
	var r domain.AppRequest
	var status string
	err := row.Scan(&r.ID, &r.ApplicationID, &r.ApplicationName, &status, &r.Title, &r.Detail, &r.Page,
		&r.RaisedBy, &r.RaisedByEmail, &r.RaisedAt,
		&r.AssigneeID, &r.AssigneeEmail,
		&r.StartedByEmail, &r.StartedAt,
		&r.ResolvedByEmail, &r.ResolvedAt, &r.ResolutionNote, &r.UpdatedAt)
	r.Status = domain.RequestStatus(status)
	return r, err
}

func (r *AppRequestRepo) query(ctx context.Context, sql string, args ...any) ([]domain.AppRequest, error) {
	rows, err := r.pool.Query(ctx, sql, args...)
	if err != nil {
		return nil, fmt.Errorf("list requests: %w", err)
	}
	defer rows.Close()
	out := []domain.AppRequest{}
	for rows.Next() {
		req, err := scanRequest(rows)
		if err != nil {
			return nil, fmt.Errorf("scan request: %w", err)
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

func (r *AppRequestRepo) Create(ctx context.Context, applicationID, raisedBy, assigneeID string, n domain.NewAppRequest) (domain.AppRequest, error) {
	var assignee any
	if assigneeID != "" {
		assignee = assigneeID
	}
	var id string
	if err := r.pool.QueryRow(ctx, `
		INSERT INTO app_requests (application_id, title, detail, page, raised_by, assignee_id)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id::text`,
		applicationID, n.Title, n.Detail, n.Page, raisedBy, assignee,
	).Scan(&id); err != nil {
		return domain.AppRequest{}, fmt.Errorf("raise request: %w", err)
	}
	return r.Get(ctx, id)
}

func (r *AppRequestRepo) Get(ctx context.Context, id string) (domain.AppRequest, error) {
	req, err := scanRequest(r.pool.QueryRow(ctx, requestSelect+` WHERE r.id::text = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.AppRequest{}, domain.ErrNotFound
	}
	if err != nil {
		return domain.AppRequest{}, fmt.Errorf("get request: %w", err)
	}
	return req, nil
}

func (r *AppRequestRepo) ListForApplication(ctx context.Context, applicationID string, activeOnly bool) ([]domain.AppRequest, error) {
	return r.query(ctx, requestSelect+`
		WHERE r.application_id = $1 AND (NOT $2 OR r.status IN ('open', 'in_progress'))
		ORDER BY r.raised_at DESC LIMIT 500`, applicationID, activeOnly)
}

func (r *AppRequestRepo) ListWaitingFor(ctx context.Context, userID string) ([]domain.AppRequest, error) {
	return r.query(ctx, requestSelect+`
		WHERE r.status IN ('open', 'in_progress')
		  AND a.lifecycle_status <> 'deleted'
		  AND (r.assignee_id = $1 OR (r.assignee_id IS NULL AND r.raised_by <> $1))
		  AND EXISTS (SELECT 1 FROM application_owners o
		              WHERE o.application_id = r.application_id AND o.user_id = $1 AND o.status = 'active')
		ORDER BY r.raised_at`, userID)
}

// Transition moves the request only if it is in one of `from`, in one
// statement, so two people acting at once can't both succeed.
func (r *AppRequestRepo) Transition(ctx context.Context, id string, from []domain.RequestStatus, to domain.RequestStatus, actorID, note string) (domain.AppRequest, error) {
	froms := make([]string, len(from))
	for i, f := range from {
		froms[i] = string(f)
	}
	args := []any{id, string(to), froms}
	var set string
	switch to {
	case domain.RequestInProgress:
		// Whoever takes a request meant for anyone becomes its assignee.
		set, args = `started_by = $4, started_at = now(), assignee_id = COALESCE(assignee_id, $4)`, append(args, actorID)
	case domain.RequestDone, domain.RequestDismissed:
		set, args = `resolved_by = $4, resolved_at = now(), resolution_note = $5`, append(args, actorID, note)
	case domain.RequestOpen:
		// Reopened: who did what before stays in the audit log.
		set = `started_by = NULL, started_at = NULL, resolved_by = NULL, resolved_at = NULL, resolution_note = ''`
	default:
		return domain.AppRequest{}, domain.ErrRequestTransition
	}
	tag, err := r.pool.Exec(ctx, `
		UPDATE app_requests SET status = $2, updated_at = now(), `+set+`
		WHERE id::text = $1 AND status = ANY($3)`, args...)
	if err != nil {
		return domain.AppRequest{}, fmt.Errorf("update request: %w", err)
	}
	if tag.RowsAffected() == 0 {
		if _, err := r.Get(ctx, id); err != nil {
			return domain.AppRequest{}, err
		}
		return domain.AppRequest{}, domain.ErrRequestTransition
	}
	return r.Get(ctx, id)
}
