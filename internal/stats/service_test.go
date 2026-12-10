package stats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"
	"pandalibrary/internal/testutil"
)

type statsFixture struct {
	service *Service
	db      *db.DB
	nextID  int
}

func newStatsFixture(t *testing.T) *statsFixture {
	t.Helper()
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "stats.db")
	databases, err := db.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := databases.Close(); err != nil {
			t.Errorf("close databases: %v", err)
		}
	})
	runner, err := migrations.NewRunner(databases.Writer, path, migrations.Files(), migrations.DefaultOptions())
	if err != nil {
		t.Fatal(err)
	}
	if err := runner.Run(ctx); err != nil {
		t.Fatal(err)
	}
	if err := testutil.RelaxSinglePublicLibrary(ctx, databases.Writer); err != nil {
		t.Fatal(err)
	}
	service, err := NewService(databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	fixture := &statsFixture{service: service, db: databases}
	for _, statement := range []string{
		`INSERT INTO users (id, username, password_hash, role, created_at, updated_at) VALUES
			(1, 'admin', 'x', 'admin', 1, 1), (2, 'reader', 'x', 'user', 1, 1),
			(3, 'other', 'x', 'user', 1, 1), (4, 'ungranted', 'x', 'user', 1, 1)`,
		`INSERT INTO libraries (id, name, slug, created_at, updated_at) VALUES
			(10, 'Main', 'main', 1, 1), (20, 'Private', 'private', 1, 1)`,
		// Migration 00042 only permits a hidden row for a private book that lives
		// in the hiding user's own personal library, so every hide-list fixture
		// needs a personal library owned by that user.
		`INSERT INTO libraries (id, name, slug, kind, personal_owner_id, created_at, updated_at) VALUES
			(30, 'Reader Shelf', 'personal-2', 'personal', 2, 1, 1),
			(31, 'Admin Shelf', 'personal-1', 'personal', 1, 1, 1)`,
		`INSERT INTO library_access (library_id, user_id, granted_at) VALUES (10, 2, 1), (20, 3, 1)`,
		`INSERT INTO books (id, library_id, title, sort_title, created_at, updated_at) VALUES
			(101, 10, 'Visible', 'visible', 1, 1),
			(103, 20, 'Private', 'private', 1, 1), (104, 10, 'Second', 'second', 1, 1)`,
		// 102 is the reader's hidden book and 115 is the admin's; both are private
		// books in their owner's personal library so the hide-list rows stay valid.
		// Private ownership keeps them invisible to everyone else even when unlocked.
		`INSERT INTO books (id, library_id, title, sort_title, owner_id, visibility, created_at, updated_at) VALUES
			(102, 30, 'Hidden', 'hidden', 2, 'private', 1, 1),
			(115, 31, 'Admin hidden', 'admin hidden', 1, 'private', 1, 1)`,
		`INSERT INTO book_hidden (user_id, book_id, hidden_by, created_at) VALUES
			(2, 102, 2, 1), (1, 115, 1, 1)`,
		`INSERT INTO authors (id, name, sort_name, created_at) VALUES
			(1, 'Later', 'later', 1), (2, 'First', 'first', 1), (3, 'Translator', 'translator', 1)`,
		`INSERT INTO book_authors (book_id, author_id, role, position) VALUES
			(101, 1, 'author', 2), (101, 2, 'author', 1), (101, 3, 'translator', 0)`,
	} {
		fixture.exec(t, statement)
	}
	return fixture
}

func (f *statsFixture) exec(t *testing.T, statement string, args ...any) {
	t.Helper()
	if _, err := f.db.Writer.ExecContext(context.Background(), statement, args...); err != nil {
		t.Fatal(err)
	}
}

func instant(t *testing.T, value string) int64 {
	t.Helper()
	parsed, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		t.Fatal(err)
	}
	return parsed.UnixMilli()
}

func (f *statsFixture) session(t *testing.T, user, book, start, active int64) {
	t.Helper()
	f.nextID++
	f.exec(t, `INSERT INTO reading_sessions
		(id, user_id, book_id, source, started_at, ended_at, active_seconds, created_at)
		VALUES (?, ?, ?, 'web', ?, ?, ?, ?)`,
		fmt.Sprintf("00000000-0000-7000-8000-%012d", f.nextID),
		user, book, start, start+active*1000, active, start)
}

func (f *statsFixture) finish(t *testing.T, user, book, at int64, status string) {
	t.Helper()
	f.exec(t, `INSERT INTO user_books (user_id, book_id, status, finished_at, updated_at, rev)
		VALUES (?, ?, ?, ?, 1, 1)`, user, book, status, at)
}

func (f *statsFixture) archive(t *testing.T, user, book, at int64, status string) {
	t.Helper()
	f.exec(t, `INSERT INTO reading_cycles (user_id, book_id, started_at, ended_at, status, percentage)
		VALUES (?, ?, ?, ?, ?, 1)`, user, book, at-1000, at, status)
}

