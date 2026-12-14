package domain

import (
	"strings"
	"testing"
	"time"
)

var scheduleServices = map[string]bool{"api": true, "web": true}

func TestParseSchedules_FillsTheDefaults(t *testing.T) {
	got, problems := ParseSchedules([]ScheduleSpec{{Name: "nightly-import", Cron: "0 0 * * *", Service: "api", Path: "/jobs/nightly"}}, scheduleServices)
	if len(problems) != 0 {
		t.Fatalf("problems = %v", problems)
	}
	want := Schedule{Name: "nightly-import", Cron: "0 0 * * *", Timezone: "Asia/Bangkok", Service: "api", Method: "POST",
		Path: "/jobs/nightly", Timeout: 30 * time.Minute}
	if len(got) != 1 || got[0] != want {
		t.Errorf("got %+v, want %+v", got, want)
	}
}

func TestParseSchedules_KeepsWhatIsWritten(t *testing.T) {
	got, problems := ParseSchedules([]ScheduleSpec{{Name: "report", Cron: "30 7 * * 1-5", Timezone: "UTC", Service: "api",
		Method: "get", Path: "/report", Timeout: "2h"}}, scheduleServices)
	if len(problems) != 0 || len(got) != 1 {
		t.Fatalf("got %+v, problems %v", got, problems)
	}
	if got[0].Method != "GET" || got[0].Timezone != "UTC" || got[0].Timeout != 2*time.Hour {
		t.Errorf("got %+v", got[0])
	}
}

func TestParseSchedules_ReportsEveryProblem(t *testing.T) {
	cases := []struct {
		name string
		spec ScheduleSpec
		want string
	}{
		{"bad name", ScheduleSpec{Name: "Nightly", Cron: "0 0 * * *", Service: "api", Path: "/x"}, "name must be"},
		{"no cron", ScheduleSpec{Name: "a", Service: "api", Path: "/x"}, "cron is required"},
		{"every", ScheduleSpec{Name: "a", Cron: "@every 1h", Service: "api", Path: "/x"}, "@every is not supported"},
		{"six fields", ScheduleSpec{Name: "a", Cron: "0 0 0 * * *", Service: "api", Path: "/x"}, "five-field"},
		{"too often", ScheduleSpec{Name: "a", Cron: "* * * * *", Service: "api", Path: "/x"}, "at most every 5 minutes"},
		{"every two minutes", ScheduleSpec{Name: "a", Cron: "*/2 * * * *", Service: "api", Path: "/x"}, "at most every 5 minutes"},
		{"two close minutes", ScheduleSpec{Name: "a", Cron: "0,1 3 * * *", Service: "api", Path: "/x"}, "at most every 5 minutes"},
		{"unknown service", ScheduleSpec{Name: "a", Cron: "0 0 * * *", Service: "worker", Path: "/x"}, `service "worker" is not one`},
		{"no service", ScheduleSpec{Name: "a", Cron: "0 0 * * *", Path: "/x"}, "service is required"},
		{"method", ScheduleSpec{Name: "a", Cron: "0 0 * * *", Service: "api", Method: "DELETE", Path: "/x"}, "method must be GET or POST"},
		{"path", ScheduleSpec{Name: "a", Cron: "0 0 * * *", Service: "api", Path: "jobs"}, "path is required"},
		{"timeout short", ScheduleSpec{Name: "a", Cron: "0 0 * * *", Service: "api", Path: "/x", Timeout: "10s"}, "timeout"},
		{"timeout long", ScheduleSpec{Name: "a", Cron: "0 0 * * *", Service: "api", Path: "/x", Timeout: "7h"}, "timeout"},
		{"timezone", ScheduleSpec{Name: "a", Cron: "0 0 * * *", Service: "api", Path: "/x", Timezone: "Mars/Base"}, "not a known time zone"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, problems := ParseSchedules([]ScheduleSpec{c.spec}, scheduleServices)
			if len(got) != 0 || len(problems) != 1 || !strings.Contains(problems[0], c.want) {
				t.Errorf("got %+v, problems %v; want one problem with %q", got, problems, c.want)
			}
		})
	}
}

func TestParseSchedules_EveryFiveMinutesIsAllowed(t *testing.T) {
	if _, problems := ParseSchedules([]ScheduleSpec{{Name: "a", Cron: "*/5 * * * *", Service: "api", Path: "/x"}}, scheduleServices); len(problems) != 0 {
		t.Errorf("problems = %v", problems)
	}
}

func TestParseSchedules_NamesAreUniqueAndCounted(t *testing.T) {
	spec := ScheduleSpec{Name: "a", Cron: "0 0 * * *", Service: "api", Path: "/x"}
	_, problems := ParseSchedules([]ScheduleSpec{spec, spec}, scheduleServices)
	if len(problems) != 1 || !strings.Contains(problems[0], "used twice") {
		t.Errorf("problems = %v", problems)
	}
	many := make([]ScheduleSpec, MaxSchedules+1)
	for i := range many {
		many[i] = spec
		many[i].Name = strings.Repeat("a", i+1)
	}
	if _, problems := ParseSchedules(many, scheduleServices); len(problems) != 1 || !strings.Contains(problems[0], "at most 10") {
		t.Errorf("problems = %v", problems)
	}
}

func TestSchedule_DueBetweenIsInItsTimezone(t *testing.T) {
	s := Schedule{Name: "a", Cron: "0 0 * * *", Timezone: "Asia/Bangkok"}
	// Midnight in Bangkok is 17:00 UTC the day before.
	from := time.Date(2026, 12, 13, 16, 55, 0, 0, time.UTC)
	due := s.DueBetween(from, from.Add(10*time.Minute))
	if len(due) != 1 || !due[0].Equal(time.Date(2026, 12, 13, 17, 0, 0, 0, time.UTC)) {
		t.Errorf("due = %v", due)
	}
	// (from, to]: the run at exactly `to` counts, at exactly `from` doesn't.
	if got := s.DueBetween(due[0], due[0].Add(time.Hour)); len(got) != 0 {
		t.Errorf("due again = %v", got)
	}
	if got := s.DueBetween(due[0].Add(-time.Minute), due[0]); len(got) != 1 {
		t.Errorf("due at the end = %v", got)
	}
	if n := s.NextAfter(due[0]); !n.Equal(due[0].Add(24 * time.Hour)) {
		t.Errorf("next = %v", n)
	}
}
