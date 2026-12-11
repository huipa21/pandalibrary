-- Collections no longer expose an icon: the sidebar lists only the Collections
-- destination and collection cards fall back to the shared folder glyph or the
-- cover mosaic. Drop the unused column so no client can store a value the UI
-- never shows.

-- +goose Up
ALTER TABLE shelves DROP COLUMN icon;

-- +goose Down
ALTER TABLE shelves ADD COLUMN icon TEXT NOT NULL DEFAULT '' CHECK (length(icon) <= 64);
