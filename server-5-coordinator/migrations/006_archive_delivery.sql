ALTER TABLE versions ADD COLUMN archived boolean NOT NULL DEFAULT false;
UPDATE versions SET archived=true WHERE pending_data IS NULL;
