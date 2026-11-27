package display

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"pandalibrary/internal/db"
)

func newTestService(t *testing.T) (*Service, *db.DB) {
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
	service, err := NewService(databases.Writer, databases.Reader)
	if err != nil {
		t.Fatal(err)
	}
	return service, databases
}

func validSettings() Settings {
	return DefaultSettings
}

func TestServiceDefaultsAndRoundTrip(t *testing.T) {
	service, databases := newTestService(t)
	ctx := context.Background()
	defaults, err := service.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if defaults != DefaultSettings {
		t.Fatalf("defaults = %+v, want %+v", defaults, DefaultSettings)
	}

	want := validSettings()
	want.TimeZone = "Asia/Shanghai"
	want.FormatLocale = "zh-CN"
	want.DateFormat = Format{Kind: "custom", Pattern: "yyyy年m月d日 dddd"}
	want.TimeFormat = Format{Kind: "preset", ID: "24h_seconds"}
	updated, err := service.Put(ctx, want)
	if err != nil {
		t.Fatal(err)
	}
	if updated.Version != CurrentVersion || updated.DateFormat != want.DateFormat {
		t.Fatalf("updated = %+v", updated)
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
		`SELECT value, updated_at FROM server_settings WHERE key = ?`, SettingsKey,
	).Scan(&stored, &updatedAt); err != nil {
		t.Fatal(err)
	}
	var decoded Settings
	if err := json.Unmarshal([]byte(stored), &decoded); err != nil || decoded != want || updatedAt <= 0 {
		t.Fatalf("stored = %s at %d, decode = %+v, error = %v", stored, updatedAt, decoded, err)
	}
}

