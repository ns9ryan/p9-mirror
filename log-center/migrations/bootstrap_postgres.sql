-- Initialize the Log Center PostgreSQL schema.

BEGIN;

SELECT pg_advisory_xact_lock(hashtextextended('public.api_event_catalog:import', 0));

-- Log Center table: public.audit_events
CREATE TABLE IF NOT EXISTS public.audit_events (
    event_id BIGINT PRIMARY KEY CHECK (event_id > 0),
    event_type TEXT NOT NULL CHECK (event_type IN ('LOGIN', 'OPERATION', 'BEHAVIOR')),
    source TEXT NOT NULL CHECK (char_length(source) BETWEEN 1 AND 128),
    trace_id TEXT NOT NULL CHECK (trace_id ~ '^[0-9a-f]{32}$' AND trace_id <> repeat('0', 32)),
    outcome TEXT NOT NULL CHECK (outcome IN ('SUCCESS', 'FAILED', 'UNKNOWN')),
    occurred_at TIMESTAMPTZ NOT NULL,
    ingested_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    payload JSONB,
    before_snapshot JSONB,
    after_snapshot JSONB,
    operator_code VARCHAR(128) NOT NULL DEFAULT '',
    menu_code VARCHAR(128),
    module_code VARCHAR(128),
    action_key VARCHAR(128),
    deleted_at TIMESTAMPTZ
);

CREATE INDEX IF NOT EXISTS audit_events_event_type_occurred_at_idx
    ON public.audit_events (event_type, occurred_at DESC, event_id DESC);

CREATE INDEX IF NOT EXISTS audit_events_occurred_at_idx
    ON public.audit_events (occurred_at, event_id);

-- Log Center table: public.api_event_catalog
CREATE TABLE IF NOT EXISTS public.api_event_catalog (
    catalog_id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY CHECK (catalog_id > 0),
    source VARCHAR(128) NOT NULL CHECK (btrim(source) <> ''),
    event_type VARCHAR(16) NOT NULL CHECK (event_type IN ('LOGIN', 'OPERATION', 'BEHAVIOR')),
    module_code VARCHAR(128),
    menu_code VARCHAR(128),
    action_key VARCHAR(128) NOT NULL CHECK (btrim(action_key) <> ''),
    action_name VARCHAR(255) NOT NULL CHECK (btrim(action_name) <> ''),
    display_key VARCHAR(255),
    display_rules JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(display_rules) = 'object'),
    ingest_rules JSONB NOT NULL DEFAULT '{}'::jsonb CHECK (jsonb_typeof(ingest_rules) = 'object'),
    enabled BOOLEAN NOT NULL DEFAULT TRUE,
    CONSTRAINT api_event_catalog_source_action_key_unique UNIQUE (source, action_key)
);

COMMENT ON COLUMN public.api_event_catalog.catalog_id IS
    'Stable ID published to reporting services. Disable retired entries and retain their IDs.';
COMMENT ON COLUMN public.api_event_catalog.display_key IS 'Frontend translation template key.';
COMMENT ON COLUMN public.api_event_catalog.display_rules IS
    'Rules for extracting display arguments from snapshots and mapping enum values to translation keys.';

COMMENT ON COLUMN public.api_event_catalog.ingest_rules IS
    'Rules applied before persisting events, independently of display rules.';

-- Log Center table: public.api_events
CREATE TABLE IF NOT EXISTS public.api_events (
    event_id BIGINT PRIMARY KEY REFERENCES public.audit_events (event_id) ON DELETE CASCADE,
    operator_code VARCHAR(128) NOT NULL,
    occurred_at TIMESTAMPTZ NOT NULL,
    event_type TEXT CHECK (event_type IN ('LOGIN', 'OPERATION', 'BEHAVIOR')) NOT NULL,
    trace_id TEXT NOT NULL,
    outcome TEXT NOT NULL,
    actor_id TEXT,
    actor_account TEXT,
    actor_type TEXT,
    action_key VARCHAR(128),
    description_key VARCHAR(255),
    menu_code VARCHAR(128),
    module_code VARCHAR(128),
    target_type TEXT,
    target_id TEXT,
    account TEXT,
    subject_type TEXT,
    login_type INTEGER,
    client_ip TEXT,
    location JSONB,
    device_type TEXT,
    udid TEXT,
    session_id TEXT,
    catalog_id BIGINT REFERENCES public.api_event_catalog (catalog_id) ON DELETE RESTRICT,
    action_name VARCHAR(255),
    fail_reason TEXT
);

CREATE INDEX IF NOT EXISTS api_events_site_type_time_idx
    ON public.api_events (operator_code, event_type, occurred_at DESC, event_id DESC);
CREATE INDEX IF NOT EXISTS api_events_site_login_account_idx
    ON public.api_events (operator_code, account) WHERE event_type = 'LOGIN';
CREATE INDEX IF NOT EXISTS api_events_site_actor_idx ON public.api_events (operator_code, actor_id);
CREATE INDEX IF NOT EXISTS api_events_site_target_idx ON public.api_events (operator_code, target_id);
CREATE INDEX IF NOT EXISTS api_events_site_trace_idx ON public.api_events (operator_code, trace_id);

COMMENT ON COLUMN public.api_events.action_name IS 'Action name recorded at the time of the event.';

CREATE INDEX IF NOT EXISTS api_events_site_catalog_time_idx
    ON public.api_events (operator_code, catalog_id, occurred_at DESC, event_id DESC)
    WHERE catalog_id IS NOT NULL;

-- Log Center table: public.audit_retention
CREATE TABLE IF NOT EXISTS public.audit_retention (
    singleton BOOLEAN PRIMARY KEY DEFAULT TRUE CHECK (singleton),
    retained_from TIMESTAMPTZ NOT NULL
);

-- Log Center table: public.ingest_pending
CREATE TABLE IF NOT EXISTS public.ingest_pending (
    event_id BIGINT PRIMARY KEY CHECK (event_id > 0),
    fingerprint BYTEA NOT NULL,
    event JSONB,
    doris_written BOOLEAN NOT NULL DEFAULT FALSE,
    created_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    CHECK (doris_written OR event IS NOT NULL)
);

CREATE INDEX IF NOT EXISTS ingest_pending_unwritten_idx ON public.ingest_pending (event_id)
    WHERE NOT doris_written;

-- Log Center table: public.ingest_rejections
CREATE TABLE IF NOT EXISTS public.ingest_rejections (
    topic TEXT NOT NULL,
    partition INTEGER NOT NULL,
    message_offset BIGINT NOT NULL,
    reason TEXT NOT NULL,
    rejected_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    PRIMARY KEY (topic, partition, message_offset)
);

COMMIT;
