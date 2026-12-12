-- Upload decisions pause an import only when an upload matches an existing
-- content hash or a similar catalog candidate. Normal uploads stay 'none' and
-- import straight through; 'pending' rows wait for a user choice and carry the
-- proposed books as a JSON array of ids.

-- +goose Up
ALTER TABLE bookheap_items ADD COLUMN decision_state TEXT NOT NULL DEFAULT 'none'
    CHECK (decision_state IN ('none', 'pending'));
ALTER TABLE bookheap_items ADD COLUMN proposed_book_ids TEXT NOT NULL DEFAULT '[]'
    CHECK (json_valid(proposed_book_ids) AND json_type(proposed_book_ids) = 'array');
CREATE INDEX bookheap_items_pending_decision ON bookheap_items (created_at, id)
    WHERE decision_state = 'pending';

-- +goose Down
DROP INDEX bookheap_items_pending_decision;
ALTER TABLE bookheap_items DROP COLUMN proposed_book_ids;
ALTER TABLE bookheap_items DROP COLUMN decision_state;
