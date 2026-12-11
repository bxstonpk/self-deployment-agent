package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"platform-api/internal/domain"
)

// AppendRequestEvents stores the proxy's requests with COPY: one round
// trip for a sweep's worth, however many there are.
func (r *MetricRepo) AppendRequestEvents(ctx context.Context, events []domain.RequestEvent) error {
	if len(events) == 0 {
		return nil
	}
	rows := make([][]any, len(events))
	for i, e := range events {
		rows[i] = []any{e.At, e.ApplicationID, e.Service, string(e.Environment), e.VisitorID, e.NewVisitor,
			e.ClientIP, e.Method, e.Route, string(e.Kind), e.Status,
			float64(e.Latency.Microseconds()) / 1000, e.ResponseBytes}
	}
	_, err := r.pool.CopyFrom(ctx, pgx.Identifier{"request_events"},
		[]string{"at", "application_id", "service", "environment", "visitor_id", "new_visitor",
			"client_ip", "method", "route", "kind", "status", "latency_ms", "response_bytes"},
		pgx.CopyFromRows(rows))
	if err != nil {
		return fmt.Errorf("store requests: %w", err)
	}
	return nil
}

func (r *MetricRepo) AppendHostSample(ctx context.Context, h domain.HostSample) error {
	if _, err := r.pool.Exec(ctx, `
		INSERT INTO host_samples (sampled_at, cpu_percent, memory_used_bytes, memory_total_bytes, load_1)
		VALUES ($1, $2, $3, $4, $5) ON CONFLICT (sampled_at) DO NOTHING`,
		h.SampledAt, h.CPUPercent, h.MemoryUsed, h.MemoryTotal, h.Load1); err != nil {
		return fmt.Errorf("store host reading: %w", err)
	}
	return nil
}

// rollUpLookBack is how far behind the last rolled-up minute (or hour) a
// roll-up starts again. Each period is recomputed whole from its source
// and replaces what was there, so going over one twice is harmless; this
// picks up readings that landed after their period was first rolled up.
const rollUpLookBack = "5 minutes"

