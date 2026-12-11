package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakeRollupStore struct {
	minutesBefore, hoursBefore         time.Time
	rawCutoff, minuteCutoff, reqCutoff time.Time
	rollErr                            error
}

func (f *fakeRollupStore) RollUpMinutes(ctx context.Context, before time.Time) (int64, error) {
	f.minutesBefore = before
	return 0, f.rollErr
}
func (f *fakeRollupStore) RollUpHours(ctx context.Context, before time.Time) (int64, error) {
	f.hoursBefore = before
	return 0, nil
}
func (f *fakeRollupStore) DeleteRawReadingsOlderThan(ctx context.Context, c time.Time) (int64, error) {
	f.rawCutoff = c
	return 3, nil
}
func (f *fakeRollupStore) DeleteMinutesOlderThan(ctx context.Context, c time.Time) (int64, error) {
	f.minuteCutoff = c
	return 2, nil
}
func (f *fakeRollupStore) DeleteRequestEventsOlderThan(ctx context.Context, c time.Time) (int64, error) {
	f.reqCutoff = c
	return 1, nil
}

func TestRollup_FoldsCompletedPeriodsOnlyAndKeepsEverythingByDefault(t *testing.T) {
	store := &fakeRollupStore{}
	s := NewMetricsRollupService(store, MetricsRetention{})
	now := time.Date(2026, 12, 11, 9, 41, 37, 0, time.UTC)
	s.now = func() time.Time { return now }

	n, err := s.Sweep(context.Background())
	if err != nil || n != 0 {
		t.Fatalf("sweep: %d, %v", n, err)
	}
	if !store.minutesBefore.Equal(time.Date(2026, 12, 11, 9, 41, 0, 0, time.UTC)) ||
		!store.hoursBefore.Equal(time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("rolled up a period still in progress: minutes<%v hours<%v", store.minutesBefore, store.hoursBefore)
	}
	if !store.rawCutoff.IsZero() || !store.minuteCutoff.IsZero() || !store.reqCutoff.IsZero() {
		t.Fatal("purged with no retention set: NFR-032 is TBD, so everything is kept")
	}
}

func TestRollup_PurgesEachTierAtItsOwnRetention(t *testing.T) {
	store := &fakeRollupStore{}
	day := 24 * time.Hour
	s := NewMetricsRollupService(store, MetricsRetention{Raw: 14 * day, Minutes: 180 * day, Requests: 90 * day})
	now := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }

	n, err := s.Sweep(context.Background())
	if err != nil || n != 6 {
		t.Fatalf("sweep: %d, %v", n, err)
	}
	if !store.rawCutoff.Equal(now.Add(-14*day)) || !store.minuteCutoff.Equal(now.Add(-180*day)) ||
		!store.reqCutoff.Equal(now.Add(-90*day)) {
		t.Fatalf("cutoffs raw %v minutes %v requests %v", store.rawCutoff, store.minuteCutoff, store.reqCutoff)
	}
}

func TestRollup_NothingIsPurgedWhenTheRollupFailed(t *testing.T) {
	store := &fakeRollupStore{rollErr: errors.New("db down")}
	s := NewMetricsRollupService(store, MetricsRetention{Raw: time.Hour * 24})
	if _, err := s.Sweep(context.Background()); err == nil {
		t.Fatal("expected the roll-up error")
	}
	if !store.rawCutoff.IsZero() {
		t.Fatal("raw readings were purged before what they add up to was stored")
	}
}
