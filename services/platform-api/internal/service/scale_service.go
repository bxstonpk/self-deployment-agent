// Scale implements Module L (docs/02_Functional_Requirements.md):
// FR-051 (eligibility), FR-052 (idle scale-down), FR-053 (cold-start
// scale-up), FR-054 (min/max, partial — see doc comment below), FR-055
// (opt-out via scaling.min>=1, already implicit in FR-051's eligibility
// rule), FR-056 (scale event logging, best-effort per its own exception
// flow).
package service

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"golang.org/x/sync/singleflight"
	"gopkg.in/yaml.v3"

	"platform-api/internal/domain"
)

type ServiceRuntimeStateRepository interface {
	Upsert(ctx context.Context, s domain.ServiceRuntimeState) error
	Get(ctx context.Context, deploymentID, serviceName string) (domain.ServiceRuntimeState, error)
	SetContainer(ctx context.Context, deploymentID, serviceName, containerID string, hostPort int) error
	ClearContainer(ctx context.Context, deploymentID, serviceName, expectedContainerID string) (bool, error)
	// ClaimIdle clears the container from the state only if it is still the
	// expected one AND nothing touched the service since idleBefore: the
	// idle sweep's claim, made before it stops the container.
	ClaimIdle(ctx context.Context, deploymentID, serviceName, expectedContainerID string, idleBefore time.Time) (bool, error)
	// TouchRunning marks the service active and returns its host port, in
	// one step, only while it has a container (running is false when it is
	// scaled to zero). One UPDATE, so it and the idle sweep's ClaimIdle
	// can't both win: either the touch lands first and the claim fails, or
	// the claim does and the touch finds nothing to touch.
	TouchRunning(ctx context.Context, deploymentID, serviceName string) (hostPort int, running bool, err error)
	ListEligibleActive(ctx context.Context) ([]domain.ServiceRuntimeState, error)
	// ListAllActive returns every service currently running a container,
	// across every deployment, regardless of scale-to-zero eligibility —
	// the candidate set for Module R's continuous health sweep (FR-084),
	// which applies to every Running instance, not only the ones
	// ListEligibleActive is scoped to.
	ListAllActive(ctx context.Context) ([]domain.ServiceRuntimeState, error)
	// ListForDeployment returns every service's state regardless of
	// eligibility — used by Suspend/Resume/Restart (lifecycle_service.go),
	// which must act on ALL services, not just the scale-to-zero-eligible
	// ones ListEligibleActive is scoped to.
	ListForDeployment(ctx context.Context, deploymentID string) ([]domain.ServiceRuntimeState, error)
	DeleteForDeployment(ctx context.Context, deploymentID string) error
}

type ScaleEventRepository interface {
	Record(ctx context.Context, deploymentID, serviceName string, direction domain.ScaleDirection, triggerReason string) error
	ListForApplication(ctx context.Context, deploymentIDs []string, limit int) ([]domain.ScaleEvent, error)
}

type ApplicationByNameRepository interface {
	GetByName(ctx context.Context, name string) (domain.Application, error)
}

type RunningDeploymentLookup interface {
	CurrentRunning(ctx context.Context, applicationID string) (domain.Deployment, error)
	// GetByID resolves a cold start back to the application it belongs to,
	// which is what Module N's database wiring is keyed on. The
	// scale-to-zero path only ever carries a deployment id.
	GetByID(ctx context.Context, deploymentID string) (domain.Deployment, error)
}

// RuntimeWirer is the read-only half of the Modules N and O seam
// (ApplicationResources): everything that starts a container needs the
// application's database environment, private network and secrets, but
// only the deploy path ever provisions anything.
type RuntimeWirer interface {
	WiringFor(ctx context.Context, applicationID string) (RuntimeWiring, error)
}

