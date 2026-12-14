package postgres

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"platform-api/internal/domain"
)

// ScheduleRepo keeps each deployment's schedules and every run (DEC-036).
type ScheduleRepo struct {
	pool *pgxpool.Pool
}

func NewScheduleRepo(pool *pgxpool.Pool) *ScheduleRepo { return &ScheduleRepo{pool: pool} }

func (r *ScheduleRepo) SaveForDeployment(ctx context.Context, deploymentID, applicationID string, schedules []domain.Schedule) error {
	if schedules == nil {
		schedules = []domain.Schedule{}
	}
	raw, err := json.Marshal(schedules)
	if err != nil {
		return err
	}
	_, err = r.pool.Exec(ctx, `
		INSERT INTO deployment_schedules (deployment_id, application_id, schedules) VALUES ($1, $2, $3)
		ON CONFLICT (deployment_id) DO UPDATE SET schedules = EXCLUDED.schedules, recorded_at = now()`,
		deploymentID, applicationID, raw)
	if err != nil {
		return fmt.Errorf("record the deployment's schedules: %w", err)
	}
	return nil
}

func (r *ScheduleRepo) ForDeployment(ctx context.Context, deploymentID string) ([]domain.Schedule, error) {
	var raw []byte
	err := r.pool.QueryRow(ctx, `SELECT schedules FROM deployment_schedules WHERE deployment_id = $1`, deploymentID).Scan(&raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return []domain.Schedule{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the deployment's schedules: %w", err)
	}
	var out []domain.Schedule
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Live is every running deployment that has schedules.
func (r *ScheduleRepo) Live(ctx context.Context) ([]domain.LiveSchedules, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT d.application_id::text, a.name, d.id::text, d.environment, s.schedules, s.recorded_at
		FROM deployments d
		JOIN deployment_schedules s ON s.deployment_id = d.id
		JOIN applications a ON a.id = d.application_id
		WHERE d.status = 'running' AND jsonb_array_length(s.schedules) > 0`)
	if err != nil {
		return nil, fmt.Errorf("list running schedules: %w", err)
	}
	defer rows.Close()
	out := []domain.LiveSchedules{}
	for rows.Next() {
		var l domain.LiveSchedules
		var raw []byte
		if err := rows.Scan(&l.ApplicationID, &l.ApplicationName, &l.DeploymentID, &l.Environment, &raw, &l.Since); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(raw, &l.Schedules); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

const scheduleRunColumns = `r.id::text, r.application_id::text, coalesce(r.deployment_id::text, ''), r.environment,
	r.schedule_name, r.trigger, coalesce(r.requested_by::text, ''), coalesce(u.email, ''), r.scheduled_for, r.status,
	r.started_at, r.finished_at, r.http_status, r.error, r.response_excerpt`

func scanScheduleRun(row rowScanner) (domain.ScheduleRun, error) {
	var run domain.ScheduleRun
	var trigger, status string
	err := row.Scan(&run.ID, &run.ApplicationID, &run.DeploymentID, &run.Environment, &run.ScheduleName, &trigger,
		&run.RequestedBy, &run.RequestedByEmail, &run.ScheduledFor, &status, &run.StartedAt, &run.FinishedAt,
		&run.HTTPStatus, &run.Error, &run.ResponseExcerpt)
	run.Trigger, run.Status = domain.ScheduleTrigger(trigger), domain.ScheduleRunStatus(status)
	return run, err
}

func (r *ScheduleRepo) get(ctx context.Context, id string) (domain.ScheduleRun, error) {
	run, err := scanScheduleRun(r.pool.QueryRow(ctx, `SELECT `+scheduleRunColumns+`
		FROM schedule_runs r LEFT JOIN users u ON u.id = r.requested_by WHERE r.id = $1`, id))
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ScheduleRun{}, domain.ErrNotFound
	}
	return run, err
}

// StartRun records a run. A run on the clock that is already recorded
// answers domain.ErrScheduleRunRecorded; a schedule already running answers
// domain.ErrScheduleRunning. A skipped run is recorded finished.
func (r *ScheduleRepo) StartRun(ctx context.Context, run domain.ScheduleRun) (domain.ScheduleRun, error) {
	var requestedBy, deploymentID any
	if run.RequestedBy != "" {
		requestedBy = run.RequestedBy
	}
	if run.DeploymentID != "" {
		deploymentID = run.DeploymentID
	}
	status := run.Status
	if status == "" {
		status = domain.ScheduleRunRunning
	}
	var id string
	err := r.pool.QueryRow(ctx, `
		INSERT INTO schedule_runs (application_id, deployment_id, environment, schedule_name, trigger, requested_by,
			scheduled_for, status, finished_at, error)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, CASE WHEN $8 = 'running' THEN NULL ELSE now() END, $9)
		RETURNING id::text`,
		run.ApplicationID, deploymentID, run.Environment, run.ScheduleName, string(run.Trigger), requestedBy,
		run.ScheduledFor, string(status), run.Error).Scan(&id)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		switch pgErr.ConstraintName {
		case "schedule_runs_one_running":
			return domain.ScheduleRun{}, domain.ErrScheduleRunning
		case "schedule_runs_once":
			return domain.ScheduleRun{}, domain.ErrScheduleRunRecorded
		}
	}
	if err != nil {
		return domain.ScheduleRun{}, fmt.Errorf("record schedule run: %w", err)
	}
	return r.get(ctx, id)
}

func (r *ScheduleRepo) FinishRun(ctx context.Context, id string, status domain.ScheduleRunStatus, httpStatus *int, errText, excerpt string) (domain.ScheduleRun, error) {
	_, err := r.pool.Exec(ctx, `
		UPDATE schedule_runs SET status = $2, finished_at = now(), http_status = $3, error = left($4, 2000),
			response_excerpt = left($5, 2000)
		WHERE id = $1 AND status = 'running'`, id, string(status), httpStatus, errText, excerpt)
	if err != nil {
		return domain.ScheduleRun{}, fmt.Errorf("finish schedule run: %w", err)
	}
	return r.get(ctx, id)
}

func (r *ScheduleRepo) ListRuns(ctx context.Context, applicationID string, limit int) ([]domain.ScheduleRun, error) {
	rows, err := r.pool.Query(ctx, `SELECT `+scheduleRunColumns+`
		FROM schedule_runs r LEFT JOIN users u ON u.id = r.requested_by
		WHERE r.application_id = $1 ORDER BY r.started_at DESC LIMIT $2`, applicationID, limit)
	if err != nil {
		return nil, fmt.Errorf("list schedule runs: %w", err)
	}
	defer rows.Close()
	out := []domain.ScheduleRun{}
	for rows.Next() {
		run, err := scanScheduleRun(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, run)
	}
	return out, rows.Err()
}

// FailInterrupted closes the runs a platform-api restart cut off.
func (r *ScheduleRepo) FailInterrupted(ctx context.Context) (int64, error) {
	tag, err := r.pool.Exec(ctx, `
		UPDATE schedule_runs SET status = 'failed', finished_at = now(),
			error = 'platform-api restarted during the run; the application may still have finished its work'
		WHERE status = 'running'`)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}
