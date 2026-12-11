-- Analytics collection: what the history view (traffic over time, CPU and
-- memory against traffic, errors, who uses which application) reads.
--
-- Three things are added:
--   1. request_events: one row per request the proxy forwards. Kept raw so
--      how traffic is counted (every hit, real actions, visits, visitors)
--      can be decided and changed later without collecting again.
--   2. host_samples: the host's own CPU and memory, which until now lived
--      only in memory for 15 minutes.
--   3. Minute and hour roll-ups of container and host readings, so a long
--      window is read from a few rows and the raw readings can be let go
--      (METRICS_RAW_RETENTION_DAYS). Every retention period defaults to
--      "keep": NFR-032's durations are TBD.

-- A visitor is a browser, known by the platform's own cookie (cp_vid), not
-- by IP: on the LAN every request arrives from the router's address.
-- new_visitor marks a request that arrived without the cookie, the first
-- one from a browser, or every one from a client that keeps no cookies.
CREATE TABLE request_events (
    id             BIGSERIAL PRIMARY KEY,
    at             TIMESTAMPTZ NOT NULL,
    application_id UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    service        TEXT NOT NULL,
    environment    TEXT NOT NULL,
    visitor_id     TEXT NOT NULL,
    new_visitor    BOOLEAN NOT NULL,
    client_ip      TEXT NOT NULL,
    method         TEXT NOT NULL,
    -- The path inside the service with identifiers replaced by :id, so
    -- /orders/123 and /orders/456 are one route.
    route          TEXT NOT NULL,
    kind           TEXT NOT NULL CHECK (kind IN ('page', 'api', 'asset', 'health')),
    status         INTEGER NOT NULL,
    latency_ms     DOUBLE PRECISION NOT NULL,
    response_bytes BIGINT NOT NULL
);

CREATE INDEX request_events_by_time ON request_events (at);
CREATE INDEX request_events_by_application ON request_events (application_id, at);
CREATE INDEX request_events_by_visitor ON request_events (visitor_id, at);

CREATE TABLE host_samples (
    sampled_at         TIMESTAMPTZ PRIMARY KEY,
    cpu_percent        DOUBLE PRECISION NOT NULL,
    memory_used_bytes  BIGINT NOT NULL,
    memory_total_bytes BIGINT NOT NULL,
    load_1             DOUBLE PRECISION NOT NULL
);

-- The roll-up reads raw samples by time across every application.
CREATE INDEX resource_samples_by_time ON resource_samples (sampled_at);

CREATE TABLE resource_minutes (
    application_id   UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    service          TEXT NOT NULL,
    minute           TIMESTAMPTZ NOT NULL,
    samples          INTEGER NOT NULL,
    cpu_avg          DOUBLE PRECISION NOT NULL,
    cpu_max          DOUBLE PRECISION NOT NULL,
    memory_avg       BIGINT NOT NULL,
    memory_max       BIGINT NOT NULL,
    memory_limit_max BIGINT NOT NULL,
    PRIMARY KEY (application_id, service, minute)
);

CREATE INDEX resource_minutes_by_time ON resource_minutes (minute);

CREATE TABLE resource_hours (
    application_id   UUID NOT NULL REFERENCES applications(id) ON DELETE CASCADE,
    service          TEXT NOT NULL,
    hour             TIMESTAMPTZ NOT NULL,
    samples          INTEGER NOT NULL,
    cpu_avg          DOUBLE PRECISION NOT NULL,
    cpu_max          DOUBLE PRECISION NOT NULL,
    memory_avg       BIGINT NOT NULL,
    memory_max       BIGINT NOT NULL,
    memory_limit_max BIGINT NOT NULL,
    PRIMARY KEY (application_id, service, hour)
);

CREATE INDEX resource_hours_by_time ON resource_hours (hour);

CREATE TABLE host_minutes (
    minute             TIMESTAMPTZ PRIMARY KEY,
    samples            INTEGER NOT NULL,
    cpu_avg            DOUBLE PRECISION NOT NULL,
    cpu_max            DOUBLE PRECISION NOT NULL,
    memory_used_avg    BIGINT NOT NULL,
    memory_used_max    BIGINT NOT NULL,
    memory_total_bytes BIGINT NOT NULL,
    load_1_max         DOUBLE PRECISION NOT NULL
);

CREATE TABLE host_hours (
    hour               TIMESTAMPTZ PRIMARY KEY,
    samples            INTEGER NOT NULL,
    cpu_avg            DOUBLE PRECISION NOT NULL,
    cpu_max            DOUBLE PRECISION NOT NULL,
    memory_used_avg    BIGINT NOT NULL,
    memory_used_max    BIGINT NOT NULL,
    memory_total_bytes BIGINT NOT NULL,
    load_1_max         DOUBLE PRECISION NOT NULL
);
