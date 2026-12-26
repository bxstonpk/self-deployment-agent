package service

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"testing"
	"time"

	"platform-api/internal/domain"
)

// memAccessStore is postgres.AccessRepo in memory.
type memAccessStore struct {
	users  map[string]domain.User
	admins map[string]domain.StoredAdmin
	keys   []domain.StoredApproverKey
	next   int
}

func (m *memAccessStore) Admins(ctx context.Context) ([]domain.StoredAdmin, error) {
	out := []domain.StoredAdmin{}
	for _, a := range m.admins {
		out = append(out, a)
	}
	return out, nil
}
func (m *memAccessStore) GrantAdmin(ctx context.Context, userID, grantedBy string) (bool, error) {
	if _, ok := m.admins[userID]; ok {
		return false, nil
	}
	m.admins[userID] = domain.StoredAdmin{UserID: userID, Email: m.users[userID].Email, GrantedBy: m.users[grantedBy].Email, GrantedAt: time.Now()}
	return true, nil
}
func (m *memAccessStore) RevokeAdmin(ctx context.Context, userID string) (bool, error) {
	_, ok := m.admins[userID]
	delete(m.admins, userID)
	return ok, nil
}
func (m *memAccessStore) ApproverKeys(ctx context.Context) ([]domain.StoredApproverKey, error) {
	return append([]domain.StoredApproverKey{}, m.keys...), nil
}
func (m *memAccessStore) AddApproverKey(ctx context.Context, userID string, pub []byte, fp, label, addedBy string) (string, error) {
	for _, k := range m.keys {
		if string(k.PublicKey) == string(pub) {
			return "", domain.ErrApproverKeyExists
		}
	}
	m.next++
	id := "key-" + string(rune('0'+m.next))
	m.keys = append(m.keys, domain.StoredApproverKey{ID: id, UserID: userID, Email: m.users[userID].Email, PublicKey: pub,
		Label: label, AddedBy: m.users[addedBy].Email, AddedAt: time.Now()})
	return id, nil
}
func (m *memAccessStore) RevokeApproverKey(ctx context.Context, id, by string) (domain.StoredApproverKey, error) {
	for i, k := range m.keys {
		if k.ID == id {
			m.keys = append(m.keys[:i], m.keys[i+1:]...)
			return k, nil
		}
	}
	return domain.StoredApproverKey{}, domain.ErrApproverKeyUnknown
}

