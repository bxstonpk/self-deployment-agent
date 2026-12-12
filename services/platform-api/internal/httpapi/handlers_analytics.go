package httpapi

import (
	"errors"
	"net/http"
	"time"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

// AnalyticsHandler serves the administrators' history view under
// /admin/analytics. Every endpoint takes the same filters:
//
//	from, to      RFC3339; default the last 24 hours, at most 400 days
//	step          a bucket size (1m 5m 15m 1h 3h 6h 24h); default the
//	              smallest that keeps a series under 1000 points
//	application   an application id; default all
//	environment   dev or production; default both
//	tz            an IANA zone for days and hours; default the platform's
//
// and answers with the window it actually used, so a chart can label
// itself.
type AnalyticsHandler struct {
	svc *service.AnalyticsService
}

func NewAnalyticsHandler(svc *service.AnalyticsService) *AnalyticsHandler {
	return &AnalyticsHandler{svc: svc}
}

type analyticsWindowResponse struct {
	From          time.Time `json:"from"`
	To            time.Time `json:"to"`
	StepSeconds   int       `json:"step_seconds"`
	ApplicationID string    `json:"application_id,omitempty"`
	Environment   string    `json:"environment,omitempty"`
	TimeZone      string    `json:"time_zone"`
}

func windowOf(q domain.AnalyticsQuery) analyticsWindowResponse {
	return analyticsWindowResponse{From: q.From, To: q.To, StepSeconds: int(q.Step.Seconds()),
		ApplicationID: q.ApplicationID, Environment: q.Environment, TimeZone: q.Location.String()}
}

// analyticsRequest reads the shared filters; false means it already
// answered with a 400.
func analyticsRequest(w http.ResponseWriter, r *http.Request) (service.AnalyticsRequest, bool) {
	v := r.URL.Query()
	var req service.AnalyticsRequest
	for _, f := range []struct {
		name string
		into *time.Time
	}{{"from", &req.From}, {"to", &req.To}} {
		if s := v.Get(f.name); s != "" {
			t, err := time.Parse(time.RFC3339, s)
			if err != nil {
				writeError(w, http.StatusBadRequest, "invalid_window", f.name+" must be an RFC3339 time, e.g. 2026-12-12T00:00:00+07:00")
				return req, false
			}
			*f.into = t
		}
	}
	if s := v.Get("step"); s != "" {
		d, err := time.ParseDuration(s)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid_step", "step must be one of 1m, 5m, 15m, 1h, 3h, 6h, 24h")
			return req, false
		}
		req.Step = d
	}
	req.ApplicationID = v.Get("application")
	req.Environment = v.Get("environment")
	req.TimeZone = v.Get("tz")
	return req, true
}

// analyticsError answers for a refused query; true means it did.
func analyticsError(w http.ResponseWriter, err error) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, domain.ErrUnauthorized):
		writeError(w, http.StatusForbidden, "forbidden", "only platform administrators can see analytics")
	case errors.Is(err, domain.ErrInvalidAnalyticsWindow):
		writeError(w, http.StatusBadRequest, "invalid_window", "from must be before to, and the window at most 400 days")
	case errors.Is(err, domain.ErrInvalidAnalyticsStep):
		writeError(w, http.StatusBadRequest, "invalid_step", "step must be one of 1m, 5m, 15m, 1h, 3h, 6h, 24h, and give at most 1000 points over the window")
	case errors.Is(err, domain.ErrInvalidAnalyticsMetric):
		writeError(w, http.StatusBadRequest, "invalid_metric", "metric must be hits, actions or visits")
	case errors.Is(err, domain.ErrInvalidAnalyticsZone):
		writeError(w, http.StatusBadRequest, "invalid_time_zone", "tz must be an IANA time zone, e.g. Asia/Bangkok")
	case errors.Is(err, domain.ErrInvalidAnalyticsEnv):
		writeError(w, http.StatusBadRequest, "invalid_environment", "environment must be dev or production")
	default:
		writeError(w, http.StatusInternalServerError, "internal_error", err.Error())
	}
	return true
}

type trafficBucketResponse struct {
	At            time.Time `json:"at"`
	Hits          int64     `json:"hits"`
	Actions       int64     `json:"actions"`
	PageViews     int64     `json:"page_views"`
	Visits        int64     `json:"visits"`
	Visitors      int64     `json:"visitors"`
	ClientErrors  int64     `json:"client_errors"`
	ServerErrors  int64     `json:"server_errors"`
	LatencyMsAvg  float64   `json:"latency_ms_avg"`
	LatencyMsP95  float64   `json:"latency_ms_p95"`
	ResponseBytes int64     `json:"response_bytes"`
	Unidentified  int64     `json:"unidentified_requests"`
}