// RollUpMinutes folds raw container and host readings before `before`
// into per-minute rows. The first run folds everything there is.
func (r *MetricRepo) RollUpMinutes(ctx context.Context, before time.Time) (int64, error) {
	var total int64
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO resource_minutes (application_id, service, minute, samples, cpu_avg, cpu_max,
		                              memory_avg, memory_max, memory_limit_max)
		SELECT application_id, service, date_trunc('minute', sampled_at), count(*),
		       avg(cpu_percent), max(cpu_percent), avg(memory_bytes)::bigint, max(memory_bytes), max(memory_limit_bytes)
		FROM resource_samples
		WHERE sampled_at >= COALESCE((SELECT max(minute) FROM resource_minutes), '-infinity'::timestamptz) - interval '`+rollUpLookBack+`'
		  AND sampled_at < $1
		GROUP BY 1, 2, 3
		ON CONFLICT (application_id, service, minute) DO UPDATE SET
			samples = EXCLUDED.samples, cpu_avg = EXCLUDED.cpu_avg, cpu_max = EXCLUDED.cpu_max,
			memory_avg = EXCLUDED.memory_avg, memory_max = EXCLUDED.memory_max,
			memory_limit_max = EXCLUDED.memory_limit_max`, before)
	if err != nil {
		return 0, fmt.Errorf("roll up container readings by minute: %w", err)
	}
	total += tag.RowsAffected()
	tag, err = r.pool.Exec(ctx, `
		INSERT INTO host_minutes (minute, samples, cpu_avg, cpu_max, memory_used_avg, memory_used_max,
		                          memory_total_bytes, load_1_max)
		SELECT date_trunc('minute', sampled_at), count(*), avg(cpu_percent), max(cpu_percent),
		       avg(memory_used_bytes)::bigint, max(memory_used_bytes), max(memory_total_bytes), max(load_1)
		FROM host_samples
		WHERE sampled_at >= COALESCE((SELECT max(minute) FROM host_minutes), '-infinity'::timestamptz) - interval '`+rollUpLookBack+`'
		  AND sampled_at < $1
		GROUP BY 1
		ON CONFLICT (minute) DO UPDATE SET
			samples = EXCLUDED.samples, cpu_avg = EXCLUDED.cpu_avg, cpu_max = EXCLUDED.cpu_max,
			memory_used_avg = EXCLUDED.memory_used_avg, memory_used_max = EXCLUDED.memory_used_max,
			memory_total_bytes = EXCLUDED.memory_total_bytes, load_1_max = EXCLUDED.load_1_max`, before)
	if err != nil {
		return total, fmt.Errorf("roll up host readings by minute: %w", err)
	}
	return total + tag.RowsAffected(), nil
}

// RollUpHours folds minute rows before `before` into per-hour rows,
// averages weighted by how many readings each minute had.
func (r *MetricRepo) RollUpHours(ctx context.Context, before time.Time) (int64, error) {
	var total int64
	tag, err := r.pool.Exec(ctx, `
		INSERT INTO resource_hours (application_id, service, hour, samples, cpu_avg, cpu_max,
		                            memory_avg, memory_max, memory_limit_max)
		SELECT application_id, service, date_trunc('hour', minute), sum(samples),
		       sum(cpu_avg * samples) / sum(samples), max(cpu_max),
		       (sum(memory_avg::double precision * samples) / sum(samples))::bigint, max(memory_max), max(memory_limit_max)
		FROM resource_minutes
		WHERE minute >= COALESCE((SELECT max(hour) FROM resource_hours), '-infinity'::timestamptz)
		  AND minute < $1
		GROUP BY 1, 2, 3
		ON CONFLICT (application_id, service, hour) DO UPDATE SET
			samples = EXCLUDED.samples, cpu_avg = EXCLUDED.cpu_avg, cpu_max = EXCLUDED.cpu_max,
			memory_avg = EXCLUDED.memory_avg, memory_max = EXCLUDED.memory_max,
			memory_limit_max = EXCLUDED.memory_limit_max`, before)
	if err != nil {
		return 0, fmt.Errorf("roll up container readings by hour: %w", err)
	}
	total += tag.RowsAffected()
	tag, err = r.pool.Exec(ctx, `
		INSERT INTO host_hours (hour, samples, cpu_avg, cpu_max, memory_used_avg, memory_used_max,
		                        memory_total_bytes, load_1_max)
		SELECT date_trunc('hour', minute), sum(samples), sum(cpu_avg * samples) / sum(samples), max(cpu_max),
		       (sum(memory_used_avg::double precision * samples) / sum(samples))::bigint, max(memory_used_max),
		       max(memory_total_bytes), max(load_1_max)
		FROM host_minutes
		WHERE minute >= COALESCE((SELECT max(hour) FROM host_hours), '-infinity'::timestamptz)
		  AND minute < $1
		GROUP BY 1
		ON CONFLICT (hour) DO UPDATE SET
			samples = EXCLUDED.samples, cpu_avg = EXCLUDED.cpu_avg, cpu_max = EXCLUDED.cpu_max,
			memory_used_avg = EXCLUDED.memory_used_avg, memory_used_max = EXCLUDED.memory_used_max,
			memory_total_bytes = EXCLUDED.memory_total_bytes, load_1_max = EXCLUDED.load_1_max`, before)
	if err != nil {
		return total, fmt.Errorf("roll up host readings by hour: %w", err)
	}
	return total + tag.RowsAffected(), nil
}

// deleteBatch is how many rows one DELETE removes, so a purge never holds
// a long lock on a large table (the same as the log purge).
const deleteBatch = 10000

func (r *MetricRepo) deleteInBatches(ctx context.Context, what, query string, cutoff time.Time) (int64, error) {
	var total int64
	for {
		tag, err := r.pool.Exec(ctx, query, cutoff, deleteBatch)
		if err != nil {
			return total, fmt.Errorf("purge %s: %w", what, err)
		}
		total += tag.RowsAffected()
		if tag.RowsAffected() < deleteBatch {
			return total, nil
		}
	}
}

// DeleteRawReadingsOlderThan purges raw container and host readings.
func (r *MetricRepo) DeleteRawReadingsOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	n, err := r.deleteInBatches(ctx, "container readings", `
		DELETE FROM resource_samples
		WHERE id IN (SELECT id FROM resource_samples WHERE sampled_at < $1 LIMIT $2)`, cutoff)
	if err != nil {
		return n, err
	}
	m, err := r.deleteInBatches(ctx, "host readings", `
		DELETE FROM host_samples
		WHERE sampled_at IN (SELECT sampled_at FROM host_samples WHERE sampled_at < $1 LIMIT $2)`, cutoff)
	return n + m, err
}

// DeleteMinutesOlderThan purges per-minute roll-ups (hours stay).
func (r *MetricRepo) DeleteMinutesOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	n, err := r.deleteInBatches(ctx, "per-minute container readings", `
		DELETE FROM resource_minutes
		WHERE (application_id, service, minute) IN (
			SELECT application_id, service, minute FROM resource_minutes WHERE minute < $1 LIMIT $2)`, cutoff)
	if err != nil {
		return n, err
	}
	m, err := r.deleteInBatches(ctx, "per-minute host readings", `
		DELETE FROM host_minutes
		WHERE minute IN (SELECT minute FROM host_minutes WHERE minute < $1 LIMIT $2)`, cutoff)
	return n + m, err
}

func (r *MetricRepo) DeleteRequestEventsOlderThan(ctx context.Context, cutoff time.Time) (int64, error) {
	return r.deleteInBatches(ctx, "requests", `
		DELETE FROM request_events
		WHERE id IN (SELECT id FROM request_events WHERE at < $1 LIMIT $2)`, cutoff)
}
