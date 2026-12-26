package service

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"

	"platform-api/internal/domain"
)

// AccessUsers finds the accounts access is given to.
type AccessUsers interface {
	GetByID(ctx context.Context, id string) (domain.User, error)
	GetByEmail(ctx context.Context, email string) (domain.User, error)
}

// AccessService is user access control in the Portal (DEC-038): an
// administrator makes another account an administrator, or adds an
// approver's public key, without editing .env or restarting. Every change
// is audited and told to every administrator and approver, so a change
// nobody expected is seen.
type AccessService struct {
	dir      *EmailAdminDirectory
	store    AccessStore
	users    AccessUsers
	audit    AuditRecorder
	notifier AuthNotifier
}

func NewAccessService(dir *EmailAdminDirectory, store AccessStore, users AccessUsers, audit AuditRecorder, notifier AuthNotifier) *AccessService {
	return &AccessService{dir: dir, store: store, users: users, audit: audit, notifier: notifier}
}

// Overview is GET /admin/access.
type AccessOverview struct {
	Admins []domain.AccessAdmin `json:"admins"`
	Keys   []domain.AccessKey   `json:"keys"`
	// SignedApprovals: production approvals need a signature from a key.
	SignedApprovals bool `json:"signed_approvals"`
}

func (s *AccessService) requireAdmin(caller domain.User, cred domain.Credential) error {
	if err := requireSession(cred); err != nil {
		return err
	}
	if !s.dir.IsAdmin(caller.Email) {
		return domain.ErrUnauthorized
	}
	return nil
}

func (s *AccessService) Overview(caller domain.User) (AccessOverview, error) {
	if !s.dir.IsAdmin(caller.Email) {
		return AccessOverview{}, domain.ErrUnauthorized
	}
	admins, keys := s.dir.Access()
	return AccessOverview{Admins: admins, Keys: keys, SignedApprovals: s.dir.HasApproverKeys()}, nil
}

func (s *AccessService) record(ctx context.Context, actor domain.User, action domain.AuditAction, targetID, detail string) {
	if s.audit == nil {
		return
	}
	if err := s.audit.Record(ctx, domain.AuditEntry{ActorUserID: actor.ID, Action: action, ResourceType: "user",
		ResourceID: targetID, Outcome: domain.AuditSuccess, Detail: detail}); err != nil {
		log.Printf("access: audit %s: %v", action, err)
	}
}

// tell notifies every administrator and approver, and the account the
// change is about.
func (s *AccessService) tell(ctx context.Context, target domain.User, title, detail string) {
	if s.notifier == nil {
		return
	}
	ids := map[string]bool{target.ID: true}
	for _, id := range s.dir.AdminUserIDs(ctx) {
		ids[id] = true
	}
	for _, k := range s.dir.Keys() {
		if u, err := s.users.GetByEmail(ctx, k.Email); err == nil {
			ids[u.ID] = true
		}
	}
	for id := range ids {
		s.notifier.NotifyUser(ctx, id, domain.NotificationAccount, title, detail, "user", target.ID)
	}
}

func (s *AccessService) reload(ctx context.Context) {
	if err := s.dir.Reload(ctx); err != nil {
		log.Printf("access: reload: %v", err)
	}
}

// GrantAdmin makes an account an administrator.
func (s *AccessService) GrantAdmin(ctx context.Context, caller domain.User, cred domain.Credential, userID string) (domain.User, error) {
	if err := s.requireAdmin(caller, cred); err != nil {
		return domain.User{}, err
	}
	target, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return domain.User{}, err
	}
	if s.dir.IsAdmin(target.Email) {
		return domain.User{}, domain.ErrAlreadyAdmin
	}
	added, err := s.store.GrantAdmin(ctx, target.ID, caller.ID)
	if err != nil {
		return domain.User{}, err
	}
	if !added {
		return domain.User{}, domain.ErrAlreadyAdmin
	}
	s.reload(ctx)
	s.record(ctx, caller, domain.AuditActionGrantAdmin, target.ID, fmt.Sprintf("made %s an administrator", target.Email))
	s.tell(ctx, target, fmt.Sprintf("%s is now an administrator", target.Email),
		fmt.Sprintf("%s made %s a platform administrator in the Portal.", caller.Email, target.Email))
	return target, nil
}

