// Analytics serves the administrators' history view: traffic counted as
// hits, actions, visits and visitors over any window; CPU and memory from
// the roll-ups; which visitor used which application; the routes that
// fail; and when the platform is busy. Only for PLATFORM_ADMIN_EMAILS,
// like the dashboard it replaces. How traffic is counted is in
// domain/analytics_query.go.
package service

import (
	"context"
	"time"

	"platform-api/internal/domain"
)

type AnalyticsRepository interface {
	Traffic(ctx context.Context, q domain.AnalyticsQuery) (domain.AnalyticsTraffic, error)
	Resources(ctx context.Context, q domain.AnalyticsQuery) (domain.AnalyticsResources, error)
	Flow(ctx context.Context, q domain.AnalyticsQuery) (domain.AnalyticsFlow, error)
	ErrorRoutes(ctx context.Context, q domain.AnalyticsQuery) ([]domain.AnalyticsErrorRoute, error)
	Heatmap(ctx context.Context, q domain.AnalyticsQuery, metric string) ([]domain.AnalyticsHeatCell, error)
}

type AnalyticsService struct {
	repo     AnalyticsRepository
	admins   AdminChecker
	location *time.Location
	now      func() time.Time
}

// NewAnalyticsService counts days and hours in location unless a query
// names its own.
func NewAnalyticsService(repo AnalyticsRepository, admins AdminChecker, location *time.Location) *AnalyticsService {
	if location == nil {
		location = time.UTC
	}
	return &AnalyticsService{repo: repo, admins: admins, location: location, now: time.Now}
}

// AnalyticsRequest is a query as the caller gave it; zero values take the
// defaults (the last 24 hours, a step that fits, the platform's zone).
type AnalyticsRequest struct {
	From, To      time.Time
	Step          time.Duration
	ApplicationID string
	Environment   string
	TimeZone      string
}

// normalize checks who is asking and settles the window, step and zone.
func (s *AnalyticsService) normalize(requester domain.User, r AnalyticsRequest) (domain.AnalyticsQuery, error) {
	if !s.admins.IsAdmin(requester.Email) {
		return domain.AnalyticsQuery{}, domain.ErrUnauthorized
	}
	q := domain.AnalyticsQuery{From: r.From.UTC(), To: r.To.UTC(), ApplicationID: r.ApplicationID,
		Environment: r.Environment, Location: s.location}
	if r.TimeZone != "" {
		loc, err := time.LoadLocation(r.TimeZone)
		if err != nil {
			return domain.AnalyticsQuery{}, domain.ErrInvalidAnalyticsZone
		}
		q.Location = loc
	}
	if r.To.IsZero() {
		q.To = s.now().UTC()
	}
	if r.From.IsZero() {
		q.From = q.To.Add(-domain.DefaultAnalyticsWindow)
	}
	if !q.From.Before(q.To) || q.To.Sub(q.From) > domain.MaxAnalyticsWindow {
		return domain.AnalyticsQuery{}, domain.ErrInvalidAnalyticsWindow
	}
	if q.Environment != "" && q.Environment != string(domain.EnvironmentDev) && q.Environment != string(domain.EnvironmentProduction) {
		return domain.AnalyticsQuery{}, domain.ErrInvalidAnalyticsEnv
	}
	step, err := domain.ChooseAnalyticsStep(q.To.Sub(q.From), r.Step)
	if err != nil {
		return domain.AnalyticsQuery{}, err
	}
	q.Step = step
	return q, nil
}

func (s *AnalyticsService) Traffic(ctx context.Context, requester domain.User, r AnalyticsRequest) (domain.AnalyticsQuery, domain.AnalyticsTraffic, error) {
	q, err := s.normalize(requester, r)
	if err != nil {
		return q, domain.AnalyticsTraffic{}, err
	}
	t, err := s.repo.Traffic(ctx, q)
	return q, t, err
}

func (s *AnalyticsService) Resources(ctx context.Context, requester domain.User, r AnalyticsRequest) (domain.AnalyticsQuery, domain.AnalyticsResources, error) {
	q, err := s.normalize(requester, r)
	if err != nil {
		return q, domain.AnalyticsResources{}, err
	}
	res, err := s.repo.Resources(ctx, q)
	return q, res, err
}

func (s *AnalyticsService) Flow(ctx context.Context, requester domain.User, r AnalyticsRequest) (domain.AnalyticsQuery, domain.AnalyticsFlow, error) {
	q, err := s.normalize(requester, r)
	if err != nil {
		return q, domain.AnalyticsFlow{}, err
	}
	f, err := s.repo.Flow(ctx, q)
	return q, f, err
}

func (s *AnalyticsService) ErrorRoutes(ctx context.Context, requester domain.User, r AnalyticsRequest) (domain.AnalyticsQuery, []domain.AnalyticsErrorRoute, error) {
	q, err := s.normalize(requester, r)
	if err != nil {
		return q, nil, err
	}
	e, err := s.repo.ErrorRoutes(ctx, q)
	return q, e, err
}

// HeatmapMetrics are what a heatmap can count.
var HeatmapMetrics = map[string]bool{"hits": true, "actions": true, "visits": true}

func (s *AnalyticsService) Heatmap(ctx context.Context, requester domain.User, r AnalyticsRequest, metric string) (domain.AnalyticsQuery, []domain.AnalyticsHeatCell, error) {
	q, err := s.normalize(requester, r)
	if err != nil {
		return q, nil, err
	}
	if metric == "" {
		metric = "actions"
	}
	if !HeatmapMetrics[metric] {
		return q, nil, domain.ErrInvalidAnalyticsMetric
	}
	cells, err := s.repo.Heatmap(ctx, q, metric)
	return q, cells, err
}
