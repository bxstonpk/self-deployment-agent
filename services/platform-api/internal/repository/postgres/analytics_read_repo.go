package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"platform-api/internal/domain"
)

// AnalyticsRepo answers the administrators' history view from
// request_events and the readings' roll-ups. How a request counts (hit,
// action, visit, visitor) is decided in scoredEvents, once, for every
// query: see domain/analytics_query.go for the rules.
type AnalyticsRepo struct {
	pool *pgxpool.Pool
}

func NewAnalyticsRepo(pool *pgxpool.Pool) *AnalyticsRepo {
	return &AnalyticsRepo{pool: pool}
}

// scoredEvents is the common head of every traffic query. Parameters:
// $1 from, $2 to, $3 application id or ”, $4 environment or ”, $5 the
// action repeat window and $6 the visit gap, both in seconds. It reads
// $6 further back than $1, so an action or visit that started before the
// window is not counted again at the window's start, and yields `scored`:
// the window's requests, each with is_action, is_visit and identified.
const scoredEvents = `
WITH scoped AS (
	SELECT *, kind IN ('page', 'api') AS used FROM request_events
	WHERE at >= $1::timestamptz - make_interval(secs => $6) AND at < $2
	  AND (NULLIF($3::text, '') IS NULL OR application_id = NULLIF($3::text, '')::uuid)
	  AND ($4::text = '' OR environment = $4)
),
-- One pass of window functions, no self-joins (a join back to the CTE
-- took over ten minutes on a million rows).
--   identified: a browser, which sent the cookie back at least once or
--     opened a page. A client that keeps no cookies has a new id per
--     request, all of them API calls arriving without the cookie.
--   prev_same / prev_any: the visitor's previous page view or API call of
--     this route, and of this application.
w AS (
	SELECT *,
	       bool_or(NOT new_visitor OR kind = 'page') OVER (PARTITION BY visitor_id) AS identified,
	       lag(at) OVER (PARTITION BY visitor_id, application_id, used, method, route ORDER BY at, id) AS prev_same,
	       lag(at) OVER (PARTITION BY visitor_id, application_id, used ORDER BY at, id) AS prev_any
	FROM scoped
),
scored AS (
	SELECT *,
	       used AND (method NOT IN ('GET', 'HEAD') OR prev_same IS NULL
	                 OR at - prev_same > make_interval(secs => $5)) AS is_action,
	       used AND identified AND (prev_any IS NULL OR at - prev_any > make_interval(secs => $6)) AS is_visit
	FROM w
	WHERE at >= $1
)`

func scoredArgs(q domain.AnalyticsQuery) []any {
	return []any{q.From, q.To, q.ApplicationID, q.Environment,
		domain.ActionRepeatWindow.Seconds(), domain.VisitGap.Seconds()}
}

// origin is where buckets start: local midnight, so a day is a local day.
func origin(q domain.AnalyticsQuery) time.Time {
	return time.Date(2000, 1, 1, 0, 0, 0, 0, q.Location)
}

// Traffic returns one row per bucket plus the window's totals, from one
// pass: GROUPING SETS gives the totals row (bucket NULL), so distinct
// visitors over the window are counted over the window, not summed.
func (r *AnalyticsRepo) Traffic(ctx context.Context, q domain.AnalyticsQuery) (domain.AnalyticsTraffic, error) {
	args := append(scoredArgs(q), q.Step.Seconds(), origin(q))
	rows, err := r.pool.Query(ctx, scoredEvents+`
		SELECT date_bin(make_interval(secs => $7), at, $8) AS bucket,
		       count(*),
		       count(*) FILTER (WHERE is_action AND kind IN ('page', 'api')),
		       count(*) FILTER (WHERE kind = 'page'),
		       count(*) FILTER (WHERE is_visit),
		       count(DISTINCT visitor_id) FILTER (WHERE identified AND kind IN ('page', 'api')),
		       count(*) FILTER (WHERE status BETWEEN 400 AND 499),
		       count(*) FILTER (WHERE status >= 500),
		       COALESCE(avg(latency_ms) FILTER (WHERE kind IN ('page', 'api')), 0),
		       COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY latency_ms) FILTER (WHERE kind IN ('page', 'api')), 0),
		       COALESCE(sum(response_bytes), 0),
		       count(*) FILTER (WHERE NOT identified)
		FROM scored
		GROUP BY GROUPING SETS ((bucket), ())
		ORDER BY bucket NULLS FIRST`, args...)
	if err != nil {
		return domain.AnalyticsTraffic{}, fmt.Errorf("query traffic history: %w", err)
	}
	defer rows.Close()

	var out domain.AnalyticsTraffic
	for rows.Next() {
		var bucket *time.Time
		var p domain.AnalyticsTrafficPoint
		if err := rows.Scan(&bucket, &p.Hits, &p.Actions, &p.PageViews, &p.Visits, &p.Visitors,
			&p.ClientErrors, &p.ServerErrors, &p.LatencyMsAvg, &p.LatencyMsP95, &p.ResponseBytes, &p.Unidentified); err != nil {
			return domain.AnalyticsTraffic{}, fmt.Errorf("scan traffic history: %w", err)
		}
		if bucket == nil {
			out.Totals = domain.AnalyticsTrafficTotals{
				Hits: p.Hits, Actions: p.Actions, PageViews: p.PageViews, Visits: p.Visits, Visitors: p.Visitors,
				ClientErrors: p.ClientErrors, ServerErrors: p.ServerErrors, UnidentifiedRequests: p.Unidentified,
				LatencyMsAvg: p.LatencyMsAvg, LatencyMsP95: p.LatencyMsP95,
			}
			continue
		}
		p.At = bucket.UTC()
		out.Points = append(out.Points, p)
	}
	return out, rows.Err()
}

