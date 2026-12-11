-- +goose Up
-- Pages whose content stream paints nothing but a background. Importing a PDF
-- with a high count usually means the file is a broken conversion, so the
-- reader surfaces it as a warning instead of silently showing blank pages.
ALTER TABLE book_files ADD COLUMN blank_page_count INTEGER
    CHECK (blank_page_count IS NULL OR blank_page_count >= 0);

-- +goose Down
ALTER TABLE book_files DROP COLUMN blank_page_count;
