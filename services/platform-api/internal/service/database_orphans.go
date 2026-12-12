package service

import (
	"context"
	"log"
	"time"

	"platform-api/internal/domain"
)

// orphanDatabaseGrace is how old a database container with no record must
// be before the sweep removes it. Provision records the database only once
// it accepts connections (databaseReadyTimeout), so a younger one may still
// be on its way to being recorded.
const orphanDatabaseGrace = 15 * time.Minute

// DatabaseContainerLister is what the sweep needs from the runtime.
type DatabaseContainerLister interface {
	ListDatabaseContainers(ctx context.Context) ([]domain.DatabaseContainer, error)
}

// LiveDatabaseLister is what the sweep needs from the records.
type LiveDatabaseLister interface {
	ListLive(ctx context.Context) ([]domain.ProvisionedDatabase, error)
}

type databaseOrphans struct {
	containers DatabaseContainerLister
	live       LiveDatabaseLister
	now        func() time.Time
}

// SetOrphanSweep enables SweepOrphans. Optional: without it, the sweep does
// nothing.
func (s *DatabaseService) SetOrphanSweep(containers DatabaseContainerLister, live LiveDatabaseLister, now func() time.Time) {
	if now == nil {
		now = time.Now
	}
	s.orphans = &databaseOrphans{containers: containers, live: live, now: now}
}

// SweepOrphans removes database containers (platform-db-*) that no live
// database record names. Two ways leave one behind:
//   - platform-api stopped while it was provisioning: the container was
//     started, the record never written;
//   - deprovisioning recorded the database as gone but failed to remove its
//     container.
//
// Such a container holds memory for nothing. The first kind also keeps its
// name, so the application's next attempt to provision cannot create its
// database. Containers younger than orphanDatabaseGrace are left alone,
// because they may still be provisioning. Returns how many it removed.
func (s *DatabaseService) SweepOrphans(ctx context.Context) (int, error) {
	if s.orphans == nil {
		return 0, nil
	}
	containers, err := s.orphans.containers.ListDatabaseContainers(ctx)
	if err != nil {
		return 0, err
	}
	if len(containers) == 0 {
		return 0, nil
	}
	live, err := s.orphans.live.ListLive(ctx)
	if err != nil {
		return 0, err
	}
	recorded := make(map[string]bool, len(live))
	for _, d := range live {
		recorded[d.ContainerID] = true
	}
	now := s.orphans.now()
	removed := 0
	for _, c := range containers {
		if recorded[c.ID] || now.Sub(c.CreatedAt) < orphanDatabaseGrace {
			continue
		}
		if err := s.runtime.Stop(ctx, c.ID); err != nil {
			log.Printf("database: orphan sweep: remove %s: %v", c.Name, err)
			continue
		}
		removed++
		log.Printf("database: removed %s: no live database record names it", c.Name)
	}
	return removed, nil
}
