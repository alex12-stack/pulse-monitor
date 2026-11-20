BEGIN;

ALTER TABLE check_results
    ALTER COLUMN status_code SET NOT NULL,
    DROP COLUMN duration_ms,
    DROP COLUMN error;

COMMIT;