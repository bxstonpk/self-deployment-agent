package service_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

// fakeConcernRepo keeps concerns in memory, with the same transition rule
// as the real one: a move only from one of the allowed statuses.
type fakeConcernRepo struct {
	mu    sync.Mutex
	byID  map[string]domain.AdminConcern
	order []string
	names map[string]string
	clock time.Time
}

func newFakeConcernRepo(names map[string]string) *fakeConcernRepo {
	return &fakeConcernRepo{byID: map[string]domain.AdminConcern{}, names: names,
		clock: time.Date(2026, 12, 12, 9, 0, 0, 0, time.UTC)}
}

func (f *fakeConcernRepo) tick() time.Time {
	f.clock = f.clock.Add(time.Minute)
	return f.clock
}

func (f *fakeConcernRepo) Create(_ context.Context, applicationID, raisedBy string, n domain.NewAdminConcern) (domain.AdminConcern, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.tick()
	c := domain.AdminConcern{
		ID: fmt.Sprintf("concern-%d", len(f.order)+1), ApplicationID: applicationID, ApplicationName: f.names[applicationID],
		Severity: n.Severity, Status: domain.ConcernOpen, Title: n.Title, Detail: n.Detail,
		Environment: n.Environment, Service: n.Service, Method: n.Method, Route: n.Route, Evidence: n.Evidence,
		RaisedBy: raisedBy, RaisedByEmail: "admin@sti-th.com", RaisedAt: now, UpdatedAt: now,
	}
	f.byID[c.ID] = c
	f.order = append(f.order, c.ID)
	return c, nil
}

func (f *fakeConcernRepo) Get(_ context.Context, id string) (domain.AdminConcern, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.byID[id]
	if !ok {
		return domain.AdminConcern{}, domain.ErrNotFound
	}
	return c, nil
}