type ScaleService struct {
	apps        ApplicationByNameRepository
	deployments RunningDeploymentLookup
	states      ServiceRuntimeStateRepository
	events      ScaleEventRepository
	stacks      StackRepository
	resources   RuntimeWirer
	runtime     RuntimeEngine

	// coldStart coalesces concurrent EnsureRunning calls for the same
	// (deployment, service) — FR-053's alternative flow ("multiple
	// simultaneous requests during cold-start ... queued/buffered rather
	// than all separately triggering redundant start attempts"). It is
	// deliberately NOT shared with the idle sweeper: singleflight shares
	// ONE execution's result across all concurrent callers for a key,
	// which is correct when every caller wants the same outcome (a host
	// port) but would be wrong if a sweep-triggered shutdown and a
	// cold-start request happened to coalesce — a caller wanting a host
	// port could receive the sweeper's "stopped" result instead. The
	// remaining sweeper-vs-cold-start race (documented, not hidden) is
	// caught at the database layer instead — see ClearContainer's
	// compare-and-swap and the comment in SweepIdle.
	coldStart singleflight.Group
}

// coldStartTimeout bounds one cold start: the container, its health check
// (15 s) and recording it. Generous, since an image can be slow to start.
const coldStartTimeout = 2 * time.Minute

func NewScaleService(
	apps ApplicationByNameRepository, deployments RunningDeploymentLookup,
	states ServiceRuntimeStateRepository, events ScaleEventRepository,
	stacks StackRepository, runtime RuntimeEngine, resources RuntimeWirer,
) *ScaleService {
	return &ScaleService{
		apps: apps, deployments: deployments, states: states, events: events,
		stacks: stacks, runtime: runtime, resources: resources,
	}
}

// InitializeForDeployment implements FR-051: determines and persists each
// service's scale-to-zero eligibility the moment a deployment reaches
// Running, from service kind (backend runtimes only — this determination
// "cannot be overridden by configuration", per FR-051's business rule) and
// the app-wide `scaling.min` (FR-055's opt-out: min >= 1 means never
// eligible). Called once, right after the deployment pipeline activates
// traffic — see deploy_service.go.
func (s *ScaleService) InitializeForDeployment(ctx context.Context, deploymentID string, deploymentYAML string, imageRefs map[string]string, containers map[string]domain.RunningContainer) error {
	var parsed domain.DeploymentYAML
	if err := yaml.NewDecoder(bytes.NewReader([]byte(deploymentYAML))).Decode(&parsed); err != nil {
		return fmt.Errorf("parse deployment.yaml for scale initialization: %w", err)
	}

	appWideMin := 0
	if parsed.Scaling.Min != nil {
		appWideMin = *parsed.Scaling.Min
	}

	for name, svc := range parsed.Services {
		running, ok := containers[name]
		if !ok {
			continue // defensive; every declared service should have started a container in deployAndActivate
		}
		containerPort := svc.Port
		if containerPort <= 0 {
			containerPort = domain.DefaultContainerPort
		}
		kind, _, err := s.stacks.FindKind(ctx, svc.Runtime)
		if err != nil {
			return fmt.Errorf("determine service kind for %s: %w", name, err)
		}
		// FR-051: static frontends never eligible, regardless of scaling.min.
		eligible := kind == domain.StackKindBackend && appWideMin == 0

		containerID := running.ContainerID
		hostPort := running.HostPort
		if err := s.states.Upsert(ctx, domain.ServiceRuntimeState{
			DeploymentID: deploymentID, ServiceName: name, ImageRef: imageRefs[name],
			ContainerPort: containerPort, Eligible: eligible,
			ContainerID: &containerID, HostPort: &hostPort,
		}); err != nil {
			return fmt.Errorf("initialize scale state for %s: %w", name, err)
		}
		s.recordEventBestEffort(ctx, deploymentID, name, domain.ScaledUp, domain.TriggerInitialActivation)
	}
	return nil
}

