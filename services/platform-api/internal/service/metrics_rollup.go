// MetricsRollup keeps the monitoring history like an IoT time series:
// raw readings (every 15s) are folded into per-minute and per-hour rows,
// and each tier can be let go after its own period. A long window is then
// read from a few rows instead of millions.
//
// Every retention period defaults to zero, which keeps that tier forever:
// NFR-032's retention durations are TBD, so the platform does not pick
// them. The roll-ups run either way.
package service

import (
	"context"
	"fmt"
	"time"
)

type MetricsRollupStore interface {
	RollUpMinutes(ctx context.Context, before time.Time) (int64, error)
	RollUpHours(ctx context.Context, before time.Time) (int64, error)
	DeleteRawReadingsOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteMinutesOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
	DeleteRequestEventsOlderThan(ctx context.Context, cutoff time.Time) (int64, error)
}

// MetricsRetention is how long each tier is kept; zero keeps it forever.
type MetricsRetention struct {
	Raw      time.Duration
	Minutes  time.Duration
	Requests time.Duration
}

type MetricsRollupService struct {
	store     MetricsRollupStore
	retention MetricsRetention
	now       func() time.Time
}

func NewMetricsRollupService(store MetricsRollupStore, retention MetricsRetention) *MetricsRollupService {
	return &MetricsRollupService{store: store, retention: retention, now: time.Now}
}

func (s *MetricsRollupService) Retention() MetricsRetention { return s.retention }

// Sweep rolls up every completed minute and hour, then purges what is past
// its retention. Nothing is purged when a roll-up failed: raw readings are
// only let go once what they add up to is stored.
func (s *MetricsRollupService) Sweep(ctx context.Context) (int, error) {
	now := s.now().UTC()
	if _, err := s.store.RollUpMinutes(ctx, now.Truncate(time.Minute)); err != nil {
		return 0, err
	}
	if _, err := s.store.RollUpHours(ctx, now.Truncate(time.Hour)); err != nil {
		return 0, err
	}
	var purged int64
	purge := func(keep time.Duration, del func(context.Context, time.Time) (int64, error)) error {
		if keep <= 0 {
			return nil
		}
		n, err := del(ctx, now.Add(-keep))
		purged += n
		return err
	}
	if err := purge(s.retention.Raw, s.store.DeleteRawReadingsOlderThan); err != nil {
		return int(purged), err
	}
	if err := purge(s.retention.Minutes, s.store.DeleteMinutesOlderThan); err != nil {
		return int(purged), err
	}
	if err := purge(s.retention.Requests, s.store.DeleteRequestEventsOlderThan); err != nil {
		return int(purged), err
	}
	return int(purged), nil
}

// Describe says what is kept, for the startup log.
func (r MetricsRetention) Describe() string {
	tier := func(d time.Duration) string {
		if d <= 0 {
			return "forever"
		}
		return fmt.Sprintf("%d days", int(d.Hours()/24))
	}
	return fmt.Sprintf("raw readings %s, per-minute %s, per-hour forever, requests %s",
		tier(r.Raw), tier(r.Minutes), tier(r.Requests))
}
