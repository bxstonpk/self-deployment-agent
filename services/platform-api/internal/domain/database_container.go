package domain

import "time"

// DatabaseContainer is one database container (platform-db-*) as Docker
// lists it, running or stopped (asleep), for the orphan sweep
// (DatabaseService.SweepOrphans).
type DatabaseContainer struct {
	ID        string
	Name      string
	CreatedAt time.Time
}
