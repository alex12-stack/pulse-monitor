BEGIN;

ALTER TABLE check_results
DROP CONSTRAINT check_results_monitor_id_fkey;

ALTER TABLE check_results
ADD CONSTRAINT check_results_monitor_id_fkey
FOREIGN KEY (monitor_id)
REFERENCES monitors(id)
ON DELETE CASCADE;

COMMIT;