// CleanupForDeployment retires a superseded deployment's services: it stops
// the container each one is running now, then removes their runtime state,
// so neither the proxy nor the sweeper considers them again.
//
// The caller (deploy_service.go) stops the containers the deployment was
// first started with, but a service that scaled to zero and was woken again
// runs in a container only this state knows. Deleting the state without
// stopping it left that container running for good, unseen by anything:
// found on the LAN host on 2026-11-19 as 38 superseded deployments' API
// containers, ~1.4 GB of memory and swap, which also kept every
// application's database awake (it sleeps only when none of the
// application's containers runs).
func (s *ScaleService) CleanupForDeployment(ctx context.Context, deploymentID string) error {
	states, err := s.states.ListForDeployment(ctx, deploymentID)
	if err != nil {
		return err
	}
	for _, st := range states {
		if st.ContainerID == nil {
			continue
		}
		if err := s.runtime.Stop(ctx, *st.ContainerID); err != nil {
			log.Printf("scale: stop %s/%s of a superseded deployment: %v (the orphan sweep retries)", deploymentID, st.ServiceName, err)
		}
	}
	return s.states.DeleteForDeployment(ctx, deploymentID)
}

// PlatformContainerLister lists every application container (running or
// not) the platform started (internal/runtimeengine).
type PlatformContainerLister interface {
	ListPlatformContainers(ctx context.Context) ([]domain.PlatformContainer, error)
}

// containerKeepingStatuses are the deployment states whose containers are
// meant to exist: live, or on their way to it. Suspended is among them
// because Resume starts and health-checks its containers before it marks
// the deployment Running again; Suspend stops them itself.
var containerKeepingStatuses = map[domain.DeploymentStatus]bool{
	domain.DeploymentSuspended:       true,
	domain.DeploymentRunning:         true,
	domain.DeploymentScanning:        true,
	domain.DeploymentPendingApproval: true,
	domain.DeploymentDeploying:       true,
	domain.DeploymentHealthCheck:     true,
}

// SweepOrphans removes application containers whose deployment is no longer
// live (superseded, failed, rejected, archived) or no longer exists. It is
// the net under every path that retires a deployment: whatever one of them
// misses (a cold start that raced a supersede, a stop that failed, a
// restart mid-deploy) is removed here instead of running for good. Returns
// how many it removed.
func (s *ScaleService) SweepOrphans(ctx context.Context) (int, error) {
	lister, ok := s.runtime.(PlatformContainerLister)
	if !ok {
		return 0, nil
	}
	containers, err := lister.ListPlatformContainers(ctx)
	if err != nil {
		return 0, err
	}
	removed := 0
	statuses := map[string]domain.DeploymentStatus{}
	for _, c := range containers {
		if c.DeploymentID == "" {
			continue
		}
		status, seen := statuses[c.DeploymentID]
		if !seen {
			d, err := s.deployments.GetByID(ctx, c.DeploymentID)
			switch {
			case errors.Is(err, domain.ErrNotFound):
				status = "" // its application is gone
			case err != nil:
				log.Printf("scale: orphan sweep: deployment %s: %v", c.DeploymentID, err)
				continue
			default:
				status = d.Status
			}
			statuses[c.DeploymentID] = status
		}
		if containerKeepingStatuses[status] {
			continue
		}
		if err := s.runtime.Stop(ctx, c.ID); err != nil {
			log.Printf("scale: orphan sweep: remove %s: %v", c.Name, err)
			continue
		}
		removed++
		log.Printf("scale: removed %s, its deployment %s is %q", c.Name, c.DeploymentID, status)
	}
	return removed, nil
}

