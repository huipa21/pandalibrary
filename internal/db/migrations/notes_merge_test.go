package migrations

import (
	"context"
	"testing"
)

func TestNotesMergeBackfillsCommentsAndColour(t *testing.T) {
	ctx := context.Background()
	d, path := openTestDB(t)
	prior := newTestRunner(t, d.Writer, path, embeddedPrefixFS(t, 35), DefaultOptions())
	if err := prior.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users(id,username,password_hash,created_at,updated_at) VALUES (1,'reader','x',1,1)`,
		`INSERT INTO libraries(id,name,slug,created_at,updated_at) VALUES (1,'Main','main',1,1)`,
		`INSERT INTO books(id,library_id,title,sort_title,created_at,updated_at) VALUES (1,1,'Book','book',1,1)`,
		// latest live note wins, and its tint moves onto the highlight
		`INSERT INTO highlights(id,user_id,book_id,locator,position,text,color,style,created_at,updated_at,rev)
			VALUES ('00000000-0000-7000-8000-000000000001',1,1,'{}',0.1,'live passage','yellow','highlight',1,1,1),
			('00000000-0000-7000-8000-000000000002',1,1,'{}',0.2,'plain passage','blue','underline',1,1,2),
			('00000000-0000-7000-8000-000000000003',1,1,'{}',0.3,'deleted own note','yellow','highlight',1,1,3),
			('00000000-0000-7000-8000-000000000004',1,1,'{}',0.4,'cascade passage','pink','highlight',1,1,4),
			('00000000-0000-7000-8000-000000000005',1,1,'{}',0.5,'purged passage','yellow','highlight',1,1,5)`,
		`INSERT INTO notes(id,user_id,book_id,highlight_id,body_md,color,created_at,updated_at,deleted_at,rev,purged)
			VALUES ('00000000-0000-7000-8000-000000000011',1,1,'00000000-0000-7000-8000-000000000001','old body','red',1,100,NULL,1,0),
			('00000000-0000-7000-8000-000000000012',1,1,'00000000-0000-7000-8000-000000000001','new body','green',1,200,NULL,2,0),
			('00000000-0000-7000-8000-000000000013',1,1,'00000000-0000-7000-8000-000000000003','removed alone','red',1,100,150,1,0),
			('00000000-0000-7000-8000-000000000014',1,1,'00000000-0000-7000-8000-000000000004','cascade body','red',1,300,300,1,0),
			('00000000-0000-7000-8000-000000000015',1,1,'00000000-0000-7000-8000-000000000005','purged body','red',1,400,400,1,1)`,
		`INSERT INTO trash_highlight_notes(highlight_id,note_id,deleted_rev)
			VALUES ('00000000-0000-7000-8000-000000000004','00000000-0000-7000-8000-000000000014',1),
			('00000000-0000-7000-8000-000000000005','00000000-0000-7000-8000-000000000015',1)`,
		`UPDATE highlights SET deleted_at = 300 WHERE id = '00000000-0000-7000-8000-000000000004'`,
		`UPDATE highlights SET deleted_at = 400 WHERE id = '00000000-0000-7000-8000-000000000005'`,
		`INSERT INTO highlights_fts(rowid,text,user_id,book_id) SELECT seq,text,user_id,book_id FROM highlights`,
		`INSERT INTO notes_fts(rowid,body,highlight_text,user_id,book_id) SELECT n.seq,n.body_md,coalesce(h.text,''),n.user_id,n.book_id FROM notes n LEFT JOIN highlights h ON h.id = n.highlight_id`,
	} {
		if _, err := d.Writer.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	runner := newTestRunner(t, d.Writer, path, embedded, DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]struct{ body, color string }{
		"00000000-0000-7000-8000-000000000001": {"new body", "green"},
		"00000000-0000-7000-8000-000000000002": {"", "blue"},
		"00000000-0000-7000-8000-000000000003": {"", "yellow"},
		"00000000-0000-7000-8000-000000000004": {"cascade body", "pink"},
		"00000000-0000-7000-8000-000000000005": {"", "yellow"},
	} {
		var body, color string
		if err := d.Reader.QueryRowContext(ctx, `SELECT body_md, color FROM highlights WHERE id = ?`, id).
			Scan(&body, &color); err != nil || body != want.body || color != want.color {
			t.Fatalf("highlight %s = (%q, %q), want (%q, %q): %v", id, body, color, want.body, want.color, err)
		}
	}
	var notes int
	if err := d.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name IN ('notes', 'notes_fts', 'trash_highlight_notes')`).
		Scan(&notes); err != nil || notes != 0 {
		t.Fatalf("dropped tables = %d, %v", notes, err)
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM highlights_fts WHERE highlights_fts MATCH '"new body"'`: 1,
		`SELECT count(*) FROM highlights_fts WHERE highlights_fts MATCH '"cascade"'`:  0,
	} {
		var got int
		if err := d.Reader.QueryRowContext(ctx, query).Scan(&got); err != nil || got != want {
			t.Fatalf("%s = %d, want %d: %v", query, got, want, err)
		}
	}
}

func TestNotesMergeDownRestoresNotesAndGuardsTrashedComments(t *testing.T) {
	ctx := context.Background()
	d, path := openTestDB(t)
	prior := newTestRunner(t, d.Writer, path, embeddedPrefixFS(t, 35), DefaultOptions())
	if err := prior.Up(ctx); err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{
		`INSERT INTO users(id,username,password_hash,created_at,updated_at) VALUES (1,'reader','x',1,1)`,
		`INSERT INTO libraries(id,name,slug,created_at,updated_at) VALUES (1,'Main','main',1,1)`,
		`INSERT INTO books(id,library_id,title,sort_title,created_at,updated_at) VALUES (1,1,'Book','book',1,1)`,
		`INSERT INTO highlights(id,user_id,book_id,locator,position,text,color,style,created_at,updated_at,rev)
			VALUES ('00000000-0000-7000-8000-000000000001',1,1,'{}',0.1,'commented','green','highlight',5,9,1),
			('00000000-0000-7000-8000-000000000002',1,1,'{}',0.2,'plain','blue','highlight',5,9,2)`,
		`INSERT INTO notes(id,user_id,book_id,highlight_id,body_md,color,created_at,updated_at,rev)
			VALUES ('00000000-0000-7000-8000-000000000011',1,1,'00000000-0000-7000-8000-000000000001','kept body','green',7,9,1)`,
	} {
		if _, err := d.Writer.ExecContext(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	runner := newTestRunner(t, d.Writer, path, embedded, DefaultOptions())
	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if err := runner.DownTo(ctx, 35); err != nil {
		t.Fatal(err)
	}
	var id, body, color, highlightID string
	if err := d.Reader.QueryRowContext(ctx,
		`SELECT id, body_md, color, highlight_id FROM notes`).Scan(&id, &body, &color, &highlightID); err != nil {
		t.Fatal(err)
	}
	if len(id) != 36 || body != "kept body" || color != "green" ||
		highlightID != "00000000-0000-7000-8000-000000000001" {
		t.Fatalf("restored note = (%q, %q, %q, %q)", id, body, color, highlightID)
	}
	var searchRows int
	if err := d.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM notes_fts WHERE notes_fts MATCH '"kept"'`).Scan(&searchRows); err != nil || searchRows != 1 {
		t.Fatalf("restored notes search rows = %d, %v", searchRows, err)
	}
	var bodyColumn int
	if err := d.Reader.QueryRowContext(ctx,
		`SELECT count(*) FROM pragma_table_info('highlights') WHERE name = 'body_md'`).Scan(&bodyColumn); err != nil || bodyColumn != 0 {
		t.Fatalf("highlights.body_md after down = %d, %v", bodyColumn, err)
	}

	if err := runner.Up(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Writer.ExecContext(ctx,
		`UPDATE highlights SET deleted_at = 900 WHERE id = '00000000-0000-7000-8000-000000000001'`); err != nil {
		t.Fatal(err)
	}
	if err := runner.DownTo(ctx, 35); err == nil {
		t.Fatal("down migration resurrected a comment on a trashed highlight")
	}
}