// RevokeAdmin ends an administrator's access given in the Portal. Not one's
// own, so there is always at least one administrator: the caller.
func (s *AccessService) RevokeAdmin(ctx context.Context, caller domain.User, cred domain.Credential, userID string) (domain.User, error) {
	if err := s.requireAdmin(caller, cred); err != nil {
		return domain.User{}, err
	}
	target, err := s.users.GetByID(ctx, userID)
	if err != nil {
		return domain.User{}, err
	}
	if target.ID == caller.ID {
		return domain.User{}, domain.ErrRevokeOwnAdmin
	}
	if s.dir.inSettings(target.Email) {
		return domain.User{}, domain.ErrSetInSettings
	}
	removed, err := s.store.RevokeAdmin(ctx, target.ID)
	if err != nil {
		return domain.User{}, err
	}
	if !removed {
		return domain.User{}, domain.ErrNotAdminGrant
	}
	s.reload(ctx)
	s.record(ctx, caller, domain.AuditActionRevokeAdmin, target.ID, fmt.Sprintf("removed %s as an administrator", target.Email))
	s.tell(ctx, target, fmt.Sprintf("%s is no longer an administrator", target.Email),
		fmt.Sprintf("%s removed %s's platform administrator access in the Portal.", caller.Email, target.Email))
	return target, nil
}

// AddApproverKey adds a public key, pasted as `company-deploy approver
// keygen` printed it. The email in the line must be an account's.
func (s *AccessService) AddApproverKey(ctx context.Context, caller domain.User, cred domain.Credential, line, label string) (domain.AccessKey, error) {
	if err := s.requireAdmin(caller, cred); err != nil {
		return domain.AccessKey{}, err
	}
	email, pub, err := domain.ParseApproverKeyLine(line)
	if err != nil {
		return domain.AccessKey{}, err
	}
	target, err := s.users.GetByEmail(ctx, email)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.AccessKey{}, fmt.Errorf("%w: %s has no account; they register first", domain.ErrNotFound, email)
	}
	if err != nil {
		return domain.AccessKey{}, err
	}
	fp := domain.KeyFingerprint(pub)
	for _, k := range s.dir.Keys() {
		if k.Fingerprint == fp {
			return domain.AccessKey{}, domain.ErrApproverKeyExists
		}
	}
	label = strings.TrimSpace(label)
	if len(label) > 100 {
		label = label[:100]
	}
	id, err := s.store.AddApproverKey(ctx, target.ID, pub, fp, label, caller.ID)
	if err != nil {
		return domain.AccessKey{}, err
	}
	s.reload(ctx)
	s.record(ctx, caller, domain.AuditActionAddApproverKey, target.ID, fmt.Sprintf("added approver key %s for %s", fp, target.Email))
	s.tell(ctx, target, fmt.Sprintf("Approver key added for %s", target.Email),
		fmt.Sprintf("%s added an approver key for %s (%s). Its holder can now sign production approvals. "+
			"If nobody expected this, remove it on the Users page.", caller.Email, target.Email, fp))
	return domain.AccessKey{ID: id, UserID: target.ID, Email: target.Email, Fingerprint: fp, Label: label,
		Source: domain.AccessFromPortal, AddedBy: caller.Email}, nil
}

// RevokeApproverKey removes a key added in the Portal. Never the last key:
// with none left, owners would approve their own production deployments.
func (s *AccessService) RevokeApproverKey(ctx context.Context, caller domain.User, cred domain.Credential, keyID string) (domain.AccessKey, error) {
	if err := s.requireAdmin(caller, cred); err != nil {
		return domain.AccessKey{}, err
	}
	_, keys := s.dir.Access()
	found := false
	for _, k := range keys {
		if k.Source == domain.AccessFromPortal && k.ID == keyID {
			found = true
		}
	}
	if !found {
		return domain.AccessKey{}, domain.ErrApproverKeyUnknown
	}
	if len(keys) <= 1 {
		return domain.AccessKey{}, domain.ErrLastApproverKey
	}
	k, err := s.store.RevokeApproverKey(ctx, keyID, caller.ID)
	if err != nil {
		return domain.AccessKey{}, err
	}
	s.reload(ctx)
	fp := domain.KeyFingerprint(k.PublicKey)
	s.record(ctx, caller, domain.AuditActionRevokeApproverKey, k.UserID, fmt.Sprintf("removed approver key %s of %s", fp, k.Email))
	target := domain.User{ID: k.UserID, Email: k.Email}
	s.tell(ctx, target, fmt.Sprintf("Approver key removed for %s", k.Email),
		fmt.Sprintf("%s removed the approver key %s of %s. It can no longer sign approvals.", caller.Email, fp, k.Email))
	return domain.AccessKey{ID: k.ID, UserID: k.UserID, Email: k.Email, Fingerprint: fp, Label: k.Label, Source: domain.AccessFromPortal}, nil
}
