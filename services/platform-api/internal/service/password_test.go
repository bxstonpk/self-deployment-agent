package service

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"

	"platform-api/internal/domain"
)

type recordedNotice struct {
	to, title, detail string
	category          domain.NotificationCategory
}

type fakeAuthNotifier struct {
	mu   sync.Mutex
	sent []recordedNotice
}

func (f *fakeAuthNotifier) NotifyUser(ctx context.Context, to string, c domain.NotificationCategory, title, detail, _, _ string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, recordedNotice{to: to, title: title, detail: detail, category: c})
}

const adminEmail = "it@sti-th.com"

func withAccountAdmin(fx *authFixture) *fakeAuthNotifier {
	n := &fakeAuthNotifier{}
	fx.svc.SetAccountAdmin(func(e string) bool { return e == adminEmail }, func(e string) bool { return false }, n)
	return n
}

func TestChangePassword_NeedsTheCurrentOneAndEndsOtherSessions(t *testing.T) {
	fx := newAuthFixture(t)
	ctx := context.Background()
	first := fx.register(t, "a@sti-th.com")
	second, err := fx.svc.Login(ctx, "a@sti-th.com", "correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	key, err := fx.svc.CreateAPIKey(ctx, first.User, first.Credential, "laptop", 0)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := fx.svc.ChangePassword(ctx, first.User, first.Credential, "wrong one!!", "a brand new secret"); !errors.Is(err, domain.ErrWrongCurrentPassword) {
		t.Errorf("wrong current: %v", err)
	}
	if _, err := fx.svc.ChangePassword(ctx, first.User, first.Credential, "correct horse battery", "short"); !errors.Is(err, domain.ErrWeakPassword) {
		t.Errorf("weak: %v", err)
	}
	if _, err := fx.svc.ChangePassword(ctx, first.User, first.Credential, "correct horse battery", "correct horse battery"); !errors.Is(err, domain.ErrSamePassword) {
		t.Errorf("same: %v", err)
	}
	if _, err := fx.svc.ChangePassword(ctx, first.User, key.Credential, "correct horse battery", "a brand new secret"); !errors.Is(err, domain.ErrSessionRequired) {
		t.Errorf("an API key changed the password: %v", err)
	}

	ended, err := fx.svc.ChangePassword(ctx, first.User, first.Credential, "correct horse battery", "a brand new secret")
	if err != nil || ended != 1 {
		t.Fatalf("change: ended %d, %v", ended, err)
	}
	if _, _, err := fx.svc.Authenticate(ctx, first.Token); err != nil {
		t.Errorf("the session it was changed with ended: %v", err)
	}
	if _, _, err := fx.svc.Authenticate(ctx, second.Token); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("another session survived: %v", err)
	}
	if _, _, err := fx.svc.Authenticate(ctx, key.Token); err != nil {
		t.Errorf("the machine's API key ended: %v", err)
	}
	if _, err := fx.svc.Login(ctx, "a@sti-th.com", "correct horse battery"); !errors.Is(err, domain.ErrInvalidCredentials) {
		t.Errorf("the old password still works: %v", err)
	}
	if _, err := fx.svc.Login(ctx, "a@sti-th.com", "a brand new secret"); err != nil {
		t.Errorf("the new password doesn't: %v", err)
	}
}

func TestChangePassword_WrongCurrentPasswordsLockOut(t *testing.T) {
	fx := newAuthFixture(t)
	ctx := context.Background()
	s := fx.register(t, "a@sti-th.com")
	for i := 0; i < 5; i++ {
		_, _ = fx.svc.ChangePassword(ctx, s.User, s.Credential, "guess number x", "a brand new secret")
	}
	if _, err := fx.svc.ChangePassword(ctx, s.User, s.Credential, "correct horse battery", "a brand new secret"); !errors.Is(err, domain.ErrAccountLocked) {
		t.Errorf("not locked after 5 wrong guesses: %v", err)
	}
}