func (f *fakeConcernRepo) ListForApplication(_ context.Context, applicationID string, activeOnly bool) ([]domain.AdminConcern, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []domain.AdminConcern{}
	for i := len(f.order) - 1; i >= 0; i-- {
		c := f.byID[f.order[i]]
		if c.ApplicationID == applicationID && (!activeOnly || c.Status.Active()) {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeConcernRepo) List(_ context.Context, status domain.ConcernStatus, limit int) ([]domain.AdminConcern, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := []domain.AdminConcern{}
	for i := len(f.order) - 1; i >= 0 && len(out) < limit; i-- {
		c := f.byID[f.order[i]]
		if status == "" || c.Status == status {
			out = append(out, c)
		}
	}
	return out, nil
}

func (f *fakeConcernRepo) Transition(_ context.Context, id string, from []domain.ConcernStatus, to domain.ConcernStatus, actorID, note string) (domain.AdminConcern, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	c, ok := f.byID[id]
	if !ok {
		return domain.AdminConcern{}, domain.ErrNotFound
	}
	allowed := false
	for _, s := range from {
		allowed = allowed || c.Status == s
	}
	if !allowed {
		return domain.AdminConcern{}, domain.ErrConcernTransition
	}
	now := f.tick()
	switch to {
	case domain.ConcernAcknowledged:
		c.AcknowledgedByEmail, c.AcknowledgedAt = actorID, &now
	case domain.ConcernFixed:
		c.FixedByEmail, c.FixedAt, c.FixNote = actorID, &now, note
	case domain.ConcernClosed:
		c.ClosedByEmail, c.ClosedAt, c.CloseNote = actorID, &now, note
	case domain.ConcernOpen:
		c.AcknowledgedAt, c.FixedAt, c.ClosedAt, c.FixNote, c.CloseNote = nil, nil, nil, "", note
	}
	c.Status, c.UpdatedAt = to, now
	f.byID[id] = c
	return c, nil
}

var (
	concernAdmin = domain.User{ID: "admin-1", Email: "admin@sti-th.com"}
	concernOwner = domain.User{ID: "owner-1", Email: "somchai@sti-th.com"}
	concernOther = domain.User{ID: "other-1", Email: "other@sti-th.com"}
)

type concernFixture struct {
	svc    *service.ConcernService
	repo   *fakeConcernRepo
	notify *fakeNotificationRecorder
	audit  *fakeAuditRecorder
}

// app-1 "overtime" owned by owner-1, with its dev copy app-1-dev.
func newConcerns(t *testing.T) concernFixture {
	t.Helper()
	app := validatedApp("app-1", "overtime")
	dev := validatedApp("app-1-dev", "overtime-dev")
	apps := newFakeLifecycleRepo(app)
	apps.apps[dev.ID] = dev
	owners := newFakeOwnerRepo()
	for _, id := range []string{app.ID, dev.ID} {
		owners.owners[id] = []domain.ApplicationOwner{{ApplicationID: id, UserID: concernOwner.ID,
			OwnershipRole: domain.OwnerRolePrimary, Status: "active"}}
	}
	repo := newFakeConcernRepo(map[string]string{app.ID: app.Name})
	notify, audit := newFakeNotificationRecorder(), newFakeAuditRecorder()
	svc := service.NewConcernService(repo, apps, owners, fakeGovernanceAdmins{}, notify, audit)
	svc.SetDevCopies(fakeParents{dev.ID: app.ID})
	return concernFixture{svc: svc, repo: repo, notify: notify, audit: audit}
}

func blockingRoute() domain.NewAdminConcern {
	return domain.NewAdminConcern{Severity: domain.ConcernBlocking, Title: "  Orders fail  ", Detail: "500s since Monday",
		Environment: "production", Service: "api", Method: "post", Route: "orders/:id", Evidence: "37 x 500 in 24 h"}
}

func TestRaiseConcern_AnAdministratorRaisesItAndTheOwnersAreTold(t *testing.T) {
	f := newConcerns(t)
	c, err := f.svc.Raise(context.Background(), concernAdmin, "app-1", blockingRoute())
	if err != nil {
		t.Fatalf("raise: %v", err)
	}
	if c.Title != "Orders fail" || c.Method != "POST" || c.Route != "/orders/:id" || c.Status != domain.ConcernOpen {
		t.Errorf("concern = %+v", c)
	}
	if got := c.Where(); got != "POST /api/orders/:id (production)" {
		t.Errorf("Where() = %q", got)
	}
	calls := f.notify.all()
	if len(calls) != 1 || calls[0].ApplicationID != "app-1" || calls[0].Category != domain.NotificationAdminConcern ||
		!strings.Contains(calls[0].Detail, "blocks production deployments") || !strings.Contains(calls[0].Detail, "get_admin_concerns") {
		t.Errorf("notifications = %+v", calls)
	}
	if len(f.audit.entries) != 1 || f.audit.entries[0].Action != service.AuditActionConcernRaise {
		t.Errorf("audit = %+v", f.audit.entries)
	}
}

func TestRaiseConcern_OnlyAnAdministrator_AndATitleAndAKnownSeverity(t *testing.T) {
	f := newConcerns(t)
	if _, err := f.svc.Raise(context.Background(), concernOwner, "app-1", blockingRoute()); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("owner raising: %v", err)
	}
	if _, err := f.svc.Raise(context.Background(), concernAdmin, "app-1", domain.NewAdminConcern{Title: " "}); !errors.Is(err, domain.ErrConcernTitleRequired) {
		t.Errorf("no title: %v", err)
	}
	if _, err := f.svc.Raise(context.Background(), concernAdmin, "app-1", domain.NewAdminConcern{Title: "x", Severity: "urgent"}); !errors.Is(err, domain.ErrConcernSeverity) {
		t.Errorf("bad severity: %v", err)
	}
	c, err := f.svc.Raise(context.Background(), concernAdmin, "app-1", domain.NewAdminConcern{Title: "slow pages"})
	if err != nil || c.Severity != domain.ConcernAdvisory {
		t.Errorf("default severity: %+v %v", c, err)
	}
}

func TestRaiseConcern_OnADevCopyBelongsToItsApplication(t *testing.T) {
	f := newConcerns(t)
	c, err := f.svc.Raise(context.Background(), concernAdmin, "app-1-dev", domain.NewAdminConcern{Title: "errors on dev"})
	if err != nil {
		t.Fatal(err)
	}
	if c.ApplicationID != "app-1" || c.Environment != "dev" {
		t.Errorf("concern = %+v", c)
	}
	// The owners' AI asks with whichever id it works on.
	for _, id := range []string{"app-1", "app-1-dev"} {
		got, err := f.svc.ForApplication(context.Background(), concernOwner, id, false)
		if err != nil || len(got) != 1 {
			t.Errorf("for %s: %v %v", id, got, err)
		}
	}
}

func TestConcernsForApplication_OwnersAndAdministratorsOnly_ActiveByDefault(t *testing.T) {
	f := newConcerns(t)
	open, _ := f.svc.Raise(context.Background(), concernAdmin, "app-1", blockingRoute())
	closed, _ := f.svc.Raise(context.Background(), concernAdmin, "app-1", domain.NewAdminConcern{Title: "old"})
	if _, err := f.svc.Close(context.Background(), concernAdmin, closed.ID, "done"); err != nil {
		t.Fatal(err)
	}
	active, err := f.svc.ForApplication(context.Background(), concernOwner, "app-1", false)
	if err != nil || len(active) != 1 || active[0].ID != open.ID {
		t.Errorf("active = %+v %v", active, err)
	}
	all, _ := f.svc.ForApplication(context.Background(), concernAdmin, "app-1", true)
	if len(all) != 2 {
		t.Errorf("all = %d", len(all))
	}
	if _, err := f.svc.ForApplication(context.Background(), concernOther, "app-1", false); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("someone else: %v", err)
	}
}

