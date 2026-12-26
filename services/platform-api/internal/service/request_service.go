package service

import (
	"context"
	"fmt"

	"platform-api/internal/domain"
)

// Requests between the people who work on an application (DEC-040): "the
// dashboard page doesn't look right", for one of them, or anyone, to do.
// Only the application's active owners, co-owners and contributors raise,
// read and move them; administrators have their own concerns (DEC-034).
// The MCP's get_requests shows each employee's AI what waits for them, so
// a request reaches whoever's Claude Code works on the application next.

type AppRequestRepository interface {
	Create(ctx context.Context, applicationID, raisedBy, assigneeID string, n domain.NewAppRequest) (domain.AppRequest, error)
	Get(ctx context.Context, id string) (domain.AppRequest, error)
	// ListForApplication is newest first; activeOnly keeps open and
	// in-progress ones.
	ListForApplication(ctx context.Context, applicationID string, activeOnly bool) ([]domain.AppRequest, error)
	// ListWaitingFor is the active requests of applications the user is an
	// active owner of that are theirs to do: assigned to them, or to anyone
	// and raised by someone else.
	ListWaitingFor(ctx context.Context, userID string) ([]domain.AppRequest, error)
	// Transition moves a request from one of `from` to `to`, recording who
	// and the note; domain.ErrRequestTransition if it is in none of them.
	Transition(ctx context.Context, id string, from []domain.RequestStatus, to domain.RequestStatus, actorID, note string) (domain.AppRequest, error)
}

// RequestTeam resolves an application (a dev copy to its application) and
// who works on it, refusing anyone else (service.ErrNotACoworker).
type RequestTeam interface {
	Team(ctx context.Context, caller domain.User, applicationID string) (domain.Application, []Coworker, error)
}

type RequestService struct {
	repo     AppRequestRepository
	team     RequestTeam
	notifier GovernanceNotifier
	audit    AuditRecorder
}

func NewRequestService(repo AppRequestRepository, team RequestTeam, notifier GovernanceNotifier, audit AuditRecorder) *RequestService {
	return &RequestService{repo: repo, team: team, notifier: notifier, audit: audit}
}

// record audits a step against the application, so its owners see it in
// the application's audit trail.
func (s *RequestService) record(ctx context.Context, actor string, action domain.AuditAction, r domain.AppRequest) error {
	if s.audit == nil {
		return nil
	}
	if err := s.audit.Record(ctx, domain.AuditEntry{
		ActorUserID: actor, Action: action, ResourceType: "application", ResourceID: r.ApplicationID,
		Outcome: domain.AuditSuccess, Detail: fmt.Sprintf("request %s: %s (%s)", r.ID, r.Title, r.Status),
	}); err != nil {
		return fmt.Errorf("recorded, but the audit trail failed to record it: %w", err)
	}
	return nil
}

func (s *RequestService) tell(ctx context.Context, userIDs []string, actorID string, r domain.AppRequest, title, detail string) {
	if s.notifier == nil {
		return
	}
	seen := map[string]bool{actorID: true}
	for _, id := range userIDs {
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		s.notifier.NotifyUser(ctx, id, domain.NotificationCoworking, title, detail, "application", r.ApplicationID)
	}
}

// Raise is a co-worker's new request, for assignee (an email of someone
// who works on the application) or, with none, for anyone.
func (s *RequestService) Raise(ctx context.Context, caller domain.User, applicationID string, n domain.NewAppRequest) (domain.AppRequest, error) {
	n, err := n.Normalize()
	if err != nil {
		return domain.AppRequest{}, err
	}
	app, team, err := s.team.Team(ctx, caller, applicationID)
	if err != nil {
		return domain.AppRequest{}, err
	}
	if app.LifecycleStatus == domain.StatusDeleted {
		return domain.AppRequest{}, domain.ErrNotFound
	}
	assignee := ""
	if n.AssigneeEmail != "" {
		for _, c := range team {
			if c.Email == n.AssigneeEmail {
				assignee = c.UserID
			}
		}
		if assignee == "" {
			return domain.AppRequest{}, domain.ErrAssigneeNotCoworker
		}
	}
	r, err := s.repo.Create(ctx, app.ID, caller.ID, assignee, n)
	if err != nil {
		return domain.AppRequest{}, err
	}
	if err := s.record(ctx, caller.ID, domain.AuditActionRequestRaise, r); err != nil {
		return r, err
	}
	who := []string{assignee}
	forWhom := "you"
	if assignee == "" {
		who = who[:0]
		for _, c := range team {
			who = append(who, c.UserID)
		}
		forWhom = "anyone who works on it"
	}
	page := ""
	if r.Page != "" {
		page = " (" + r.Page + ")"
	}
	s.tell(ctx, who, caller.ID, r, fmt.Sprintf("%s: a request from %s", r.ApplicationName, caller.Email),
		fmt.Sprintf("\"%s\"%s, for %s. %s Your AI assistant sees it with get_requests.", r.Title, page, forWhom, r.Detail))
	return r, nil
}

