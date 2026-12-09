ALTER TABLE monitors
    ADD COLUMN alert_failures integer NOT NULL DEFAULT 0,
    ADD COLUMN alert_opened_at timestamptz;

CREATE TABLE alert_outbox (
    check_id bigint PRIMARY KEY,
    payload jsonb NOT NULL
);
