package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"platform-api/internal/domain"
)

// Working together on an application (DEC-040). The people who work on it
// are its active owners, co-owners and contributors, of it or of its dev
// copy (they are granted together). This file answers three things for
// them, over the same builds the source history lists:
//
//   - Head: the newest version (newest successful build of the application
//     or its dev copy whose source is kept), the caller's own newest, and
//     any build of someone else still running. The MCP's sync_application
//     uses it to bring a co-worker's changes into a folder.
//   - CheckBase: run before a build is accepted. An upload that started
//     from an older version than the newest, or that names none while
//     someone else made the newest, is refused, so nobody's work is
//     replaced without being brought in first (like a git push that isn't a
//     fast-forward).
//   - AnnounceNewVersion: after a build succeeds, everyone else who works
//     on the application is told.

// Coworker is someone who works on an application.
type Coworker struct {
	UserID string
	Email  string
	Role   domain.OwnershipRole
}

// SetNotifier tells co-workers about new versions.
func (s *SourceHistoryService) SetNotifier(n GovernanceNotifier) { s.notifier = n }

// coworkersOf is every active owner of the application (members[0]). Its
// dev copy's owners are granted from it (DevCopyService.joinCopy) and
// revoked with it, so the application's list is the one that counts: a
// copy-only grant never makes someone a co-worker.
func (s *SourceHistoryService) coworkersOf(ctx context.Context, members []familyMember) ([]Coworker, error) {
	seen := map[string]bool{}
	emails := map[string]string{}
	out := []Coworker{}
	for _, m := range members[:1] {
		owners, err := s.owners.ListForApplication(ctx, m.app.ID)
		if err != nil {
			return nil, err
		}
		for _, o := range owners {
			if o.Status != "active" || seen[o.UserID] {
				continue
			}
			seen[o.UserID] = true
			out = append(out, Coworker{UserID: o.UserID, Email: s.email(ctx, emails, o.UserID), Role: o.OwnershipRole})
		}
	}
	return out, nil
}

// Team is the application (never its dev copy) and the people who work on
// it; ErrNotACoworker if the caller isn't one of them.
func (s *SourceHistoryService) Team(ctx context.Context, caller domain.User, applicationID string) (domain.Application, []Coworker, error) {
	members, err := s.family(ctx, applicationID)
	if err != nil {
		return domain.Application{}, nil, err
	}
	team, err := s.coworkersOf(ctx, members)
	if err != nil {
		return domain.Application{}, nil, err
	}
	for _, c := range team {
		if c.UserID == caller.ID {
			return members[0].app, team, nil
		}
	}
	return domain.Application{}, nil, ErrNotACoworker
}

// HeadInfo is where an application's versions stand.
type HeadInfo struct {
	ApplicationID   string
	ApplicationName string
	Role            domain.OwnershipRole
	Head            *domain.HeadBuild  // nil: no successful build with its source yet
	Mine            *domain.HeadBuild  // the caller's own newest successful build
	Building        []domain.HeadBuild // others' builds still running
	Coworkers       []Coworker
}

func headOf(e SourceEntry) domain.HeadBuild {
	return domain.HeadBuild{BuildID: e.Build.ID, ApplicationName: e.ApplicationName, DevCopy: e.DevCopy,
		By: e.TriggeredBy, ByUserID: e.Build.TriggeredBy, At: e.Build.StartedAt}
}

func building(b domain.Build) bool {
	return b.Status == domain.BuildQueued || b.Status == domain.BuildInProgress
}

