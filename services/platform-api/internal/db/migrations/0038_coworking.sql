-- Working together on an application (DEC-040).
--
-- A request between the people who work on an application: "the dashboard
-- page doesn't look right", for one of them (or anyone) to do. Only the
-- application's active owners, co-owners and contributors raise, read and
-- move them. A request raised on a dev copy belongs to its application.
--
-- Status: open -> in_progress (someone took it) -> done (with what was
-- done) or dismissed (with why). Done or dismissed can be reopened.
CREATE TABLE app_requests (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id   UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    status           TEXT NOT NULL DEFAULT 'open' CHECK (status IN ('open', 'in_progress', 'done', 'dismissed')),
    title            TEXT NOT NULL CHECK (length(btrim(title)) > 0 AND length(title) <= 200),
    detail           TEXT NOT NULL DEFAULT '' CHECK (length(detail) <= 4000),
    -- Which page or address it is about, e.g. "/leave/dashboard".
    page             TEXT NOT NULL DEFAULT '' CHECK (length(page) <= 500),
    raised_by        UUID NOT NULL REFERENCES users(id),
    raised_at        TIMESTAMPTZ NOT NULL DEFAULT now(),
    -- Who should do it; NULL is anyone who works on the application.
    assignee_id      UUID REFERENCES users(id),
    started_by       UUID REFERENCES users(id),
    started_at       TIMESTAMPTZ,
    resolved_by      UUID REFERENCES users(id),
    resolved_at      TIMESTAMPTZ,
    -- What was done (done) or why not (dismissed).
    resolution_note  TEXT NOT NULL DEFAULT '' CHECK (length(resolution_note) <= 1000),
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (status <> 'in_progress' OR started_at IS NOT NULL),
    CHECK (status NOT IN ('done', 'dismissed') OR (resolved_at IS NOT NULL AND length(btrim(resolution_note)) > 0))
);
CREATE INDEX app_requests_active ON app_requests (application_id, raised_at) WHERE status IN ('open', 'in_progress');
CREATE INDEX app_requests_assignee ON app_requests (assignee_id) WHERE status IN ('open', 'in_progress');

-- "coworking": a co-worker deployed a newer version, or a request was
-- raised, taken, done, dismissed or reopened.
ALTER TABLE notifications DROP CONSTRAINT notifications_category_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_category_check CHECK (category IN (
    'deployment_status', 'approval_request', 'ownership_transfer', 'health_remediation', 'database_backup', 'alert',
    'standard_exception', 'admin_concern', 'schedule', 'account', 'coworking'
));
