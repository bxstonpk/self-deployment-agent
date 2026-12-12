package service

import (
	"context"
	"errors"
	"testing"
	"time"

	"platform-api/internal/domain"
)

type fakeAnalyticsRepo struct {
	last   domain.AnalyticsQuery
	metric string
}

func (f *fakeAnalyticsRepo) Traffic(ctx context.Context, q domain.AnalyticsQuery) (domain.AnalyticsTraffic, error) {
	f.last = q
	return domain.AnalyticsTraffic{}, nil
}
func (f *fakeAnalyticsRepo) Resources(ctx context.Context, q domain.AnalyticsQuery) (domain.AnalyticsResources, error) {
	f.last = q
	return domain.AnalyticsResources{}, nil
}
func (f *fakeAnalyticsRepo) Flow(ctx context.Context, q domain.AnalyticsQuery) (domain.AnalyticsFlow, error) {
	f.last = q
	return domain.AnalyticsFlow{}, nil
}
func (f *fakeAnalyticsRepo) ErrorRoutes(ctx context.Context, q domain.AnalyticsQuery) ([]domain.AnalyticsErrorRoute, error) {
	f.last = q
	return nil, nil
}
func (f *fakeAnalyticsRepo) Heatmap(ctx context.Context, q domain.AnalyticsQuery, metric string) ([]domain.AnalyticsHeatCell, error) {
	f.last, f.metric = q, metric
	return nil, nil
}

type oneAdmin string

func (a oneAdmin) IsAdmin(email string) bool { return email == string(a) }

func newAnalytics(t *testing.T) (*AnalyticsService, *fakeAnalyticsRepo, time.Time) {
	t.Helper()
	repo := &fakeAnalyticsRepo{}
	bkk, err := time.LoadLocation("Asia/Bangkok")
	if err != nil {
		t.Skip("no time zone database")
	}
	s := NewAnalyticsService(repo, oneAdmin("admin@sti-th.com"), bkk)
	now := time.Date(2026, 12, 12, 3, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, repo, now
}

var analyticsAdmin = domain.User{Email: "admin@sti-th.com"}

func TestAnalytics_OnlyAdministrators(t *testing.T) {
	s, _, _ := newAnalytics(t)
	if _, _, err := s.Traffic(context.Background(), domain.User{Email: "owner@sti-th.com"}, AnalyticsRequest{}); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("a non-administrator got %v", err)
	}
}

func TestAnalytics_DefaultsToTheLastDayInThePlatformsZone(t *testing.T) {
	s, repo, now := newAnalytics(t)
	if _, _, err := s.Traffic(context.Background(), analyticsAdmin, AnalyticsRequest{}); err != nil {
		t.Fatal(err)
	}
	q := repo.last
	if !q.To.Equal(now) || !q.From.Equal(now.Add(-24*time.Hour)) || q.Step != 5*time.Minute || q.Location.String() != "Asia/Bangkok" {
		t.Fatalf("defaults: %+v", q)
	}
}

func TestAnalytics_RefusesWhatItCantAnswer(t *testing.T) {
	s, _, now := newAnalytics(t)
	cases := map[string]struct {
		req  AnalyticsRequest
		want error
	}{
		"backwards":       {AnalyticsRequest{From: now, To: now.Add(-time.Hour)}, domain.ErrInvalidAnalyticsWindow},
		"over 400 days":   {AnalyticsRequest{From: now.Add(-401 * 24 * time.Hour), To: now}, domain.ErrInvalidAnalyticsWindow},
		"too fine a step": {AnalyticsRequest{From: now.Add(-30 * 24 * time.Hour), To: now, Step: time.Minute}, domain.ErrInvalidAnalyticsStep},
		"unknown zone":    {AnalyticsRequest{TimeZone: "Mars/Olympus"}, domain.ErrInvalidAnalyticsZone},
		"unknown env":     {AnalyticsRequest{Environment: "staging"}, domain.ErrInvalidAnalyticsEnv},
	}
	for name, c := range cases {
		if _, _, err := s.Traffic(context.Background(), analyticsAdmin, c.req); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	if _, _, err := s.Heatmap(context.Background(), analyticsAdmin, AnalyticsRequest{}, "bytes"); !errors.Is(err, domain.ErrInvalidAnalyticsMetric) {
		t.Errorf("unknown heatmap metric: %v", err)
	}
}

func TestAnalytics_PassesFiltersThrough(t *testing.T) {
	s, repo, now := newAnalytics(t)
	from := now.Add(-7 * 24 * time.Hour)
	_, _, err := s.Heatmap(context.Background(), analyticsAdmin,
		AnalyticsRequest{From: from, To: now, ApplicationID: "app-1", Environment: "production", TimeZone: "UTC"}, "")
	if err != nil {
		t.Fatal(err)
	}
	q := repo.last
	if q.ApplicationID != "app-1" || q.Environment != "production" || q.Location != time.UTC || !q.From.Equal(from) || repo.metric != "actions" {
		t.Fatalf("filters lost: %+v, metric %q", q, repo.metric)
	}
}
