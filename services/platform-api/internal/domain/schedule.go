package domain

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"github.com/robfig/cron/v3"
)

// Scheduled runs (DEC-036): an application declares in deployment.yaml when
// the platform should wake it and call one of its own endpoints, for batch
// work such as a nightly import. Production runs on the clock; a dev copy
// runs only when someone asks (Run now).

const (
	// ScheduleTokenSecret is the platform-managed secret every application
	// is given as an environment variable. The platform sends it with each
	// scheduled call, so the application can tell the call is the
	// platform's and refuse anyone else.
	ScheduleTokenSecret = "PLATFORM_SCHEDULE_TOKEN"
	// ScheduleTokenHeader carries it.
	ScheduleTokenHeader = "X-Platform-Schedule-Token"
	// ScheduleNameHeader and ScheduleRunHeader say which schedule and run.
	ScheduleNameHeader = "X-Platform-Schedule"
	ScheduleRunHeader  = "X-Platform-Schedule-Run"

	DefaultScheduleTimezone = "Asia/Bangkok"
	DefaultScheduleTimeout  = 30 * time.Minute
	MinScheduleTimeout      = time.Minute
	MaxScheduleTimeout      = 6 * time.Hour
	// MinScheduleInterval: a schedule may not run more often than this.
	MinScheduleInterval = 5 * time.Minute
	MaxSchedules        = 10

	NotificationSchedule NotificationCategory = "schedule"
)

var (
	ErrScheduleNotFound = errors.New("no such schedule in the application's running deployment")
	ErrScheduleRunning  = errors.New("this schedule is already running; wait for it to finish")
	ErrScheduleNoDeploy = errors.New("the application has no running deployment to run a schedule on")
	// ErrScheduleRunRecorded: this run on the clock is already recorded.
	ErrScheduleRunRecorded = errors.New("this scheduled run is already recorded")
)

// ScheduleSpec is one entry of deployment.yaml's schedules, as written.
type ScheduleSpec struct {
	Name     string `yaml:"name" json:"name"`
	Cron     string `yaml:"cron" json:"cron"`
	Timezone string `yaml:"timezone" json:"timezone,omitempty"`
	Service  string `yaml:"service" json:"service"`
	Method   string `yaml:"method" json:"method,omitempty"`
	Path     string `yaml:"path" json:"path"`
	Timeout  string `yaml:"timeout" json:"timeout,omitempty"`
}

// Schedule is a checked ScheduleSpec, with its defaults filled in.
type Schedule struct {
	Name     string        `json:"name"`
	Cron     string        `json:"cron"`
	Timezone string        `json:"timezone"`
	Service  string        `json:"service"`
	Method   string        `json:"method"`
	Path     string        `json:"path"`
	Timeout  time.Duration `json:"timeout"`
}

var scheduleNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)

var cronParser = cron.NewParser(cron.Minute | cron.Hour | cron.Dom | cron.Month | cron.Dow | cron.Descriptor)

// next is the schedule's first run strictly after t.
func (s Schedule) next(t time.Time) (time.Time, error) {
	loc, err := time.LoadLocation(s.Timezone)
	if err != nil {
		return time.Time{}, err
	}
	sched, err := cronParser.Parse(s.Cron)
	if err != nil {
		return time.Time{}, err
	}
	return sched.Next(t.In(loc)), nil
}

// NextAfter is the schedule's first run strictly after t, or the zero time
// if the schedule can't be read (it was checked when deployed, so it can).
func (s Schedule) NextAfter(t time.Time) time.Time {
	n, err := s.next(t)
	if err != nil {
		return time.Time{}
	}
	return n.UTC()
}

// DueBetween lists the run times in (from, to], oldest first.
func (s Schedule) DueBetween(from, to time.Time) []time.Time {
	var out []time.Time
	for t := s.NextAfter(from); !t.IsZero() && !t.After(to); t = s.NextAfter(t) {
		out = append(out, t)
		if len(out) > 100 {
			break
		}
	}
	return out
}

