-- Who is an administrator and who holds an approver key, set in the
-- Portal (DEC-038). PLATFORM_ADMIN_EMAILS and PLATFORM_APPROVER_KEYS still
-- count and can't be removed from the Portal; these tables add to them.

CREATE TABLE platform_admins (
    user_id     UUID PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    granted_by  UUID NOT NULL REFERENCES users(id),
    granted_at  TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- An approver's Ed25519 public key. The private half never reaches the
-- platform. A removed key stays as a row (revoked_at), so the fingerprint
-- recorded on past approvals still names whose key it was.
CREATE TABLE approver_keys (
    id           UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    user_id      UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    public_key   BYTEA NOT NULL CHECK (length(public_key) = 32),
    fingerprint  TEXT NOT NULL,
    label        TEXT NOT NULL DEFAULT '',
    added_by     UUID NOT NULL REFERENCES users(id),
    added_at     TIMESTAMPTZ NOT NULL DEFAULT now(),
    revoked_by   UUID REFERENCES users(id),
    revoked_at   TIMESTAMPTZ,
    CHECK ((revoked_at IS NULL) = (revoked_by IS NULL))
);

-- One active row per key: the same key can't be given to two accounts.
CREATE UNIQUE INDEX approver_keys_active_key ON approver_keys (public_key) WHERE revoked_at IS NULL;
CREATE INDEX approver_keys_user ON approver_keys (user_id);