// Resources reads the per-minute roll-ups for steps under an hour and the
// per-hour ones otherwise. An application's services are added together
// for each period first, then periods averaged into the bucket; periods
// with nothing running (scaled to zero) have no row and are a gap, not a
// zero.
func (r *AnalyticsRepo) Resources(ctx context.Context, q domain.AnalyticsQuery) (domain.AnalyticsResources, error) {
	tier, hostTable, appTable, col := "minute", "host_minutes", "resource_minutes", "minute"
	if q.Step >= time.Hour {
		tier, hostTable, appTable, col = "hour", "host_hours", "resource_hours", "hour"
	}
	out := domain.AnalyticsResources{Tier: tier}
	scan := func(sql string, args ...any) ([]domain.AnalyticsResourcePoint, error) {
		rows, err := r.pool.Query(ctx, sql, args...)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		var points []domain.AnalyticsResourcePoint
		for rows.Next() {
			var p domain.AnalyticsResourcePoint
			if err := rows.Scan(&p.At, &p.CPUAvg, &p.CPUMax, &p.MemoryAvg, &p.MemoryMax, &p.MemoryTotal); err != nil {
				return nil, err
			}
			p.At = p.At.UTC()
			points = append(points, p)
		}
		return points, rows.Err()
	}
	var err error
	out.Host, err = scan(fmt.Sprintf(`
		SELECT date_bin(make_interval(secs => $3), %[1]s, $4) AS b,
		       sum(cpu_avg * samples) / sum(samples), max(cpu_max),
		       (sum(memory_used_avg::double precision * samples) / sum(samples))::bigint,
		       max(memory_used_max), max(memory_total_bytes)
		FROM %[2]s WHERE %[1]s >= $1 AND %[1]s < $2
		GROUP BY 1 ORDER BY 1`, col, hostTable), q.From, q.To, q.Step.Seconds(), origin(q))
	if err != nil {
		return out, fmt.Errorf("query host history: %w", err)
	}
	if q.ApplicationID == "" {
		return out, nil
	}
	out.Application, err = scan(fmt.Sprintf(`
		WITH per AS (
			SELECT %[1]s AS t, sum(cpu_avg) AS cpu, sum(cpu_max) AS cpu_max, sum(memory_avg) AS mem,
			       sum(memory_max) AS mem_max, sum(memory_limit_max) AS lim
			FROM %[2]s WHERE application_id = $5::uuid AND %[1]s >= $1 AND %[1]s < $2
			GROUP BY 1
		)
		SELECT date_bin(make_interval(secs => $3), t, $4), avg(cpu), max(cpu_max), avg(mem)::bigint, max(mem_max), max(lim)
		FROM per GROUP BY 1 ORDER BY 1`, col, appTable), q.From, q.To, q.Step.Seconds(), origin(q), q.ApplicationID)
	if err != nil {
		return out, fmt.Errorf("query application resource history: %w", err)
	}
	return out, nil
}

// maxFlowLinks caps the visitor -> application list.
const maxFlowLinks = 500

