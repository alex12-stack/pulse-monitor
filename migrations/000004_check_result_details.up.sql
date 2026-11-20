BEGIN;

ALTER TABLE check_results
    ALTER COLUMN status_code DROP NOT NULL,
    ADD COLUMN duration_ms BIGINT NOT NULL DEFAULT 0
        CHECK (duration_ms >= 0),
    ADD COLUMN error TEXT NOT NULL DEFAULT '';

COMMIT;