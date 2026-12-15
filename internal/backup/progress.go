package backup

import (
	"errors"
	"time"
)

// Operation/state values exposed by the backup status API.
const (
	StateIdle      = "idle"
	StateRunning   = "running"
	StateCompleted = "completed"
	StateFailed    = "failed"
)

// Phase values describe the current step of a create or restore operation.
const (
	PhasePreparing    = "preparing"
	PhaseSnapshotting = "snapshotting"
	PhaseLinking      = "linking"
	PhasePackaging    = "packaging"
	PhaseVerifying    = "verifying"
	PhasePublishing   = "publishing"
	PhaseReceiving    = "receiving"
	PhaseRestoring    = "restoring"
)

// Progress describes the running (or most recent) backup operation.
type Progress struct {
	Operation    string     `json:"operation,omitempty"`
	State        string     `json:"state"`
	Phase        string     `json:"phase,omitempty"`
	Package      string     `json:"package,omitempty"`
	Percent      int        `json:"percent"`
	EntriesDone  int        `json:"entries_done"`
	EntriesTotal int        `json:"entries_total"`
	BytesDone    int64      `json:"bytes_done"`
	BytesTotal   int64      `json:"bytes_total"`
	Current      string     `json:"current,omitempty"`
	Set          string     `json:"set,omitempty"`
	StartedAt    *time.Time `json:"started_at,omitempty"`
	FinishedAt   *time.Time `json:"finished_at,omitempty"`
	Error        string     `json:"error,omitempty"`
	Backup       *Info      `json:"backup,omitempty"`
}

// Progress returns a copy of the current operation state.
func (s *Service) Progress() Progress {
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	value := s.progress
	if value.Backup != nil {
		backup := *value.Backup
		value.Backup = &backup
	}
	return value
}

// Busy reports whether a create or restore operation is running.
func (s *Service) Busy() bool {
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	return s.progress.State == StateRunning
}

// Creating reports whether the exclusive, site-wide create is running. The HTTP
// layer turns this into the read-only maintenance window; a restore stage only
// writes under the backups directory and keeps the site writable.
func (s *Service) Creating() bool {
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	return s.progress.State == StateRunning && s.progress.Operation == "create"
}

func (s *Service) begin(operation string) error {
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	if s.progress.State == StateRunning {
		return ErrBusy
	}
	started := time.Now().UTC()
	s.progress = Progress{
		Operation: operation, State: StateRunning, Phase: PhasePreparing, StartedAt: &started,
	}
	return nil
}

func (s *Service) finish(info Info, cause error) {
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	finished := time.Now().UTC()
	s.progress.FinishedAt = &finished
	if cause != nil {
		s.progress.State = StateFailed
		s.progress.Error = progressError(cause)
		s.progress.Percent = 0
		return
	}
	s.progress.State = StateCompleted
	s.progress.Phase = ""
	s.progress.Percent = 100
	s.progress.Current = ""
	s.progress.Error = ""
	if info.Name != "" {
		backup := info
		s.progress.Backup = &backup
	} else {
		s.progress.Backup = nil
	}
}

// update mutates the running state under the progress lock. It is a no-op once
// the operation has finished so a late callback cannot resurrect a stale bar.
func (s *Service) update(fn func(*Progress)) {
	s.progressMu.Lock()
	defer s.progressMu.Unlock()
	if s.progress.State != StateRunning {
		return
	}
	fn(&s.progress)
}

func (s *Service) step(phase, pkg string, percent int) {
	s.update(func(p *Progress) {
		if phase != "" {
			p.Phase = phase
		}
		p.Package = pkg
		p.Percent = percent
	})
}

func (s *Service) count(entriesDone, entriesTotal int, bytesDone, bytesTotal int64, current string) {
	s.update(func(p *Progress) {
		p.EntriesDone = entriesDone
		p.EntriesTotal = entriesTotal
		p.BytesDone = bytesDone
		p.BytesTotal = bytesTotal
		p.Current = current
	})
}

func progressError(cause error) string {
	switch {
	case cause == nil:
		return ""
	case errors.Is(cause, ErrBusy):
		return "busy"
	case errors.Is(cause, ErrPassphrase):
		return "passphrase"
	case errors.Is(cause, ErrInvalid):
		return "invalid"
	default:
		return "failed"
	}
}

// scale maps done/total onto [low, high].
func scale(done, total int64, low, high int) int {
	if total <= 0 || done <= 0 {
		return low
	}
	if done >= total {
		return high
	}
	return low + int((int64(high-low)*done)/total)
}
