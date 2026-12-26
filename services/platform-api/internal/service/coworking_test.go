package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

// The fixture (newSourceFixture): leave, owned by owner; leave-dev, its dev
// copy, owned by copyOwner. leave's newest kept successful build is
// prodBuild, by owner; the dev copy's newer build failed.

func TestCheckBaseRefusesReplacingANewerVersion(t *testing.T) {
	f := newSourceFixture(t)
	ctx := context.Background()
	var stale *domain.StaleBaseError
	for _, tc := range []struct {
		name    string
		who     domain.User
		app     string
		base    string
		wantErr error // nil, ErrNewerVersion or ErrUnknownBase
		noBase  bool
	}{
		{"from the newest", f.copyOwner, f.parentID, f.prodBuild, nil, false},
		{"from the newest, through the dev copy", f.copyOwner, f.copyID, f.prodBuild, nil, false},
		{"alone, naming none", f.owner, f.parentID, "", nil, false},
		{"naming none while someone else made the newest", f.copyOwner, f.copyID, "", domain.ErrNewerVersion, true},
		{"from an older version", f.copyOwner, f.parentID, f.oldBuild, domain.ErrNewerVersion, false},
		{"from a failed build", f.owner, f.parentID, f.devBuild, domain.ErrUnknownBase, false},
		{"from another application's build", f.owner, f.parentID, f.otherBuild, domain.ErrUnknownBase, false},
		{"from no build at all", f.owner, f.parentID, "b-nope", domain.ErrUnknownBase, false},
	} {
		err := f.svc.CheckBase(ctx, tc.who, tc.app, tc.base)
		if tc.wantErr == nil {
			if err != nil {
				t.Errorf("%s: want nil, got %v", tc.name, err)
			}
			continue
		}
		if !errors.Is(err, tc.wantErr) {
			t.Errorf("%s: want %v, got %v", tc.name, tc.wantErr, err)
			continue
		}
		if errors.As(err, &stale) {
			if stale.Head.BuildID != f.prodBuild || stale.Head.By != "owner@sti-th.com" || stale.NoBase != tc.noBase || stale.ApplicationName != "leave" {
				t.Errorf("%s: %+v", tc.name, stale)
			}
		}
	}
	if err := f.svc.CheckBase(ctx, f.owner, "app-missing", ""); err != nil {
		t.Errorf("an application that doesn't exist is left to the build: %v", err)
	}
}

func TestCheckBaseRefusesWhileACoworkerBuilds(t *testing.T) {
	f := newSourceFixture(t)
	ctx := context.Background()
	f.builds.builds = append(f.builds.builds, domain.Build{ID: "b-running", ApplicationID: f.parentID, TriggeredBy: f.owner.ID,
		Status: domain.BuildInProgress, StartedAt: time.Date(2026, 11, 6, 9, 30, 0, 0, time.UTC)})
	var stale *domain.StaleBaseError
	err := f.svc.CheckBase(ctx, f.copyOwner, f.copyID, f.prodBuild)
	if !errors.As(err, &stale) || !stale.Building || stale.Head.BuildID != "b-running" {
		t.Fatalf("want a building refusal, got %v", err)
	}
	if err := f.svc.CheckBase(ctx, f.owner, f.parentID, f.prodBuild); err != nil {
		t.Errorf("one's own running build doesn't refuse: %v", err)
	}
}

func TestHeadIsForCoworkers(t *testing.T) {
	f := newSourceFixture(t)
	ctx := context.Background()
	info, err := f.svc.Head(ctx, f.copyOwner, f.copyID)
	if err != nil {
		t.Fatal(err)
	}
	if info.ApplicationID != f.parentID || info.Head == nil || info.Head.BuildID != f.prodBuild || info.Head.By != "owner@sti-th.com" || info.Mine != nil {
		t.Errorf("copy owner: %+v head=%+v mine=%+v", info, info.Head, info.Mine)
	}
	if len(info.Coworkers) != 2 {
		t.Errorf("coworkers: %+v", info.Coworkers)
	}
	info, err = f.svc.Head(ctx, f.owner, f.parentID)
	if err != nil || info.Mine == nil || info.Mine.BuildID != f.prodBuild {
		t.Errorf("owner's own: %v %+v", err, info.Mine)
	}
	for _, who := range []domain.User{f.admin, f.approver, f.stranger} {
		if _, err := f.svc.Head(ctx, who, f.parentID); !errors.Is(err, service.ErrNotACoworker) {
			t.Errorf("%s: want ErrNotACoworker, got %v", who.Email, err)
		}
	}
}

