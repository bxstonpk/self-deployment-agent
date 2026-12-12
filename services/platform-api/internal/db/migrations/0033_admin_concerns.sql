-- An administrator's concern about an application (DEC-034): something
-- seen in Analytics, such as many errors on one route, that the
-- application's owners should fix. The employee's AI asks for them once
-- per working session (the MCP's get_admin_concerns), so they are pulled,
-- not pushed into other answers.
--
-- Two severities:
--   advisory: the AI tells the employee, who decides when to fix it.
--   blocking: production deployments are refused while it is open or
--             acknowledged. Dev deployments and dev copies are never
--             blocked, so the fix can be built and tried.
--
-- Status: open -> acknowledged (the owners' AI saw it) -> fixed (an owner
-- says it is fixed, which lifts a block) -> closed (an administrator
-- agrees, or drops it). An administrator can reopen a fixed or closed one.
-- A concern raised on a dev copy belongs to its application.
CREATE TABLE admin_concerns (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id   UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    severity         TEXT NOT NULL CHECK (severity IN ('advisory', 'blocking')),
    status           TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'acknowledged', 'fixed', 'closed')),
    title            TEXT NOT NULL CHECK (length(btrim(title)) > 0 AND length(title) <= 200),
    detail           TEXT NOT NULL DEFAULT '' CHECK (length(detail) <= 4000),
    -- Where, when it is about one route: all empty otherwise.
    environment      TEXT NOT NULL DEFAULT '' CHECK (environment IN ('', 'dev', 'production')),
    service          TEXT NOT NULL DEFAULT '',
    method           TEXT NOT NULL DEFAULT '',
    route            TEXT NOT NULL DEFAULT '',
    -- What the administrator saw, e.g. "37 x 500 in the last 24 hours".
    evidence         TEXT NOT NULL DEFAULT '' CHECK (length(evidence) <= 1000),
    raised_by        UUID NOT NULL REFERENCES users(id),
    raised_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    acknowledged_by  UUID REFERENCES users(id),
    acknowledged_at  TIMESTAMPTZ,
    fixed_by         UUID REFERENCES users(id),
    fixed_at         TIMESTAMPTZ,
    fix_note         TEXT NOT NULL DEFAULT '',
    closed_by        UUID REFERENCES users(id),
    closed_at        TIMESTAMPTZ,
    close_note       TEXT NOT NULL DEFAULT '',
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (status <> 'acknowledged' OR acknowledged_at IS NOT NULL),
    CHECK (status <> 'fixed' OR fixed_at IS NOT NULL),
    CHECK (status <> 'closed' OR closed_at IS NOT NULL)
);
-- What the deploy gate and the AI ask for: an application's active ones.
CREATE INDEX admin_concerns_active ON admin_concerns (application_id, raised_at)
    WHERE status IN ('open', 'acknowledged');
CREATE INDEX admin_concerns_by_time ON admin_concerns (updated_at);

ALTER TABLE notifications DROP CONSTRAINT notifications_category_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_category_check CHECK (category IN (
    'deployment_status', 'approval_request', 'ownership_transfer', 'health_remediation', 'database_backup', 'alert',
    'standard_exception', 'admin_concern'
));
