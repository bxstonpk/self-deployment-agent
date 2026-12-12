package domain

import (
	"errors"
	"time"
)

// The analytics read side: what the administrators' history view asks of
// request_events and the readings' roll-ups. How traffic is counted lives
// here, in one place, so every chart counts the same way.
//
//   - Hits: every request the proxy forwarded, assets and probes included.
//     What the server actually handled; what CPU is compared against.
//   - Actions: what people did. Page views and API calls only (no assets,
//     no health checks); a GET or HEAD of the same route by the same
//     visitor within ActionRepeatWindow of the previous one is the same
//     action still going (a tab polling every minute is one action, not
//     sixty). Anything else (POST, PUT, DELETE) is always an action.
//   - Visits: a visitor's stretch of use of one application, ending after
//     VisitGap without a page view or API call.
//   - Visitors: distinct browsers, by the cp_vid cookie. A client that
//     keeps no cookies gets a new id on every request; it is not counted as
//     a visitor or a visit (it would be one per request), only as hits and
//     actions, and as UnidentifiedRequests.
const (
	ActionRepeatWindow = 5 * time.Minute
	VisitGap           = 30 * time.Minute
)

var (
	ErrInvalidAnalyticsWindow = errors.New("invalid analytics window")
	ErrInvalidAnalyticsStep   = errors.New("invalid analytics step")
	ErrInvalidAnalyticsMetric = errors.New("invalid analytics metric")
	ErrInvalidAnalyticsZone   = errors.New("invalid analytics time zone")
	ErrInvalidAnalyticsEnv    = errors.New("invalid analytics environment")
)

// Analytics window bounds: a default that answers "how was today", and a
// cap that keeps one call from scanning years.
const (
	DefaultAnalyticsWindow = 24 * time.Hour
	MaxAnalyticsWindow     = 400 * 24 * time.Hour
	// MaxAnalyticsPoints is the most buckets one series returns; the step
	// is chosen (or a requested one refused) to stay under it.
	MaxAnalyticsPoints = 1000
)

// AnalyticsSteps are the bucket sizes a series can use, smallest first.
var AnalyticsSteps = []time.Duration{
	time.Minute, 5 * time.Minute, 15 * time.Minute, time.Hour, 3 * time.Hour, 6 * time.Hour, 24 * time.Hour,
}

type AnalyticsQuery struct {
	From, To      time.Time
	Step          time.Duration
	ApplicationID string
	Environment   string
	// Location is where days and hours are counted: buckets of a day or
	// more start at local midnight, and the heatmap's hours are local.
	Location *time.Location
}

// AnalyticsTrafficPoint is one bucket of the traffic series. Latency is
// over page views and API calls only: an asset answered 304 from cache
// says nothing about how fast the application is.
type AnalyticsTrafficPoint struct {
	At            time.Time
	Hits          int64
	Actions       int64
	PageViews     int64
	Visits        int64
	Visitors      int64
	ClientErrors  int64 // 4xx
	ServerErrors  int64 // 5xx, the proxy's own 502 included
	LatencyMsAvg  float64
	LatencyMsP95  float64
	ResponseBytes int64
	Unidentified  int64
}

type AnalyticsTrafficTotals struct {
	Hits, Actions, PageViews, Visits, Visitors int64
	ClientErrors, ServerErrors                 int64
	UnidentifiedRequests                       int64
	LatencyMsAvg, LatencyMsP95                 float64
}

type AnalyticsTraffic struct {
	Points []AnalyticsTrafficPoint
	Totals AnalyticsTrafficTotals
}

// AnalyticsResourcePoint is one bucket of CPU and memory: for one
// application, its services added together; for the host, the host.
type AnalyticsResourcePoint struct {
	At          time.Time
	CPUAvg      float64
	CPUMax      float64
	MemoryAvg   int64
	MemoryMax   int64
	MemoryTotal int64 // the host's total, or the application's limits added up
}

type AnalyticsResources struct {
	// Tier is which readings answered: "minute" or "hour".
	Tier        string
	Host        []AnalyticsResourcePoint
	Application []AnalyticsResourcePoint
}

// AnalyticsAppUsage is one application's share of the window.
type AnalyticsAppUsage struct {
	ApplicationID string
	Name          string
	Environment   string
	Hits          int64
	Actions       int64
	Visits        int64
	Visitors      int64
	ServerErrors  int64
	LastUsedAt    time.Time
}

// AnalyticsVisitorUsage is one visitor's use of one application.
type AnalyticsVisitorUsage struct {
	VisitorID     string
	ApplicationID string
	Name          string
	Environment   string
	Actions       int64
	Visits        int64
	FirstAt       time.Time
	LastAt        time.Time
}

type AnalyticsFlow struct {
	Applications []AnalyticsAppUsage
	// Links are visitor -> application, the busiest first, capped.
	Links []AnalyticsVisitorUsage
}

// AnalyticsErrorRoute is one route's failures in the window.
type AnalyticsErrorRoute struct {
	ApplicationID string
	Name          string
	Environment   string
	Service       string
	Method        string
	Route         string
	Hits          int64
	ClientErrors  int64
	ServerErrors  int64
	LastErrorAt   time.Time
	LastStatus    int
}

// AnalyticsHeatCell is one weekday × hour, in the query's location.
// Weekday 0 is Sunday.
type AnalyticsHeatCell struct {
	Weekday int
	Hour    int
	Count   int64
}

// ChooseAnalyticsStep picks the smallest step that keeps the window under
// MaxAnalyticsPoints buckets, or checks a requested one does.
func ChooseAnalyticsStep(window, requested time.Duration) (time.Duration, error) {
	if requested > 0 {
		known := false
		for _, s := range AnalyticsSteps {
			known = known || s == requested
		}
		if !known || window/requested > MaxAnalyticsPoints {
			return 0, ErrInvalidAnalyticsStep
		}
		return requested, nil
	}
	for _, s := range AnalyticsSteps {
		if window/s <= MaxAnalyticsPoints {
			return s, nil
		}
	}
	return AnalyticsSteps[len(AnalyticsSteps)-1], nil
}
