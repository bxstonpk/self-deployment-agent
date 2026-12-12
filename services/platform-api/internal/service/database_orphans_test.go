package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"platform-api/internal/domain"
)

func (f *fakeProvisionedDatabaseRepo) ListLive(ctx context.Context) ([]domain.ProvisionedDatabase, error) {
	out := []domain.ProvisionedDatabase{}
	for _, d := range f.rows {
		if d.Status == domain.DatabaseProvisioned {
			out = append(out, d)
		}
	}
	return out, nil
}

type fakeDatabaseContainers struct {
	list []domain.DatabaseContainer
	err  error
}

func (f *fakeDatabaseContainers) ListDatabaseContainers(ctx context.Context) ([]domain.DatabaseContainer, error) {
	return f.list, f.err
}

func TestSweepOrphans_RemovesOnlyOldContainersNoLiveRecordNames(t *testing.T) {
	svc, repo, runtime := newDatabaseService()
	ctx := context.Background()

	live, err := svc.EnsureProvisioned(ctx, testApp(), "mysql")
	if err != nil {
		t.Fatal(err)
	}
	gone, err := svc.EnsureProvisioned(ctx, domain.Application{ID: "app-2", Name: "Old"}, "postgres")
	if err != nil {
		t.Fatal(err)
	}
	// Deprovisioning recorded it as gone, but its container stayed.
	if err := repo.MarkDeprovisioned(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}

	now := time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)
	old := now.Add(-2 * time.Hour)
	containers := &fakeDatabaseContainers{list: []domain.DatabaseContainer{
		{ID: live.ContainerID, Name: "platform-db-leave-tracker-app1", CreatedAt: old},
		{ID: gone.ContainerID, Name: "platform-db-old-app2", CreatedAt: old},
		// Started, never recorded: platform-api stopped mid-provisioning.
		{ID: "never-recorded", Name: "platform-db-half-app3", CreatedAt: old},
		// May still be provisioning: too young to judge.
		{ID: "provisioning", Name: "platform-db-new-app4", CreatedAt: now.Add(-3 * time.Minute)},
	}}
	svc.SetOrphanSweep(containers, repo, func() time.Time { return now })
	runtime.stopped = nil

	n, err := svc.SweepOrphans(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if n != 2 || len(runtime.stopped) != 2 || runtime.stopped[0] != gone.ContainerID || runtime.stopped[1] != "never-recorded" {
		t.Fatalf("removed %d: %v; want the deprovisioned one and the never-recorded one", n, runtime.stopped)
	}
}

func TestSweepOrphans_RemovesNothingWhenTheRecordsCantBeRead(t *testing.T) {
	svc, _, runtime := newDatabaseService()
	containers := &fakeDatabaseContainers{list: []domain.DatabaseContainer{
		{ID: "c1", Name: "platform-db-x", CreatedAt: time.Now().Add(-time.Hour)},
	}}
	svc.SetOrphanSweep(containers, failingLive{}, nil)
	if _, err := svc.SweepOrphans(context.Background()); err == nil {
		t.Fatal("expected the records' error")
	}
	if len(runtime.stopped) != 0 {
		t.Fatalf("removed %v without knowing which are live", runtime.stopped)
	}
}

func TestSweepOrphans_DoesNothingUnlessEnabled(t *testing.T) {
	svc, _, _ := newDatabaseService()
	if n, err := svc.SweepOrphans(context.Background()); n != 0 || err != nil {
		t.Fatalf("got %d, %v", n, err)
	}
}

type failingLive struct{}

func (failingLive) ListLive(ctx context.Context) ([]domain.ProvisionedDatabase, error) {
	return nil, errors.New("database unavailable")
}
