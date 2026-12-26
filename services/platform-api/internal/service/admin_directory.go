package service

import (
	"context"
	"log"
	"sort"
	"strings"
	"sync"

	"platform-api/internal/domain"
)

type UserByEmail interface {
	GetByEmail(ctx context.Context, email string) (domain.User, error)
}

// AccessStore keeps the administrators and approver keys set in the Portal
// (DEC-038; postgres.AccessRepo).
type AccessStore interface {
	Admins(ctx context.Context) ([]domain.StoredAdmin, error)
	GrantAdmin(ctx context.Context, userID, grantedBy string) (bool, error)
	RevokeAdmin(ctx context.Context, userID string) (bool, error)
	ApproverKeys(ctx context.Context) ([]domain.StoredApproverKey, error)
	AddApproverKey(ctx context.Context, userID string, pub []byte, fingerprint, label, addedBy string) (string, error)
	RevokeApproverKey(ctx context.Context, id, revokedBy string) (domain.StoredApproverKey, error)
}

// EmailAdminDirectory says who the platform administrators and approvers
// are: PLATFORM_ADMIN_EMAILS and PLATFORM_APPROVER_KEYS, plus those set in
// the Portal (DEC-038) once a store is attached. The Portal's part is held
// in memory, read at start and again after every change, so the checks
// every request makes don't query the database. One platform-api process
// makes every change, so the copy can't go stale.
type EmailAdminDirectory struct {
	users   UserByEmail
	emails  []string
	envKeys []domain.ApproverKey

	store    AccessStore
	mu       sync.RWMutex
	dbAdmins []domain.StoredAdmin
	dbKeys   []domain.StoredApproverKey
}

func NewEmailAdminDirectory(users UserByEmail, emails []string) *EmailAdminDirectory {
	return &EmailAdminDirectory{users: users, emails: emails}
}

// SetApproverKeys sets the keys from PLATFORM_APPROVER_KEYS.
func (d *EmailAdminDirectory) SetApproverKeys(keys []domain.ApproverKey) { d.envKeys = keys }

// SetStore attaches the Portal's grants and reads them.
func (d *EmailAdminDirectory) SetStore(ctx context.Context, store AccessStore) error {
	d.store = store
	return d.Reload(ctx)
}

// Reload reads the Portal's grants again.
func (d *EmailAdminDirectory) Reload(ctx context.Context) error {
	if d.store == nil {
		return nil
	}
	admins, err := d.store.Admins(ctx)
	if err != nil {
		return err
	}
	keys, err := d.store.ApproverKeys(ctx)
	if err != nil {
		return err
	}
	d.mu.Lock()
	d.dbAdmins, d.dbKeys = admins, keys
	d.mu.Unlock()
	return nil
}

func sameEmail(a, b string) bool { return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b)) }

func (d *EmailAdminDirectory) inSettings(email string) bool {
	for _, e := range d.emails {
		if sameEmail(e, email) {
			return true
		}
	}
	return false
}

// IsAdmin reports whether email is an administrator, from the settings or
// the Portal. Case doesn't matter.
func (d *EmailAdminDirectory) IsAdmin(email string) bool {
	if d.inSettings(email) {
		return true
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, a := range d.dbAdmins {
		if sameEmail(a.Email, email) {
			return true
		}
	}
	return false
}

// Emails is every administrator's email.
func (d *EmailAdminDirectory) Emails() []string {
	out := append([]string{}, d.emails...)
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, a := range d.dbAdmins {
		if !d.inSettings(a.Email) {
			out = append(out, a.Email)
		}
	}
	return out
}

func (d *EmailAdminDirectory) AdminUserIDs(ctx context.Context) []string {
	ids := []string{}
	seen := map[string]bool{}
	for _, email := range d.emails {
		if d.users == nil {
			break
		}
		u, err := d.users.GetByEmail(ctx, email)
		if err != nil {
			log.Printf("admins: %s has no account yet", email)
			continue
		}
		if !seen[u.ID] {
			seen[u.ID] = true
			ids = append(ids, u.ID)
		}
	}
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, a := range d.dbAdmins {
		if !seen[a.UserID] {
			seen[a.UserID] = true
			ids = append(ids, a.UserID)
		}
	}
	return ids
}

// Keys is every approver key: the settings' and the Portal's.
func (d *EmailAdminDirectory) Keys() []domain.ApproverKey {
	out := append([]domain.ApproverKey{}, d.envKeys...)
	d.mu.RLock()
	defer d.mu.RUnlock()
	for _, k := range d.dbKeys {
		out = append(out, domain.ApproverKey{Email: strings.ToLower(k.Email), PublicKey: k.PublicKey,
			Fingerprint: domain.KeyFingerprint(k.PublicKey)})
	}
	return out
}

// HasApproverKeys: whether production approvals must be signed.
func (d *EmailAdminDirectory) HasApproverKeys() bool { return len(d.Keys()) > 0 }

// IsApprover reports whether email holds an approver key.
func (d *EmailAdminDirectory) IsApprover(email string) bool {
	for _, k := range d.Keys() {
		if sameEmail(k.Email, email) {
			return true
		}
	}
	return false
}

// Access lists the administrators and approver keys, each with where it
// comes from.
func (d *EmailAdminDirectory) Access() ([]domain.AccessAdmin, []domain.AccessKey) {
	admins := []domain.AccessAdmin{}
	for _, e := range d.emails {
		admins = append(admins, domain.AccessAdmin{Email: strings.ToLower(strings.TrimSpace(e)), Source: domain.AccessFromSettings})
	}
	keys := []domain.AccessKey{}
	for _, k := range d.envKeys {
		keys = append(keys, domain.AccessKey{Email: k.Email, Fingerprint: k.Fingerprint, Source: domain.AccessFromSettings})
	}
	d.mu.RLock()
	for _, a := range d.dbAdmins {
		if d.inSettings(a.Email) {
			continue
		}
		at := a.GrantedAt
		admins = append(admins, domain.AccessAdmin{UserID: a.UserID, Email: a.Email, FullName: a.FullName,
			Source: domain.AccessFromPortal, GrantedBy: a.GrantedBy, GrantedAt: &at})
	}
	for _, k := range d.dbKeys {
		at := k.AddedAt
		keys = append(keys, domain.AccessKey{ID: k.ID, UserID: k.UserID, Email: k.Email,
			Fingerprint: domain.KeyFingerprint(k.PublicKey), Label: k.Label, Source: domain.AccessFromPortal,
			AddedBy: k.AddedBy, AddedAt: &at})
	}
	d.mu.RUnlock()
	sort.SliceStable(admins, func(i, j int) bool { return admins[i].Email < admins[j].Email })
	sort.SliceStable(keys, func(i, j int) bool { return keys[i].Email < keys[j].Email })
	return admins, keys
}