func TestAnnounceNewVersionTellsTheOtherCoworkers(t *testing.T) {
	f := newSourceFixture(t)
	ctx := context.Background()
	notes := newFakeNotificationRecorder()
	f.svc.SetNotifier(notes)
	since := time.Date(2026, 11, 6, 10, 0, 0, 0, time.UTC)
	f.svc.AnnounceNewVersion(ctx, f.copyOwner, f.copyID, since)
	if n := len(notes.allUserCalls()); n != 0 {
		t.Fatalf("no build since then: want no notification, got %d", n)
	}
	f.builds.builds = append(f.builds.builds, domain.Build{ID: "b-new", ApplicationID: f.copyID, TriggeredBy: f.copyOwner.ID,
		Status: domain.BuildSucceeded, StartedAt: since.Add(time.Second)})
	f.svc.AnnounceNewVersion(ctx, f.copyOwner, f.copyID, since)
	calls := notes.allUserCalls()
	if len(calls) != 1 || calls[0].RecipientUserID != f.owner.ID || calls[0].Category != domain.NotificationCoworking ||
		calls[0].ResourceID != f.parentID {
		t.Fatalf("want one notification to the owner, got %+v", calls)
	}
}

// fakeRequestRepo keeps requests in memory.
type fakeRequestRepo struct {
	byID  map[string]domain.AppRequest
	order []string
}

func newFakeRequestRepo() *fakeRequestRepo {
	return &fakeRequestRepo{byID: map[string]domain.AppRequest{}}
}

func (r *fakeRequestRepo) Create(_ context.Context, applicationID, raisedBy, assigneeID string, n domain.NewAppRequest) (domain.AppRequest, error) {
	id := "req-" + string(rune('a'+len(r.order)))
	q := domain.AppRequest{ID: id, ApplicationID: applicationID, ApplicationName: "leave", Status: domain.RequestOpen,
		Title: n.Title, Detail: n.Detail, Page: n.Page, RaisedBy: raisedBy, AssigneeID: assigneeID}
	r.byID[id] = q
	r.order = append(r.order, id)
	return q, nil
}

func (r *fakeRequestRepo) Get(_ context.Context, id string) (domain.AppRequest, error) {
	q, ok := r.byID[id]
	if !ok {
		return domain.AppRequest{}, domain.ErrNotFound
	}
	return q, nil
}

func (r *fakeRequestRepo) ListForApplication(_ context.Context, applicationID string, activeOnly bool) ([]domain.AppRequest, error) {
	out := []domain.AppRequest{}
	for _, id := range r.order {
		if q := r.byID[id]; q.ApplicationID == applicationID && (!activeOnly || q.Status.Active()) {
			out = append(out, q)
		}
	}
	return out, nil
}

func (r *fakeRequestRepo) ListWaitingFor(_ context.Context, userID string) ([]domain.AppRequest, error) {
	out := []domain.AppRequest{}
	for _, id := range r.order {
		if q := r.byID[id]; q.Status.Active() && (q.AssigneeID == userID || (q.AssigneeID == "" && q.RaisedBy != userID)) {
			out = append(out, q)
		}
	}
	return out, nil
}

func (r *fakeRequestRepo) Transition(_ context.Context, id string, from []domain.RequestStatus, to domain.RequestStatus, actorID, note string) (domain.AppRequest, error) {
	q, ok := r.byID[id]
	if !ok {
		return domain.AppRequest{}, domain.ErrNotFound
	}
	allowed := false
	for _, s := range from {
		allowed = allowed || q.Status == s
	}
	if !allowed {
		return domain.AppRequest{}, domain.ErrRequestTransition
	}
	q.Status = to
	switch to {
	case domain.RequestInProgress:
		if q.AssigneeID == "" {
			q.AssigneeID = actorID
		}
	case domain.RequestDone, domain.RequestDismissed:
		q.ResolutionNote = note
	case domain.RequestOpen:
		q.ResolutionNote = ""
	}
	r.byID[id] = q
	return q, nil
}

