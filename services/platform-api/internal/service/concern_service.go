package service

import (
	"context"
	"errors"
	"fmt"

	"platform-api/internal/domain"
)

// An administrator's concerns about an application (DEC-034): something
// seen in Analytics that its owners should fix. The employee's AI asks
// for them once per working session (the MCP's get_admin_concerns), so
// they are pulled, not pushed into other answers. Blocking ones refuse
// production deployments (DeploymentService checks BlockingFor) until an
// owner marks them fixed or an administrator closes them; dev is never
// blocked. A dev copy's concerns are its application's.

const (
	AuditActionConcernRaise       domain.AuditAction = "concern.raise"
	AuditActionConcernAcknowledge domain.AuditAction = "concern.acknowledge"
	AuditActionConcernFixed       domain.AuditAction = "concern.fixed"
	AuditActionConcernClose       domain.AuditAction = "concern.close"
	AuditActionConcernReopen      domain.AuditAction = "concern.reopen"
)

type AdminConcernRepository interface {
	Create(ctx context.Context, applicationID, raisedBy string, n domain.NewAdminConcern) (domain.AdminConcern, error)
	Get(ctx context.Context, id string) (domain.AdminConcern, error)
	// ListForApplication is newest first; activeOnly keeps open and
	// acknowledged ones.
	ListForApplication(ctx context.Context, applicationID string, activeOnly bool) ([]domain.AdminConcern, error)
	// List is every application's, newest change first; status "" is all.
	List(ctx context.Context, status domain.ConcernStatus, limit int) ([]domain.AdminConcern, error)
	// Transition moves a concern from one of `from` to `to`, recording who
	// and the note; domain.ErrConcernTransition if it is in none of them.
	Transition(ctx context.Context, id string, from []domain.ConcernStatus, to domain.ConcernStatus, actorID, note string) (domain.AdminConcern, error)
}

// ConcernAdmins are the platform administrators: who may raise and close
// concerns, and who hears when one is marked fixed.
type ConcernAdmins interface {
	IsAdmin(email string) bool
	AdminUserIDs(ctx context.Context) []string
}

type ConcernService struct {
	repo     AdminConcernRepository
	apps     ApplicationLifecycleRepository
	owners   ApplicationOwnerRepository
	admins   ConcernAdmins
	notifier GovernanceNotifier
	audit    AuditRecorder
	parents  CopyParents
}

func NewConcernService(repo AdminConcernRepository, apps ApplicationLifecycleRepository, owners ApplicationOwnerRepository,
	admins ConcernAdmins, notifier GovernanceNotifier, audit AuditRecorder) *ConcernService {
	return &ConcernService{repo: repo, apps: apps, owners: owners, admins: admins, notifier: notifier, audit: audit}
}

// SetDevCopies makes a dev copy's concerns its application's.
func (s *ConcernService) SetDevCopies(p CopyParents) { s.parents = p }

// home is the application a concern about applicationID belongs to: its
// application if it is a dev copy, else itself.
func (s *ConcernService) home(ctx context.Context, applicationID string) (string, error) {
	if s.parents == nil {
		return applicationID, nil
	}
	parent, err := s.parents.ParentOf(ctx, applicationID)
	if err != nil {
		return "", err
	}
	if parent != "" {
		return parent, nil
	}
	return applicationID, nil
}

