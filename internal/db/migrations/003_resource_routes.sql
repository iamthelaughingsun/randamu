-- Sticky routes are no longer Files API only: cachedContents, batches and
-- tunedModels are also bound to the upstream project (key) that created them.
ALTER TABLE file_routes RENAME TO resource_routes;
ALTER TABLE resource_routes RENAME COLUMN file_name TO resource_name;
ALTER INDEX IF EXISTS file_routes_key_idx RENAME TO resource_routes_key_idx;