func TestResetPassword_GivesATemporaryPasswordThatMustBeChanged(t *testing.T) {
	fx := newAuthFixture(t)
	notes := withAccountAdmin(fx)
	ctx := context.Background()
	admin := fx.register(t, adminEmail)
	user := fx.register(t, "forgot@sti-th.com")
	key, _ := fx.svc.CreateAPIKey(ctx, user.User, user.Credential, "laptop", 0)

	temp, target, err := fx.svc.ResetPassword(ctx, admin.User, admin.Credential, user.User.ID)
	if err != nil {
		t.Fatalf("reset: %v", err)
	}
	if len(temp) < 16 || !target.PasswordMustChange || strings.ContainsAny(temp, "0O1lI") {
		t.Errorf("temp %q, target %+v", temp, target)
	}
	if _, _, err := fx.svc.Authenticate(ctx, user.Token); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("the account's session survived the reset: %v", err)
	}
	if _, _, err := fx.svc.Authenticate(ctx, key.Token); err != nil {
		t.Errorf("the machine's API key ended: %v", err)
	}
	if len(notes.sent) != 1 || notes.sent[0].to != user.User.ID || notes.sent[0].category != domain.NotificationAccount ||
		!strings.Contains(notes.sent[0].detail, adminEmail) {
		t.Errorf("notifications = %+v", notes.sent)
	}

	signedIn, err := fx.svc.Login(ctx, "forgot@sti-th.com", temp)
	if err != nil || !signedIn.User.PasswordMustChange {
		t.Fatalf("sign in with the temporary password: %+v, %v", signedIn.User, err)
	}
	if _, err := fx.svc.ChangePassword(ctx, signedIn.User, signedIn.Credential, temp, "mine again, longer"); err != nil {
		t.Fatalf("change: %v", err)
	}
	after, err := fx.svc.Login(ctx, "forgot@sti-th.com", "mine again, longer")
	if err != nil || after.User.PasswordMustChange {
		t.Errorf("after the change: %+v, %v", after.User, err)
	}
}

func TestResetPassword_OnlyAnAdministratorAndNeverTheirOwn(t *testing.T) {
	fx := newAuthFixture(t)
	withAccountAdmin(fx)
	ctx := context.Background()
	admin := fx.register(t, adminEmail)
	user := fx.register(t, "a@sti-th.com")
	other := fx.register(t, "b@sti-th.com")
	key, _ := fx.svc.CreateAPIKey(ctx, admin.User, admin.Credential, "laptop", 0)

	if _, _, err := fx.svc.ResetPassword(ctx, other.User, other.Credential, user.User.ID); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("not an administrator: %v", err)
	}
	if _, _, err := fx.svc.ResetPassword(ctx, admin.User, key.Credential, user.User.ID); !errors.Is(err, domain.ErrSessionRequired) {
		t.Errorf("with an API key: %v", err)
	}
	if _, _, err := fx.svc.ResetPassword(ctx, admin.User, admin.Credential, admin.User.ID); !errors.Is(err, domain.ErrResetOwnPassword) {
		t.Errorf("their own: %v", err)
	}
	if _, _, err := fx.svc.ResetPassword(ctx, admin.User, admin.Credential, "nobody"); !errors.Is(err, domain.ErrNotFound) {
		t.Errorf("unknown account: %v", err)
	}
	if _, err := fx.svc.ListAccounts(ctx, other.User); !errors.Is(err, domain.ErrUnauthorized) {
		t.Errorf("list by a non-administrator: %v", err)
	}
	accounts, err := fx.svc.ListAccounts(ctx, admin.User)
	if err != nil || len(accounts) != 3 {
		t.Fatalf("list: %d, %v", len(accounts), err)
	}
	for _, a := range accounts {
		if a.IsAdmin != (a.Email == adminEmail) {
			t.Errorf("%s is_admin %v", a.Email, a.IsAdmin)
		}
	}
}
