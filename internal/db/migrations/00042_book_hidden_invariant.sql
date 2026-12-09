-- +goose Up

-- Invariant: a book_hidden row may only refer to a private book that lives in a
-- personal library owned by that same user. Public-library books are never
-- hidden per user, and legacy public hidden rows were deleted by migration
-- 00041_library_roles_personal_shelf.sql before this trigger existed.
-- +goose StatementBegin
CREATE TRIGGER book_hidden_private_owner_insert
BEFORE INSERT ON book_hidden
FOR EACH ROW
WHEN NOT EXISTS (
    SELECT 1
    FROM books b
    JOIN libraries l ON l.id = b.library_id
    WHERE b.id = NEW.book_id
      AND b.visibility = 'private'
      AND l.kind = 'personal'
      AND b.owner_id = NEW.user_id
)
BEGIN
    SELECT RAISE(ABORT, 'book_hidden requires a private book in the owner''s personal library');
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER book_hidden_private_owner_update
BEFORE UPDATE OF book_id, user_id ON book_hidden
FOR EACH ROW
WHEN NOT EXISTS (
    SELECT 1
    FROM books b
    JOIN libraries l ON l.id = b.library_id
    WHERE b.id = NEW.book_id
      AND b.visibility = 'private'
      AND l.kind = 'personal'
      AND b.owner_id = NEW.user_id
)
BEGIN
    SELECT RAISE(ABORT, 'book_hidden requires a private book in the owner''s personal library');
END;
-- +goose StatementEnd

-- +goose Down

DROP TRIGGER book_hidden_private_owner_update;
DROP TRIGGER book_hidden_private_owner_insert;