func TestCalendarValidation(t *testing.T) {
	for _, test := range []struct {
		from, to, zone string
	}{
		{"", "2026-01-01", "UTC"},
		{"2026-01-01", "", "UTC"},
		{"2026-02-29", "2026-03-01", "UTC"},
		{"2026-01-01", "2026-02-30", "UTC"},
		{"2026-1-01", "2026-01-01", "UTC"},
		{"0000-01-01", "0000-01-01", "UTC"},
		{"2026-01-02", "2026-01-01", "UTC"},
		{"2024-01-01", "2025-01-01", "UTC"},
		{"2026-01-01", "2026-01-01", ""},
		{"2026-01-01", "2026-01-01", "Local"},
		{"2026-01-01", "2026-01-01", "Unknown/Zone"},
		{"2026-01-01", "2026-01-01", "../UTC"},
		{"2026-01-01", "2026-01-01", " UTC"},
	} {
		t.Run(test.from+"/"+test.to+"/"+test.zone, func(t *testing.T) {
			if _, err := parseCalendar(test.from, test.to, test.zone); !errors.Is(err, ErrInvalid) {
				t.Fatalf("error = %v, want invalid", err)
			}
		})
	}
	for _, zone := range []string{"UTC", "Asia/Shanghai", "Asia/Kathmandu", "America/New_York"} {
		cal, err := parseCalendar("2024-01-01", "2024-12-31", zone)
		if err != nil || len(cal.days) != 366 {
			t.Fatalf("366-day calendar in %s = %d days, %v", zone, len(cal.days), err)
		}
	}
	if _, err := NewService(nil); err == nil {
		t.Fatal("nil reader accepted")
	}
}

func TestLocalMidnightsUseIANAOffsets(t *testing.T) {
	for _, test := range []struct {
		date, zone, start, end string
		hours                  int64
	}{
		{"2026-03-08", "America/New_York", "2026-03-08T05:00:00Z", "2026-03-09T04:00:00Z", 23},
		{"2026-11-01", "America/New_York", "2026-11-01T04:00:00Z", "2026-11-02T05:00:00Z", 25},
		{"2018-11-04", "America/Sao_Paulo", "2018-11-04T03:00:00Z", "2018-11-05T02:00:00Z", 23},
		{"2020-11-01", "America/Havana", "2020-11-01T04:00:00Z", "2020-11-02T05:00:00Z", 25},
		{"2011-12-30", "Pacific/Apia", "2011-12-30T10:00:00Z", "2011-12-30T10:00:00Z", 0},
		{"2026-01-01", "Asia/Kathmandu", "2025-12-31T18:15:00Z", "2026-01-01T18:15:00Z", 24},
	} {
		t.Run(test.zone+"/"+test.date, func(t *testing.T) {
			cal, err := parseCalendar(test.date, test.date, test.zone)
			if err != nil {
				t.Fatal(err)
			}
			day := cal.days[0]
			if day.Start != instant(t, test.start) || day.End != instant(t, test.end) ||
				day.End-day.Start != test.hours*3600000 {
				t.Fatalf("boundaries = %+v, want %s to %s (%dh)", day, test.start, test.end, test.hours)
			}
		})
	}
}

func TestZoneIntervalsCrossLeapYearAndHonorBounds(t *testing.T) {
	location, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Fatal(err)
	}
	start, end := instant(t, "2024-12-30T00:00:00Z"), instant(t, "2025-03-10T00:00:00Z")
	encoded, err := zoneIntervals(context.Background(), start, end, location)
	if err != nil {
		t.Fatal(err)
	}
	var zones []zoneInterval
	if err := json.Unmarshal([]byte(encoded), &zones); err != nil {
		t.Fatal(err)
	}
	cursor := start
	for _, zone := range zones {
		if zone.Start != cursor || zone.End <= zone.Start || zone.End > end {
			t.Fatalf("noncontiguous timezone interval: %+v", zone)
		}
		for _, at := range []int64{zone.Start, zone.End - 1} {
			_, offset := time.UnixMilli(at).In(location).Zone()
			if zone.Offset != int64(offset)*1000 {
				t.Fatalf("wrong offset at %v: %+v", time.UnixMilli(at), zone)
			}
		}
		cursor = zone.End
	}
	if cursor != end {
		t.Fatalf("intervals end at %d, want %d", cursor, end)
	}
	canceled, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := zoneIntervals(canceled, start, end, location); !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled timezone calculation = %v", err)
	}
	if _, err := zoneIntervals(context.Background(), start, time.Date(15000, 1, 1, 0, 0, 0, 0, time.UTC).UnixMilli(), location); err == nil {
		t.Fatal("unbounded timezone history accepted")
	}
}
