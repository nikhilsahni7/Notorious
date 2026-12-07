CREATE TABLE IF NOT EXISTS search_metrics (
    attempt_id UUID PRIMARY KEY,
    started_at TIMESTAMPTZ NOT NULL,
    search_type TEXT NOT NULL,
    field_names TEXT[] NOT NULL,
    request_kind TEXT NOT NULL,
    server_version TEXT NOT NULL,
    outcome TEXT NOT NULL,
    failure_category TEXT,
    http_status SMALLINT NOT NULL,
    first_response_ms INTEGER NOT NULL,
    opensearch_ms INTEGER,
    completion_ms INTEGER,
    result_count INTEGER,
    partial BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX IF NOT EXISTS search_metrics_started_at_idx ON search_metrics (started_at);