func TestServiceAppliesDefaultsToPartialStoredSettings(t *testing.T) {
	service, databases := newTestService(t)
	ctx := context.Background()
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO server_settings (key, value, updated_at) VALUES (?, ?, ?)`,
		SettingsKey, `{"time_zone":"UTC"}`, 1,
	); err != nil {
		t.Fatal(err)
	}
	got, err := service.Get(ctx)
	if err != nil {
		t.Fatal(err)
	}
	want := DefaultSettings
	want.TimeZone = "UTC"
	if got != want {
		t.Fatalf("partial settings = %+v, want %+v", got, want)
	}
}

func TestServiceRejectsCorruptStoredSettings(t *testing.T) {
	service, databases := newTestService(t)
	ctx := context.Background()
	if _, err := databases.Writer.ExecContext(ctx,
		`INSERT INTO server_settings (key, value, updated_at) VALUES (?, ?, ?)`,
		SettingsKey, `{"version":1,"time_zone":"Mars/Base","format_locale":"auto","date_format":{"kind":"preset","id":"medium"},"time_format":{"kind":"preset","id":"short"}}`, 1,
	); err != nil {
		t.Fatal(err)
	}
	if _, err := service.Get(ctx); !errors.Is(err, ErrCorrupt) {
		t.Fatalf("corrupt read = %v, want ErrCorrupt", err)
	}
}

func TestServicePutValidation(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	for _, test := range []struct {
		name   string
		change func(*Settings)
	}{
		{"unsupported timezone", func(s *Settings) { s.TimeZone = "Mars/Base" }},
		{"local timezone", func(s *Settings) { s.TimeZone = "Local" }},
		{"blank timezone", func(s *Settings) { s.TimeZone = "" }},
		{"padded timezone", func(s *Settings) { s.TimeZone = " UTC" }},
		{"unsupported locale", func(s *Settings) { s.FormatLocale = "fr-FR" }},
		{"unknown date kind", func(s *Settings) { s.DateFormat = Format{Kind: "other", ID: "medium"} }},
		{"unknown date preset", func(s *Settings) { s.DateFormat = Format{Kind: "preset", ID: "nope"} }},
		{"mixed date preset", func(s *Settings) { s.DateFormat = Format{Kind: "preset", ID: "medium", Pattern: "yyyy"} }},
		{"mixed date custom", func(s *Settings) { s.DateFormat = Format{Kind: "custom", ID: "medium", Pattern: "yyyy"} }},
		{"empty date pattern", func(s *Settings) { s.DateFormat = Format{Kind: "custom"} }},
		{"long date pattern", func(s *Settings) {
			s.DateFormat = Format{Kind: "custom", Pattern: strings.Repeat("y", maxPatternLength+1)}
		}},
		{"control date pattern", func(s *Settings) { s.DateFormat = Format{Kind: "custom", Pattern: "yyyy\nmm"} }},
		{"time token in date", func(s *Settings) { s.DateFormat = Format{Kind: "custom", Pattern: "h:mm"} }},
		{"no date token", func(s *Settings) { s.DateFormat = Format{Kind: "custom", Pattern: `"hello"`} }},
		{"unknown time kind", func(s *Settings) { s.TimeFormat = Format{Kind: "other", ID: "short"} }},
		{"unknown time preset", func(s *Settings) { s.TimeFormat = Format{Kind: "preset", ID: "nope"} }},
		{"mixed time preset", func(s *Settings) { s.TimeFormat = Format{Kind: "preset", ID: "short", Pattern: "hh"} }},
		{"mixed time custom", func(s *Settings) { s.TimeFormat = Format{Kind: "custom", ID: "short", Pattern: "hh"} }},
		{"empty time pattern", func(s *Settings) { s.TimeFormat = Format{Kind: "custom"} }},
		{"long time pattern", func(s *Settings) {
			s.TimeFormat = Format{Kind: "custom", Pattern: strings.Repeat("h", maxPatternLength+1)}
		}},
		{"control time pattern", func(s *Settings) { s.TimeFormat = Format{Kind: "custom", Pattern: "hh\nmm"} }},
		{"date token in time", func(s *Settings) { s.TimeFormat = Format{Kind: "custom", Pattern: "yyyy-mm-dd"} }},
		{"no time token", func(s *Settings) { s.TimeFormat = Format{Kind: "custom", Pattern: "++"} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			settings := validSettings()
			test.change(&settings)
			if _, err := service.Put(ctx, settings); !errors.Is(err, ErrInvalid) {
				t.Fatalf("Put = %v, want ErrInvalid", err)
			}
		})
	}
}

func TestServicePutAcceptsCustomPatterns(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	for _, test := range []struct {
		name   string
		change func(*Settings)
	}{
		{"date month token", func(s *Settings) { s.DateFormat = Format{Kind: "custom", Pattern: "mm"} }},
		{"time minute token", func(s *Settings) { s.TimeFormat = Format{Kind: "custom", Pattern: "mm"} }},
		{"date year-month-day", func(s *Settings) { s.DateFormat = Format{Kind: "custom", Pattern: "dd-mmm-yyyy"} }},
		{"time 12 hour", func(s *Settings) { s.TimeFormat = Format{Kind: "custom", Pattern: "h:mm AM/PM"} }},
		{"quoted literals", func(s *Settings) { s.DateFormat = Format{Kind: "custom", Pattern: `"Q" yyyy`} }},
		{"escaped literals", func(s *Settings) { s.DateFormat = Format{Kind: "custom", Pattern: `yyyy\-mm\-dd`} }},
		{"localized date names", func(s *Settings) { s.DateFormat = Format{Kind: "custom", Pattern: "yyyy年m月d日 dddd"} }},
	} {
		t.Run(test.name, func(t *testing.T) {
			settings := validSettings()
			test.change(&settings)
			if _, err := service.Put(ctx, settings); err != nil {
				t.Fatalf("Put = %v", err)
			}
		})
	}
}

func TestValidateRejectsWrongVersion(t *testing.T) {
	settings := DefaultSettings
	settings.Version = 2
	if err := settings.Validate(); !errors.Is(err, ErrInvalid) {
		t.Fatalf("Validate = %v, want ErrInvalid", err)
	}
}

func TestNewServiceRequiresDatabases(t *testing.T) {
	if _, err := NewService(nil, nil); err == nil {
		t.Fatal("expected missing database error")
	}
}
