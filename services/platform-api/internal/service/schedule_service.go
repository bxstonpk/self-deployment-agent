package service

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"platform-api/internal/domain"
)

// Scheduled runs (DEC-036). Every running production deployment's schedules
// are read on each tick; a run that is due is recorded once (a unique index
// makes that hold across restarts), then the application is woken (with its
// database) and its endpoint called with the platform's token. Dev copies
// run only on request.

const (
	AuditActionScheduleRun domain.AuditAction = "schedule.run"

	// scheduleCatchUp is how far back a tick looks for runs that are due,
	// so one missed while platform-api restarted still happens, late.
	scheduleCatchUp = 10 * time.Minute
	// scheduleConcurrency is how many runs may call applications at once.
	scheduleConcurrency = 3
	// scheduleKeepAwake is how often a running call touches its service, so
	// the scale-to-zero sweep never stops it mid-run.
	scheduleKeepAwake = 30 * time.Second
	scheduleExcerpt   = 1000
)

type ScheduleRepository interface {
	SaveForDeployment(ctx context.Context, deploymentID, applicationID string, schedules []domain.Schedule) error
	ForDeployment(ctx context.Context, deploymentID string) ([]domain.Schedule, error)
	Live(ctx context.Context) ([]domain.LiveSchedules, error)
	StartRun(ctx context.Context, run domain.ScheduleRun) (domain.ScheduleRun, error)
	FinishRun(ctx context.Context, id string, status domain.ScheduleRunStatus, httpStatus *int, errText, excerpt string) (domain.ScheduleRun, error)
	ListRuns(ctx context.Context, applicationID string, limit int) ([]domain.ScheduleRun, error)
	FailInterrupted(ctx context.Context) (int64, error)
}

// ScheduleWaker starts (or touches) a deployment's service and says where it
// listens. ScaleService.EnsureRunning: a cold start brings the database too.
type ScheduleWaker interface {
	EnsureRunning(ctx context.Context, deploymentID, serviceName string) (int, error)
}

type ScheduleTokens interface {
	PutManaged(ctx context.Context, applicationID, name, value string) error
	ManagedValue(ctx context.Context, applicationID, name string) (string, error)
}

type scheduleDeployments interface {
	CurrentRunning(ctx context.Context, applicationID string) (domain.Deployment, error)
}

type ScheduleAdmins interface {
	IsAdmin(email string) bool
}

type ScheduleService struct {
	repo        ScheduleRepository
	apps        ApplicationLifecycleRepository
	owners      ApplicationOwnerRepository
	deployments scheduleDeployments
	waker       ScheduleWaker
	tokens      ScheduleTokens
	notifier    GovernanceNotifier
	audit       AuditRecorder
	admins      ScheduleAdmins

	client       *http.Client
	upstreamHost string
	now          func() time.Time
	slots        chan struct{}
	wg           sync.WaitGroup
	tokenMu      sync.Mutex
}

func NewScheduleService(repo ScheduleRepository, apps ApplicationLifecycleRepository, owners ApplicationOwnerRepository,
	deployments scheduleDeployments, waker ScheduleWaker, tokens ScheduleTokens, notifier GovernanceNotifier, audit AuditRecorder) *ScheduleService {
	return &ScheduleService{
		repo: repo, apps: apps, owners: owners, deployments: deployments, waker: waker, tokens: tokens,
		notifier: notifier, audit: audit,
		// No client timeout: each run sets its own, from its schedule.
		client:       &http.Client{},
		upstreamHost: "host.docker.internal",
		now:          time.Now,
		slots:        make(chan struct{}, scheduleConcurrency),
	}
}

func (s *ScheduleService) SetAdmins(a ScheduleAdmins) { s.admins = a }

// SetUpstream points the calls somewhere else, for tests.
func (s *ScheduleService) SetUpstream(host string, now func() time.Time) {
	s.upstreamHost = host
	if now != nil {
		s.now = now
	}
}

// Wait blocks until every run started so far has finished, for tests.
func (s *ScheduleService) Wait() { s.wg.Wait() }

// Record keeps a deployment's schedules, parsed from the deployment.yaml it
// is activated with. Only well-formed ones reach here: validation refuses
// the rest.
func (s *ScheduleService) Record(ctx context.Context, deploymentID, applicationID string, parsed domain.DeploymentYAML) error {
	declared := make(map[string]bool, len(parsed.Services))
	for name := range parsed.Services {
		declared[name] = true
	}
	schedules, problems := domain.ParseSchedules(parsed.Schedules, declared)
	if len(problems) > 0 {
		return fmt.Errorf("schedules: %s", strings.Join(problems, "; "))
	}
	return s.repo.SaveForDeployment(ctx, deploymentID, applicationID, schedules)
}

