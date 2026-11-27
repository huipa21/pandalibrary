-- +goose Up
UPDATE server_settings
SET value = json_set(
        value,
        '$.date_format.id', 'iso',
        '$.time_format.id', '24h_seconds'
    ),
    updated_at = CAST(strftime('%s', 'now') AS INTEGER) * 1000
WHERE key = 'display.defaults.v1'
  AND json_extract(value, '$.date_format.id') = 'medium'
  AND json_extract(value, '$.time_format.id') = '24h';

-- +goose Down
UPDATE server_settings
SET value = json_set(
        value,
        '$.date_format.id', 'medium',
        '$.time_format.id', '24h'
    ),
    updated_at = CAST(strftime('%s', 'now') AS INTEGER) * 1000
WHERE key = 'display.defaults.v1'
  AND json_extract(value, '$.date_format.id') = 'iso'
  AND json_extract(value, '$.time_format.id') = '24h_seconds';
