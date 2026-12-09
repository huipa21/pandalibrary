package migrations

import (
	"context"
	"testing"
)

func TestBookHiddenPrivateOwnerInvariant(t *testing.T) {
	ctx := context.Background()
	databases, path := openTestDB(t)
	runner := newTestRunner(t, databases.Writer, path, embedded, DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}

	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES
			(1, 'admin', 'x', 'admin', 1, 1), (2, 'reader', 'x', 'user', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at) VALUES
			(10, 'Main', 'main', 'public', NULL, 1, 1),
			(30, 'Private Shelf 2', 'personal-2', 'personal', 2, 1, 1),
			(31, 'Private Shelf 1', 'personal-1', 'personal', 1, 1, 1)`,
		`INSERT INTO books (id, library_id, title, sort_title, visibility, owner_id, created_at, updated_at) VALUES
			(101, 10, 'Library Book', 'library-book', 'library', NULL, 1, 1),
			(102, 30, 'Owned Private', 'owned-private', 'private', 2, 1, 1),
			(103, 10, 'Private In Public', 'private-in-public', 'private', 2, 1, 1),
			(104, 31, 'Other Owner Private', 'other-owner-private', 'private', 1, 1, 1)`,
	} {
		if _, err := databases.Writer.ExecContext(ctx, statement); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}

	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES (2, 102, 1, 1)`); err != nil {
		t.Fatalf("insert valid hidden row: %v", err)
	}

	for _, row := range []struct {
		userID int64
		bookID int64
	}{
		{2, 101}, // library visibility in a public library
		{2, 103}, // private book in a public library
		{2, 104}, // private book in another user's personal library
		{1, 102}, // private book owned by a different user
	} {
		if _, err := databases.Writer.ExecContext(ctx,
			`INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES (?, ?, 1, 1)`,
			row.userID, row.bookID); err == nil {
			t.Fatalf("hidden row (%d, %d) was accepted", row.userID, row.bookID)
		}
	}

	if _, err := databases.Writer.ExecContext(ctx,
		`UPDATE book_hidden SET book_id = 101 WHERE user_id = 2 AND book_id = 102`); err == nil {
		t.Fatal("hidden row update to a library book was accepted")
	}
}
