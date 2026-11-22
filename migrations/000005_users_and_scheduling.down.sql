BEGIN;
DROP INDEX check_results_monitor_history_idx;
ALTER TABLE monitors DROP COLUMN next_check_at;
ALTER TABLE monitors DROP COLUMN owner_id;
DROP TABLE users;
COMMIT;
