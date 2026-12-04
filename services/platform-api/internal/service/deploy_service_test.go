package service_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"testing"
	"time"

	"platform-api/internal/domain"
	"platform-api/internal/service"
)

type fakeDeploymentRepo struct {
	byID map[string]domain.Deployment
	next int
}

func newFakeDeploymentRepo() *fakeDeploymentRepo {
	return &fakeDeploymentRepo{byID: map[string]domain.Deployment{}}
}

func (f *fakeDeploymentRepo) Create(ctx context.Context, applicationID, buildID, requestedBy string, environment domain.Environment) (domain.Deployment, error) {
	f.next++
	id := "deploy-" + string(rune('a'+f.next))
	// Real Postgres timestamps at microsecond resolution, so sequential
	// inserts never tie in practice; time.Now() alone is coarse enough that
	// two Creates within the same test can land on the same instant, making
	// created_at-ordered reads (LatestForApplication, ListForApplication)
	// nondeterministic here. Offsetting by f.next keeps creation order
	// strictly increasing, matching real insert-order behavior.
	createdAt := time.Now().Add(time.Duration(f.next) * time.Millisecond)
	d := domain.Deployment{
		ID: id, ApplicationID: applicationID, BuildID: buildID, RequestedBy: requestedBy,
		Environment: environment, Status: domain.DeploymentScanning, CreatedAt: createdAt, UpdatedAt: createdAt,
	}
	f.byID[id] = d
	return d, nil
}

func (f *fakeDeploymentRepo) UpdateScanResult(ctx context.Context, deploymentID string, reports map[string]domain.ScanReport) (domain.Deployment, error) {
	d := f.byID[deploymentID]
	passed := true
	critical, high := 0, 0
	for _, r := range reports {
		if !r.Passed {
			passed = false
		}
		critical += r.CriticalCount
		high += r.HighCount
	}
	d.ScanPassed = &passed
	d.ScanCriticalCount = &critical
	d.ScanHighCount = &high
	d.ScanReports = reports
	f.byID[deploymentID] = d
	return d, nil
}

func (f *fakeDeploymentRepo) SetStatus(ctx context.Context, deploymentID string, status domain.DeploymentStatus) (domain.Deployment, error) {
	d := f.byID[deploymentID]
	d.Status = status
	f.byID[deploymentID] = d
	return d, nil
}

func (f *fakeDeploymentRepo) SetFailed(ctx context.Context, deploymentID, reason string) (domain.Deployment, error) {
	d := f.byID[deploymentID]
	d.Status = domain.DeploymentFailed
	d.FailureReason = &reason
	now := time.Now()
	d.CompletedAt = &now
	f.byID[deploymentID] = d
	return d, nil
}

func (f *fakeDeploymentRepo) SetRejected(ctx context.Context, deploymentID, reason string) (domain.Deployment, error) {
	d := f.byID[deploymentID]
	d.Status = domain.DeploymentRejected
	d.RejectionReason = &reason
	now := time.Now()
	d.CompletedAt = &now
	f.byID[deploymentID] = d
	return d, nil
}

func (f *fakeDeploymentRepo) SetRunning(ctx context.Context, deploymentID string, containers map[string]domain.RunningContainer) (domain.Deployment, error) {
	d := f.byID[deploymentID]
	d.Status = domain.DeploymentRunning
	d.Containers = containers
	now := time.Now()
	d.CompletedAt = &now
	f.byID[deploymentID] = d
	return d, nil
}

func (f *fakeDeploymentRepo) UpdateContainers(ctx context.Context, deploymentID string, containers map[string]domain.RunningContainer) (domain.Deployment, error) {
	d := f.byID[deploymentID]
	d.Containers = containers
	f.byID[deploymentID] = d
	return d, nil
}

func (f *fakeDeploymentRepo) SetSuperseded(ctx context.Context, deploymentID string) (domain.Deployment, error) {
	d := f.byID[deploymentID]
	d.Status = domain.DeploymentSuperseded
	f.byID[deploymentID] = d
	return d, nil
}

func (f *fakeDeploymentRepo) GetByID(ctx context.Context, deploymentID string) (domain.Deployment, error) {
	d, ok := f.byID[deploymentID]
	if !ok {
		return domain.Deployment{}, domain.ErrNotFound
	}
	return d, nil
}

func (f *fakeDeploymentRepo) LatestForApplication(ctx context.Context, applicationID string) (domain.Deployment, error) {
	var latest domain.Deployment
	found := false
	for _, d := range f.byID {
		if d.ApplicationID != applicationID {
			continue
		}
		if !found || d.CreatedAt.After(latest.CreatedAt) {
			latest = d
			found = true
		}
	}
	if !found {
		return domain.Deployment{}, domain.ErrNotFound
	}
	return latest, nil
}

func (f *fakeDeploymentRepo) SetDevDataSource(ctx context.Context, deploymentID, fromApplicationID, summary string) (domain.Deployment, error) {
	d := f.byID[deploymentID]
	d.DevDataFrom, d.DevDataSummary = &fromApplicationID, summary
	f.byID[deploymentID] = d
	return d, nil
}

func (f *fakeDeploymentRepo) SetDevDataCopied(ctx context.Context, deploymentID, copyError string) (domain.Deployment, error) {
	d := f.byID[deploymentID]
	d.DevDataCopyError = copyError
	if copyError == "" {
		now := time.Now()
		d.DevDataCopiedAt = &now
	}
	f.byID[deploymentID] = d
	return d, nil
}

func (f *fakeDeploymentRepo) PreviousRunning(ctx context.Context, applicationID, excludeDeploymentID string) (domain.Deployment, error) {
	for _, d := range f.byID {
		if d.ApplicationID == applicationID && d.Status == domain.DeploymentRunning && d.ID != excludeDeploymentID {
			return d, nil
		}
	}
	return domain.Deployment{}, domain.ErrNotFound
}

