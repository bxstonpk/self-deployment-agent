package service_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

// fakeScheduleRepo keeps the two unique indexes of migration 0035: a run on
// the clock is recorded once, and a schedule has one running run at a time.
type fakeScheduleRepo struct {
	mu          sync.Mutex
	byDep       map[string][]domain.Schedule
	live        []domain.LiveSchedules
	runs        []domain.ScheduleRun
	interrupted int64
}

func newFakeScheduleRepo() *fakeScheduleRepo {
	return &fakeScheduleRepo{byDep: map[string][]domain.Schedule{}}
}

func (f *fakeScheduleRepo) SaveForDeployment(ctx context.Context, deploymentID, applicationID string, s []domain.Schedule) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byDep[deploymentID] = s
	return nil
}

func (f *fakeScheduleRepo) ForDeployment(ctx context.Context, deploymentID string) ([]domain.Schedule, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]domain.Schedule{}, f.byDep[deploymentID]...), nil
}

func (f *fakeScheduleRepo) Live(ctx context.Context) ([]domain.LiveSchedules, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]domain.LiveSchedules{}, f.live...), nil
}

func (f *fakeScheduleRepo) StartRun(ctx context.Context, run domain.ScheduleRun) (domain.ScheduleRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if run.Status == "" {
		run.Status = domain.ScheduleRunRunning
	}
	for _, r := range f.runs {
		if r.ApplicationID != run.ApplicationID || r.ScheduleName != run.ScheduleName {
			continue
		}
		if run.Trigger == domain.ScheduleTriggerClock && r.Trigger == domain.ScheduleTriggerClock && r.ScheduledFor.Equal(*run.ScheduledFor) {
			return domain.ScheduleRun{}, domain.ErrScheduleRunRecorded
		}
		if run.Status == domain.ScheduleRunRunning && r.Status == domain.ScheduleRunRunning {
			return domain.ScheduleRun{}, domain.ErrScheduleRunning
		}
	}
	run.ID = fmt.Sprintf("run-%d", len(f.runs)+1)
	run.StartedAt = time.Now()
	if run.Status != domain.ScheduleRunRunning {
		now := time.Now()
		run.FinishedAt = &now
	}
	f.runs = append(f.runs, run)
	return run, nil
}

func (f *fakeScheduleRepo) FinishRun(ctx context.Context, id string, status domain.ScheduleRunStatus, httpStatus *int, errText, excerpt string) (domain.ScheduleRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	for i := range f.runs {
		if f.runs[i].ID == id {
			now := time.Now()
			f.runs[i].Status, f.runs[i].HTTPStatus, f.runs[i].Error, f.runs[i].ResponseExcerpt, f.runs[i].FinishedAt =
				status, httpStatus, errText, excerpt, &now
			return f.runs[i], nil
		}
	}
	return domain.ScheduleRun{}, domain.ErrNotFound
}

func (f *fakeScheduleRepo) ListRuns(ctx context.Context, applicationID string, limit int) ([]domain.ScheduleRun, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var out []domain.ScheduleRun
	for i := len(f.runs) - 1; i >= 0; i-- {
		if f.runs[i].ApplicationID == applicationID {
			out = append(out, f.runs[i])
		}
	}
	return out, nil
}

func (f *fakeScheduleRepo) FailInterrupted(ctx context.Context) (int64, error) { return f.interrupted, nil }

func (f *fakeScheduleRepo) all() []domain.ScheduleRun {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]domain.ScheduleRun{}, f.runs...)
}

type fakeWaker struct {
	mu    sync.Mutex
	port  int
	err   error
	calls []string
}

func (f *fakeWaker) EnsureRunning(ctx context.Context, deploymentID, serviceName string) (int, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, deploymentID+"/"+serviceName)
	return f.port, f.err
}

type fakeScheduleTokens struct {
	mu     sync.Mutex
	values map[string]string
	puts   int
}

func (f *fakeScheduleTokens) PutManaged(ctx context.Context, applicationID, name, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.values[applicationID+"/"+name] = value
	f.puts++
	return nil
}

func (f *fakeScheduleTokens) ManagedValue(ctx context.Context, applicationID, name string) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	v, ok := f.values[applicationID+"/"+name]
	if !ok {
		return "", domain.ErrSecretNotFound
	}
	return v, nil
}

