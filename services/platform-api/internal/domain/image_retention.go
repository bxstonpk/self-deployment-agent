package domain

import "time"

// BuildImage is one image a build made (platform-build/*), as Docker has it.
type BuildImage struct {
	Ref     string
	Created time.Time
}

// RetentionBuild is a succeeded build whose images are still on the host,
// with what image retention needs to know about it.
type RetentionBuild struct {
	ID            string
	ApplicationID string
	ImageRefs     map[string]string
	CompletedAt   time.Time
	// InUse: a deployment of it is live, on its way, waiting for approval
	// or suspended.
	InUse bool
	// LastDeployedAt is when it last went live (nil: never did).
	LastDeployedAt *time.Time
	// ApplicationDeleted: its application is deleted (the row stays, for
	// the audit trail); nothing of it can be deployed again.
	ApplicationDeleted bool
}