func TestConcern_AcknowledgedByTheOwnersThenFixedWithANote(t *testing.T) {
	f := newConcerns(t)
	c, _ := f.svc.Raise(context.Background(), concernAdmin, "app-1", blockingRoute())

	// An administrator who doesn't own it can't speak for the owners.
	if _, err := f.svc.Acknowledge(context.Background(), concernAdmin, "app-1", c.ID); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("admin acknowledging: %v", err)
	}
	for i := 0; i < 2; i++ { // twice is harmless
		got, err := f.svc.Acknowledge(context.Background(), concernOwner, "app-1-dev", c.ID)
		if err != nil || got.Status != domain.ConcernAcknowledged {
			t.Fatalf("acknowledge #%d: %+v %v", i+1, got, err)
		}
	}
	if err := f.svc.BlockingFor(context.Background(), "app-1"); !errors.Is(err, domain.ErrBlockingConcerns) {
		t.Errorf("acknowledged still blocks: %v", err)
	}

	if _, err := f.svc.MarkFixed(context.Background(), concernOwner, "app-1", c.ID, "  "); !errors.Is(err, domain.ErrConcernFixNote) {
		t.Errorf("fixed without a note: %v", err)
	}
	fixed, err := f.svc.MarkFixed(context.Background(), concernOwner, "app-1", c.ID, "retry on deadlock")
	if err != nil || fixed.Status != domain.ConcernFixed || fixed.FixNote != "retry on deadlock" {
		t.Fatalf("fixed: %+v %v", fixed, err)
	}
	if err := f.svc.BlockingFor(context.Background(), "app-1"); err != nil {
		t.Errorf("fixed still blocks: %v", err)
	}
	users := f.notify.allUserCalls()
	if len(users) != 1 || users[0].RecipientUserID != "admin-1" || !strings.Contains(users[0].Detail, "retry on deadlock") {
		t.Errorf("administrators told: %+v", users)
	}
	if _, err := f.svc.Acknowledge(context.Background(), concernOwner, "app-1", c.ID); !errors.Is(err, domain.ErrConcernTransition) {
		t.Errorf("acknowledging a fixed one: %v", err)
	}
}