type trafficTotalsResponse struct {
	Hits                 int64   `json:"hits"`
	Actions              int64   `json:"actions"`
	PageViews            int64   `json:"page_views"`
	Visits               int64   `json:"visits"`
	Visitors             int64   `json:"visitors"`
	ClientErrors         int64   `json:"client_errors"`
	ServerErrors         int64   `json:"server_errors"`
	UnidentifiedRequests int64   `json:"unidentified_requests"`
	LatencyMsAvg         float64 `json:"latency_ms_avg"`
	LatencyMsP95         float64 `json:"latency_ms_p95"`
}

// Traffic is GET /admin/analytics/traffic.
func (h *AnalyticsHandler) Traffic(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	req, ok := analyticsRequest(w, r)
	if !ok {
		return
	}
	q, t, err := h.svc.Traffic(r.Context(), user, req)
	if analyticsError(w, err) {
		return
	}
	points := make([]trafficBucketResponse, 0, len(t.Points))
	for _, p := range t.Points {
		points = append(points, trafficBucketResponse{At: p.At, Hits: p.Hits, Actions: p.Actions, PageViews: p.PageViews,
			Visits: p.Visits, Visitors: p.Visitors, ClientErrors: p.ClientErrors, ServerErrors: p.ServerErrors,
			LatencyMsAvg: p.LatencyMsAvg, LatencyMsP95: p.LatencyMsP95, ResponseBytes: p.ResponseBytes, Unidentified: p.Unidentified})
	}
	tt := t.Totals
	writeJSON(w, http.StatusOK, map[string]any{
		"window": windowOf(q),
		"counting": map[string]any{
			"action_repeat_window_seconds": int(domain.ActionRepeatWindow.Seconds()),
			"visit_gap_seconds":            int(domain.VisitGap.Seconds()),
		},
		"totals": trafficTotalsResponse{Hits: tt.Hits, Actions: tt.Actions, PageViews: tt.PageViews, Visits: tt.Visits,
			Visitors: tt.Visitors, ClientErrors: tt.ClientErrors, ServerErrors: tt.ServerErrors,
			UnidentifiedRequests: tt.UnidentifiedRequests, LatencyMsAvg: tt.LatencyMsAvg, LatencyMsP95: tt.LatencyMsP95},
		"points": points,
	})
}

type resourceBucketResponse struct {
	At          time.Time `json:"at"`
	CPUAvg      float64   `json:"cpu_percent_avg"`
	CPUMax      float64   `json:"cpu_percent_max"`
	MemoryAvg   int64     `json:"memory_bytes_avg"`
	MemoryMax   int64     `json:"memory_bytes_max"`
	MemoryTotal int64     `json:"memory_bytes_total"`
}

func resourcePoints(in []domain.AnalyticsResourcePoint) []resourceBucketResponse {
	out := make([]resourceBucketResponse, 0, len(in))
	for _, p := range in {
		out = append(out, resourceBucketResponse{At: p.At, CPUAvg: p.CPUAvg, CPUMax: p.CPUMax,
			MemoryAvg: p.MemoryAvg, MemoryMax: p.MemoryMax, MemoryTotal: p.MemoryTotal})
	}
	return out
}

// Resources is GET /admin/analytics/resources: the host's CPU and memory,
// and the application's when one is named. Same buckets as traffic for
// the same filters, so the two line up point for point.
func (h *AnalyticsHandler) Resources(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	req, ok := analyticsRequest(w, r)
	if !ok {
		return
	}
	q, res, err := h.svc.Resources(r.Context(), user, req)
	if analyticsError(w, err) {
		return
	}
	body := map[string]any{"window": windowOf(q), "tier": res.Tier, "host": resourcePoints(res.Host)}
	if q.ApplicationID != "" {
		body["application"] = resourcePoints(res.Application)
	}
	writeJSON(w, http.StatusOK, body)
}

type appUsageResponse struct {
	ApplicationID string    `json:"application_id"`
	Name          string    `json:"name"`
	Environment   string    `json:"environment"`
	Hits          int64     `json:"hits"`
	Actions       int64     `json:"actions"`
	Visits        int64     `json:"visits"`
	Visitors      int64     `json:"visitors"`
	ServerErrors  int64     `json:"server_errors"`
	LastUsedAt    time.Time `json:"last_used_at"`
}

