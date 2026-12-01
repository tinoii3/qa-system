CREATE TABLE IF NOT EXISTS test_runs (
    id            BIGSERIAL PRIMARY KEY,
    station_id    TEXT        NOT NULL CHECK (station_id <> ''),
    event_id      TEXT        NOT NULL CHECK (event_id <> ''),
    serial_number TEXT        NOT NULL CHECK (serial_number <> ''),
    tested_at     TIMESTAMPTZ NOT NULL,
    tested_at_raw TEXT        NOT NULL,
    result        TEXT        NOT NULL CHECK (result IN ('PASS', 'FAIL')),
    clip_file     TEXT        NULL,
    received_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    CONSTRAINT test_runs_station_event_key UNIQUE (station_id, event_id)
);

CREATE INDEX IF NOT EXISTS test_runs_serial_tested_idx
    ON test_runs (serial_number, tested_at DESC);

CREATE TABLE IF NOT EXISTS qa_notes (
    id          BIGSERIAL PRIMARY KEY,
    test_run_id BIGINT      NOT NULL REFERENCES test_runs (id),
    author      TEXT        NOT NULL CHECK (author <> ''),
    body        TEXT        NOT NULL CHECK (body <> ''),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT clock_timestamp()
);

CREATE INDEX IF NOT EXISTS qa_notes_run_idx ON qa_notes (test_run_id, created_at);
