CREATE TABLE IF NOT EXISTS audit_events (
    event_id BIGINT NOT NULL,
    operator_code VARCHAR(128) NOT NULL,
    event_time DATETIME(3) NOT NULL,
    event_type VARCHAR(16) NOT NULL,
    source VARCHAR(128) NOT NULL,
    trace_id VARCHAR(32) NOT NULL,
    outcome VARCHAR(7) NOT NULL,
    payload STRING NULL,
    before_snapshot STRING NULL,
    after_snapshot STRING NULL,
    menu_code VARCHAR(128) NULL,
    module_code VARCHAR(128) NULL,
    action_key VARCHAR(128) NULL
)
ENGINE=OLAP
UNIQUE KEY(event_id, operator_code, event_time)
AUTO PARTITION BY RANGE (date_trunc(event_time, 'month')) ()
DISTRIBUTED BY HASH(event_id, operator_code) BUCKETS 8
PROPERTIES (
    "replication_num" = "1",
    "enable_unique_key_merge_on_write" = "true",
    "light_schema_change" = "true"
);

CREATE TABLE IF NOT EXISTS api_events (
    event_id BIGINT NOT NULL,
    operator_code VARCHAR(128) NOT NULL,
    event_time DATETIME(3) NOT NULL,
    event_type VARCHAR(16) NOT NULL,
    trace_id VARCHAR(32) NOT NULL,
    outcome VARCHAR(7) NOT NULL,
    actor_id STRING NULL,
    actor_account STRING NULL,
    actor_type STRING NULL,
    action_key VARCHAR(128) NULL,
    description_key VARCHAR(1020) NULL,
    menu_code VARCHAR(128) NULL,
    module_code VARCHAR(128) NULL,
    target_type STRING NULL,
    target_id STRING NULL,
    account STRING NULL,
    subject_type STRING NULL,
    login_type INT NULL,
    client_ip VARCHAR(45) NULL,
    location STRING NULL,
    device_type STRING NULL,
    udid STRING NULL,
    session_id STRING NULL,
    catalog_id BIGINT NULL,
    action_name VARCHAR(1020) NULL,
    fail_reason STRING NULL
)
ENGINE=OLAP
UNIQUE KEY(event_id, operator_code, event_time)
AUTO PARTITION BY RANGE (date_trunc(event_time, 'month')) ()
DISTRIBUTED BY HASH(event_id, operator_code) BUCKETS 8
PROPERTIES (
    "replication_num" = "1",
    "enable_unique_key_merge_on_write" = "true"
);
