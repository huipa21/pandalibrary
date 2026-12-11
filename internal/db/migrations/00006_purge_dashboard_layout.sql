-- The dashboard overview always shows its fixed sections now, so the per-user
-- layout setting is neither read nor written by clients. Remove rows left by
-- older clients so no obsolete settings remain on the server.

-- +goose Up
DELETE FROM user_settings WHERE "key" = 'dashboard.layout.v1';

-- +goose Down
-- Deleted layouts cannot be reconstructed, so there is nothing to restore.
SELECT 1;
