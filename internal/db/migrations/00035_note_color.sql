-- +goose Up
-- Notes carry their own background colour so a comment keeps the reader's chosen sticky-note tint.
ALTER TABLE notes ADD COLUMN color TEXT NOT NULL DEFAULT 'yellow'
    CHECK (length(color) BETWEEN 1 AND 32);

-- +goose Down
ALTER TABLE notes DROP COLUMN color;