// ForApplication is the application's requests, active ones only unless
// all is set. Asking with a dev copy's id answers for its application.
func (s *RequestService) ForApplication(ctx context.Context, caller domain.User, applicationID string, all bool) ([]domain.AppRequest, error) {
	app, _, err := s.team.Team(ctx, caller, applicationID)
	if err != nil {
		return nil, err
	}
	return s.repo.ListForApplication(ctx, app.ID, !all)
}

// Waiting is what waits for the caller across every application they work
// on.
func (s *RequestService) Waiting(ctx context.Context, caller domain.User) ([]domain.AppRequest, error) {
	return s.repo.ListWaitingFor(ctx, caller.ID)
}

// Move takes a request (in_progress), finishes it (done, with what was
// done), drops it (dismissed, with why), or reopens it (open). Anyone who
// works on the application may; the others concerned are told.
func (s *RequestService) Move(ctx context.Context, caller domain.User, applicationID, requestID string, to domain.RequestStatus, note string) (domain.AppRequest, error) {
	note, err := domain.NormalizeRequestNote(note)
	if err != nil {
		return domain.AppRequest{}, err
	}
	var from []domain.RequestStatus
	var action domain.AuditAction
	switch to {
	case domain.RequestInProgress:
		from, action = []domain.RequestStatus{domain.RequestOpen}, domain.AuditActionRequestStart
	case domain.RequestDone, domain.RequestDismissed:
		if note == "" {
			return domain.AppRequest{}, domain.ErrRequestNoteRequired
		}
		from, action = []domain.RequestStatus{domain.RequestOpen, domain.RequestInProgress}, domain.AuditActionRequestDone
		if to == domain.RequestDismissed {
			action = domain.AuditActionRequestDismiss
		}
	case domain.RequestOpen:
		from, action = []domain.RequestStatus{domain.RequestDone, domain.RequestDismissed}, domain.AuditActionRequestReopen
	default:
		return domain.AppRequest{}, domain.ErrRequestStatus
	}
	app, _, err := s.team.Team(ctx, caller, applicationID)
	if err != nil {
		return domain.AppRequest{}, err
	}
	r, err := s.repo.Get(ctx, requestID)
	if err != nil {
		return domain.AppRequest{}, err
	}
	if r.ApplicationID != app.ID {
		return domain.AppRequest{}, domain.ErrNotFound
	}
	r, err = s.repo.Transition(ctx, r.ID, from, to, caller.ID, note)
	if err != nil {
		return domain.AppRequest{}, err
	}
	if err := s.record(ctx, caller.ID, action, r); err != nil {
		return r, err
	}
	switch to {
	case domain.RequestInProgress:
		s.tell(ctx, []string{r.RaisedBy}, caller.ID, r, fmt.Sprintf("%s: %s is on your request", r.ApplicationName, caller.Email),
			fmt.Sprintf("\"%s\" is in progress.", r.Title))
	case domain.RequestDone:
		s.tell(ctx, []string{r.RaisedBy, r.AssigneeID}, caller.ID, r, fmt.Sprintf("%s: request done", r.ApplicationName),
			fmt.Sprintf("%s finished \"%s\": %s. Have a look, and reopen it if it isn't right.", caller.Email, r.Title, note))
	case domain.RequestDismissed:
		s.tell(ctx, []string{r.RaisedBy, r.AssigneeID}, caller.ID, r, fmt.Sprintf("%s: request dismissed", r.ApplicationName),
			fmt.Sprintf("%s dismissed \"%s\": %s.", caller.Email, r.Title, note))
	case domain.RequestOpen:
		detail := fmt.Sprintf("%s reopened \"%s\".", caller.Email, r.Title)
		if note != "" {
			detail += " " + note + "."
		}
		s.tell(ctx, []string{r.AssigneeID, r.RaisedBy}, caller.ID, r, fmt.Sprintf("%s: request reopened", r.ApplicationName), detail)
	}
	return r, nil
}
