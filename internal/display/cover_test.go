package display

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"pandalibrary/internal/db"
)

func newCoverTestService(t *testing.T) (*CoverService, *db.DB) {
	t.Helper()
	databases, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := databases.Close(); err != nil {
			t.Errorf("close databases: %v", err)
		}
	})
	if _, err := databases.Writer.Exec(`
		CREATE TABLE server_settings (
			key TEXT PRIMARY KEY,
			value TEXT NOT NULL CHECK (json_valid(value)),
			updated_at INTEGER NOT NULL
		) WITHOUT ROWID
	`); err != nil {
		t.Fatal(err)
	}
	service, err := NewCoverService(databases.Writer, databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return service, databases
}

func TestCoverDefaultsAndRoundTrip(t *testing.T) {
	service, databases := newCoverTestService(t)
	ctx := context.Background()
	defaults, err := service.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if defaults != DefaultCoverDefaults {
		t.Fatalf("defaults = %+v, want %+v", defaults, DefaultCoverDefaults)
	}

	want := DefaultCoverDefaults
	want.Phone = CoverSize{Size: 132, Spacing: 10}
	want.LargeScreen = CoverSize{Size: 276, Spacing: 46}
	updated, err := service.Put(ctx, want)
	if err != nil {
		t.Fatal(err)
	}
	if updated != want {
		t.Fatalf("updated = %+v, want %+v", updated, want)
	}
	got, err := service.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got != want {
		t.Fatalf("round trip = %+v, want %+v", got, want)
	}
	var stored string
	var updatedAt int64
	if err := databases.Reader.QueryRowContext(ctx,
		`SELECT value, updated_at FROM server_settings WHERE key = ?`, CoverSettingsKey,
	).Scan(&stored, &updatedAt); err != nil {
		t.Fatal(err)
	}
	var decoded CoverDefaults
	if err := json.Unmarshal([]byte(stored), &decoded); err != nil || decoded != want || updatedAt <= 0 {
		t.Fatalf("stored = %s at %d, decode = %+v, error = %v", stored, updatedAt, decoded, err)
	}
}

func TestCoverAppliesDefaultsToPartialStoredSettings(t *testing.T) {
	service, databases := newCoverTestService(t)
	ctx := context.Background()
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO server_settings (key, value, updated_at) VALUES (?, ?, ?)`,
		CoverSettingsKey, `{"phone":{"size":132,"spacing":10}}`, 1,
	); err != nil {
		t.Fatal(err)
	}
	got, err := service.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultCoverDefaults
	want.Phone = CoverSize{Size: 132, Spacing: 10}
	if got != want {
		t.Fatalf("partial defaults = %+v, want %+v", got, want)
	}
}

func TestCoverRejectsCorruptStoredDefaults(t *testing.T) {
	service, databases := newCoverTestService(t)
	ctx := context.Background()
	for _, test := range []struct {
		name  string
		value string
	}{
		{"bad json", `"not-an-object"`},
		{"bad size", `{"version":1,"phone":{"size":99,"spacing":8}}`},
		{"bad spacing", `{"version":1,"tablet":{"size":160,"spacing":7}}`},
		{"wrong version", `{"version":2,"phone":{"size":120,"spacing":8}}`},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := databases.Writer.ExecContext(ctx,
				`INSERT INTO server_settings (key, value, updated_at) VALUES (?, ?, ?)
				 ON CONFLICT(key) DO UPDATE SET value = excluded.value`,
				CoverSettingsKey, test.value, 1,
			); err != nil {
				t.Fatal(err)
			}
			if _, err := service.Get(ctx); !errors.Is(err, ErrCorruptCoverDefaults) {
				t.Fatalf("corrupt read = %v, want ErrCorruptCoverDefaults", err)
			}
		})
	}
}

func TestCoverPutValidation(t *testing.T) {
	service, _ := newCoverTestService(t)
	ctx := context.Background()
	for _, test := range []struct {
		name   string
		change func(*CoverDefaults)
		detail string
	}{
		{"phone size too small", func(s *CoverDefaults) { s.Phone.Size = 99 }, "phone.size"},
		{"phone size too large", func(s *CoverDefaults) { s.Phone.Size = 281 }, "phone.size"},
		{"phone spacing odd", func(s *CoverDefaults) { s.Phone.Spacing = 7 }, "phone.spacing"},
		{"phone spacing too large", func(s *CoverDefaults) { s.Phone.Spacing = 50 }, "phone.spacing"},
		{"phone spacing negative", func(s *CoverDefaults) { s.Phone.Spacing = -2 }, "phone.spacing"},
		{"tablet size too small", func(s *CoverDefaults) { s.Tablet.Size = 0 }, "tablet.size"},
		{"tablet spacing odd", func(s *CoverDefaults) { s.Tablet.Spacing = 13 }, "tablet.spacing"},
		{"small screen size too large", func(s *CoverDefaults) { s.SmallScreen.Size = 281 }, "small_screen.size"},
		{"small screen spacing odd", func(s *CoverDefaults) { s.SmallScreen.Spacing = 21 }, "small_screen.spacing"},
		{"large screen size too small", func(s *CoverDefaults) { s.LargeScreen.Size = 99 }, "large_screen.size"},
		{"large screen spacing too large", func(s *CoverDefaults) { s.LargeScreen.Spacing = 50 }, "large_screen.spacing"},
	} {
		t.Run(test.name, func(t *testing.T) {
			settings := DefaultCoverDefaults
			test.change(&settings)
			_, err := service.Put(ctx, settings)
			if !errors.Is(err, ErrInvalidCoverDefaults) {
				t.Fatalf("Put = %v, want ErrInvalidCoverDefaults", err)
			}
			if !strings.Contains(err.Error(), test.detail) {
				t.Fatalf("Put error = %v, want field %q", err, test.detail)
			}
		})
	}
}

func TestCoverPutForcesVersion(t *testing.T) {
	service, _ := newCoverTestService(t)
	settings := DefaultCoverDefaults
	settings.Version = 7
	updated, err := service.Put(context.Background(), settings)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != CoverCurrentVersion {
		t.Fatalf("version = %d, want %d", updated.Version, CoverCurrentVersion)
	}
}

func TestCoverValidateRejectsWrongVersion(t *testing.T) {
	settings := DefaultCoverDefaults
	settings.Version = 2
	if err := settings.Validate(); !errors.Is(err, ErrInvalidCoverDefaults) {
		t.Fatalf("Validate = %v, want ErrInvalidCoverDefaults", err)
	}
}

func TestNewCoverServiceRequiresDatabases(t *testing.T) {
	if _, err := NewCoverService(nil, nil); err == nil {
		t.Fatal("expected missing database error")
	}
}
