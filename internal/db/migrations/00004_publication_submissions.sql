-- +goose Up
CREATE TABLE bookheap_publications (
    item_id        INTEGER PRIMARY KEY REFERENCES bookheap_items (id) ON DELETE CASCADE,
    source_book_id INTEGER,
    metadata_json  TEXT NOT NULL CHECK (json_valid(metadata_json)),
    created_at     INTEGER NOT NULL
);

-- +goose Down
DROP TABLE bookheap_publications;
