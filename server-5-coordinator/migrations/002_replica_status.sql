ALTER TABLE accounts ADD COLUMN replica_status jsonb NOT NULL DEFAULT '{}'::jsonb;
