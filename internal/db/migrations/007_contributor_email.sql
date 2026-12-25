-- Existing and administrator-created keys need not have a contributor email.
ALTER TABLE upstream_keys ADD COLUMN contributor_email text;