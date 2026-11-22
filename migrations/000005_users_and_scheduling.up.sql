BEGIN;
CREATE TABLE users (
 id BIGINT GENERATED ALWAYS AS IDENTITY PRIMARY KEY,
 email TEXT NOT NULL UNIQUE,
 password_hash TEXT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);
ALTER TABLE monitors ADD COLUMN owner_id BIGINT REFERENCES users(id) ON DELETE CASCADE;
ALTER TABLE monitors ADD COLUMN next_check_at TIMESTAMPTZ NOT NULL DEFAULT NOW();
CREATE INDEX monitors_owner_id_idx ON monitors(owner_id);
CREATE INDEX monitors_next_check_at_idx ON monitors(next_check_at) WHERE owner_id IS NOT NULL;
CREATE INDEX check_results_monitor_history_idx ON check_results(monitor_id, checked_at DESC, id DESC);
COMMIT;
