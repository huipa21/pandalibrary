-- +goose Up
DELETE FROM server_settings WHERE key = 'display.defaults.v1';

-- +goose Down
SELECT 1;
