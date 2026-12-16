package maintenance

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func testLogger() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func assertState(t *testing.T, got State, enabled bool, reason string, since, restartsAt bool) {
	t.Helper()
	if got.Enabled != enabled {
		t.Fatalf("enabled = %v, want %v", got.Enabled, enabled)
	}
	if got.Reason != reason {
		t.Fatalf("reason = %q, want %q", got.Reason, reason)
	}
	if got.Since.IsZero() == since {
		t.Fatalf("since = %v, want set = %v", got.Since, since)
	}
	if got.RestartsAt.IsZero() == restartsAt {
		t.Fatalf("restarts_at = %v, want set = %v", got.RestartsAt, restartsAt)
	}
}

func TestModeStateSurvivesReopen(t *testing.T) {
	restartAt := time.Date(2026, 5, 1, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name       string
		steps      []func(*Mode) error
		enabled    bool
		reason     string
		since      bool
		restartsAt bool
	}{
		{
			name:    "enable",
			steps:   []func(*Mode) error{func(m *Mode) error { return m.Enable(ReasonManual) }},
			enabled: true,
			reason:  ReasonManual,
			since:   true,
		},
		{
			name: "enable then disable",
			steps: []func(*Mode) error{
				func(m *Mode) error { return m.Enable(ReasonRestore) },
				func(m *Mode) error { return m.Disable() },
			},
		},
		{
			name: "enable disable enable",
			steps: []func(*Mode) error{
				func(m *Mode) error { return m.Enable(ReasonRestore) },
				func(m *Mode) error { return m.Disable() },
				func(m *Mode) error { return m.Enable(ReasonManual) },
			},
			enabled: true,
			reason:  ReasonManual,
			since:   true,
		},
		{
			name: "schedule restart",
			steps: []func(*Mode) error{
				func(m *Mode) error { return m.ScheduleRestart(restartAt) },
			},
			restartsAt: true,
		},
		{
			name: "schedule then cancel restart",
			steps: []func(*Mode) error{
				func(m *Mode) error { return m.ScheduleRestart(restartAt) },
				func(m *Mode) error { return m.CancelRestart() },
			},
		},
		{
			name: "disable clears a scheduled restart",
			steps: []func(*Mode) error{
				func(m *Mode) error { return m.Enable(ReasonRestore) },
				func(m *Mode) error { return m.ScheduleRestart(restartAt) },
				func(m *Mode) error { return m.Disable() },
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			mode, err := Open(dir, testLogger())
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			for _, step := range test.steps {
				if err := step(mode); err != nil {
					t.Fatalf("step: %v", err)
				}
			}
			assertState(t, mode.State(), test.enabled, test.reason, test.since, test.restartsAt)
			if mode.Enabled() != test.enabled {
				t.Fatalf("Enabled() = %v, want %v", mode.Enabled(), test.enabled)
			}
			reopened, err := Open(dir, testLogger())
			if err != nil {
				t.Fatalf("reopen: %v", err)
			}
			assertState(t, reopened.State(), test.enabled, test.reason, test.since, test.restartsAt)
		})
	}
}

func TestOpenTreatsCorruptStateAsClosed(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, stateName), []byte("{"), 0o600); err != nil {
		t.Fatalf("seed corrupt state: %v", err)
	}
	mode, err := Open(dir, testLogger())
	if err != nil {
		t.Fatalf("open corrupt state: %v", err)
	}
	if mode.Enabled() {
		t.Fatal("corrupt state opened the site as enabled")
	}
	if state := mode.State(); !state.Since.IsZero() || state.Reason != "" {
		t.Fatalf("corrupt state leaked into memory: %+v", state)
	}
}

func TestEnableKeepsSince(t *testing.T) {
	mode, err := Open(t.TempDir(), testLogger())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := mode.Enable(ReasonRestore); err != nil {
		t.Fatalf("first enable: %v", err)
	}
	since := mode.State().Since
	if since.IsZero() {
		t.Fatal("first enable did not stamp since")
	}
	if err := mode.Enable(ReasonManual); err != nil {
		t.Fatalf("second enable: %v", err)
	}
	state := mode.State()
	if !state.Since.Equal(since) {
		t.Fatalf("since = %v, want %v", state.Since, since)
	}
	if state.Reason != ReasonManual {
		t.Fatalf("reason = %q, want %q", state.Reason, ReasonManual)
	}
}

func TestOpenWritesPrivateStateFile(t *testing.T) {
	dir := t.TempDir()
	mode, err := Open(dir, testLogger())
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if err := mode.Enable(ReasonManual); err != nil {
		t.Fatalf("enable: %v", err)
	}
	info, err := os.Stat(filepath.Join(dir, stateName))
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("mode = %o, want 600", perm)
	}
}