func (r *AnalyticsRepo) Flow(ctx context.Context, q domain.AnalyticsQuery) (domain.AnalyticsFlow, error) {
	var out domain.AnalyticsFlow
	rows, err := r.pool.Query(ctx, scoredEvents+`
		SELECT s.application_id, a.name, s.environment, count(*),
		       count(*) FILTER (WHERE is_action AND kind IN ('page', 'api')),
		       count(*) FILTER (WHERE is_visit),
		       count(DISTINCT visitor_id) FILTER (WHERE identified AND kind IN ('page', 'api')),
		       count(*) FILTER (WHERE status >= 500),
		       max(at)
		FROM scored s JOIN applications a ON a.id = s.application_id
		GROUP BY 1, 2, 3
		ORDER BY 5 DESC, 4 DESC`, scoredArgs(q)...)
	if err != nil {
		return out, fmt.Errorf("query application usage: %w", err)
	}
	for rows.Next() {
		var u domain.AnalyticsAppUsage
		if err := rows.Scan(&u.ApplicationID, &u.Name, &u.Environment, &u.Hits, &u.Actions, &u.Visits,
			&u.Visitors, &u.ServerErrors, &u.LastUsedAt); err != nil {
			rows.Close()
			return out, fmt.Errorf("scan application usage: %w", err)
		}
		out.Applications = append(out.Applications, u)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return out, err
	}

	rows, err = r.pool.Query(ctx, scoredEvents+`
		SELECT s.visitor_id, s.application_id, a.name, s.environment,
		       count(*) FILTER (WHERE is_action), count(*) FILTER (WHERE is_visit), min(at), max(at)
		FROM scored s JOIN applications a ON a.id = s.application_id
		WHERE identified AND kind IN ('page', 'api')
		GROUP BY 1, 2, 3, 4
		ORDER BY 5 DESC, 8 DESC
		LIMIT $7`, append(scoredArgs(q), maxFlowLinks)...)
	if err != nil {
		return out, fmt.Errorf("query visitor usage: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var l domain.AnalyticsVisitorUsage
		if err := rows.Scan(&l.VisitorID, &l.ApplicationID, &l.Name, &l.Environment, &l.Actions, &l.Visits,
			&l.FirstAt, &l.LastAt); err != nil {
			return out, fmt.Errorf("scan visitor usage: %w", err)
		}
		out.Links = append(out.Links, l)
	}
	return out, rows.Err()
}

// maxErrorRoutes caps the routes-with-errors list.
const maxErrorRoutes = 100

func (r *AnalyticsRepo) ErrorRoutes(ctx context.Context, q domain.AnalyticsQuery) ([]domain.AnalyticsErrorRoute, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT e.application_id, a.name, e.environment, e.service, e.method, e.route, count(*),
		       count(*) FILTER (WHERE e.status BETWEEN 400 AND 499),
		       count(*) FILTER (WHERE e.status >= 500),
		       max(e.at) FILTER (WHERE e.status >= 400),
		       (array_agg(e.status ORDER BY e.at DESC) FILTER (WHERE e.status >= 400))[1]
		FROM request_events e JOIN applications a ON a.id = e.application_id
		WHERE e.at >= $1 AND e.at < $2
		  AND (NULLIF($3::text, '') IS NULL OR e.application_id = NULLIF($3::text, '')::uuid)
		  AND ($4::text = '' OR e.environment = $4)
		GROUP BY 1, 2, 3, 4, 5, 6
		HAVING count(*) FILTER (WHERE e.status >= 400) > 0
		ORDER BY 9 DESC, 8 DESC, 7 DESC
		LIMIT $5`, q.From, q.To, q.ApplicationID, q.Environment, maxErrorRoutes)
	if err != nil {
		return nil, fmt.Errorf("query routes with errors: %w", err)
	}
	defer rows.Close()
	var out []domain.AnalyticsErrorRoute
	for rows.Next() {
		var e domain.AnalyticsErrorRoute
		if err := rows.Scan(&e.ApplicationID, &e.Name, &e.Environment, &e.Service, &e.Method, &e.Route, &e.Hits,
			&e.ClientErrors, &e.ServerErrors, &e.LastErrorAt, &e.LastStatus); err != nil {
			return nil, fmt.Errorf("scan routes with errors: %w", err)
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// Heatmap counts metric ("hits", "actions" or "visits") by local weekday
// and hour.
func (r *AnalyticsRepo) Heatmap(ctx context.Context, q domain.AnalyticsQuery, metric string) ([]domain.AnalyticsHeatCell, error) {
	filter := map[string]string{
		"hits":    "true",
		"actions": "is_action AND kind IN ('page', 'api')",
		"visits":  "is_visit",
	}[metric]
	if filter == "" {
		return nil, fmt.Errorf("unknown heatmap metric %q", metric)
	}
	rows, err := r.pool.Query(ctx, scoredEvents+`
		SELECT extract(dow FROM at AT TIME ZONE $7)::int, extract(hour FROM at AT TIME ZONE $7)::int,
		       count(*) FILTER (WHERE `+filter+`)
		FROM scored GROUP BY 1, 2 ORDER BY 1, 2`, append(scoredArgs(q), q.Location.String())...)
	if err != nil {
		return nil, fmt.Errorf("query heatmap: %w", err)
	}
	defer rows.Close()
	var out []domain.AnalyticsHeatCell
	for rows.Next() {
		var c domain.AnalyticsHeatCell
		if err := rows.Scan(&c.Weekday, &c.Hour, &c.Count); err != nil {
			return nil, fmt.Errorf("scan heatmap: %w", err)
		}
		out = append(out, c)
	}
	return out, rows.Err()
}