// Head answers for the people who work on the application only.
func (s *SourceHistoryService) Head(ctx context.Context, caller domain.User, applicationID string) (HeadInfo, error) {
	members, err := s.family(ctx, applicationID)
	if err != nil {
		return HeadInfo{}, err
	}
	role, err := s.coworkerRole(ctx, caller, members)
	if err != nil {
		return HeadInfo{}, err
	}
	team, err := s.coworkersOf(ctx, members)
	if err != nil {
		return HeadInfo{}, err
	}
	entries, err := s.listFamily(ctx, members)
	if err != nil {
		return HeadInfo{}, err
	}
	info := HeadInfo{ApplicationID: members[0].app.ID, ApplicationName: members[0].app.Name, Role: role,
		Building: []domain.HeadBuild{}, Coworkers: team}
	for _, e := range entries {
		switch {
		case building(e.Build) && e.Build.TriggeredBy != caller.ID:
			info.Building = append(info.Building, headOf(e))
		case e.Build.Status == domain.BuildSucceeded && e.Kept:
			h := headOf(e)
			if info.Head == nil {
				info.Head = &h
			}
			if info.Mine == nil && e.Build.TriggeredBy == caller.ID {
				info.Mine = &h
			}
		}
	}
	return info, nil
}

// CheckBase decides whether an upload by the caller to applicationID (the
// application or its dev copy) may be built. base is the build the
// uploader's folder started from ("" when it doesn't say). Returns a
// *domain.StaleBaseError or domain.ErrUnknownBase to refuse; nil to go on.
// An application that doesn't exist, or a caller who doesn't work on it,
// is left to the build's own checks.
func (s *SourceHistoryService) CheckBase(ctx context.Context, caller domain.User, applicationID, base string) error {
	members, err := s.family(ctx, applicationID)
	if errors.Is(err, domain.ErrNotFound) || errors.Is(err, domain.ErrApplicationNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	entries, err := s.listFamily(ctx, members)
	if err != nil {
		return err
	}
	name := members[0].app.Name
	var head *SourceEntry
	baseFound := false
	for i := range entries {
		e := &entries[i]
		if building(e.Build) && e.Build.TriggeredBy != caller.ID {
			return &domain.StaleBaseError{ApplicationName: name, Head: headOf(*e), Building: true}
		}
		if e.Build.Status != domain.BuildSucceeded {
			continue
		}
		if head == nil && e.Kept {
			head = e
		}
		if e.Build.ID == base {
			baseFound = true
		}
	}
	switch {
	case base != "" && !baseFound:
		return domain.ErrUnknownBase
	case head == nil:
		return nil
	case base != "" && head.Build.ID != base:
		return &domain.StaleBaseError{ApplicationName: name, Head: headOf(*head)}
	case base == "" && head.Build.TriggeredBy != caller.ID:
		// Someone else made the newest version, and this upload can't say
		// it includes it. One person working alone is never refused.
		return &domain.StaleBaseError{ApplicationName: name, Head: headOf(*head), NoBase: true}
	}
	return nil
}

// AnnounceNewVersion tells everyone else who works on the application
// about the caller's newest successful build, if it started at or after
// since. Errors are logged: the build has already happened.
func (s *SourceHistoryService) AnnounceNewVersion(ctx context.Context, caller domain.User, applicationID string, since time.Time) {
	if s.notifier == nil {
		return
	}
	members, err := s.family(ctx, applicationID)
	if err != nil {
		return
	}
	entries, err := s.listFamily(ctx, members)
	if err != nil {
		log.Printf("coworking: announce: %v", err)
		return
	}
	var built *SourceEntry
	for i := range entries {
		e := &entries[i]
		if e.Build.TriggeredBy == caller.ID && e.Build.Status == domain.BuildSucceeded && !e.Build.StartedAt.Before(since) {
			built = e
			break
		}
	}
	if built == nil {
		return
	}
	team, err := s.coworkersOf(ctx, members)
	if err != nil {
		log.Printf("coworking: announce: %v", err)
		return
	}
	parent := members[0].app
	where := parent.Name
	if built.DevCopy {
		where = built.ApplicationName + " (the dev copy)"
	}
	short := built.Build.ID
	if len(short) > 8 {
		short = short[:8]
	}
	for _, c := range team {
		if c.UserID == caller.ID {
			continue
		}
		s.notifier.NotifyUser(ctx, c.UserID, domain.NotificationCoworking,
			fmt.Sprintf("%s deployed a new version of %s", caller.Email, parent.Name),
			fmt.Sprintf("Build %s, to %s. Before you deploy %s again, your AI assistant brings these changes into your folder "+
				"(sync_application); a deploy that would replace them is refused.", short, where, parent.Name),
			"application", parent.ID)
	}
}