// ServiceForPath resolves the short application address, /{app}/{rest}: if
// rest's first segment names one of the running deployment's services, the
// request is for that service and the segment is consumed
// (/{app}/api/items -> "api", "/items"); otherwise it's for the application's
// default service (domain.DefaultService) with the whole of rest
// (/{app}/assets/x.js -> "frontend", "/assets/x.js").
func (s *ScaleService) ServiceForPath(ctx context.Context, appName, firstSegment string) (serviceName string, consumesSegment bool, err error) {
	app, err := s.apps.GetByName(ctx, appName)
	if err != nil {
		return "", false, err
	}
	deployment, err := s.deployments.CurrentRunning(ctx, app.ID)
	if err != nil {
		return "", false, err
	}
	states, err := s.states.ListForDeployment(ctx, deployment.ID)
	if err != nil {
		return "", false, err
	}
	names := make([]string, 0, len(states))
	for _, st := range states {
		if firstSegment != "" && st.ServiceName == firstSegment {
			return st.ServiceName, true, nil
		}
		names = append(names, st.ServiceName)
	}
	if def := domain.DefaultService(names); def != "" {
		return def, false, nil
	}
	return "", false, domain.ErrServiceStateNotFound
}

// EnsureRunningByName implements the proxy's entry point (FR-053): resolve
// a public application/service name to its current live deployment, then
// ensure a container is up.
func (s *ScaleService) EnsureRunningByName(ctx context.Context, appName, serviceName string) (domain.ResolvedService, error) {
	app, err := s.apps.GetByName(ctx, appName)
	if err != nil {
		return domain.ResolvedService{}, err
	}
	deployment, err := s.deployments.CurrentRunning(ctx, app.ID)
	if err != nil {
		return domain.ResolvedService{}, err
	}
	hostPort, err := s.EnsureRunning(ctx, deployment.ID, serviceName)
	if err != nil {
		return domain.ResolvedService{}, err
	}
	// Who the request was for, not only where it goes: Module T counts it
	// against this application, service and environment.
	return domain.ResolvedService{
		ApplicationID: app.ID, DeploymentID: deployment.ID, Environment: deployment.Environment,
		ServiceName: serviceName, HostPort: hostPort,
	}, nil
}

// EnsureRunning implements FR-052 (touch activity on a live service) and
// FR-053 (cold-start a scaled-to-zero one). Concurrent calls for the same
// key are coalesced via singleflight — see the field doc comment.
func (s *ScaleService) EnsureRunning(ctx context.Context, deploymentID, serviceName string) (int, error) {
	key := deploymentID + ":" + serviceName
	v, err, _ := s.coldStart.Do(key, func() (any, error) {
		// The start is the service's, not one request's: it runs to the end
		// even when the request that triggered it goes away, and every
		// request coalesced onto it shares the outcome. Cut off on the first
		// request's context, a browser that left mid-start (0.03 s in, as
		// reproduced) left a container created but never started, and every
		// later cold start collided with its name: sti-production-report's
		// API was down for three days (2026-10-30).
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), coldStartTimeout)
		defer cancel()
		if port, running, err := s.states.TouchRunning(ctx, deploymentID, serviceName); err != nil {
			return nil, err
		} else if running {
			return port, nil
		}
		state, err := s.states.Get(ctx, deploymentID, serviceName)
		if err != nil {
			return nil, err
		}
		if !state.ScaledToZero() {
			// Started by someone else between the two reads.
			return *state.HostPort, nil
		}

		containerName := fmt.Sprintf("platform-run-%s-%s", shortID(deploymentID), sanitizeName(serviceName))
		// FR-062/FR-063: a cold-started container is a new container too —
		// scaling to zero and back must not quietly drop the application's
		// database connection.
		dep, err := s.deployments.GetByID(ctx, deploymentID)
		if err != nil {
			return nil, fmt.Errorf("cold start: failed to resolve the deployment's application: %w", err)
		}
		wiring, err := s.resources.WiringFor(ctx, dep.ApplicationID)
		if err != nil {
			return nil, fmt.Errorf("cold start: failed to resolve the application's database and secrets: %w", err)
		}
		running, err := s.runtime.StartContainer(ctx, domain.ContainerSpec{
			Name: containerName, ImageRef: state.ImageRef, ContainerPort: state.ContainerPort,
			Env: wiring.Env, NetworkID: wiring.NetworkID,
			Log: domain.LogSource{ApplicationID: dep.ApplicationID, DeploymentID: deploymentID, Service: serviceName},
		})
		if err != nil {
			return nil, fmt.Errorf("cold start service %s: %w", serviceName, err)
		}

		checkURL := fmt.Sprintf("http://host.docker.internal:%d", running.HostPort)
		if err := s.runtime.HealthCheck(ctx, checkURL, 15*time.Second); err != nil {
			_ = s.runtime.Stop(ctx, running.ContainerID)
			return nil, fmt.Errorf("cold-started service %s failed health check: %w", serviceName, err)
		}

		if err := s.states.SetContainer(ctx, deploymentID, serviceName, running.ContainerID, running.HostPort); err != nil {
			return nil, fmt.Errorf("record cold-started container: %w", err)
		}
		s.recordEventBestEffort(ctx, deploymentID, serviceName, domain.ScaledUp, domain.TriggerColdStart)
		return running.HostPort, nil
	})
	if err != nil {
		return 0, err
	}
	return v.(int), nil
}

