ALTER TABLE accounts ADD COLUMN replica_counts jsonb NOT NULL DEFAULT '{}'::jsonb;
UPDATE accounts SET sync_pending=true;