func (m *memAccessStore) GetByID(ctx context.Context, id string) (domain.User, error) {
	if u, ok := m.users[id]; ok {
		return u, nil
	}
	return domain.User{}, domain.ErrNotFound
}
func (m *memAccessStore) GetByEmail(ctx context.Context, email string) (domain.User, error) {
	for _, u := range m.users {
		if strings.EqualFold(u.Email, email) {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrNotFound
}

type accessFixture struct {
	svc      *AccessService
	dir      *EmailAdminDirectory
	store    *memAccessStore
	notified *memAlertNotifier
	root     domain.User // in PLATFORM_ADMIN_EMAILS
	it       domain.User
	bob      domain.User
	session  domain.Credential
}

func newAccessFixture(t *testing.T, envKeys ...domain.ApproverKey) *accessFixture {
	t.Helper()
	root := domain.User{ID: "u-root", Email: "root@example.com"}
	it := domain.User{ID: "u-it", Email: "it@example.com"}
	bob := domain.User{ID: "u-bob", Email: "bob@example.com"}
	store := &memAccessStore{users: map[string]domain.User{root.ID: root, it.ID: it, bob.ID: bob}, admins: map[string]domain.StoredAdmin{}}
	dir := NewEmailAdminDirectory(store, []string{"Root@example.com"})
	dir.SetApproverKeys(envKeys)
	if err := dir.SetStore(context.Background(), store); err != nil {
		t.Fatal(err)
	}
	n := &memAlertNotifier{}
	return &accessFixture{svc: NewAccessService(dir, store, store, nil, n), dir: dir, store: store, notified: n,
		root: root, it: it, bob: bob, session: domain.Credential{ID: "c1", Kind: domain.CredentialSession}}
}

func keyLine(t *testing.T, email string) (string, ed25519.PublicKey) {
	t.Helper()
	pub, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return email + "=ed25519:" + base64.StdEncoding.EncodeToString(pub), pub
}

func TestAccess_GrantAndRevokeAdmin_TakeEffectAtOnce(t *testing.T) {
	fx := newAccessFixture(t)
	ctx := context.Background()
	if fx.dir.IsAdmin(fx.it.Email) {
		t.Fatal("IT is not an administrator yet")
	}
	if _, err := fx.svc.GrantAdmin(ctx, fx.root, fx.session, fx.it.ID); err != nil {
		t.Fatal(err)
	}
	if !fx.dir.IsAdmin("IT@example.com") {
		t.Fatal("granted, but not an administrator")
	}
	if ids := fx.dir.AdminUserIDs(ctx); len(ids) != 2 {
		t.Fatalf("admin ids: %v", ids)
	}
	if _, err := fx.svc.GrantAdmin(ctx, fx.root, fx.session, fx.it.ID); !errors.Is(err, domain.ErrAlreadyAdmin) {
		t.Fatalf("second grant: %v", err)
	}
	if len(fx.notified.sent) == 0 || !strings.Contains(fx.notified.sent[0].title, "now an administrator") {
		t.Fatalf("not told: %+v", fx.notified.sent)
	}
	// The new administrator can act too, but never on their own access.
	if _, err := fx.svc.RevokeAdmin(ctx, fx.it, fx.session, fx.it.ID); !errors.Is(err, domain.ErrRevokeOwnAdmin) {
		t.Fatalf("own revoke: %v", err)
	}
	if _, err := fx.svc.RevokeAdmin(ctx, fx.it, fx.session, fx.root.ID); !errors.Is(err, domain.ErrSetInSettings) {
		t.Fatalf("revoke a settings admin: %v", err)
	}
	if _, err := fx.svc.RevokeAdmin(ctx, fx.root, fx.session, fx.it.ID); err != nil {
		t.Fatal(err)
	}
	if fx.dir.IsAdmin(fx.it.Email) {
		t.Fatal("revoked, still an administrator")
	}
	if _, err := fx.svc.RevokeAdmin(ctx, fx.root, fx.session, fx.bob.ID); !errors.Is(err, domain.ErrNotAdminGrant) {
		t.Fatalf("revoke a non-admin: %v", err)
	}
}

func TestAccess_OnlyAnAdministratorsSession(t *testing.T) {
	fx := newAccessFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.GrantAdmin(ctx, fx.bob, fx.session, fx.bob.ID); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("employee grants: %v", err)
	}
	key := domain.Credential{ID: "k1", Kind: domain.CredentialAPIKey}
	if _, err := fx.svc.GrantAdmin(ctx, fx.root, key, fx.it.ID); !errors.Is(err, domain.ErrSessionRequired) {
		t.Fatalf("API key grants: %v", err)
	}
	line, _ := keyLine(t, fx.bob.Email)
	if _, err := fx.svc.AddApproverKey(ctx, fx.bob, fx.session, line, ""); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("employee adds a key: %v", err)
	}
	if _, err := fx.svc.Overview(fx.bob); !errors.Is(err, domain.ErrUnauthorized) {
		t.Fatalf("employee reads access: %v", err)
	}
	if _, err := fx.svc.GrantAdmin(ctx, fx.root, fx.session, "nobody"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("unknown account: %v", err)
	}
}

