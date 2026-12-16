// Package maintenance implements the site-wide maintenance mode: an HTTP
// read-only gate persisted in the data directory so a restart keeps the site
// closed until an operator reopens it.
//
// It is unrelated to jobs.Maintenance, which is the scheduled garbage
// collection task.
package maintenance

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

const (
	ReasonManual  = "manual"
	ReasonRestore = "restore"
)

const stateName = "maintenance.json"

// State is the persisted maintenance description. A zero RestartsAt means no
// restart is scheduled.
type State struct {
	Enabled    bool      `json:"enabled"`
	Reason     string    `json:"reason,omitempty"`
	Since      time.Time `json:"since,omitempty"`
	RestartsAt time.Time `json:"restarts_at,omitempty"` // zero: no restart scheduled
	Message    string    `json:"message,omitempty"`
}

// Mode owns the maintenance state file. Reads are lock-free through an atomic
// snapshot; every write is serialized by mu and persisted before it becomes
// visible.
type Mode struct {
	path   string
	logger *slog.Logger
	mu     sync.Mutex
	state  atomic.Pointer[State]
}

// Open loads the maintenance state. A missing file means the site is open; a
// corrupt file is logged and treated as open so startup is never blocked.
func Open(dataDir string, logger *slog.Logger) (*Mode, error) {
	m := &Mode{path: filepath.Join(dataDir, stateName), logger: logger}
	m.state.Store(&State{})
	data, err := os.ReadFile(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read maintenance state: %w", err)
	}
	var state State
	if err := json.Unmarshal(data, &state); err != nil {
		m.warn("ignoring unreadable maintenance state", "path", m.path, "error", err)
		return m, nil
	}
	m.state.Store(&state)
	return m, nil
}

// Enabled reports whether the site is closed for maintenance.
func (m *Mode) Enabled() bool {
	state := m.load()
	return state != nil && state.Enabled
}

// State returns a copy of the current state.
func (m *Mode) State() State {
	if state := m.load(); state != nil {
		return *state
	}
	return State{}
}

// Enable closes the site. Since is only stamped on the open-to-closed edge so a
// repeated Enable keeps the original start of the window.
func (m *Mode) Enable(reason string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.State()
	if !state.Enabled {
		state.Since = time.Now().UTC()
	}
	state.Enabled = true
	state.Reason = reason
	return m.save(state)
}

// Disable reopens the site and clears the window description.
func (m *Mode) Disable() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.State()
	state.Enabled = false
	state.Reason = ""
	state.Since = time.Time{}
	state.RestartsAt = time.Time{}
	return m.save(state)
}

// ScheduleRestart records when the process is expected to restart; it never
// changes whether the site is enabled.
func (m *Mode) ScheduleRestart(at time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.State()
	state.RestartsAt = at
	return m.save(state)
}

// CancelRestart clears a scheduled restart.
func (m *Mode) CancelRestart() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	state := m.State()
	state.RestartsAt = time.Time{}
	return m.save(state)
}

func (m *Mode) load() *State { return m.state.Load() }

// save persists state and only then publishes it, so readers never observe a
// state that failed to reach disk.
func (m *Mode) save(state State) error {
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err := writeAtomic(m.path, data); err != nil {
		return err
	}
	m.state.Store(&state)
	return nil
}

func (m *Mode) warn(msg string, args ...any) {
	if m.logger != nil {
		m.logger.Warn(msg, args...)
	}
}

// writeAtomic replaces name with data: a synced temporary sibling is renamed
// into place and the parent directory is synced so the rename itself survives.
func writeAtomic(name string, data []byte) error {
	file, err := os.OpenFile(name+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) // #nosec G304 -- service-owned path in the data directory; fixed file name, opened 0600
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	if err := os.Rename(name+".new", name); err != nil {
		return err
	}
	return syncDirectory(filepath.Dir(name))
}

// syncDirectory fsyncs dir so a rename is durable. Windows has no directory
// handle to sync, so it is skipped there.
func syncDirectory(dir string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	file, err := os.Open(dir) // #nosec G304 -- service-owned directory opened only for fsync; no file content is read
	if err != nil {
		return err
	}
	return errors.Join(file.Sync(), file.Close())
}