type visitorUsageResponse struct {
	VisitorID     string    `json:"visitor_id"`
	ApplicationID string    `json:"application_id"`
	Name          string    `json:"name"`
	Environment   string    `json:"environment"`
	Actions       int64     `json:"actions"`
	Visits        int64     `json:"visits"`
	FirstAt       time.Time `json:"first_at"`
	LastAt        time.Time `json:"last_at"`
}

// Flow is GET /admin/analytics/flow: each application's use in the
// window, busiest first, and which visitor used which application.
func (h *AnalyticsHandler) Flow(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	req, ok := analyticsRequest(w, r)
	if !ok {
		return
	}
	q, f, err := h.svc.Flow(r.Context(), user, req)
	if analyticsError(w, err) {
		return
	}
	apps := make([]appUsageResponse, 0, len(f.Applications))
	for _, a := range f.Applications {
		apps = append(apps, appUsageResponse{ApplicationID: a.ApplicationID, Name: a.Name, Environment: a.Environment,
			Hits: a.Hits, Actions: a.Actions, Visits: a.Visits, Visitors: a.Visitors, ServerErrors: a.ServerErrors,
			LastUsedAt: a.LastUsedAt})
	}
	links := make([]visitorUsageResponse, 0, len(f.Links))
	for _, l := range f.Links {
		links = append(links, visitorUsageResponse{VisitorID: l.VisitorID, ApplicationID: l.ApplicationID, Name: l.Name,
			Environment: l.Environment, Actions: l.Actions, Visits: l.Visits, FirstAt: l.FirstAt, LastAt: l.LastAt})
	}
	writeJSON(w, http.StatusOK, map[string]any{"window": windowOf(q), "applications": apps, "links": links})
}

type errorRouteResponse struct {
	ApplicationID string    `json:"application_id"`
	Name          string    `json:"name"`
	Environment   string    `json:"environment"`
	Service       string    `json:"service"`
	Method        string    `json:"method"`
	Route         string    `json:"route"`
	Hits          int64     `json:"hits"`
	ClientErrors  int64     `json:"client_errors"`
	ServerErrors  int64     `json:"server_errors"`
	LastErrorAt   time.Time `json:"last_error_at"`
	LastStatus    int       `json:"last_status"`
}

// Errors is GET /admin/analytics/errors: routes that answered 4xx or 5xx
// in the window, those failing on the server first.
func (h *AnalyticsHandler) Errors(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	req, ok := analyticsRequest(w, r)
	if !ok {
		return
	}
	q, routes, err := h.svc.ErrorRoutes(r.Context(), user, req)
	if analyticsError(w, err) {
		return
	}
	out := make([]errorRouteResponse, 0, len(routes))
	for _, e := range routes {
		out = append(out, errorRouteResponse{ApplicationID: e.ApplicationID, Name: e.Name, Environment: e.Environment,
			Service: e.Service, Method: e.Method, Route: e.Route, Hits: e.Hits, ClientErrors: e.ClientErrors,
			ServerErrors: e.ServerErrors, LastErrorAt: e.LastErrorAt, LastStatus: e.LastStatus})
	}
	writeJSON(w, http.StatusOK, map[string]any{"window": windowOf(q), "routes": out})
}

type heatCellResponse struct {
	Weekday int   `json:"weekday"`
	Hour    int   `json:"hour"`
	Count   int64 `json:"count"`
}

// Heatmap is GET /admin/analytics/heatmap?metric=hits|actions|visits:
// counts by weekday (0 is Sunday) and hour, in the window's time zone.
func (h *AnalyticsHandler) Heatmap(w http.ResponseWriter, r *http.Request) {
	user, _, ok := caller(w, r)
	if !ok {
		return
	}
	req, ok := analyticsRequest(w, r)
	if !ok {
		return
	}
	metric := r.URL.Query().Get("metric")
	q, cells, err := h.svc.Heatmap(r.Context(), user, req, metric)
	if analyticsError(w, err) {
		return
	}
	if metric == "" {
		metric = "actions"
	}
	out := make([]heatCellResponse, 0, len(cells))
	for _, c := range cells {
		out = append(out, heatCellResponse{Weekday: c.Weekday, Hour: c.Hour, Count: c.Count})
	}
	writeJSON(w, http.StatusOK, map[string]any{"window": windowOf(q), "metric": metric, "cells": out})
}
