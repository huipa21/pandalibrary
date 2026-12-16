package backup

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pandalibrary/internal/config"
)

func discardFixture(t *testing.T) *Service {
	t.Helper()
	service, err := New(config.Config{DataDir: t.TempDir()}, nil, &sync.RWMutex{})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(service.directory(), 0o700); err != nil {
		t.Fatal(err)
	}
	return service
}

func TestDiscardRemovesPendingArtifacts(t *testing.T) {
	s := discardFixture(t)
	dir := s.directory()
	write(t, filepath.Join(dir, pendingDatabaseName), "database")
	write(t, filepath.Join(dir, pendingArchiveName), "archive")
	write(t, filepath.Join(dir, pendingMetaName), `{"version":2}`)
	write(t, filepath.Join(dir, journalName), `{"committed":false}`)

	if err := s.Discard(); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{pendingDatabaseName, pendingArchiveName, pendingMetaName} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s still present after Discard: %v", name, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, journalName)); err != nil {
		t.Fatalf("Discard must not touch the recovery journal: %v", err)
	}
	pending, err := s.PendingStatus()
	if err != nil {
		t.Fatal(err)
	}
	if pending {
		t.Fatal("PendingStatus still reports a staged restore after Discard")
	}
	// Discarding an empty directory is a no-op.
	if err := s.Discard(); err != nil {
		t.Fatalf("second Discard: %v", err)
	}
}

func TestDiscardRefusesWhileBusy(t *testing.T) {
	s := discardFixture(t)
	write(t, filepath.Join(s.directory(), pendingMetaName), `{"version":2}`)
	if err := s.begin("create"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.finish(Info{}, nil) })

	if err := s.Discard(); !errors.Is(err, ErrBusy) {
		t.Fatalf("Discard while busy = %v, want ErrBusy", err)
	}
	if _, err := os.Lstat(s.pendingMetaPath()); err != nil {
		t.Fatalf("busy Discard removed the staged restore: %v", err)
	}
}

// TestDiscardSerializesWithStage proves Discard takes the stage lock: while
// another operation holds mu, Discard neither deletes staged files nor returns,
// and it completes as soon as the lock is released.
func TestDiscardSerializesWithStage(t *testing.T) {
	s := discardFixture(t)
	write(t, filepath.Join(s.directory(), pendingMetaName), `{"version":2}`)

	s.mu.Lock()
	started := make(chan struct{})
	done := make(chan error, 1)
	go func() {
		close(started)
		done <- s.Discard()
	}()
	<-started

	// The bounded wait only guards against an early return; the ordering proof
	// is that the call completes exactly once mu is released below.
	select {
	case err := <-done:
		s.mu.Unlock()
		t.Fatalf("Discard returned %v while the stage lock was held", err)
	case <-time.After(100 * time.Millisecond):
	}
	if _, err := os.Lstat(s.pendingMetaPath()); err != nil {
		s.mu.Unlock()
		t.Fatalf("blocked Discard touched the staged restore: %v", err)
	}
	s.mu.Unlock()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Discard after unlock: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("Discard did not return after the stage lock was released")
	}
	if _, err := os.Lstat(s.pendingMetaPath()); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staged restore survived Discard: %v", err)
	}
}

func TestQuarantineMovesStageAndRecordsFailure(t *testing.T) {
	s := discardFixture(t)
	dir := s.directory()
	write(t, filepath.Join(dir, pendingDatabaseName), "database")
	write(t, filepath.Join(dir, pendingMetaName), `{"version":2}`)
	reason := errors.New("manifest checksum mismatch")

	if err := s.Quarantine(reason); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{pendingDatabaseName, pendingMetaName} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s still present after Quarantine: %v", name, err)
		}
	}
	quarantined, err := filepath.Glob(filepath.Join(dir, ".failed-restore-*.db"))
	if err != nil {
		t.Fatal(err)
	}
	if len(quarantined) != 1 {
		t.Fatalf("quarantined files = %v, want exactly one .failed-restore-*.db", quarantined)
	}
	failure, ok, err := s.Failure()
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("Failure reports no marker after Quarantine")
	}
	if !strings.Contains(failure.Error, reason.Error()) {
		t.Fatalf("Failure.Error = %q, want it to contain %q", failure.Error, reason)
	}
	if failure.At.IsZero() {
		t.Fatal("Failure.At is zero")
	}
	if err := s.ClearFailure(); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Failure(); err != nil || ok {
		t.Fatalf("Failure after ClearFailure = (%v, %v), want (false, nil)", ok, err)
	}
	// Clearing a missing marker is not an error.
	if err := s.ClearFailure(); err != nil {
		t.Fatalf("second ClearFailure: %v", err)
	}
}