func (f *fakeDeploymentRepo) ListForApplication(ctx context.Context, applicationID string) ([]domain.Deployment, error) {
	var results []domain.Deployment
	for _, d := range f.byID {
		if d.ApplicationID == applicationID {
			results = append(results, d)
		}
	}
	sort.Slice(results, func(i, j int) bool { return results[i].CreatedAt.After(results[j].CreatedAt) })
	return results, nil
}

type fakeApprovalRepo struct {
	byDeployment map[string]domain.DeploymentApproval
}

func newFakeApprovalRepo() *fakeApprovalRepo {
	return &fakeApprovalRepo{byDeployment: map[string]domain.DeploymentApproval{}}
}

func (f *fakeApprovalRepo) Create(ctx context.Context, deploymentID, requestedBy string) (domain.DeploymentApproval, error) {
	a := domain.DeploymentApproval{ID: "appr-" + deploymentID, DeploymentID: deploymentID, RequestedBy: requestedBy, Decision: domain.ApprovalPending, CreatedAt: time.Now()}
	f.byDeployment[deploymentID] = a
	return a, nil
}

func (f *fakeApprovalRepo) Decide(ctx context.Context, deploymentID, decidedBy string, decision domain.ApprovalDecision, reason string) (domain.DeploymentApproval, error) {
	a := f.byDeployment[deploymentID]
	a.DecidedBy = &decidedBy
	a.Decision = decision
	a.Reason = &reason
	now := time.Now()
	a.DecidedAt = &now
	f.byDeployment[deploymentID] = a
	return a, nil
}

type fakeScanner struct {
	reportByImage map[string]domain.ScanReport
	defaultReport domain.ScanReport
	err           error
}

func newPassingScanner() *fakeScanner {
	return &fakeScanner{defaultReport: domain.ScanReport{Passed: true}}
}

func (f *fakeScanner) Scan(ctx context.Context, imageRef string) (domain.ScanReport, error) {
	if f.err != nil {
		return domain.ScanReport{}, f.err
	}
	if r, ok := f.reportByImage[imageRef]; ok {
		return r, nil
	}
	return f.defaultReport, nil
}

type fakeRuntime struct {
	startedSpecs []domain.ContainerSpec
	// startCtxErrs is each start's context error as the start ran.
	startCtxErrs   []error
	started        []string
	stopped        []string
	healthCheckErr error
	startErr       error
	// startFailsAfter makes every start fail once this many have
	// succeeded (0: never).
	startFailsAfter int
	nextPort        int
}

func newHealthyRuntime() *fakeRuntime {
	return &fakeRuntime{nextPort: 20000}
}

func (f *fakeRuntime) StartContainer(ctx context.Context, spec domain.ContainerSpec) (domain.RunningContainer, error) {
	if f.startErr != nil {
		return domain.RunningContainer{}, f.startErr
	}
	if f.startFailsAfter > 0 && len(f.started) >= f.startFailsAfter {
		return domain.RunningContainer{}, errors.New("container exited as it started")
	}
	f.startCtxErrs = append(f.startCtxErrs, ctx.Err())
	f.started = append(f.started, spec.Name)
	// Recorded so tests can assert Module N actually handed the database
	// wiring to every start path, not just the deploy one.
	f.startedSpecs = append(f.startedSpecs, spec)
	f.nextPort++
	return domain.RunningContainer{ContainerID: "container-" + spec.Name, HostPort: f.nextPort, URL: "http://localhost:0"}, nil
}

func (f *fakeRuntime) HealthCheck(ctx context.Context, url string, timeout time.Duration) error {
	return f.healthCheckErr
}

func (f *fakeRuntime) Stop(ctx context.Context, containerID string) error {
	f.stopped = append(f.stopped, containerID)
	return nil
}

type fakeScaleInitializer struct {
	initialized []string
	cleaned     []string
}

func (f *fakeScaleInitializer) InitializeForDeployment(ctx context.Context, deploymentID string, deploymentYAML string, imageRefs map[string]string, containers map[string]domain.RunningContainer) error {
	f.initialized = append(f.initialized, deploymentID)
	return nil
}

func (f *fakeScaleInitializer) CleanupForDeployment(ctx context.Context, deploymentID string) error {
	f.cleaned = append(f.cleaned, deploymentID)
	return nil
}

func newDeployService(app domain.Application, build domain.Build, ownerID string) (
	*service.DeploymentService, *fakeLifecycleRepo, *fakeDeploymentRepo, *fakeRuntime, *fakeScanner, *fakeBuildRepo,
) {
	return newDeployServiceWithDatabase(app, build, ownerID, newFakeDatabaseService())
}

// newDeployServiceWithDatabase is the same construction with the Module N
// seam left in the test's hands, so it can assert what the deploy path
// does with an application that declares a database.
func newDeployServiceWithDatabase(app domain.Application, build domain.Build, ownerID string, databases *fakeDatabaseService) (
	*service.DeploymentService, *fakeLifecycleRepo, *fakeDeploymentRepo, *fakeRuntime, *fakeScanner, *fakeBuildRepo,
) {
	apps := newFakeLifecycleRepo(app)
	owners := newFakeOwnerRepo()
	owners.owners[app.ID] = []domain.ApplicationOwner{{
		ApplicationID: app.ID, UserID: ownerID, OwnershipRole: domain.OwnerRolePrimary, Status: "active",
	}}
	builds := newFakeBuildRepo()
	builds.byID[build.ID] = build
	builds.byApp[app.ID] = build.ID
	deployments := newFakeDeploymentRepo()
	approvals := newFakeApprovalRepo()
	scanner := newPassingScanner()
	runtime := newHealthyRuntime()
	scale := &fakeScaleInitializer{}

	svc := service.NewDeploymentService(apps, owners, builds, deployments, approvals, scanner, runtime, scale, newFakeAuditRecorder(), newFakeNotificationRecorder(), databases)
	return svc, apps, deployments, runtime, scanner, builds
}