type fakeRunningDeployments map[string]domain.Deployment

func (f fakeRunningDeployments) CurrentRunning(ctx context.Context, applicationID string) (domain.Deployment, error) {
	d, ok := f[applicationID]
	if !ok {
		return domain.Deployment{}, domain.ErrNoRunningDeployment
	}
	return d, nil
}

// scheduledRequest is what the application saw.
type scheduledRequest struct {
	Method, Path, Token, Name, Run string
}

type scheduleFixture struct {
	svc    *service.ScheduleService
	repo   *fakeScheduleRepo
	waker  *fakeWaker
	tokens *fakeScheduleTokens
	notify *fakeNotificationRecorder
	audit  *fakeAuditRecorder
	deps   fakeRunningDeployments
	now    time.Time

	mu       sync.Mutex
	seen     []scheduledRequest
	answer   func(w http.ResponseWriter)
	release  chan struct{}
}

var nightly = domain.Schedule{Name: "nightly", Cron: "0 0 * * *", Timezone: "Asia/Bangkok", Service: "api",
	Method: "POST", Path: "/jobs/nightly", Timeout: time.Minute}

// app-1 owned by owner-1 runs production deployment dep-1, with "nightly";
// app-1-dev runs dev deployment dep-dev. The clock reads 00:01 in Bangkok.
func newSchedules(t *testing.T) *scheduleFixture {
	t.Helper()
	f := &scheduleFixture{answer: func(w http.ResponseWriter) { _, _ = io.WriteString(w, `{"imported":42}`) }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.seen = append(f.seen, scheduledRequest{r.Method, r.URL.Path, r.Header.Get(domain.ScheduleTokenHeader),
			r.Header.Get(domain.ScheduleNameHeader), r.Header.Get(domain.ScheduleRunHeader)})
		answer, release := f.answer, f.release
		f.mu.Unlock()
		if release != nil {
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		answer(w)
	}))
	t.Cleanup(srv.Close)
	host, portText, _ := net.SplitHostPort(strings.TrimPrefix(srv.URL, "http://"))
	port, _ := strconv.Atoi(portText)

	app, dev := validatedApp("app-1", "overtime"), validatedApp("app-1-dev", "overtime-dev")
	apps := newFakeLifecycleRepo(app)
	apps.apps[dev.ID] = dev
	owners := newFakeOwnerRepo()
	for _, id := range []string{app.ID, dev.ID} {
		owners.owners[id] = []domain.ApplicationOwner{{ApplicationID: id, UserID: concernOwner.ID,
			OwnershipRole: domain.OwnerRolePrimary, Status: "active"}}
	}
	f.repo = newFakeScheduleRepo()
	f.repo.byDep["dep-1"] = []domain.Schedule{nightly}
	f.repo.byDep["dep-dev"] = []domain.Schedule{nightly}
	f.repo.live = []domain.LiveSchedules{
		{ApplicationID: app.ID, ApplicationName: app.Name, DeploymentID: "dep-1", Environment: "production",
			Schedules: []domain.Schedule{nightly}, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)},
		{ApplicationID: dev.ID, ApplicationName: dev.Name, DeploymentID: "dep-dev", Environment: "dev",
			Schedules: []domain.Schedule{nightly}, Since: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)},
	}
	f.deps = fakeRunningDeployments{
		app.ID: {ID: "dep-1", ApplicationID: app.ID, Environment: domain.EnvironmentProduction},
		dev.ID: {ID: "dep-dev", ApplicationID: dev.ID, Environment: domain.EnvironmentDev},
	}
	f.waker = &fakeWaker{port: port}
	f.tokens = &fakeScheduleTokens{values: map[string]string{}}
	f.notify, f.audit = newFakeNotificationRecorder(), newFakeAuditRecorder()
	f.now = time.Date(2026, 12, 13, 17, 1, 0, 0, time.UTC) // 00:01 on the 14th in Bangkok
	f.svc = service.NewScheduleService(f.repo, apps, owners, f.deps, f.waker, f.tokens, f.notify, f.audit)
	f.svc.SetAdmins(fakeGovernanceAdmins{})
	f.svc.SetUpstream(host, func() time.Time { return f.now })
	return f
}

