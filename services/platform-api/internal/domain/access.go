package domain

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"strings"
	"time"
)

// User access control (DEC-038): administrators and approver keys set in
// the Portal, on top of PLATFORM_ADMIN_EMAILS and PLATFORM_APPROVER_KEYS.

// AccessSource says where a grant comes from. One from the settings (.env)
// can't be removed in the Portal.
type AccessSource string

const (
	AccessFromSettings AccessSource = "settings"
	AccessFromPortal   AccessSource = "portal"
)

// AccessAdmin is one platform administrator.
type AccessAdmin struct {
	UserID    string       `json:"user_id,omitempty"`
	Email     string       `json:"email"`
	FullName  string       `json:"full_name,omitempty"`
	Source    AccessSource `json:"source"`
	GrantedBy string       `json:"granted_by,omitempty"` // email
	GrantedAt *time.Time   `json:"granted_at,omitempty"`
}

// AccessKey is one approver key, by fingerprint: the key itself is public
// but there's no reason to show it.
type AccessKey struct {
	ID          string       `json:"id,omitempty"`
	UserID      string       `json:"user_id,omitempty"`
	Email       string       `json:"email"`
	Fingerprint string       `json:"fingerprint"`
	Label       string       `json:"label,omitempty"`
	Source      AccessSource `json:"source"`
	AddedBy     string       `json:"added_by,omitempty"` // email
	AddedAt     *time.Time   `json:"added_at,omitempty"`
}

// StoredApproverKey is a Portal-added key as the repository returns it.
type StoredApproverKey struct {
	ID        string
	UserID    string
	Email     string
	FullName  string
	PublicKey ed25519.PublicKey
	Label     string
	AddedBy   string
	AddedAt   time.Time
}

// StoredAdmin is a Portal-granted administrator as the repository returns it.
type StoredAdmin struct {
	UserID    string
	Email     string
	FullName  string
	GrantedBy string
	GrantedAt time.Time
}

var (
	ErrSetInSettings      = errors.New("this comes from the platform's settings (.env) and can't be changed in the Portal")
	ErrRevokeOwnAdmin     = errors.New("you can't remove your own administrator access; ask another administrator")
	ErrAlreadyAdmin       = errors.New("this account is already an administrator")
	ErrNotAdminGrant      = errors.New("this account is not an administrator granted in the Portal")
	ErrBadApproverKey     = errors.New("paste the line `company-deploy approver keygen` printed: email=ed25519:<base64 public key>")
	ErrApproverKeyExists  = errors.New("this key is already an approver key")
	ErrLastApproverKey    = errors.New("this is the last approver key: removing it would let owners approve their own production deployments")
	ErrApproverKeyUnknown = errors.New("no such approver key")
)

const (
	AuditActionGrantAdmin       AuditAction = "access.grant_admin"
	AuditActionRevokeAdmin      AuditAction = "access.revoke_admin"
	AuditActionAddApproverKey   AuditAction = "access.add_approver_key"
	AuditActionRevokeApproverKey AuditAction = "access.revoke_approver_key"
)

// ParseApproverKeyLine reads one key as `company-deploy approver keygen`
// prints it (email=ed25519:<base64>). The email says whose key it is.
func ParseApproverKeyLine(line string) (string, ed25519.PublicKey, error) {
	email, key, ok := strings.Cut(strings.TrimSpace(line), "=")
	email = strings.ToLower(strings.TrimSpace(email))
	key = strings.TrimSpace(key)
	if !ok || !strings.Contains(email, "@") || !strings.HasPrefix(key, "ed25519:") {
		return "", nil, ErrBadApproverKey
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(key, "ed25519:"))
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return "", nil, ErrBadApproverKey
	}
	return email, ed25519.PublicKey(raw), nil
}
