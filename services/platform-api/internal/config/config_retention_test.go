package config

import (
	"testing"
	"time"
)

// DEC-035: unset, each tier gets the decided period; 0 still keeps it.
func TestRetentionDays(t *testing.T) {
	const day = 24 * time.Hour
	for _, c := range []struct {
		key, def, set string
		want          time.Duration
	}{
		{"METRICS_RAW_RETENTION_DAYS", "14", "", 14 * day},
		{"METRICS_MINUTE_RETENTION_DAYS", "180", "", 180 * day},
		{"REQUEST_EVENT_RETENTION_DAYS", "90", "", 90 * day},
		{"REQUEST_EVENT_RETENTION_DAYS", "90", "0", 0},
		{"METRICS_RAW_RETENTION_DAYS", "14", "7", 7 * day},
	} {
		t.Setenv(c.key, c.set)
		got, err := getEnvRetentionDays(c.key, c.def)
		if err != nil || got != c.want {
			t.Errorf("%s=%q: got %v, %v; want %v", c.key, c.set, got, err, c.want)
		}
	}
	t.Setenv("METRICS_RAW_RETENTION_DAYS", "-1")
	if _, err := getEnvRetentionDays("METRICS_RAW_RETENTION_DAYS", "14"); err == nil {
		t.Error("a negative period must be refused")
	}
}