// ParseSchedules checks deployment.yaml's schedules against the declared
// services and fills in the defaults. It returns every problem, not only
// the first, the way validation reports.
func ParseSchedules(specs []ScheduleSpec, services map[string]bool) ([]Schedule, []string) {
	var out []Schedule
	var problems []string
	if len(specs) > MaxSchedules {
		problems = append(problems, fmt.Sprintf("schedules: at most %d", MaxSchedules))
	}
	seen := map[string]bool{}
	for i, sp := range specs {
		where := fmt.Sprintf("schedules[%d]", i)
		name := strings.TrimSpace(sp.Name)
		if name != "" {
			where = fmt.Sprintf("schedule %q", name)
		}
		var bad []string
		switch {
		case !scheduleNamePattern.MatchString(name):
			bad = append(bad, "name must be 1-40 lowercase letters, digits or dashes, starting with a letter or digit")
		case seen[name]:
			bad = append(bad, "name is used twice")
		}
		seen[name] = true

		s := Schedule{
			Name: name, Cron: strings.TrimSpace(sp.Cron), Timezone: strings.TrimSpace(sp.Timezone),
			Service: strings.TrimSpace(sp.Service), Method: strings.ToUpper(strings.TrimSpace(sp.Method)),
			Path: strings.TrimSpace(sp.Path), Timeout: DefaultScheduleTimeout,
		}
		if s.Timezone == "" {
			s.Timezone = DefaultScheduleTimezone
		}
		if s.Method == "" {
			s.Method = "POST"
		}
		if _, err := time.LoadLocation(s.Timezone); err != nil {
			bad = append(bad, fmt.Sprintf("timezone %q is not a known time zone (for example Asia/Bangkok)", s.Timezone))
		}
		if s.Cron == "" {
			bad = append(bad, `cron is required, for example "0 0 * * *" for every midnight`)
		} else if strings.HasPrefix(s.Cron, "@every") {
			bad = append(bad, `cron: @every is not supported; use a cron expression such as "*/15 * * * *"`)
		} else if _, err := cronParser.Parse(s.Cron); err != nil {
			bad = append(bad, fmt.Sprintf("cron %q is not a five-field cron expression (minute hour day month weekday): %v", s.Cron, err))
		} else if gap := shortestGap(s.Cron); gap < MinScheduleInterval {
			bad = append(bad, fmt.Sprintf("cron %q runs %s apart at the closest; a schedule may run at most every %d minutes",
				s.Cron, gap, int(MinScheduleInterval/time.Minute)))
		}
		if s.Service == "" {
			bad = append(bad, "service is required: the declared service to call, for example api")
		} else if !services[s.Service] {
			bad = append(bad, fmt.Sprintf("service %q is not one of the services declared in deployment.yaml", s.Service))
		}
		if s.Method != "GET" && s.Method != "POST" {
			bad = append(bad, "method must be GET or POST (POST if left out)")
		}
		if !strings.HasPrefix(s.Path, "/") || len(s.Path) > 200 {
			bad = append(bad, "path is required, starts with / and is at most 200 characters, for example /jobs/nightly")
		}
		if t := strings.TrimSpace(sp.Timeout); t != "" {
			d, err := time.ParseDuration(t)
			if err != nil || d < MinScheduleTimeout || d > MaxScheduleTimeout {
				bad = append(bad, fmt.Sprintf("timeout %q must be a duration from %s to %s, for example 30m or 2h", t, MinScheduleTimeout, MaxScheduleTimeout))
			} else {
				s.Timeout = d
			}
		}
		for _, b := range bad {
			problems = append(problems, where+": "+b)
		}
		if len(bad) == 0 {
			out = append(out, s)
		}
	}
	return out, problems
}

// shortestGap is the shortest time between two runs over the next few
// weeks, enough to catch "* * * * *" and "*/2 ..." alike. It is measured in
// UTC: the time zone moves the runs, not the gaps between them.
func shortestGap(expr string) time.Duration {
	sched, err := cronParser.Parse(expr)
	if err != nil {
		return 0
	}
	prev := sched.Next(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC))
	shortest := time.Duration(1<<63 - 1)
	for i := 0; i < 400 && !prev.IsZero(); i++ {
		n := sched.Next(prev)
		if n.IsZero() {
			break
		}
		if g := n.Sub(prev); g < shortest {
			shortest = g
		}
		prev = n
	}
	return shortest
}

type ScheduleTrigger string

const (
	ScheduleTriggerClock  ScheduleTrigger = "scheduled"
	ScheduleTriggerManual ScheduleTrigger = "manual"
)

type ScheduleRunStatus string

const (
	ScheduleRunRunning   ScheduleRunStatus = "running"
	ScheduleRunSucceeded ScheduleRunStatus = "succeeded"
	ScheduleRunFailed    ScheduleRunStatus = "failed"
	ScheduleRunTimedOut  ScheduleRunStatus = "timed_out"
	ScheduleRunSkipped   ScheduleRunStatus = "skipped"
)

// ScheduleRun is one run of a schedule, on the clock or on request.
type ScheduleRun struct {
	ID               string            `json:"id"`
	ApplicationID    string            `json:"application_id"`
	DeploymentID     string            `json:"deployment_id"`
	Environment      string            `json:"environment"`
	ScheduleName     string            `json:"schedule_name"`
	Trigger          ScheduleTrigger   `json:"trigger"`
	RequestedBy      string            `json:"-"`
	RequestedByEmail string            `json:"requested_by_email,omitempty"`
	ScheduledFor     *time.Time        `json:"scheduled_for,omitempty"`
	Status           ScheduleRunStatus `json:"status"`
	StartedAt        time.Time         `json:"started_at"`
	FinishedAt       *time.Time        `json:"finished_at,omitempty"`
	HTTPStatus       *int              `json:"http_status,omitempty"`
	Error            string            `json:"error,omitempty"`
	ResponseExcerpt  string            `json:"response_excerpt,omitempty"`
}

// LiveSchedules is a running deployment's schedules.
type LiveSchedules struct {
	ApplicationID   string
	ApplicationName string
	DeploymentID    string
	Environment     string
	Schedules       []Schedule
	// Since is when the schedules were recorded: no run is due before it,
	// so a deployment made at 00:05 doesn't catch up on midnight's run.
	Since time.Time
}
