package service

import (
	"context"
	"errors"
	"slices"
	"sort"
	"testing"
	"time"

	"platform-api/internal/domain"
)

type fakeRetentionRepo struct {
	builds []domain.RetentionBuild
	known  map[string]bool
	marked []string
}

func (f *fakeRetentionRepo) ListForRetention(ctx context.Context) ([]domain.RetentionBuild, error) {
	return f.builds, nil
}
func (f *fakeRetentionRepo) KnownImageRefs(ctx context.Context) (map[string]bool, error) {
	return f.known, nil
}
func (f *fakeRetentionRepo) MarkImagesRemoved(ctx context.Context, buildID string) error {
	f.marked = append(f.marked, buildID)
	return nil
}

type fakeImageStore struct {
	images  []domain.BuildImage
	removed []string
	refuse  map[string]bool
	pruned  bool
}

func (f *fakeImageStore) ListBuildImages(ctx context.Context) ([]domain.BuildImage, error) {
	return f.images, nil
}
func (f *fakeImageStore) RemoveImage(ctx context.Context, ref string) error {
	if f.refuse[ref] {
		return errors.New("conflict: image is being used by a running container")
	}
	f.removed = append(f.removed, ref)
	return nil
}
func (f *fakeImageStore) PruneLeftovers(ctx context.Context) (uint64, error) {
	f.pruned = true
	return 0, nil
}

func TestImageRetention_KeepsWhatCanStillBeDeployedOrRolledBackTo(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	day := func(n int) time.Time { return now.AddDate(0, 0, -n) }
	deployed := func(n int) *time.Time { t := day(n); return &t }
	b := func(id string, done int, live *time.Time, inUse bool) domain.RetentionBuild {
		return domain.RetentionBuild{ID: id, ApplicationID: "app", CompletedAt: day(done), LastDeployedAt: live, InUse: inUse,
			ImageRefs: map[string]string{"api": "platform-build/app-api:" + id}}
	}
	repo := &fakeRetentionRepo{known: map[string]bool{}, builds: []domain.RetentionBuild{
		b("newest-undeployed", 2, nil, false), // the next deploy
		b("live", 3, deployed(3), true),
		b("prev1", 5, deployed(5), false),
		b("prev2", 6, deployed(6), false),
		b("prev3", 7, deployed(7), false),
		b("prev4", 8, deployed(8), false),  // one version too old to roll back to
		b("never-deployed", 9, nil, false), // built, never went live
		b("waiting", 10, nil, true),        // waiting for approval
		{ID: "other-old", ApplicationID: "other", CompletedAt: day(30), ImageRefs: map[string]string{"web": "platform-build/other-web:x"}},
	}}
	for i := range repo.builds {
		for _, ref := range repo.builds[i].ImageRefs {
			repo.known[ref] = true
		}
	}
	// Another application's old newest build and an hour-old one beside
	// it: the hour-old one is kept by the grace period alone.
	repo.builds = append(repo.builds, domain.RetentionBuild{ID: "fresh", ApplicationID: "other", CompletedAt: now.Add(-time.Hour),
		ImageRefs: map[string]string{"web": "platform-build/other-web:fresh"}})
	store := &fakeImageStore{images: []domain.BuildImage{
		{Ref: "platform-build/deleted-app-api:aaa", Created: day(3)},           // no build owns it: removed
		{Ref: "platform-build/building-api:bbb", Created: now.Add(-time.Hour)}, // a build in progress: kept
		{Ref: "platform-build/app-api:live", Created: day(3)},
	}}
	svc := NewImageRetentionService(repo, store, true)
	svc.now = func() time.Time { return now }

	n, err := svc.Sweep(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(repo.marked)
	if want := []string{"never-deployed", "other-old", "prev4"}; !slices.Equal(repo.marked, want) {
		t.Fatalf("builds marked removed = %v, want %v", repo.marked, want)
	}
	sort.Strings(store.removed)
	want := []string{"platform-build/app-api:never-deployed", "platform-build/app-api:prev4", "platform-build/deleted-app-api:aaa", "platform-build/other-web:x"}
	if n != 4 || !slices.Equal(store.removed, want) {
		t.Fatalf("removed %d %v, want %v", n, store.removed, want)
	}
	if !store.pruned {
		t.Fatal("untagged images and old build cache weren't pruned")
	}
}

// An image Docker won't remove (a container still runs it) leaves its
// build deployable, to be tried again next sweep.
func TestImageRetention_ABuildIsMarkedOnlyWhenAllItsImagesAreGone(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	old := now.AddDate(0, 0, -30)
	repo := &fakeRetentionRepo{known: map[string]bool{}, builds: []domain.RetentionBuild{
		{ID: "new", ApplicationID: "app", CompletedAt: now.AddDate(0, 0, -2), ImageRefs: map[string]string{"api": "n"}},
		{ID: "old", ApplicationID: "app", CompletedAt: old, ImageRefs: map[string]string{"api": "old-api", "frontend": "old-front"}},
	}}
	store := &fakeImageStore{refuse: map[string]bool{"old-front": true}}
	svc := NewImageRetentionService(repo, store, true)
	svc.now = func() time.Time { return now }
	if _, err := svc.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.marked) != 0 {
		t.Fatalf("marked %v although one of its images is still there", repo.marked)
	}
}

func TestBuildDeployable(t *testing.T) {
	removed := time.Now()
	if !(domain.Build{Status: domain.BuildSucceeded}).Deployable() {
		t.Fatal("a succeeded build with its images isn't deployable")
	}
	if (domain.Build{Status: domain.BuildSucceeded, ImagesRemovedAt: &removed}).Deployable() {
		t.Fatal("a build whose images were removed is deployable")
	}
}

func TestImageRetention_LeavesTheDaemonAloneWhenToldTo(t *testing.T) {
	store := &fakeImageStore{}
	svc := NewImageRetentionService(&fakeRetentionRepo{known: map[string]bool{}}, store, false)
	if _, err := svc.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if store.pruned {
		t.Fatal("pruned the daemon's untagged images and build cache with IMAGE_RETENTION_PRUNE_HOST=false")
	}
}

// A deleted application's rows stay for the audit trail; its images don't,
// not even its newest build's or one finished within the grace period.
func TestImageRetention_KeepsNothingOfADeletedApplication(t *testing.T) {
	now := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	last := now.AddDate(0, 0, -3)
	repo := &fakeRetentionRepo{known: map[string]bool{}, builds: []domain.RetentionBuild{
		{ID: "gone-live", ApplicationID: "gone", ApplicationDeleted: true, CompletedAt: last, LastDeployedAt: &last,
			ImageRefs: map[string]string{"api": "platform-build/gone-api:1"}},
		{ID: "gone-fresh", ApplicationID: "gone", ApplicationDeleted: true, CompletedAt: now.Add(-time.Hour),
			ImageRefs: map[string]string{"api": "platform-build/gone-api:2"}},
	}}
	store := &fakeImageStore{}
	svc := NewImageRetentionService(repo, store, true)
	svc.now = func() time.Time { return now }
	if _, err := svc.Sweep(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(repo.marked) != 2 || len(store.removed) != 2 {
		t.Fatalf("marked %v, removed %v: want both builds of the deleted application", repo.marked, store.removed)
	}
}