func TestRequestsBetweenCoworkers(t *testing.T) {
	f := newSourceFixture(t)
	ctx := context.Background()
	repo := newFakeRequestRepo()
	notes := newFakeNotificationRecorder()
	audit := newFakeAuditRecorder()
	svc := service.NewRequestService(repo, f.svc, notes, audit)

	// Only co-workers raise, for a co-worker or anyone.
	for _, who := range []domain.User{f.stranger, f.admin, f.approver} {
		if _, err := svc.Raise(ctx, who, f.parentID, domain.NewAppRequest{Title: "x"}); !errors.Is(err, service.ErrNotACoworker) {
			t.Errorf("%s raising: want ErrNotACoworker, got %v", who.Email, err)
		}
	}
	if _, err := svc.Raise(ctx, f.owner, f.parentID, domain.NewAppRequest{Title: "x", AssigneeEmail: "stranger@sti-th.com"}); !errors.Is(err, domain.ErrAssigneeNotCoworker) {
		t.Errorf("for a stranger: want ErrAssigneeNotCoworker, got %v", err)
	}
	if _, err := svc.Raise(ctx, f.owner, f.parentID, domain.NewAppRequest{Title: "  "}); !errors.Is(err, domain.ErrRequestTitleRequired) {
		t.Errorf("no title: %v", err)
	}
	q, err := svc.Raise(ctx, f.owner, f.copyID, domain.NewAppRequest{Title: "The dashboard looks off", Page: "/leave/dashboard",
		AssigneeEmail: " COPY@sti-th.com "})
	if err != nil {
		t.Fatal(err)
	}
	if q.ApplicationID != f.parentID || q.AssigneeID != f.copyOwner.ID {
		t.Fatalf("raised on the dev copy belongs to the application, for copy@: %+v", q)
	}
	if c := notes.allUserCalls(); len(c) != 1 || c[0].RecipientUserID != f.copyOwner.ID || c[0].Category != domain.NotificationCoworking {
		t.Fatalf("the assignee is told: %+v", c)
	}
	waiting, _ := svc.Waiting(ctx, f.copyOwner)
	if len(waiting) != 1 || waiting[0].ID != q.ID {
		t.Errorf("waiting for copy@: %+v", waiting)
	}
	if _, err := svc.ForApplication(ctx, f.stranger, f.parentID, false); !errors.Is(err, service.ErrNotACoworker) {
		t.Errorf("a stranger reading: %v", err)
	}

	// Taken, done with a note, reopened.
	if _, err := svc.Move(ctx, f.copyOwner, f.parentID, q.ID, domain.RequestInProgress, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.Move(ctx, f.copyOwner, f.parentID, q.ID, domain.RequestDone, " "); !errors.Is(err, domain.ErrRequestNoteRequired) {
		t.Errorf("done without a note: %v", err)
	}
	done, err := svc.Move(ctx, f.copyOwner, f.copyID, q.ID, domain.RequestDone, "new chart colours, deployed to dev")
	if err != nil || done.Status != domain.RequestDone {
		t.Fatalf("done: %v %+v", err, done)
	}
	last := notes.allUserCalls()[len(notes.allUserCalls())-1]
	if last.RecipientUserID != f.owner.ID {
		t.Errorf("the raiser hears it's done: %+v", last)
	}
	if _, err := svc.Move(ctx, f.copyOwner, f.parentID, q.ID, domain.RequestDone, "again"); !errors.Is(err, domain.ErrRequestTransition) {
		t.Errorf("done twice: %v", err)
	}
	if r, err := svc.Move(ctx, f.owner, f.parentID, q.ID, domain.RequestOpen, "the legend still overlaps"); err != nil || r.Status != domain.RequestOpen {
		t.Errorf("reopen: %v %+v", err, r)
	}
	if _, err := svc.Move(ctx, f.owner, f.parentID, q.ID, "closed", "x"); !errors.Is(err, domain.ErrRequestStatus) {
		t.Errorf("unknown status: %v", err)
	}
	if _, err := svc.Move(ctx, f.owner, f.parentID, "req-zzz", domain.RequestInProgress, ""); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown request: %v", err)
	}
	if n := len(audit.entries); n != 4 {
		t.Errorf("raise, start, done and reopen audited: %d", n)
	}
}