func TestAccess_ApproverKeys(t *testing.T) {
	fx := newAccessFixture(t)
	ctx := context.Background()
	if fx.dir.HasApproverKeys() {
		t.Fatal("no keys yet")
	}
	for _, bad := range []string{"", "it@example.com", "it@example.com=ed25519:notbase64!", "ed25519:AAAA", "it@example.com=ssh-rsa:AAAA"} {
		if _, err := fx.svc.AddApproverKey(ctx, fx.root, fx.session, bad, ""); !errors.Is(err, domain.ErrBadApproverKey) {
			t.Errorf("%q: %v", bad, err)
		}
	}
	stranger, _ := keyLine(t, "stranger@example.com")
	if _, err := fx.svc.AddApproverKey(ctx, fx.root, fx.session, stranger, ""); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("no account: %v", err)
	}
	line, pub := keyLine(t, "IT@example.com")
	k, err := fx.svc.AddApproverKey(ctx, fx.root, fx.session, "  "+line+"\n", "IT notebook")
	if err != nil {
		t.Fatal(err)
	}
	if k.Email != fx.it.Email || k.Fingerprint != domain.KeyFingerprint(pub) || k.Label != "IT notebook" {
		t.Fatalf("key: %+v", k)
	}
	if !fx.dir.IsApprover(fx.it.Email) || !fx.dir.HasApproverKeys() || len(fx.dir.Keys()) != 1 {
		t.Fatal("the key isn't in use")
	}
	if _, err := fx.svc.AddApproverKey(ctx, fx.root, fx.session, line, ""); !errors.Is(err, domain.ErrApproverKeyExists) {
		t.Fatalf("duplicate: %v", err)
	}
	// The same key under someone else's email is still the same key.
	sameKeyBob := "bob@example.com" + line[strings.Index(line, "="):]
	if _, err := fx.svc.AddApproverKey(ctx, fx.root, fx.session, sameKeyBob, ""); !errors.Is(err, domain.ErrApproverKeyExists) {
		t.Fatalf("same key, other account: %v", err)
	}
	// Never the last key.
	if _, err := fx.svc.RevokeApproverKey(ctx, fx.root, fx.session, k.ID); !errors.Is(err, domain.ErrLastApproverKey) {
		t.Fatalf("last key: %v", err)
	}
	line2, _ := keyLine(t, fx.root.Email)
	if _, err := fx.svc.AddApproverKey(ctx, fx.root, fx.session, line2, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := fx.svc.RevokeApproverKey(ctx, fx.root, fx.session, k.ID); err != nil {
		t.Fatal(err)
	}
	if fx.dir.IsApprover(fx.it.Email) {
		t.Fatal("removed, still an approver")
	}
	if _, err := fx.svc.RevokeApproverKey(ctx, fx.root, fx.session, "key-x"); !errors.Is(err, domain.ErrApproverKeyUnknown) {
		t.Fatalf("unknown key: %v", err)
	}
	// IT was told about both changes to their own key.
	toIT := 0
	for _, n := range fx.notified.sent {
		if n.to == "user:"+fx.it.ID && strings.HasSuffix(n.title, "for it@example.com") {
			toIT++
		}
	}
	if toIT != 2 {
		t.Fatalf("IT told %d times: %+v", toIT, fx.notified.sent)
	}
}

func TestAccess_SettingsKeysStayAndCount(t *testing.T) {
	line, pub := keyLine(t, "root@example.com")
	_ = line
	fx := newAccessFixture(t, domain.ApproverKey{Email: "root@example.com", PublicKey: pub, Fingerprint: domain.KeyFingerprint(pub)})
	ctx := context.Background()
	if !fx.dir.HasApproverKeys() || !fx.dir.IsApprover("ROOT@example.com") {
		t.Fatal("the settings key counts")
	}
	itLine, _ := keyLine(t, fx.it.Email)
	k, err := fx.svc.AddApproverKey(ctx, fx.root, fx.session, itLine, "")
	if err != nil {
		t.Fatal(err)
	}
	// With the settings key there, the Portal's key is not the last one.
	if _, err := fx.svc.RevokeApproverKey(ctx, fx.root, fx.session, k.ID); err != nil {
		t.Fatal(err)
	}
	// The settings key itself can't be added again from the Portal.
	if _, err := fx.svc.AddApproverKey(ctx, fx.root, fx.session, line, ""); !errors.Is(err, domain.ErrApproverKeyExists) {
		t.Fatalf("settings key again: %v", err)
	}
	ov, err := fx.svc.Overview(fx.root)
	if err != nil {
		t.Fatal(err)
	}
	if len(ov.Keys) != 1 || ov.Keys[0].Source != domain.AccessFromSettings || len(ov.Admins) != 1 ||
		ov.Admins[0].Source != domain.AccessFromSettings || !ov.SignedApprovals {
		t.Fatalf("overview: %+v", ov)
	}
}