func TestConcern_ClosedAndReopenedByAdministratorsOnly(t *testing.T) {
	f := newConcerns(t)
	c, _ := f.svc.Raise(context.Background(), concernAdmin, "app-1", blockingRoute())
	if _, err := f.svc.Reopen(context.Background(), concernAdmin, c.ID, ""); !errors.Is(err, domain.ErrConcernTransition) {
		t.Errorf("reopening an open one: %v", err)
	}
	if _, err := f.svc.Close(context.Background(), concernOwner, c.ID, ""); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("owner closing: %v", err)
	}
	if _, err := f.svc.Close(context.Background(), concernAdmin, c.ID, "false alarm"); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.BlockingFor(context.Background(), "app-1"); err != nil {
		t.Errorf("closed still blocks: %v", err)
	}
	reopened, err := f.svc.Reopen(context.Background(), concernAdmin, c.ID, "it's back")
	if err != nil || reopened.Status != domain.ConcernOpen {
		t.Fatalf("reopen: %+v %v", reopened, err)
	}
	if err := f.svc.BlockingFor(context.Background(), "app-1"); !errors.Is(err, domain.ErrBlockingConcerns) {
		t.Errorf("reopened doesn't block: %v", err)
	}
	last := f.notify.all()[len(f.notify.all())-1]
	if !strings.Contains(last.Detail, "blocks production deployments again") {
		t.Errorf("owners told: %q", last.Detail)
	}
}

func TestBlockingFor_ListsOnlyActiveBlockingOnes(t *testing.T) {
	f := newConcerns(t)
	_, _ = f.svc.Raise(context.Background(), concernAdmin, "app-1", domain.NewAdminConcern{Title: "advisory only"})
	if err := f.svc.BlockingFor(context.Background(), "app-1"); err != nil {
		t.Errorf("advisory blocks: %v", err)
	}
	b, _ := f.svc.Raise(context.Background(), concernAdmin, "app-1", blockingRoute())
	err := f.svc.BlockingFor(context.Background(), "app-1")
	var blocked *domain.BlockingConcernsError
	if !errors.As(err, &blocked) || len(blocked.Concerns) != 1 || blocked.Concerns[0].ID != b.ID {
		t.Fatalf("err = %v", err)
	}
	if msg := err.Error(); !strings.Contains(msg, b.ID) || !strings.Contains(msg, "Orders fail at POST /api/orders/:id (production)") ||
		!strings.Contains(msg, "dev is not blocked") {
		t.Errorf("message = %q", msg)
	}
}

// The deploy gate (DEC-034): production refused, dev and approval rules.

func TestInitiateDeploy_BlockingConcern_RefusesProductionNotDev(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, deployments, _, _, _ := newDeployService(app, build, "owner-1")
	f := newConcerns(t)
	svc.SetConcerns(f.svc)
	if _, err := f.svc.Raise(context.Background(), concernAdmin, "app-1", blockingRoute()); err != nil {
		t.Fatal(err)
	}

	_, err := svc.InitiateDeploy(reviewed(), "app-1", "owner-1", domain.EnvironmentProduction)
	if !errors.Is(err, domain.ErrBlockingConcerns) {
		t.Fatalf("production: %v", err)
	}
	if len(deployments.byID) != 0 {
		t.Errorf("a refused deployment was still created: %v", deployments.byID)
	}
	d, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil || d.Status != domain.DeploymentRunning {
		t.Errorf("dev: %+v %v", d, err)
	}
}

func TestDecideApproval_BlockingConcernRaisedWhileWaiting_RefusesApprovalNotRejection(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, runtime, _, _ := newDeployService(app, build, "owner-1")
	f := newConcerns(t)
	svc.SetConcerns(f.svc)
	d, err := svc.InitiateDeploy(reviewed(), "app-1", "owner-1", domain.EnvironmentProduction)
	if err != nil || d.Status != domain.DeploymentPendingApproval {
		t.Fatalf("setup: %+v %v", d, err)
	}
	if _, err := f.svc.Raise(context.Background(), concernAdmin, "app-1", blockingRoute()); err != nil {
		t.Fatal(err)
	}

	if _, err := svc.DecideApproval(context.Background(), d.ID, "owner-1", true, "ok"); !errors.Is(err, domain.ErrBlockingConcerns) {
		t.Fatalf("approve: %v", err)
	}
	if len(runtime.started) != 0 {
		t.Errorf("started anyway: %v", runtime.started)
	}
	rejected, err := svc.DecideApproval(context.Background(), d.ID, "owner-1", false, "fix the orders first")
	if err != nil || rejected.Status != domain.DeploymentRejected {
		t.Errorf("reject: %+v %v", rejected, err)
	}
}