// TokenEnv is the application's schedule token as an environment variable,
// made the first time it's asked for. Every container gets it, so an
// application can check who is calling its scheduled endpoint.
func (s *ScheduleService) TokenEnv(ctx context.Context, applicationID string) ([]string, error) {
	token, err := s.token(ctx, applicationID)
	if err != nil {
		return nil, err
	}
	return []string{domain.ScheduleTokenSecret + "=" + token}, nil
}

func (s *ScheduleService) token(ctx context.Context, applicationID string) (string, error) {
	s.tokenMu.Lock()
	defer s.tokenMu.Unlock()
	token, err := s.tokens.ManagedValue(ctx, applicationID, domain.ScheduleTokenSecret)
	if err == nil {
		return token, nil
	}
	if !errors.Is(err, domain.ErrSecretNotFound) {
		return "", err
	}
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	token = base64.RawURLEncoding.EncodeToString(buf)
	if err := s.tokens.PutManaged(ctx, applicationID, domain.ScheduleTokenSecret, token); err != nil {
		return "", fmt.Errorf("store the schedule token: %w", err)
	}
	return token, nil
}

// FailInterrupted closes runs a restart cut off. Called once at start.
func (s *ScheduleService) FailInterrupted(ctx context.Context) (int, error) {
	n, err := s.repo.FailInterrupted(ctx)
	return int(n), err
}

// Tick starts every production run that is due. Returns how many started.
func (s *ScheduleService) Tick(ctx context.Context) (int, error) {
	live, err := s.repo.Live(ctx)
	if err != nil {
		return 0, err
	}
	now := s.now().UTC()
	started := 0
	for _, l := range live {
		if l.Environment != string(domain.EnvironmentProduction) {
			continue // dev runs only on request
		}
		from := now.Add(-scheduleCatchUp)
		if l.Since.After(from) {
			from = l.Since
		}
		for _, sch := range l.Schedules {
			// Only the latest run that is due: after a pause, one late
			// run makes up for the missed ones rather than a burst.
			dues := sch.DueBetween(from, now)
			if len(dues) > 1 {
				dues = dues[len(dues)-1:]
			}
			for _, due := range dues {
				due := due
				run, err := s.repo.StartRun(ctx, domain.ScheduleRun{
					ApplicationID: l.ApplicationID, DeploymentID: l.DeploymentID, Environment: l.Environment,
					ScheduleName: sch.Name, Trigger: domain.ScheduleTriggerClock, ScheduledFor: &due,
				})
				switch {
				case errors.Is(err, domain.ErrScheduleRunRecorded):
					continue
				case errors.Is(err, domain.ErrScheduleRunning):
					// The previous run is still going: this one is skipped,
					// and says so.
					if _, err := s.repo.StartRun(ctx, domain.ScheduleRun{
						ApplicationID: l.ApplicationID, DeploymentID: l.DeploymentID, Environment: l.Environment,
						ScheduleName: sch.Name, Trigger: domain.ScheduleTriggerClock, ScheduledFor: &due,
						Status: domain.ScheduleRunSkipped, Error: "the previous run was still running",
					}); err != nil && !errors.Is(err, domain.ErrScheduleRunRecorded) {
						log.Printf("schedules: record skipped %s/%s: %v", l.ApplicationName, sch.Name, err)
					}
					continue
				case err != nil:
					log.Printf("schedules: start %s/%s: %v", l.ApplicationName, sch.Name, err)
					continue
				}
				started++
				s.launch(run, sch)
			}
		}
	}
	return started, nil
}