func (f *scheduleFixture) requests() []scheduledRequest {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]scheduledRequest{}, f.seen...)
}

func TestScheduleTick_RunsAProductionScheduleOnceWithTheToken(t *testing.T) {
	f := newSchedules(t)
	n, err := f.svc.Tick(context.Background())
	if err != nil || n != 1 {
		t.Fatalf("tick = %d, %v", n, err)
	}
	f.svc.Wait()
	// The next tick, a minute later, finds midnight's run already recorded.
	f.now = f.now.Add(time.Minute)
	if n, _ := f.svc.Tick(context.Background()); n != 0 {
		t.Errorf("second tick started %d", n)
	}
	f.svc.Wait()

	runs := f.repo.all()
	if len(runs) != 1 {
		t.Fatalf("runs = %+v", runs)
	}
	r := runs[0]
	if r.ApplicationID != "app-1" || r.Trigger != domain.ScheduleTriggerClock || r.Status != domain.ScheduleRunSucceeded ||
		r.HTTPStatus == nil || *r.HTTPStatus != 200 || r.ResponseExcerpt != `{"imported":42}` ||
		!r.ScheduledFor.Equal(time.Date(2026, 12, 13, 17, 0, 0, 0, time.UTC)) {
		t.Errorf("run = %+v", r)
	}
	seen := f.requests()
	token := f.tokens.values["app-1/"+domain.ScheduleTokenSecret]
	if len(seen) != 1 || seen[0] != (scheduledRequest{"POST", "/jobs/nightly", token, "nightly", r.ID}) || len(token) < 40 {
		t.Errorf("the application saw %+v (token %q)", seen, token)
	}
	if len(f.waker.calls) == 0 || f.waker.calls[0] != "dep-1/api" {
		t.Errorf("woke %v", f.waker.calls)
	}
	if len(f.notify.all()) != 0 {
		t.Errorf("a successful run notified: %+v", f.notify.all())
	}
}

func TestScheduleTick_DevCopiesRunOnlyOnRequest(t *testing.T) {
	f := newSchedules(t)
	f.repo.live = f.repo.live[1:] // only the dev copy
	if n, _ := f.svc.Tick(context.Background()); n != 0 {
		t.Errorf("a dev copy ran on the clock")
	}
}

func TestScheduleTick_NothingDueBeforeTheSchedulesWereRecorded(t *testing.T) {
	f := newSchedules(t)
	// Deployed at 00:00:30, after midnight's run was due.
	f.repo.live[0].Since = time.Date(2026, 12, 13, 17, 0, 30, 0, time.UTC)
	if n, _ := f.svc.Tick(context.Background()); n != 0 {
		t.Errorf("a run from before the deployment started")
	}
}

func TestScheduleTick_ARunTooLateIsNotCaughtUp(t *testing.T) {
	f := newSchedules(t)
	f.now = f.now.Add(15 * time.Minute) // platform-api was down over midnight for 16 minutes
	if n, _ := f.svc.Tick(context.Background()); n != 0 {
		t.Errorf("caught up a run 16 minutes late")
	}
}

func TestScheduleTick_ARunWhileThePreviousIsStillGoingIsSkipped(t *testing.T) {
	f := newSchedules(t)
	every5 := nightly
	every5.Name, every5.Cron = "often", "*/5 * * * *"
	f.repo.live[0].Schedules = []domain.Schedule{every5}
	f.release = make(chan struct{})
	f.now = time.Date(2026, 12, 13, 17, 0, 10, 0, time.UTC)
	if n, _ := f.svc.Tick(context.Background()); n != 1 {
		t.Fatalf("first tick started %d", n)
	}
	f.now = f.now.Add(5 * time.Minute)
	if n, _ := f.svc.Tick(context.Background()); n != 0 {
		t.Errorf("second tick started %d while the first still ran", n)
	}
	close(f.release)
	f.svc.Wait()
	runs := f.repo.all()
	// 16:55 was in the catch-up window too, but only the latest due run
	// (17:00) is made up.
	if len(runs) != 2 || runs[0].Status != domain.ScheduleRunSucceeded || runs[1].Status != domain.ScheduleRunSkipped ||
		!runs[0].ScheduledFor.Equal(time.Date(2026, 12, 13, 17, 0, 0, 0, time.UTC)) ||
		!runs[1].ScheduledFor.Equal(time.Date(2026, 12, 13, 17, 5, 0, 0, time.UTC)) ||
		!strings.Contains(runs[1].Error, "still running") {
		t.Errorf("runs = %+v", runs)
	}
}

