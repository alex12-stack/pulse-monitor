ALTER TABLE check_results
    ADD COLUMN job_id TEXT,
    ADD CONSTRAINT check_results_job_id_unique UNIQUE (job_id);