func (s *ConcernService) isOwner(ctx context.Context, applicationID, userID string) (bool, error) {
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

func (s *ConcernService) isAdmin(caller domain.User) bool {
	return s.admins != nil && s.admins.IsAdmin(caller.Email)
}

// readable resolves the application (a dev copy to its application) and
// checks the caller is one of its owners or an administrator. An owner of
// the dev copy only is an owner of the application too (they are granted
// together), but both are checked.
func (s *ConcernService) readable(ctx context.Context, applicationID string, caller domain.User) (string, error) {
	if _, err := s.apps.GetByID(ctx, applicationID); err != nil {
		return "", err
	}
	home, err := s.home(ctx, applicationID)
	if err != nil {
		return "", err
	}
	if s.isAdmin(caller) {
		return home, nil
	}
	for _, id := range []string{home, applicationID} {
		ok, err := s.isOwner(ctx, id, caller.ID)
		if err != nil {
			return "", err
		}
		if ok {
			return home, nil
		}
	}
	return "", domain.ErrUnauthorized
}

// record audits a step against the application, not the concern, so its
// owners see every step in the application's audit trail (the audit log
// shows an entry to its actor and to the owners of the application it
// concerns). The concern's id is in the detail.
func (s *ConcernService) record(ctx context.Context, actor string, action domain.AuditAction, concern domain.AdminConcern) error {
	if err := s.audit.Record(ctx, domain.AuditEntry{
		ActorUserID: actor, Action: action, ResourceType: "application", ResourceID: concern.ApplicationID,
		Outcome: domain.AuditSuccess,
		Detail:  fmt.Sprintf("concern %s: %s (%s, %s)", concern.ID, concern.Title, concern.Severity, concern.Status),
	}); err != nil {
		return fmt.Errorf("recorded, but the audit trail failed to record it: %w", err)
	}
	return nil
}

// Raise is an administrator's new concern. One raised on a dev copy is
// its application's; the owners are told.
func (s *ConcernService) Raise(ctx context.Context, caller domain.User, applicationID string, n domain.NewAdminConcern) (domain.AdminConcern, error) {
	if !s.isAdmin(caller) {
		return domain.AdminConcern{}, domain.ErrUnauthorized
	}
	n, err := n.Normalize()
	if err != nil {
		return domain.AdminConcern{}, err
	}
	app, err := s.apps.GetByID(ctx, applicationID)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	if app.LifecycleStatus == domain.StatusDeleted {
		return domain.AdminConcern{}, domain.ErrNotFound
	}
	home, err := s.home(ctx, applicationID)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	if home != applicationID && n.Environment == "" {
		n.Environment = string(domain.EnvironmentDev) // seen on the dev copy
	}
	c, err := s.repo.Create(ctx, home, caller.ID, n)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	if err := s.record(ctx, caller.ID, AuditActionConcernRaise, c); err != nil {
		return c, err
	}
	if s.notifier != nil {
		effect := "It doesn't block anything: fix it when you can."
		if c.Severity == domain.ConcernBlocking {
			effect = "It blocks production deployments until an owner marks it fixed or an administrator closes it. Dev deployments aren't blocked."
		}
		where := ""
		if w := c.Where(); w != "" {
			where = " at " + w
		}
		s.notifier.NotifyOwners(ctx, home, domain.NotificationAdminConcern,
			fmt.Sprintf("A platform administrator raised a concern about %s: %s", c.ApplicationName, c.Title),
			fmt.Sprintf("%s%s. %s %s Your AI assistant sees it with get_admin_concerns. Raised by %s.",
				c.Title, where, c.Detail, effect, caller.Email),
			"admin_concern", c.ID)
	}
	return c, nil
}

// ForApplication is what the owners (and their AI) read: the
// application's concerns, active ones only unless all is set. Asking with
// a dev copy's id answers for its application.
func (s *ConcernService) ForApplication(ctx context.Context, caller domain.User, applicationID string, all bool) ([]domain.AdminConcern, error) {
	home, err := s.readable(ctx, applicationID, caller)
	if err != nil {
		return nil, err
	}
	return s.repo.ListForApplication(ctx, home, !all)
}

// All is the administrators' list across applications.
func (s *ConcernService) All(ctx context.Context, caller domain.User, status domain.ConcernStatus) ([]domain.AdminConcern, error) {
	if !s.isAdmin(caller) {
		return nil, domain.ErrUnauthorized
	}
	switch status {
	case "", domain.ConcernOpen, domain.ConcernAcknowledged, domain.ConcernFixed, domain.ConcernClosed:
	default:
		return nil, domain.ErrConcernTransition
	}
	return s.repo.List(ctx, status, 500)
}

// concernFor loads a concern and checks it belongs to applicationID (or
// its dev copy's application) and the caller may act on it.
func (s *ConcernService) concernFor(ctx context.Context, caller domain.User, applicationID, concernID string, ownerOnly bool) (domain.AdminConcern, error) {
	home, err := s.readable(ctx, applicationID, caller)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	if ownerOnly && s.isAdmin(caller) {
		ok, err := s.isOwner(ctx, home, caller.ID)
		if err != nil {
			return domain.AdminConcern{}, err
		}
		if !ok {
			return domain.AdminConcern{}, domain.ErrUnauthorized
		}
	}
	c, err := s.repo.Get(ctx, concernID)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	if c.ApplicationID != home {
		return domain.AdminConcern{}, domain.ErrNotFound
	}
	return c, nil
}

// Acknowledge is the owners' AI saying the employee has seen it. Doing it
// again is harmless.
func (s *ConcernService) Acknowledge(ctx context.Context, caller domain.User, applicationID, concernID string) (domain.AdminConcern, error) {
	c, err := s.concernFor(ctx, caller, applicationID, concernID, true)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	if c.Status == domain.ConcernAcknowledged {
		return c, nil
	}
	c, err = s.repo.Transition(ctx, concernID, []domain.ConcernStatus{domain.ConcernOpen}, domain.ConcernAcknowledged, caller.ID, "")
	if err != nil {
		return domain.AdminConcern{}, err
	}
	return c, s.record(ctx, caller.ID, AuditActionConcernAcknowledge, c)
}

// MarkFixed is an owner saying it is fixed, with what was done. It lifts a
// block; the administrators are told, and can close it or reopen it.
func (s *ConcernService) MarkFixed(ctx context.Context, caller domain.User, applicationID, concernID, note string) (domain.AdminConcern, error) {
	note, err := domain.NormalizeConcernNote(note)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	if note == "" {
		return domain.AdminConcern{}, domain.ErrConcernFixNote
	}
	c, err := s.concernFor(ctx, caller, applicationID, concernID, true)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	c, err = s.repo.Transition(ctx, c.ID, []domain.ConcernStatus{domain.ConcernOpen, domain.ConcernAcknowledged},
		domain.ConcernFixed, caller.ID, note)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	if err := s.record(ctx, caller.ID, AuditActionConcernFixed, c); err != nil {
		return c, err
	}
	if s.notifier != nil && s.admins != nil {
		for _, id := range s.admins.AdminUserIDs(ctx) {
			s.notifier.NotifyUser(ctx, id, domain.NotificationAdminConcern,
				fmt.Sprintf("%s: concern marked fixed", c.ApplicationName),
				fmt.Sprintf("%s marked \"%s\" fixed: %s. Close it if you agree, or reopen it.", caller.Email, c.Title, note),
				"admin_concern", c.ID)
		}
	}
	return c, nil
}

// Close is an administrator ending a concern: agreeing it is fixed, or
// dropping it.
func (s *ConcernService) Close(ctx context.Context, caller domain.User, concernID, note string) (domain.AdminConcern, error) {
	return s.adminMove(ctx, caller, concernID, note, AuditActionConcernClose,
		[]domain.ConcernStatus{domain.ConcernOpen, domain.ConcernAcknowledged, domain.ConcernFixed}, domain.ConcernClosed,
		"closed", "It no longer needs anything from you.")
}

// Reopen is an administrator saying a fixed or closed concern isn't over.
// A blocking one blocks production again.
func (s *ConcernService) Reopen(ctx context.Context, caller domain.User, concernID, note string) (domain.AdminConcern, error) {
	return s.adminMove(ctx, caller, concernID, note, AuditActionConcernReopen,
		[]domain.ConcernStatus{domain.ConcernFixed, domain.ConcernClosed}, domain.ConcernOpen,
		"reopened", "Your AI assistant will see it again with get_admin_concerns.")
}

func (s *ConcernService) adminMove(ctx context.Context, caller domain.User, concernID, note string, action domain.AuditAction,
	from []domain.ConcernStatus, to domain.ConcernStatus, verb, effect string) (domain.AdminConcern, error) {
	if !s.isAdmin(caller) {
		return domain.AdminConcern{}, domain.ErrUnauthorized
	}
	note, err := domain.NormalizeConcernNote(note)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	c, err := s.repo.Transition(ctx, concernID, from, to, caller.ID, note)
	if err != nil {
		return domain.AdminConcern{}, err
	}
	if err := s.record(ctx, caller.ID, action, c); err != nil {
		return c, err
	}
	if s.notifier != nil {
		detail := fmt.Sprintf("%s %s \"%s\".", caller.Email, verb, c.Title)
		if note != "" {
			detail += " Note: " + note + "."
		}
		if to == domain.ConcernOpen && c.Severity == domain.ConcernBlocking {
			effect = "It blocks production deployments again. " + effect
		}
		s.notifier.NotifyOwners(ctx, c.ApplicationID, domain.NotificationAdminConcern,
			fmt.Sprintf("%s: a platform administrator %s a concern", c.ApplicationName, verb),
			detail+" "+effect, "admin_concern", c.ID)
	}
	return c, nil
}

// BlockingFor is what refuses a production deployment: the application's
// active blocking concerns, as a *domain.BlockingConcernsError, or nil.
func (s *ConcernService) BlockingFor(ctx context.Context, applicationID string) error {
	active, err := s.repo.ListForApplication(ctx, applicationID, true)
	if err != nil {
		return fmt.Errorf("check the administrators' concerns: %w", err)
	}
	var blocking []domain.AdminConcern
	for _, c := range active {
		if c.Severity == domain.ConcernBlocking {
			blocking = append(blocking, c)
		}
	}
	if len(blocking) == 0 {
		return nil
	}
	return &domain.BlockingConcernsError{Concerns: blocking}
}

// IsBlockingConcerns reports whether err is a production deploy refused
// for blocking concerns.
func IsBlockingConcerns(err error) bool { return errors.Is(err, domain.ErrBlockingConcerns) }