func TestScheduleRun_AFailureTellsTheOwners(t *testing.T) {
	f := newSchedules(t)
	f.answer = func(w http.ResponseWriter) { w.WriteHeader(500); _, _ = io.WriteString(w, "database is down") }
	_, _ = f.svc.Tick(context.Background())
	f.svc.Wait()
	r := f.repo.all()[0]
	if r.Status != domain.ScheduleRunFailed || *r.HTTPStatus != 500 || r.ResponseExcerpt != "database is down" ||
		!strings.Contains(r.Error, "HTTP 500") {
		t.Errorf("run = %+v", r)
	}
	calls := f.notify.all()
	if len(calls) != 1 || calls[0].Category != domain.NotificationSchedule || calls[0].ApplicationID != "app-1" ||
		!strings.Contains(calls[0].Title, `"nightly" failed`) || !strings.Contains(calls[0].Detail, "POST /jobs/nightly on api") {
		t.Errorf("notifications = %+v", calls)
	}
}

func TestScheduleRun_NoAnswerInTimeIsTimedOut(t *testing.T) {
	f := newSchedules(t)
	short := nightly
	short.Timeout = 50 * time.Millisecond
	f.repo.live[0].Schedules = []domain.Schedule{short}
	f.release = make(chan struct{})
	defer close(f.release)
	_, _ = f.svc.Tick(context.Background())
	f.svc.Wait()
	r := f.repo.all()[0]
	if r.Status != domain.ScheduleRunTimedOut || r.HTTPStatus != nil || !strings.Contains(r.Error, "timeout") {
		t.Errorf("run = %+v", r)
	}
	if calls := f.notify.all(); len(calls) != 1 || !strings.Contains(calls[0].Title, "timed out") {
		t.Errorf("notifications = %+v", calls)
	}
}

func TestScheduleRun_AServiceThatWontStartFails(t *testing.T) {
	f := newSchedules(t)
	f.waker.err = errors.New("image missing")
	_, _ = f.svc.Tick(context.Background())
	f.svc.Wait()
	if r := f.repo.all()[0]; r.Status != domain.ScheduleRunFailed || !strings.Contains(r.Error, "could not start service api: image missing") {
		t.Errorf("run = %+v", r)
	}
	if len(f.requests()) != 0 {
		t.Errorf("called an application that didn't start")
	}
}

func TestRunNow_AnOwnerRunsTheDevCopysSchedule(t *testing.T) {
	f := newSchedules(t)
	run, err := f.svc.RunNow(context.Background(), concernOwner, "app-1-dev", "nightly")
	if err != nil {
		t.Fatalf("run now: %v", err)
	}
	f.svc.Wait()
	r := f.repo.all()[0]
	if run.Trigger != domain.ScheduleTriggerManual || run.Environment != "dev" || run.RequestedBy != concernOwner.ID ||
		r.Status != domain.ScheduleRunSucceeded || r.ScheduledFor != nil {
		t.Errorf("run = %+v, stored %+v", run, r)
	}
	if got := f.waker.calls[0]; got != "dep-dev/api" {
		t.Errorf("woke %s", got)
	}
	entries := f.audit.all()
	if len(entries) != 1 || entries[0].Action != service.AuditActionScheduleRun || entries[0].ResourceID != "app-1-dev" {
		t.Errorf("audit = %+v", entries)
	}
	// The dev copy has its own token, not production's.
	if f.tokens.values["app-1-dev/"+domain.ScheduleTokenSecret] == "" || f.tokens.values["app-1/"+domain.ScheduleTokenSecret] != "" {
		t.Errorf("tokens = %v", f.tokens.values)
	}
}