// RunNow runs a schedule of the application's running deployment on an
// owner's request, in any environment (how a dev copy's schedule is tried).
func (s *ScheduleService) RunNow(ctx context.Context, caller domain.User, applicationID, name string) (domain.ScheduleRun, error) {
	if err := s.requireOwner(ctx, applicationID, caller); err != nil {
		return domain.ScheduleRun{}, err
	}
	dep, err := s.deployments.CurrentRunning(ctx, applicationID)
	if err != nil {
		if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrNoRunningDeployment) {
			return domain.ScheduleRun{}, domain.ErrScheduleNoDeploy
		}
		return domain.ScheduleRun{}, err
	}
	schedules, err := s.repo.ForDeployment(ctx, dep.ID)
	if err != nil {
		return domain.ScheduleRun{}, err
	}
	var sch *domain.Schedule
	for i := range schedules {
		if schedules[i].Name == name {
			sch = &schedules[i]
		}
	}
	if sch == nil {
		return domain.ScheduleRun{}, domain.ErrScheduleNotFound
	}
	run, err := s.repo.StartRun(ctx, domain.ScheduleRun{
		ApplicationID: applicationID, DeploymentID: dep.ID, Environment: string(dep.Environment),
		ScheduleName: name, Trigger: domain.ScheduleTriggerManual, RequestedBy: caller.ID,
	})
	if err != nil {
		return domain.ScheduleRun{}, err
	}
	if err := s.audit.Record(ctx, domain.AuditEntry{
		ActorUserID: caller.ID, Action: AuditActionScheduleRun, ResourceType: "application", ResourceID: applicationID,
		Outcome: domain.AuditSuccess,
		Detail:  fmt.Sprintf("ran schedule %s now (run %s, %s)", name, run.ID, dep.Environment),
	}); err != nil {
		log.Printf("schedules: audit run %s: %v", run.ID, err)
	}
	s.launch(run, *sch)
	return run, nil
}

// ScheduleView is one schedule as its owners see it.
type ScheduleView struct {
	Name           string     `json:"name"`
	Cron           string     `json:"cron"`
	Timezone       string     `json:"timezone"`
	Service        string     `json:"service"`
	Method         string     `json:"method"`
	Path           string     `json:"path"`
	TimeoutSeconds int        `json:"timeout_seconds"`
	NextRunAt      *time.Time `json:"next_run_at,omitempty"`
}

type ScheduleOverview struct {
	Environment  string               `json:"environment"`
	DeploymentID string               `json:"deployment_id,omitempty"`
	OnTheClock   bool                 `json:"on_the_clock"`
	Schedules    []ScheduleView       `json:"schedules"`
	Runs         []domain.ScheduleRun `json:"runs"`
}

// Overview is the running deployment's schedules, when each runs next (on
// the clock in production only), and the latest runs.
func (s *ScheduleService) Overview(ctx context.Context, caller domain.User, applicationID string) (ScheduleOverview, error) {
	if err := s.requireReader(ctx, applicationID, caller); err != nil {
		return ScheduleOverview{}, err
	}
	out := ScheduleOverview{Schedules: []ScheduleView{}}
	if dep, err := s.deployments.CurrentRunning(ctx, applicationID); err == nil {
		out.Environment, out.DeploymentID = string(dep.Environment), dep.ID
		out.OnTheClock = dep.Environment == domain.EnvironmentProduction
		schedules, err := s.repo.ForDeployment(ctx, dep.ID)
		if err != nil {
			return ScheduleOverview{}, err
		}
		for _, sch := range schedules {
			v := ScheduleView{Name: sch.Name, Cron: sch.Cron, Timezone: sch.Timezone, Service: sch.Service,
				Method: sch.Method, Path: sch.Path, TimeoutSeconds: int(sch.Timeout / time.Second)}
			if out.OnTheClock {
				if n := sch.NextAfter(s.now()); !n.IsZero() {
					v.NextRunAt = &n
				}
			}
			out.Schedules = append(out.Schedules, v)
		}
	}
	runs, err := s.repo.ListRuns(ctx, applicationID, 30)
	if err != nil {
		return ScheduleOverview{}, err
	}
	out.Runs = runs
	return out, nil
}

func (s *ScheduleService) isOwner(ctx context.Context, applicationID, userID string) (bool, error) {
	owners, err := s.owners.ListForApplication(ctx, applicationID)
	if err != nil {
		return false, err
	}
	for _, o := range owners {
		if o.UserID == userID && o.Status == "active" {
			return true, nil
		}
	}
	return false, nil
}

func (s *ScheduleService) requireOwner(ctx context.Context, applicationID string, caller domain.User) error {
	if _, err := s.apps.GetByID(ctx, applicationID); err != nil {
		return err
	}
	ok, err := s.isOwner(ctx, applicationID, caller.ID)
	if err != nil {
		return err
	}
	if !ok {
		return domain.ErrUnauthorized
	}
	return nil
}

func (s *ScheduleService) requireReader(ctx context.Context, applicationID string, caller domain.User) error {
	if s.admins != nil && s.admins.IsAdmin(caller.Email) {
		if _, err := s.apps.GetByID(ctx, applicationID); err != nil {
			return err
		}
		return nil
	}
	return s.requireOwner(ctx, applicationID, caller)
}