func TestQuarantineKeepsOnlyTheNewestArtifact(t *testing.T) {
	s := discardFixture(t)
	dir := s.directory()
	stamp := time.Now().UTC().Unix()
	oldest := filepath.Join(dir, fmt.Sprintf(".failed-restore-%d.db", stamp-86400))
	older := filepath.Join(dir, fmt.Sprintf(".failed-restore-%d.tar.gz", stamp-7200))
	write(t, oldest, "old")
	write(t, older, "old")
	write(t, filepath.Join(dir, pendingDatabaseName), "database")
	write(t, filepath.Join(dir, pendingMetaName), `{"version":2}`)

	if err := s.Quarantine(errors.New("checksum mismatch")); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{oldest, older, filepath.Join(dir, pendingDatabaseName), filepath.Join(dir, pendingMetaName)} {
		if _, err := os.Lstat(name); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("%s still present after Quarantine: %v", filepath.Base(name), err)
		}
	}
	artifacts, err := filepath.Glob(filepath.Join(dir, ".failed-restore-*"))
	if err != nil {
		t.Fatal(err)
	}
	if len(artifacts) != 1 || !strings.HasSuffix(artifacts[0], ".db") {
		t.Fatalf("quarantined artifacts = %v, want only the newest .failed-restore-*.db", artifacts)
	}
	failure, ok, err := s.Failure()
	if err != nil || !ok {
		t.Fatalf("Failure = (%v, %v), want a recorded rejection", ok, err)
	}
	if !strings.Contains(failure.Error, "checksum mismatch") {
		t.Fatalf("Failure.Error = %q", failure.Error)
	}
}

// TestQuarantineKeepsStageWhenRenameFails pins the target name with collision
// directories: Quarantine derives .failed-restore-<unix seconds>.<ext> from the
// wall clock, so every plausible second is occupied and the rename of the
// regular staged file onto a directory must fail.
func TestQuarantineKeepsStageWhenRenameFails(t *testing.T) {
	s := discardFixture(t)
	dir := s.directory()
	write(t, filepath.Join(dir, pendingDatabaseName), "database")
	write(t, filepath.Join(dir, pendingMetaName), `{"version":2}`)
	now := time.Now().UTC().Unix()
	for offset := int64(-30); offset <= 120; offset++ {
		if err := os.Mkdir(filepath.Join(dir, fmt.Sprintf(".failed-restore-%d.db", now+offset)), 0o700); err != nil {
			t.Fatal(err)
		}
	}

	if err := s.Quarantine(errors.New("checksum mismatch")); err == nil {
		t.Fatal("Quarantine succeeded although the staged file could not be moved")
	}
	for _, name := range []string{pendingDatabaseName, pendingMetaName} {
		if _, err := os.Lstat(filepath.Join(dir, name)); err != nil {
			t.Fatalf("%s was removed although the rename failed: %v", name, err)
		}
	}
	if _, err := os.Lstat(filepath.Join(dir, failureName)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejection recorded although the rename failed: %v", err)
	}
	if _, ok, err := s.Failure(); err != nil || ok {
		t.Fatalf("Failure = (%v, %v), want no marker", ok, err)
	}
}

func TestApplyDatabaseRejectedMissingStage(t *testing.T) {
	s := discardFixture(t)
	err := s.applyDatabase(context.Background(), pendingMeta{Version: 2})
	if !errors.Is(err, ErrRejected) {
		t.Fatalf("applyDatabase without a staged database = %v, want ErrRejected", err)
	}
}
