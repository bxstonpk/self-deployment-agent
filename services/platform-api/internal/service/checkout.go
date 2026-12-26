package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"log"

	"platform-api/internal/domain"
)

// Checkout: a co-worker takes an application's source to carry on its work
// (DEC-039). Only someone who works on the application, an active owner,
// co-owner or contributor of it or of its dev copy, may. Unlike reading the
// source history, administrators and approvers get no exception here:
// reviewing a build is part of their job, carrying on its development is
// not.

var ErrNotACoworker = errors.New("only the application's owners, co-owners and contributors can check out its source; ask its owner to add you (grant_application_access)")

// CheckoutResult is the archive and what it is.
type CheckoutResult struct {
	Archive         io.ReadCloser
	Size            int64
	SHA256          string
	Build           domain.Build
	ApplicationID   string // the application, never the dev copy
	ApplicationName string
	DevCopy         bool // the build is of the dev copy
	Role            domain.OwnershipRole
	Deployments     []SourceDeployment
}

// SetAudit records each checkout in the application's audit trail.
func (s *SourceHistoryService) SetAudit(audit AuditRecorder) { s.audit = audit }

// coworkerRole is the caller's role on the application (members[0], never
// the dev copy alone: see coworkersOf).
func (s *SourceHistoryService) coworkerRole(ctx context.Context, caller domain.User, members []familyMember) (domain.OwnershipRole, error) {
	for _, m := range members[:1] {
		owners, err := s.owners.ListForApplication(ctx, m.app.ID)
		if err != nil {
			return "", err
		}
		for _, o := range owners {
			if o.UserID == caller.ID && o.Status == "active" {
				return o.OwnershipRole, nil
			}
		}
	}
	return "", ErrNotACoworker
}

// Checkout opens a build's kept source: buildID, or (empty) the newest
// successful build of the application or its dev copy whose source is kept.
func (s *SourceHistoryService) Checkout(ctx context.Context, caller domain.User, applicationID, buildID string) (CheckoutResult, error) {
	members, err := s.family(ctx, applicationID)
	if err != nil {
		return CheckoutResult{}, err
	}
	role, err := s.coworkerRole(ctx, caller, members)
	if err != nil {
		return CheckoutResult{}, err
	}
	// The same listing as the history, newest first; the role check above
	// is the gate, so List's wider check is not relied on.
	var chosen *SourceEntry
	entries, err := s.listFamily(ctx, members)
	if err != nil {
		return CheckoutResult{}, err
	}
	for i := range entries {
		e := &entries[i]
		if buildID != "" {
			if e.Build.ID == buildID {
				chosen = e
				break
			}
			continue
		}
		if e.Build.Status == domain.BuildSucceeded && e.Kept {
			chosen = e
			break
		}
	}
	if chosen == nil || !chosen.Kept {
		return CheckoutResult{}, domain.ErrNotFound
	}
	appID := chosen.Build.ApplicationID
	f, _, err := s.sources.Open(appID, chosen.Build.ID)
	if err != nil {
		return CheckoutResult{}, domain.ErrNotFound
	}
	h := sha256.New()
	_, err = io.Copy(h, f)
	f.Close()
	if err != nil {
		return CheckoutResult{}, fmt.Errorf("read source: %w", err)
	}
	f, size, err := s.sources.Open(appID, chosen.Build.ID)
	if err != nil {
		return CheckoutResult{}, domain.ErrNotFound
	}
	parent := members[0].app
	if s.audit != nil {
		if err := s.audit.Record(ctx, domain.AuditEntry{ActorUserID: caller.ID, Action: domain.AuditActionCheckout,
			ResourceType: "application", ResourceID: parent.ID, Outcome: domain.AuditSuccess,
			Detail: fmt.Sprintf("checked out the source of build %s", chosen.Build.ID)}); err != nil {
			log.Printf("checkout: audit: %v", err)
		}
	}
	return CheckoutResult{Archive: f, Size: size, SHA256: fmt.Sprintf("%x", h.Sum(nil)), Build: chosen.Build,
		ApplicationID: parent.ID, ApplicationName: parent.Name, DevCopy: chosen.DevCopy, Role: role,
		Deployments: chosen.Deployments}, nil
}
