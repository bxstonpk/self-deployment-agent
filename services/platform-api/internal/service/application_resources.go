package service

import (
	"context"
	"fmt"

	"platform-api/internal/domain"
)

// DatabaseLifecycle is Module N as ApplicationResources needs it.
type DatabaseLifecycle interface {
	EnsureProvisioned(ctx context.Context, app domain.Application, declaredType string) (domain.ProvisionedDatabase, error)
	WiringFor(ctx context.Context, applicationID string) (RuntimeWiring, error)
	Deprovision(ctx context.Context, applicationID string) error
}

// SecretInjector is Module O as ApplicationResources needs it.
type SecretInjector interface {
	EnvFor(ctx context.Context, applicationID string) ([]string, error)
	DeleteAllForApplication(ctx context.Context, applicationID string) error
}

// ApplicationResources is everything the platform provides an application
// beyond its image — its database (Module N) and its secrets (Module O) —
// behind the one seam every container-starting path already uses. Deploy,
// resume, restart and scale-to-zero cold start each call WiringFor once and
// hand the result straight to the runtime, so adding Module O did not add
// a fifth call site to get wrong (see database_wiring_test.go for why that
// matters).
type ApplicationResources struct {
	databases DatabaseLifecycle
	secrets   SecretInjector
	backups   BackupPurger
	sources   BackupPurger
	handoffs  BackupPurger
	// scheduleToken is PLATFORM_SCHEDULE_TOKEN for every container (DEC-036).
	scheduleToken func(ctx context.Context, applicationID string) ([]string, error)
}

// SetScheduleToken gives every container its application's schedule token.
func (r *ApplicationResources) SetScheduleToken(f func(ctx context.Context, applicationID string) ([]string, error)) {
	r.scheduleToken = f
}

// BackupPurger is the part of database backups (FR-064) that deleting an
// application needs.
type BackupPurger interface {
	PurgeApplication(ctx context.Context, applicationID string) error
}

// SetBackups makes Deprovision delete the application's backups too
// (FR-065: purge). Optional, so the many tests that build resources
// without backups keep working unchanged.
func (r *ApplicationResources) SetBackups(b BackupPurger) { r.backups = b }

// SetSources makes Deprovision delete the application's kept build sources.
func (r *ApplicationResources) SetSources(p BackupPurger) { r.sources = p }

// SetHandoffs makes Deprovision delete the application's IT handoff
// packages (DEC-033).
func (r *ApplicationResources) SetHandoffs(p BackupPurger) { r.handoffs = p }

func NewApplicationResources(databases DatabaseLifecycle, secrets SecretInjector) *ApplicationResources {
	return &ApplicationResources{databases: databases, secrets: secrets}
}

func (r *ApplicationResources) EnsureProvisioned(ctx context.Context, app domain.Application, declaredType string) (domain.ProvisionedDatabase, error) {
	return r.databases.EnsureProvisioned(ctx, app, declaredType)
}

// WiringFor merges the database's connection environment with the
// application's secrets. Fails closed if either can't be resolved: a
// container never starts with part of what it was promised.
func (r *ApplicationResources) WiringFor(ctx context.Context, applicationID string) (RuntimeWiring, error) {
	wiring, err := r.databases.WiringFor(ctx, applicationID)
	if err != nil {
		return RuntimeWiring{}, err
	}
	secretEnv, err := r.secrets.EnvFor(ctx, applicationID)
	if err != nil {
		return RuntimeWiring{}, fmt.Errorf("resolve application secrets: %w", err)
	}
	// A fresh slice rather than appending in place: the database's Env isn't
	// this function's to grow.
	env := make([]string, 0, len(wiring.Env)+len(secretEnv)+1)
	env = append(env, wiring.Env...)
	env = append(env, secretEnv...)
	if r.scheduleToken != nil {
		tokenEnv, err := r.scheduleToken(ctx, applicationID)
		if err != nil {
			return RuntimeWiring{}, fmt.Errorf("resolve the schedule token: %w", err)
		}
		env = append(env, tokenEnv...)
	}
	wiring.Env = env
	return wiring, nil
}

// Deprovision implements FR-050's resource teardown on Delete: the
// database first (FR-065), then every secret. If the database teardown
// fails, the secrets are left for the retry rather than half the
// application's resources going.
func (r *ApplicationResources) Deprovision(ctx context.Context, applicationID string) error {
	if err := r.databases.Deprovision(ctx, applicationID); err != nil {
		return err
	}
	if r.backups != nil {
		if err := r.backups.PurgeApplication(ctx, applicationID); err != nil {
			return fmt.Errorf("delete database backups: %w", err)
		}
	}
	if r.sources != nil {
		if err := r.sources.PurgeApplication(ctx, applicationID); err != nil {
			return fmt.Errorf("delete kept build sources: %w", err)
		}
	}
	if r.handoffs != nil {
		if err := r.handoffs.PurgeApplication(ctx, applicationID); err != nil {
			return fmt.Errorf("delete IT handoff packages: %w", err)
		}
	}
	if err := r.secrets.DeleteAllForApplication(ctx, applicationID); err != nil {
		return fmt.Errorf("delete application secrets: %w", err)
	}
	return nil
}