func TestRunNow_IsRefusedFittingly(t *testing.T) {
	f := newSchedules(t)
	ctx := context.Background()
	if _, err := f.svc.RunNow(ctx, concernOther, "app-1", "nightly"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("not an owner: %v", err)
	}
	if _, err := f.svc.RunNow(ctx, concernAdmin, "app-1", "nightly"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("an administrator who isn't an owner: %v", err)
	}
	if _, err := f.svc.RunNow(ctx, concernOwner, "app-1", "weekly"); !errors.Is(err, domain.ErrScheduleNotFound) {
		t.Errorf("unknown schedule: %v", err)
	}
	if _, err := f.svc.RunNow(ctx, concernOwner, "missing", "nightly"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown application: %v", err)
	}
	f.release = make(chan struct{})
	if _, err := f.svc.RunNow(ctx, concernOwner, "app-1", "nightly"); err != nil {
		t.Fatalf("first: %v", err)
	}
	if _, err := f.svc.RunNow(ctx, concernOwner, "app-1", "nightly"); !errors.Is(err, domain.ErrScheduleRunning) {
		t.Errorf("while running: %v", err)
	}
	close(f.release)
	f.svc.Wait()
}

func TestRunNow_NeedsARunningDeployment(t *testing.T) {
	f := newSchedules(t)
	delete(f.deps, "app-1") // suspended, say
	if _, err := f.svc.RunNow(context.Background(), concernOwner, "app-1", "nightly"); !errors.Is(err, domain.ErrScheduleNoDeploy) {
		t.Errorf("err = %v", err)
	}
	if o, err := f.svc.Overview(context.Background(), concernOwner, "app-1"); err != nil || len(o.Schedules) != 0 || o.OnTheClock {
		t.Errorf("overview = %+v, %v", o, err)
	}
}

func TestScheduleOverview_ShowsTheNextRunInProductionOnly(t *testing.T) {
	f := newSchedules(t)
	prod, err := f.svc.Overview(context.Background(), concernOwner, "app-1")
	if err != nil {
		t.Fatalf("overview: %v", err)
	}
	if !prod.OnTheClock || len(prod.Schedules) != 1 || prod.Schedules[0].TimeoutSeconds != 60 || prod.Schedules[0].NextRunAt == nil ||
		!prod.Schedules[0].NextRunAt.Equal(time.Date(2026, 12, 14, 17, 0, 0, 0, time.UTC)) {
		t.Errorf("production = %+v", prod)
	}
	dev, _ := f.svc.Overview(context.Background(), concernOwner, "app-1-dev")
	if dev.OnTheClock || dev.Environment != "dev" || dev.Schedules[0].NextRunAt != nil {
		t.Errorf("dev = %+v", dev)
	}
	if _, err := f.svc.Overview(context.Background(), concernAdmin, "app-1"); err != nil {
		t.Errorf("an administrator reads it: %v", err)
	}
	if _, err := f.svc.Overview(context.Background(), concernOther, "app-1"); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("someone else: %v", err)
	}
}

func TestScheduleTokenEnv_IsMadeOnceAndKept(t *testing.T) {
	f := newSchedules(t)
	a, err := f.svc.TokenEnv(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("token: %v", err)
	}
	b, _ := f.svc.TokenEnv(context.Background(), "app-1")
	if len(a) != 1 || a[0] != b[0] || !strings.HasPrefix(a[0], domain.ScheduleTokenSecret+"=") || f.tokens.puts != 1 {
		t.Errorf("a = %v, b = %v, puts %d", a, b, f.tokens.puts)
	}
}

func TestScheduleRecord_KeepsTheParsedSchedules(t *testing.T) {
	f := newSchedules(t)
	var parsed domain.DeploymentYAML
	if err := yaml.Unmarshal([]byte(`
services:
  api: {runtime: go, port: 8080}
schedules:
  - {name: weekly, cron: "0 6 * * 1", service: api, path: /jobs/weekly}
`), &parsed); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Record(context.Background(), "dep-9", "app-1", parsed); err != nil {
		t.Fatalf("record: %v", err)
	}
	if got := f.repo.byDep["dep-9"]; len(got) != 1 || got[0].Name != "weekly" || got[0].Method != "POST" {
		t.Errorf("recorded %+v", got)
	}
	parsed.Schedules[0].Service = "worker"
	if err := f.svc.Record(context.Background(), "dep-10", "app-1", parsed); err == nil {
		t.Errorf("recorded a schedule for an undeclared service")
	}
}