// launch runs the call in the background, at most scheduleConcurrency at a
// time. The run outlives whatever request or tick started it.
func (s *ScheduleService) launch(run domain.ScheduleRun, sch domain.Schedule) {
	s.wg.Add(1)
	go func() {
		defer s.wg.Done()
		s.slots <- struct{}{}
		defer func() { <-s.slots }()
		s.execute(context.Background(), run, sch)
	}()
}

func (s *ScheduleService) execute(ctx context.Context, run domain.ScheduleRun, sch domain.Schedule) {
	status, httpStatus, errText, excerpt := s.call(ctx, run, sch)
	finished, err := s.repo.FinishRun(ctx, run.ID, status, httpStatus, errText, excerpt)
	if err != nil {
		log.Printf("schedules: finish run %s: %v", run.ID, err)
		return
	}
	log.Printf("schedules: %s %s run %s: %s %s", run.ApplicationID, sch.Name, run.ID, status, errText)
	if status != domain.ScheduleRunSucceeded && run.Trigger == domain.ScheduleTriggerClock {
		s.notifier.NotifyOwners(ctx, run.ApplicationID, domain.NotificationSchedule,
			fmt.Sprintf("Scheduled run %q %s", sch.Name, strings.ReplaceAll(string(finished.Status), "_", " ")),
			fmt.Sprintf("%s %s on %s: %s", sch.Method, sch.Path, sch.Service, errText), "application", run.ApplicationID)
	}
}

// call wakes the service and calls the schedule's endpoint, keeping the
// service awake until the answer comes.
func (s *ScheduleService) call(ctx context.Context, run domain.ScheduleRun, sch domain.Schedule) (domain.ScheduleRunStatus, *int, string, string) {
	token, err := s.token(ctx, run.ApplicationID)
	if err != nil {
		return domain.ScheduleRunFailed, nil, "could not read the application's schedule token: " + err.Error(), ""
	}
	port, err := s.waker.EnsureRunning(ctx, run.DeploymentID, sch.Service)
	if err != nil {
		return domain.ScheduleRunFailed, nil, fmt.Sprintf("could not start service %s: %v", sch.Service, err), ""
	}

	callCtx, cancel := context.WithTimeout(ctx, sch.Timeout)
	defer cancel()
	go func() {
		t := time.NewTicker(scheduleKeepAwake)
		defer t.Stop()
		for {
			select {
			case <-callCtx.Done():
				return
			case <-t.C:
				if _, err := s.waker.EnsureRunning(ctx, run.DeploymentID, sch.Service); err != nil {
					log.Printf("schedules: keep %s awake for run %s: %v", sch.Service, run.ID, err)
				}
			}
		}
	}()

	url := "http://" + s.upstreamHost + ":" + strconv.Itoa(port) + sch.Path
	req, err := http.NewRequestWithContext(callCtx, sch.Method, url, nil)
	if err != nil {
		return domain.ScheduleRunFailed, nil, "could not build the request: " + err.Error(), ""
	}
	req.Header.Set(domain.ScheduleTokenHeader, token)
	req.Header.Set(domain.ScheduleNameHeader, sch.Name)
	req.Header.Set(domain.ScheduleRunHeader, run.ID)
	req.Header.Set("User-Agent", "company-platform-scheduler")
	resp, err := s.client.Do(req)
	if err != nil {
		if errors.Is(callCtx.Err(), context.DeadlineExceeded) {
			return domain.ScheduleRunTimedOut, nil, fmt.Sprintf("no answer within the schedule's timeout (%s)", sch.Timeout), ""
		}
		return domain.ScheduleRunFailed, nil, "the application did not answer: " + err.Error(), ""
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, scheduleExcerpt))
	_, _ = io.Copy(io.Discard, resp.Body)
	code := resp.StatusCode
	excerpt := textExcerpt(body)
	if code >= 200 && code < 300 {
		return domain.ScheduleRunSucceeded, &code, "", excerpt
	}
	return domain.ScheduleRunFailed, &code, fmt.Sprintf("the application answered HTTP %d", code), excerpt
}

// textExcerpt keeps a readable start of the answer, nothing binary.
func textExcerpt(b []byte) string {
	for len(b) > 0 && !utf8.Valid(b) {
		b = b[:len(b)-1] // cut off mid-character by the limit
	}
	if !utf8.Valid(b) || strings.ContainsRune(string(b), 0) {
		return ""
	}
	return strings.TrimSpace(string(b))
}