// SweepIdle implements FR-052: scales down every eligible service that's
// had no activity for idleTimeout. Intended to be called periodically by a
// background goroutine (see cmd/api/main.go).
//
// The sweep claims a service before it stops it: ClaimIdle clears the
// state only if the container is the one listed and nothing touched the
// service since the idle cutoff, in one compare-and-swap. A request (or a
// scheduled run, DEC-036) that touched it first wins, and the container is
// left running; one that comes after the claim finds the service scaled to
// zero and cold-starts it. It used to be the other way round, stop first
// and clear after: the seconds a `docker stop` takes were a window in
// which EnsureRunning handed out the port of a container being stopped.
// Scheduled runs, which come exactly when an application has been idle,
// hit it at once (verify_schedules.py, 2026-12-14: the run's call got EOF).
func (s *ScaleService) SweepIdle(ctx context.Context, idleTimeout time.Duration) (scaledDown int, err error) {
	candidates, err := s.states.ListEligibleActive(ctx)
	if err != nil {
		return 0, fmt.Errorf("list eligible active services: %w", err)
	}

	for _, c := range candidates {
		if time.Since(c.LastActiveAt) < idleTimeout {
			continue
		}
		if c.ContainerID == nil {
			continue // already scaled to zero by the time we got here
		}
		claimed, err := s.states.ClaimIdle(ctx, c.DeploymentID, c.ServiceName, *c.ContainerID, time.Now().Add(-idleTimeout))
		if err != nil {
			log.Printf("scale: failed to claim idle %s/%s: %v", c.DeploymentID, c.ServiceName, err)
			continue
		}
		if !claimed {
			continue // used again, or replaced, since it was listed
		}
		if err := s.runtime.Stop(ctx, *c.ContainerID); err != nil {
			// The state already says scaled to zero, so the next request
			// starts a new container; the orphan sweep removes this one.
			log.Printf("scale: failed to stop idle container for %s/%s: %v", c.DeploymentID, c.ServiceName, err)
		}
		scaledDown++
		s.recordEventBestEffort(ctx, c.DeploymentID, c.ServiceName, domain.ScaledToZero, domain.TriggerIdleTimeout)
	}
	return scaledDown, nil
}

func (s *ScaleService) ScaleEvents(ctx context.Context, deploymentIDs []string, limit int) ([]domain.ScaleEvent, error) {
	return s.events.ListForApplication(ctx, deploymentIDs, limit)
}

func (s *ScaleService) recordEventBestEffort(ctx context.Context, deploymentID, serviceName string, direction domain.ScaleDirection, reason string) {
	if err := s.events.Record(ctx, deploymentID, serviceName, direction, reason); err != nil {
		log.Printf("scale: failed to record %s event for %s/%s: %v", direction, deploymentID, serviceName, err)
	}
}
