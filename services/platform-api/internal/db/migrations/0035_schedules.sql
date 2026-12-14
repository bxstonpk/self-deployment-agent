-- Scheduled runs (DEC-036): an application declares in deployment.yaml when
-- the platform wakes it and calls one of its endpoints (a nightly batch,
-- for example). The schedules are recorded per deployment when it is
-- activated, so the clock follows what is running, and every run is kept.

CREATE TABLE deployment_schedules (
    deployment_id  UUID PRIMARY KEY REFERENCES deployments(id) ON DELETE CASCADE,
    application_id UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    schedules      JSONB NOT NULL,
    recorded_at    TIMESTAMPTZ NOT NULL DEFAULT now()
);

CREATE TABLE schedule_runs (
    id               UUID PRIMARY KEY DEFAULT gen_random_uuid(),
    application_id   UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    deployment_id    UUID REFERENCES deployments(id) ON DELETE SET NULL,
    environment      TEXT NOT NULL,
    schedule_name    TEXT NOT NULL,
    trigger          TEXT NOT NULL CHECK (trigger IN ('scheduled', 'manual')),
    requested_by     UUID REFERENCES users(id),
    scheduled_for    TIMESTAMPTZ,
    status           TEXT NOT NULL CHECK (status IN ('running', 'succeeded', 'failed', 'timed_out', 'skipped')),
    started_at       TIMESTAMPTZ NOT NULL DEFAULT now(),
    finished_at      TIMESTAMPTZ,
    http_status      INT,
    error            TEXT NOT NULL DEFAULT '' CHECK (length(error) <= 2000),
    response_excerpt TEXT NOT NULL DEFAULT '' CHECK (length(response_excerpt) <= 2000),
    -- A run on the clock says which time it is for; one on request doesn't.
    CHECK ((trigger = 'scheduled') = (scheduled_for IS NOT NULL)),
    CHECK ((status = 'running') = (finished_at IS NULL))
);

-- One run per schedule and time, however many times the clock is read
-- (a restart re-reads the last minutes).
CREATE UNIQUE INDEX schedule_runs_once ON schedule_runs (application_id, schedule_name, scheduled_for)
    WHERE trigger = 'scheduled';
-- At most one run of a schedule at a time.
CREATE UNIQUE INDEX schedule_runs_one_running ON schedule_runs (application_id, schedule_name)
    WHERE status = 'running';
CREATE INDEX schedule_runs_by_application ON schedule_runs (application_id, started_at DESC);

ALTER TABLE notifications DROP CONSTRAINT notifications_category_check;
ALTER TABLE notifications ADD CONSTRAINT notifications_category_check CHECK (category IN (
    'deployment_status', 'approval_request', 'ownership_transfer', 'health_remediation', 'database_backup', 'alert',
    'standard_exception', 'admin_concern', 'schedule'
));
