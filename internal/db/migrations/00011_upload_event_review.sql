-- +goose Up
ALTER TABLE upload_events ADD COLUMN approval_state TEXT NOT NULL DEFAULT '';
ALTER TABLE upload_events ADD COLUMN reviewed_by INTEGER REFERENCES users (id) ON DELETE SET NULL;
ALTER TABLE upload_events ADD COLUMN reviewed_at INTEGER;
CREATE INDEX upload_events_item ON upload_events (item_id);
CREATE INDEX upload_events_import_job ON upload_events (import_job_id);
UPDATE upload_events
SET approval_state = COALESCE((SELECT approval_state FROM bookheap_items WHERE id = upload_events.item_id), ''),
    reviewed_by = (SELECT approved_by FROM bookheap_items WHERE id = upload_events.item_id),
    reviewed_at = (SELECT approved_at FROM bookheap_items WHERE id = upload_events.item_id)
WHERE item_id IS NOT NULL;

-- +goose Down
DROP INDEX upload_events_import_job;
DROP INDEX upload_events_item;
ALTER TABLE upload_events DROP COLUMN reviewed_at;
ALTER TABLE upload_events DROP COLUMN reviewed_by;
ALTER TABLE upload_events DROP COLUMN approval_state;
