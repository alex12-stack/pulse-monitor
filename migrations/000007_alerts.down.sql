DROP TABLE alert_outbox;

ALTER TABLE monitors
    DROP COLUMN alert_opened_at,
    DROP COLUMN alert_failures;
