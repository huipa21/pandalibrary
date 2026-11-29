-- +goose Up
-- Custom dictionary providers use an unbounded response schema and are no
-- longer supported. Remove their stored configuration automatically.
DELETE FROM dictionary_providers WHERE kind = 'custom';

-- +goose Down
-- Removed provider settings cannot be restored by this migration. Restore the
-- pre-migration backup created by the migration runner if they are needed.
SELECT 1;
