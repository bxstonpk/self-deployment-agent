package httpapi

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"platform-api/internal/domain"
)

type fixedCredential struct {
	user domain.User
	cred domain.Credential
}

func (f fixedCredential) Authenticate(r *http.Request) (domain.User, error) { return f.user, nil }
func (f fixedCredential) AuthenticateCredential(r *http.Request) (domain.User, domain.Credential, error) {
	return f.user, f.cred, nil
}

// A session signed in with a temporary password (DEC-037) can only see who
// it is, sign out and set a new password; a machine's API key isn't held.
func TestRequireAuth_ATemporaryPasswordSessionCanOnlySetANewPassword(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	cases := []struct {
		kind domain.CredentialKind
		must bool
		path string
		want int
	}{
		{domain.CredentialSession, true, "/applications", http.StatusForbidden},
		{domain.CredentialSession, true, "/auth/api-keys", http.StatusForbidden},
		{domain.CredentialSession, true, "/auth/device/ABCD-EFGH/approve", http.StatusForbidden},
		{domain.CredentialSession, true, "/auth/me", http.StatusOK},
		{domain.CredentialSession, true, "/auth/logout", http.StatusOK},
		{domain.CredentialSession, true, "/auth/password", http.StatusOK},
		{domain.CredentialAPIKey, true, "/applications", http.StatusOK},
		{domain.CredentialSession, false, "/applications", http.StatusOK},
	}
	for _, c := range cases {
		auth := fixedCredential{user: domain.User{ID: "u", PasswordMustChange: c.must}, cred: domain.Credential{Kind: c.kind}}
		rec := httptest.NewRecorder()
		RequireAuth(auth)(ok).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, c.path, nil))
		if rec.Code != c.want {
			t.Errorf("%s must=%v %s: %d, want %d", c.kind, c.must, c.path, rec.Code, c.want)
		}
	}
}