func builtApp(id, name string) (domain.Application, domain.Build) {
	app := domain.Application{
		ID: id, Name: name, LifecycleStatus: domain.StatusBuild,
		DeploymentYAMLDraft: "app:\n  name: " + name + "\n  owner: HR\nservices:\n  api:\n    runtime: go\n    port: 8080\n",
	}
	build := domain.Build{ID: "build-" + id, ApplicationID: id, Status: domain.BuildSucceeded, ImageRefs: map[string]string{"api": "platform-build/" + name + "-api:latest"}}
	return app, build
}

func TestInitiateDeploy_Dev_Success_ActivatesAndSetsRunning(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, deployments, runtime, _, _ := newDeployService(app, build, "owner-1")

	d, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Status != domain.DeploymentRunning {
		t.Errorf("expected deployment Running, got %q (failure=%v)", d.Status, d.FailureReason)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusRunning {
		t.Errorf("expected application Running, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
	if len(runtime.started) != 1 {
		t.Errorf("expected exactly one container started, got %v", runtime.started)
	}
	if deployments.byID[d.ID].Environment != domain.EnvironmentDev {
		t.Errorf("expected dev environment recorded")
	}
}

func TestInitiateDeploy_Production_PausesForApproval(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, _, runtime, _, _ := newDeployService(app, build, "owner-1")

	d, err := svc.InitiateDeploy(reviewed(), "app-1", "owner-1", domain.EnvironmentProduction)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Status != domain.DeploymentPendingApproval {
		t.Errorf("expected PendingApproval, got %q", d.Status)
	}
	if len(runtime.started) != 0 {
		t.Error("expected no containers started before approval")
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusBuild {
		t.Errorf("expected application to remain in Build state pending approval, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
}

func TestDecideApproval_Approved_ContinuesToRunning(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, _, runtime, _, _ := newDeployService(app, build, "owner-1")

	d, err := svc.InitiateDeploy(reviewed(), "app-1", "owner-1", domain.EnvironmentProduction)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	approved, err := svc.DecideApproval(context.Background(), d.ID, "owner-1", true, "looks good")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if approved.Status != domain.DeploymentRunning {
		t.Errorf("expected Running after approval, got %q", approved.Status)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusRunning {
		t.Errorf("expected application Running, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
	if len(runtime.started) != 1 {
		t.Errorf("expected container started after approval, got %v", runtime.started)
	}
}

func TestDecideApproval_Rejected_MarksFailedWithReason(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, _, runtime, _, _ := newDeployService(app, build, "owner-1")

	d, err := svc.InitiateDeploy(reviewed(), "app-1", "owner-1", domain.EnvironmentProduction)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	rejected, err := svc.DecideApproval(context.Background(), d.ID, "owner-1", false, "not ready")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rejected.Status != domain.DeploymentRejected {
		t.Errorf("expected Rejected, got %q", rejected.Status)
	}
	if rejected.RejectionReason == nil || *rejected.RejectionReason != "not ready" {
		t.Errorf("expected rejection reason recorded, got %v", rejected.RejectionReason)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusFailed {
		t.Errorf("expected application Failed (first-ever deploy rejected), got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
	if len(runtime.started) != 0 {
		t.Error("expected no containers started for a rejected deployment")
	}
}

// A rejected redeploy leaves the version already serving: the application
// is Running, so it can still be archived (it used to be left Failed).
func TestDecideApproval_RejectedWhileAnEarlierVersionServes_LeavesItRunning(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, deployments, _, _, _ := newDeployService(app, build, "owner-1")
	deployments.byID["earlier"] = domain.Deployment{ID: "earlier", ApplicationID: "app-1", Status: domain.DeploymentRunning,
		Environment: domain.EnvironmentDev}

	d, err := svc.InitiateDeploy(reviewed(), "app-1", "owner-1", domain.EnvironmentProduction)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := svc.DecideApproval(context.Background(), d.ID, "owner-1", false, "not ready"); err != nil {
		t.Fatal(err)
	}
	if got := lifecycle.apps["app-1"].LifecycleStatus; got != domain.StatusRunning {
		t.Fatalf("an earlier version still serves: want Running, got %q", got)
	}
}

func TestDecideApproval_Rejected_NotifiesOwnersOfDeploymentStatus(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, notifications := newDeployServiceWithNotifications(app, build, "owner-1")

	d, err := svc.InitiateDeploy(reviewed(), "app-1", "owner-1", domain.EnvironmentProduction)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	notifications.calls = nil // only care about the notification from the decision itself

	rejected, err := svc.DecideApproval(context.Background(), d.ID, "owner-1", false, "not ready")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	calls := notifications.all()
	if len(calls) != 1 {
		t.Fatalf("expected exactly one notification, got %d: %+v", len(calls), calls)
	}
	if calls[0].Category != domain.NotificationDeploymentStatus || calls[0].ResourceID != rejected.ID {
		t.Fatalf("unexpected notification: %+v", calls[0])
	}
	if !strings.Contains(calls[0].Detail, "not ready") {
		t.Errorf("expected the rejection reason in the notification detail, got %q", calls[0].Detail)
	}
}

func TestDecideApproval_NotPendingApproval_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, _, _, _ := newDeployService(app, build, "owner-1")

	d, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	_, err = svc.DecideApproval(context.Background(), d.ID, "owner-1", true, "")
	if !errors.Is(err, domain.ErrDeploymentNotPendingApproval) {
		t.Errorf("expected ErrDeploymentNotPendingApproval, got %v", err)
	}
}

func TestInitiateDeploy_ScanFailure_MarksDeploymentAndAppFailed(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, _, runtime, scanner, _ := newDeployService(app, build, "owner-1")
	scanner.defaultReport = domain.ScanReport{Passed: false, CriticalCount: 3}

	d, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Status != domain.DeploymentFailed {
		t.Errorf("expected Failed, got %q", d.Status)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusFailed {
		t.Errorf("expected application Failed, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
	if len(runtime.started) != 0 {
		t.Error("expected no containers started after a failed scan")
	}
}

func TestInitiateDeploy_HealthCheckFailure_FirstDeploy_MarksAppFailed(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, _, runtime, _, _ := newDeployService(app, build, "owner-1")
	runtime.healthCheckErr = errors.New("connection refused")

	d, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Status != domain.DeploymentFailed {
		t.Errorf("expected Failed, got %q", d.Status)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusFailed {
		t.Errorf("expected application Failed (no prior good version existed), got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
	if len(runtime.stopped) != 1 {
		t.Errorf("expected the failed attempt's container to be cleaned up, got %v", runtime.stopped)
	}
}

func TestInitiateDeploy_HealthCheckFailure_Redeploy_LeavesAppRunning(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, _, runtime, _, _ := newDeployService(app, build, "owner-1")

	// First deploy succeeds normally.
	if _, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev); err != nil {
		t.Fatalf("setup (first deploy): %v", err)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusRunning {
		t.Fatalf("setup: expected app Running after first deploy, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}

	// A redeploy attempt then fails its health check.
	runtime.healthCheckErr = errors.New("crash loop")
	d, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Status != domain.DeploymentFailed {
		t.Errorf("expected the redeploy attempt itself marked Failed, got %q", d.Status)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusRunning {
		t.Errorf("FR-044: a failed redeploy must not take down the currently Running version, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
}

func TestInitiateDeploy_SuccessfulRedeploy_SupersedesPreviousAndStopsItsContainers(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, deployments, runtime, _, _ := newDeployService(app, build, "owner-1")

	first, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup (first deploy): %v", err)
	}
	firstContainerID := first.Containers["api"].ContainerID

	second, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("second deploy: %v", err)
	}
	if second.Status != domain.DeploymentRunning {
		t.Fatalf("expected second deployment Running, got %q", second.Status)
	}
	if deployments.byID[first.ID].Status != domain.DeploymentSuperseded {
		t.Errorf("expected first deployment marked Superseded, got %q", deployments.byID[first.ID].Status)
	}
	found := false
	for _, stopped := range runtime.stopped {
		if stopped == firstContainerID {
			found = true
		}
	}
	if !found {
		t.Errorf("expected the superseded deployment's container to be stopped, stopped=%v", runtime.stopped)
	}
}

func TestInitiateDeploy_NoSuccessfulBuild_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	build.Status = domain.BuildFailed
	svc, _, _, _, _, _ := newDeployService(app, build, "owner-1")

	_, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if !errors.Is(err, domain.ErrNoSuccessfulBuild) {
		t.Errorf("expected ErrNoSuccessfulBuild, got %v", err)
	}
}

func TestInitiateDeploy_NonOwner_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, _, _, _ := newDeployService(app, build, "owner-1")

	_, err := svc.InitiateDeploy(context.Background(), "app-1", "stranger", domain.EnvironmentDev)
	if !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized, got %v", err)
	}
}

func TestInitiateDeploy_InvalidEnvironment_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, _, _, _ := newDeployService(app, build, "owner-1")

	_, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.Environment("staging"))
	if !errors.Is(err, domain.ErrInvalidEnvironment) {
		t.Errorf("expected ErrInvalidEnvironment, got %v", err)
	}
}

func TestInitiateDeploy_AlreadyInFlight_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, _, _, _ := newDeployService(app, build, "owner-1")

	if _, err := svc.InitiateDeploy(reviewed(), "app-1", "owner-1", domain.EnvironmentProduction); err != nil {
		t.Fatalf("setup: %v", err) // leaves a pending_approval deployment in flight
	}

	_, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if !errors.Is(err, domain.ErrDeploymentAlreadyInFlight) {
		t.Errorf("expected ErrDeploymentAlreadyInFlight, got %v", err)
	}
}

// deployASecondVersion simulates a second Build-state run producing a new
// build, then deploys it, so the test ends up with two distinct successful
// deployments (v1 now Superseded, v2 now Running) to roll back between.
func deployASecondVersion(t *testing.T, svc *service.DeploymentService, builds *fakeBuildRepo, appID, ownerID string) domain.Deployment {
	t.Helper()
	v2 := domain.Build{
		ID: "build-v2", ApplicationID: appID, Status: domain.BuildSucceeded,
		ImageRefs: map[string]string{"api": "platform-build/v2-api:latest"},
	}
	builds.byID[v2.ID] = v2
	builds.byApp[appID] = v2.ID

	d, err := svc.InitiateDeploy(context.Background(), appID, ownerID, domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup (second deploy): %v", err)
	}
	if d.Status != domain.DeploymentRunning {
		t.Fatalf("setup: expected second deployment Running, got %q (failure=%v)", d.Status, d.FailureReason)
	}
	return d
}

func TestRollback_ToSupersededVersion_ReactivatesItAndSupersedesCurrent(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, deployments, runtime, _, builds := newDeployService(app, build, "owner-1")

	v1, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup (first deploy): %v", err)
	}
	v2 := deployASecondVersion(t, svc, builds, "app-1", "owner-1")
	v2ContainerID := v2.Containers["api"].ContainerID

	rolledBack, err := svc.Rollback(context.Background(), "app-1", "owner-1", v1.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rolledBack.Status != domain.DeploymentRunning {
		t.Errorf("expected rollback deployment Running, got %q (failure=%v)", rolledBack.Status, rolledBack.FailureReason)
	}
	if rolledBack.BuildID != v1.BuildID {
		t.Errorf("expected rollback to redeploy v1's build %q, got %q", v1.BuildID, rolledBack.BuildID)
	}
	if rolledBack.ID == v1.ID {
		t.Errorf("expected rollback to create a NEW deployment record, not reuse v1's, for FR-101 auditability")
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusRunning {
		t.Errorf("expected application Running after a successful rollback, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
	if deployments.byID[v2.ID].Status != domain.DeploymentSuperseded {
		t.Errorf("expected v2 marked Superseded by the rollback, got %q", deployments.byID[v2.ID].Status)
	}
	found := false
	for _, stopped := range runtime.stopped {
		if stopped == v2ContainerID {
			found = true
		}
	}
	if !found {
		t.Errorf("expected v2's container to be stopped on rollback cutover, stopped=%v", runtime.stopped)
	}
}

func TestRollback_FromFailedApplication_Succeeds(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, _, _, _, _ := newDeployService(app, build, "owner-1")

	v1, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup (first deploy): %v", err)
	}
	// A bad forward deploy fails outright (simulated directly — FR-044 already
	// covers the case where a failed redeploy leaves a Running app untouched;
	// here we force the app to Failed to exercise rollback's OTHER valid
	// starting state).
	if _, err := lifecycle.UpdateLifecycleStatus(context.Background(), "app-1", domain.StatusRunning, domain.StatusFailed, false); err != nil {
		t.Fatalf("setup: %v", err)
	}

	rolledBack, err := svc.Rollback(context.Background(), "app-1", "owner-1", v1.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rolledBack.Status != domain.DeploymentRunning {
		t.Errorf("expected rollback deployment Running, got %q", rolledBack.Status)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusRunning {
		t.Errorf("expected application recovered to Running, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
}

func TestRollback_TargetStillFailed_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, deployments, _, _, _ := newDeployService(app, build, "owner-1")

	if _, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev); err != nil {
		t.Fatalf("setup: %v", err)
	}
	// Fabricate a Failed deployment record to attempt rolling back to — this
	// must never be a valid rollback target (FR-100).
	failed := domain.Deployment{ID: "deploy-failed", ApplicationID: "app-1", BuildID: build.ID, Status: domain.DeploymentFailed}
	deployments.byID[failed.ID] = failed

	_, err := svc.Rollback(context.Background(), "app-1", "owner-1", failed.ID)
	if !errors.Is(err, domain.ErrInvalidRollbackTarget) {
		t.Errorf("expected ErrInvalidRollbackTarget, got %v", err)
	}
}

func TestRollback_TargetBelongsToDifferentApplication_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, deployments, _, _, _ := newDeployService(app, build, "owner-1")

	if _, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev); err != nil {
		t.Fatalf("setup: %v", err)
	}
	other := domain.Deployment{ID: "deploy-other-app", ApplicationID: "app-2", BuildID: build.ID, Status: domain.DeploymentRunning}
	deployments.byID[other.ID] = other

	_, err := svc.Rollback(context.Background(), "app-1", "owner-1", other.ID)
	if !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("expected ErrNotFound (cross-application target must not be reachable), got %v", err)
	}
}

func TestRollback_ApplicationNotRunningOrFailed_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	app.LifecycleStatus = domain.StatusValidated // never deployed — nothing to roll back to or from
	svc, _, _, _, _, _ := newDeployService(app, build, "owner-1")

	_, err := svc.Rollback(context.Background(), "app-1", "owner-1", "does-not-matter")
	if !errors.Is(err, domain.ErrInvalidLifecycleTransition) {
		t.Errorf("expected ErrInvalidLifecycleTransition, got %v", err)
	}
}

func TestRollback_NonOwner_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, _, _, _ := newDeployService(app, build, "owner-1")

	v1, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	_, err = svc.Rollback(context.Background(), "app-1", "stranger", v1.ID)
	if !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("expected ErrUnauthorized, got %v", err)
	}
}

func TestDeploymentHistory_ReturnsAllAttemptsNewestFirst(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, _, _, builds := newDeployService(app, build, "owner-1")

	v1, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	v2 := deployASecondVersion(t, svc, builds, "app-1", "owner-1")

	history, err := svc.DeploymentHistory(context.Background(), "app-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(history) != 2 {
		t.Fatalf("expected 2 deployments in history, got %d", len(history))
	}
	if history[0].ID != v2.ID || history[1].ID != v1.ID {
		t.Errorf("expected newest-first ordering [%s, %s], got [%s, %s]", v2.ID, v1.ID, history[0].ID, history[1].ID)
	}
}

func newDeployServiceWithAudit(app domain.Application, build domain.Build, ownerID string) (
	*service.DeploymentService, *fakeRuntime, *fakeBuildRepo, *fakeAuditRecorder,
) {
	apps := newFakeLifecycleRepo(app)
	owners := newFakeOwnerRepo()
	owners.owners[app.ID] = []domain.ApplicationOwner{{
		ApplicationID: app.ID, UserID: ownerID, OwnershipRole: domain.OwnerRolePrimary, Status: "active",
	}}
	builds := newFakeBuildRepo()
	builds.byID[build.ID] = build
	builds.byApp[app.ID] = build.ID
	deployments := newFakeDeploymentRepo()
	approvals := newFakeApprovalRepo()
	scanner := newPassingScanner()
	runtime := newHealthyRuntime()
	scale := &fakeScaleInitializer{}
	audit := newFakeAuditRecorder()

	svc := service.NewDeploymentService(apps, owners, builds, deployments, approvals, scanner, runtime, scale, audit, newFakeNotificationRecorder(), newFakeDatabaseService())
	return svc, runtime, builds, audit
}

func TestInitiateDeploy_Success_RecordsAuditSuccessEntry(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, audit := newDeployServiceWithAudit(app, build, "owner-1")

	d, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	entries := audit.all()
	if len(entries) != 1 {
		t.Fatalf("expected exactly one audit entry, got %d", len(entries))
	}
	if e := entries[0]; e.Action != domain.AuditActionInitiateDeploy || e.Outcome != domain.AuditSuccess || e.ResourceID != d.ID {
		t.Fatalf("unexpected audit entry: %+v", e)
	}
}

func TestInitiateDeploy_HealthCheckFailure_RecordsAuditFailureEntry(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, runtime, _, audit := newDeployServiceWithAudit(app, build, "owner-1")
	runtime.healthCheckErr = errors.New("connection refused")

	d, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("a failed deploy is a normal outcome, expected nil error, got: %v", err)
	}

	entries := audit.all()
	if len(entries) != 1 {
		t.Fatalf("expected exactly one audit entry, got %d", len(entries))
	}
	e := entries[0]
	if e.Action != domain.AuditActionInitiateDeploy || e.Outcome != domain.AuditFailure || e.ResourceID != d.ID {
		t.Fatalf("unexpected audit entry: %+v", e)
	}
	if !strings.Contains(e.Detail, "connection refused") {
		t.Errorf("expected the deployment's own failure reason to be reused, got %q", e.Detail)
	}
}

func TestRollback_Success_RecordsAuditSuccessEntry(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, builds, audit := newDeployServiceWithAudit(app, build, "owner-1")

	v1, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup (first deploy): %v", err)
	}
	deployASecondVersion(t, svc, builds, "app-1", "owner-1")

	rolledBack, err := svc.Rollback(context.Background(), "app-1", "owner-1", v1.ID)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	entries := audit.all()
	var rollbackEntry *domain.AuditEntry
	for i := range entries {
		if entries[i].Action == domain.AuditActionRollback {
			rollbackEntry = &entries[i]
		}
	}
	if rollbackEntry == nil {
		t.Fatalf("expected a rollback audit entry among %+v", entries)
	}
	if rollbackEntry.Outcome != domain.AuditSuccess || rollbackEntry.ResourceID != rolledBack.ID {
		t.Fatalf("unexpected rollback audit entry: %+v", *rollbackEntry)
	}
}

func newDeployServiceWithNotifications(app domain.Application, build domain.Build, ownerID string) (
	*service.DeploymentService, *fakeRuntime, *fakeNotificationRecorder,
) {
	apps := newFakeLifecycleRepo(app)
	owners := newFakeOwnerRepo()
	owners.owners[app.ID] = []domain.ApplicationOwner{{
		ApplicationID: app.ID, UserID: ownerID, OwnershipRole: domain.OwnerRolePrimary, Status: "active",
	}}
	builds := newFakeBuildRepo()
	builds.byID[build.ID] = build
	builds.byApp[app.ID] = build.ID
	deployments := newFakeDeploymentRepo()
	approvals := newFakeApprovalRepo()
	scanner := newPassingScanner()
	runtime := newHealthyRuntime()
	scale := &fakeScaleInitializer{}
	notifications := newFakeNotificationRecorder()

	svc := service.NewDeploymentService(apps, owners, builds, deployments, approvals, scanner, runtime, scale, newFakeAuditRecorder(), notifications, newFakeDatabaseService())
	return svc, runtime, notifications
}

func TestInitiateDeploy_Success_NotifiesOwnersOfDeploymentStatus(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, notifications := newDeployServiceWithNotifications(app, build, "owner-1")

	d, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	calls := notifications.all()
	if len(calls) != 1 {
		t.Fatalf("expected exactly one notification, got %d: %+v", len(calls), calls)
	}
	if calls[0].Category != domain.NotificationDeploymentStatus || calls[0].ApplicationID != "app-1" || calls[0].ResourceID != d.ID {
		t.Fatalf("unexpected notification: %+v", calls[0])
	}
}

func TestInitiateDeploy_HealthCheckFailure_NotifiesOwnersOfFailure(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, runtime, notifications := newDeployServiceWithNotifications(app, build, "owner-1")
	runtime.healthCheckErr = errors.New("connection refused")

	d, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("a failed deploy is a normal outcome, expected nil error, got: %v", err)
	}

	calls := notifications.all()
	if len(calls) != 1 {
		t.Fatalf("expected exactly one notification, got %d: %+v", len(calls), calls)
	}
	if calls[0].Category != domain.NotificationDeploymentStatus || calls[0].ResourceID != d.ID {
		t.Fatalf("unexpected notification: %+v", calls[0])
	}
	if !strings.Contains(calls[0].Detail, "connection refused") {
		t.Errorf("expected the failure reason in the notification detail, got %q", calls[0].Detail)
	}
}

func TestInitiateDeploy_Production_NotifiesOwnersOfApprovalRequest(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, notifications := newDeployServiceWithNotifications(app, build, "owner-1")

	d, err := svc.InitiateDeploy(reviewed(), "app-1", "owner-1", domain.EnvironmentProduction)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if d.Status != domain.DeploymentPendingApproval {
		t.Fatalf("expected PendingApproval, got %q", d.Status)
	}

	calls := notifications.all()
	if len(calls) != 1 {
		t.Fatalf("expected exactly one notification, got %d: %+v", len(calls), calls)
	}
	if calls[0].Category != domain.NotificationApprovalRequest || calls[0].ResourceID != d.ID {
		t.Fatalf("unexpected notification: %+v", calls[0])
	}
}

// A deployment whose second service fails to start must not leave the
// first one running: nothing would ever route to it, stop it or remove it.
func TestInitiateDeploy_AServiceFailingToStart_StopsTheOnesAlreadyStarted(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	app.DeploymentYAMLDraft = "app:\n  name: overtime\n  owner: HR\nservices:\n  api:\n    runtime: go\n    port: 8080\n  worker:\n    runtime: go\n    port: 9090\n"
	build.ImageRefs["worker"] = "platform-build/overtime-worker:latest"
	svc, _, _, runtime, _, _ := newDeployService(app, build, "owner-1")
	runtime.startFailsAfter = 1

	d, _ := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)

	if len(runtime.started) != 1 {
		t.Fatalf("expected one service started before the other failed, got %v", runtime.started)
	}
	if want := "container-" + runtime.started[0]; len(runtime.stopped) != 1 || runtime.stopped[0] != want {
		t.Fatalf("expected %s stopped after the failed start, got %v", want, runtime.stopped)
	}
	if d.Status != domain.DeploymentFailed {
		t.Errorf("expected the deployment Failed, got %q", d.Status)
	}
}

// newDeployServiceForAutoRollback is the fixture for
// TriggerAutomaticRollback's own tests: unlike newDeployService, it also
// wires a real fakeNotificationRecorder so those tests can assert on
// FR-099's owner notifications, the same way
// newDeployServiceWithNotifications does for the forward-deploy path.
func newDeployServiceForAutoRollback(app domain.Application, build domain.Build, ownerID string) (
	*service.DeploymentService, *fakeLifecycleRepo, *fakeDeploymentRepo, *fakeRuntime, *fakeBuildRepo, *fakeNotificationRecorder,
) {
	apps := newFakeLifecycleRepo(app)
	owners := newFakeOwnerRepo()
	owners.owners[app.ID] = []domain.ApplicationOwner{{
		ApplicationID: app.ID, UserID: ownerID, OwnershipRole: domain.OwnerRolePrimary, Status: "active",
	}}
	builds := newFakeBuildRepo()
	builds.byID[build.ID] = build
	builds.byApp[app.ID] = build.ID
	deployments := newFakeDeploymentRepo()
	approvals := newFakeApprovalRepo()
	scanner := newPassingScanner()
	runtime := newHealthyRuntime()
	scale := &fakeScaleInitializer{}
	notifications := newFakeNotificationRecorder()

	svc := service.NewDeploymentService(apps, owners, builds, deployments, approvals, scanner, runtime, scale, newFakeAuditRecorder(), notifications, newFakeDatabaseService())
	return svc, apps, deployments, runtime, builds, notifications
}

func TestTriggerAutomaticRollback_Success_RollsBackToLastKnownGood(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, deployments, runtime, builds, notifications := newDeployServiceForAutoRollback(app, build, "owner-1")

	v1, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup (first deploy): %v", err)
	}
	v2 := deployASecondVersion(t, svc, builds, "app-1", "owner-1")
	v2ContainerID := v2.Containers["api"].ContainerID

	rolledBack, err := svc.TriggerAutomaticRollback(context.Background(), "app-1", "The api instance kept failing its health check.")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if rolledBack.Status != domain.DeploymentRunning {
		t.Errorf("expected the automatic rollback Running, got %q (failure=%v)", rolledBack.Status, rolledBack.FailureReason)
	}
	if rolledBack.BuildID != v1.BuildID {
		t.Errorf("expected the automatic rollback to redeploy v1's build %q, got %q", v1.BuildID, rolledBack.BuildID)
	}
	if rolledBack.ID == v1.ID || rolledBack.ID == v2.ID {
		t.Errorf("expected a NEW deployment record, not a reused one, for auditability")
	}
	if rolledBack.RequestedBy != "owner-1" {
		t.Errorf("expected the automatic rollback attributed to the application's primary owner, got %q", rolledBack.RequestedBy)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusRunning {
		t.Errorf("expected application Running after a successful automatic rollback, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
	if deployments.byID[v2.ID].Status != domain.DeploymentSuperseded {
		t.Errorf("expected v2 (the version that regressed) marked Superseded, got %q", deployments.byID[v2.ID].Status)
	}
	found := false
	for _, stopped := range runtime.stopped {
		if stopped == v2ContainerID {
			found = true
		}
	}
	if !found {
		t.Errorf("expected v2's container to be stopped on rollback cutover, stopped=%v", runtime.stopped)
	}

	var sawRollingBack, sawSucceeded bool
	for _, c := range notifications.all() {
		if c.Category != domain.NotificationHealthRemediation {
			continue // deployAndActivate's own generic "deployment succeeded" notification is expected too — not what this asserts on
		}
		if strings.Contains(c.Title, "automatically rolling back") {
			sawRollingBack = true
		}
		if strings.Contains(c.Title, "automatic rollback succeeded") {
			sawSucceeded = true
		}
	}
	if !sawRollingBack || !sawSucceeded {
		t.Errorf("expected both a 'rolling back' and a 'succeeded' owner notification, got %+v", notifications.all())
	}
}

func TestTriggerAutomaticRollback_NoPriorVersion_MarksApplicationFailed(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, deployments, _, _, notifications := newDeployServiceForAutoRollback(app, build, "owner-1")

	v1, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup: %v", err)
	}

	_, err = svc.TriggerAutomaticRollback(context.Background(), "app-1", "The api instance kept failing its health check.")
	if !errors.Is(err, domain.ErrInvalidRollbackTarget) {
		t.Fatalf("expected ErrInvalidRollbackTarget, got %v", err)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusFailed {
		t.Errorf("expected application marked Failed when there is no prior version to roll back to (FR-099's alternative flow), got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
	if deployments.byID[v1.ID].Status != domain.DeploymentFailed {
		t.Errorf("expected the application's only deployment marked Failed, got %q", deployments.byID[v1.ID].Status)
	}
	found := false
	for _, c := range notifications.all() {
		if c.Category == domain.NotificationHealthRemediation {
			found = true
		}
	}
	if !found {
		t.Error("expected an owner notification explaining there was nothing to automatically roll back to")
	}
}

func TestTriggerAutomaticRollback_OnlyPriorBuildPurged_MarksApplicationFailed(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, _, _, builds, _ := newDeployServiceForAutoRollback(app, build, "owner-1")

	v1, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup (first deploy): %v", err)
	}
	deployASecondVersion(t, svc, builds, "app-1", "owner-1")

	// Simulate v1's build artifact having been purged by retention (FR-097)
	// after it was superseded — the same FR-100 eligibility check the
	// manual Rollback path applies.
	v1Build := builds.byID[v1.BuildID]
	v1Build.Status = domain.BuildFailed
	builds.byID[v1.BuildID] = v1Build

	_, err = svc.TriggerAutomaticRollback(context.Background(), "app-1", "The api instance kept failing its health check.")
	if !errors.Is(err, domain.ErrInvalidRollbackTarget) {
		t.Fatalf("expected ErrInvalidRollbackTarget, got %v", err)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusFailed {
		t.Errorf("expected application marked Failed when the only otherwise-eligible version's build isn't usable, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
}

func TestTriggerAutomaticRollback_ApplicationNotRunning_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, _, _, _ := newDeployServiceForAutoRollback(app, build, "owner-1")
	// Never deployed — builtApp's fixture starts at StatusBuild, never reaches Running.

	_, err := svc.TriggerAutomaticRollback(context.Background(), "app-1", "reason")
	if !errors.Is(err, domain.ErrInvalidLifecycleTransition) {
		t.Fatalf("expected ErrInvalidLifecycleTransition, got %v", err)
	}
}

// reviewed is a request context carrying a REVIEW.md, as every deploy to an
// environment that waits for approval must.
func reviewed() context.Context {
	return domain.WithReviewDocument(context.Background(), "# leave: workflow, structure, paths, what changed")
}

func TestInitiateDeploy_GatedEnvironmentWithoutReviewDocument_RefusedBeforeAnythingHappens(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, runtime, _, _ := newDeployService(app, build, "owner-1")
	_, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentProduction)
	if !errors.Is(err, domain.ErrReviewDocumentRequired) {
		t.Fatalf("expected ErrReviewDocumentRequired, got %v", err)
	}
	if len(runtime.started) != 0 {
		t.Fatalf("nothing may start without a review document, started %v", runtime.started)
	}
	// Whitespace isn't a review.
	_, err = svc.InitiateDeploy(domain.WithReviewDocument(context.Background(), " \t\n "), "app-1", "owner-1", domain.EnvironmentProduction)
	if !errors.Is(err, domain.ErrReviewDocumentRequired) {
		t.Fatalf("a blank review document must be refused too, got %v", err)
	}
}

func TestInitiateDeploy_UngatedEnvironmentNeedsNoReviewDocument(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, _, _, _ := newDeployService(app, build, "owner-1")
	if _, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev); err != nil {
		t.Fatalf("dev isn't gated by default, so no review document is needed: %v", err)
	}
}

// DEC-033: what goes live is handed to IT. The hook hears of every
// deployment that went live (it decides itself what to pack), and of none
// that didn't.
func TestDeploymentThatGoesLiveIsToldToTheHandoffHook(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, runtime, _, _ := newDeployService(app, build, "owner-1")
	var told []domain.Deployment
	svc.SetPromotionHook(func(_ context.Context, a domain.Application, d domain.Deployment) {
		if a.ID != "app-1" {
			t.Errorf("hook told of %s", a.ID)
		}
		told = append(told, d)
	})

	d, err := svc.InitiateDeploy(reviewed(), "app-1", "owner-1", domain.EnvironmentProduction)
	if err != nil {
		t.Fatal(err)
	}
	if len(told) != 0 {
		t.Fatalf("told before approval: %+v", told)
	}
	if _, err := svc.DecideApproval(context.Background(), d.ID, "owner-1", true, "ok"); err != nil {
		t.Fatal(err)
	}
	if len(told) != 1 || told[0].ID != d.ID || told[0].Environment != domain.EnvironmentProduction ||
		told[0].Status != domain.DeploymentRunning {
		t.Fatalf("told %+v", told)
	}

	runtime.healthCheckErr = errors.New("unhealthy")
	failed, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatal(err)
	}
	if failed.Status != domain.DeploymentFailed || len(told) != 1 {
		t.Fatalf("a failed deployment (%s) told the hook: %d", failed.Status, len(told))
	}
}

// Image retention removed v1's images: a rollback to it is refused up
// front, instead of failing half way when its container can't be created.
func TestRollback_TargetWhoseImagesWereRemoved_Rejected(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, _, _, runtime, _, builds := newDeployService(app, build, "owner-1")
	v1, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup (first deploy): %v", err)
	}
	deployASecondVersion(t, svc, builds, "app-1", "owner-1")
	removed := time.Now()
	v1Build := builds.byID[v1.BuildID]
	v1Build.ImagesRemovedAt = &removed
	builds.byID[v1.BuildID] = v1Build
	startsBefore := len(runtime.started)

	_, err = svc.Rollback(context.Background(), "app-1", "owner-1", v1.ID)
	if !errors.Is(err, domain.ErrInvalidRollbackTarget) || !strings.Contains(err.Error(), "image retention") {
		t.Fatalf("expected ErrInvalidRollbackTarget naming image retention, got %v", err)
	}
	if len(runtime.started) != startsBefore {
		t.Errorf("a container was started for a build with no images: %v", runtime.started[startsBefore:])
	}
}

func TestTriggerAutomaticRollback_PriorBuildsImagesRemoved_MarksApplicationFailed(t *testing.T) {
	app, build := builtApp("app-1", "overtime")
	svc, lifecycle, _, _, builds, _ := newDeployServiceForAutoRollback(app, build, "owner-1")
	v1, err := svc.InitiateDeploy(context.Background(), "app-1", "owner-1", domain.EnvironmentDev)
	if err != nil {
		t.Fatalf("setup (first deploy): %v", err)
	}
	deployASecondVersion(t, svc, builds, "app-1", "owner-1")
	removed := time.Now()
	v1Build := builds.byID[v1.BuildID]
	v1Build.ImagesRemovedAt = &removed
	builds.byID[v1.BuildID] = v1Build

	_, err = svc.TriggerAutomaticRollback(context.Background(), "app-1", "The api instance kept failing its health check.")
	if !errors.Is(err, domain.ErrInvalidRollbackTarget) {
		t.Fatalf("expected ErrInvalidRollbackTarget, got %v", err)
	}
	if lifecycle.apps["app-1"].LifecycleStatus != domain.StatusFailed {
		t.Errorf("expected Failed, got %q", lifecycle.apps["app-1"].LifecycleStatus)
	}
}
