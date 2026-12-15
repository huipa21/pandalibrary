package cloud

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/db/sqlc"
)

// fetchTimeout bounds one cold fetch. It is intentionally generous: personal
// drives can be slow, and the request-level wait is bounded separately.
const fetchTimeout = 2 * time.Hour

type fetchState struct {
	done  chan struct{}
	ready bool
	err   error
}

// Ensure makes a book blob local again. It returns ready=false when the fetch is
// still running so the caller can answer with a retryable status instead of
// blocking a request for minutes. ErrNoCopy means no enabled target holds it.
func (s *Service) Ensure(ctx context.Context, sha, format string, size int64) (bool, error) {
	present, err := s.blobs.HasBook(sha, format)
	if err != nil {
		return false, err
	}
	if present {
		return true, nil
	}
	rel, err := blobstore.BookPath(sha, format)
	if err != nil {
		return false, ErrNoCopy
	}
	if !s.Configured() {
		return false, ErrNoCopy
	}
	target, ok, err := s.targetWithCopy(ctx, rel)
	if err != nil {
		return false, err
	}
	if !ok {
		return false, ErrNoCopy
	}

	key := rel
	s.mu.Lock()
	if running, ok := s.inflight[key]; ok {
		s.mu.Unlock()
		return s.wait(ctx, running)
	}
	state := &fetchState{done: make(chan struct{})}
	s.inflight[key] = state
	s.mu.Unlock()

	go s.fetch(context.WithoutCancel(ctx), key, state, target, rel, sha, format, size)
	return s.wait(ctx, state)
}

func (s *Service) wait(ctx context.Context, state *fetchState) (bool, error) {
	timer := time.NewTimer(s.fetchBlock)
	defer timer.Stop()
	select {
	case <-state.done:
		return state.ready, state.err
	case <-timer.C:
		return false, nil
	case <-ctx.Done():
		return false, ctx.Err()
	}
}

func (s *Service) targetWithCopy(ctx context.Context, rel string) (string, bool, error) {
	targets, err := s.EnabledTargets(ctx)
	if err != nil {
		return "", false, err
	}
	for _, target := range targets {
		status, err := sqlc.New(s.reader).CloudObjectStatus(ctx, sqlc.CloudObjectStatusParams{
			Target: target, RelPath: rel,
		})
		if errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil {
			return "", false, err
		}
		if status == "done" {
			return target, true, nil
		}
	}
	return "", false, nil
}

func (s *Service) fetch(ctx context.Context, key string, state *fetchState, target, rel, sha, format string, size int64) {
	defer func() {
		s.mu.Lock()
		delete(s.inflight, key)
		s.mu.Unlock()
		close(state.done)
	}()
	deadline, cancel := context.WithTimeout(ctx, fetchTimeout)
	defer cancel()

	body, length, err := s.clients[target].Get(deadline, rel)
	if err != nil {
		state.err = err
		return
	}
	defer func() { _ = body.Close() }()
	if length >= 0 && length != size {
		state.err = fmt.Errorf("%w: cloud size %d differs from catalog size %d", ErrMismatch, length, size)
		return
	}

	staged, err := s.blobs.StageBook(deadline, body)
	if err != nil {
		state.err = fmt.Errorf("stage cloud fetch: %w", err)
		return
	}
	cleanup := func() {
		if err := s.blobs.RemoveStaged(staged.Token); err != nil {
			s.logger.WarnContext(ctx, "remove staged cloud fetch", "error", err)
		}
	}
	if staged.SHA256 != sha || staged.Size != size {
		cleanup()
		state.err = fmt.Errorf("%w: fetched content does not match the catalog", ErrMismatch)
		return
	}
	if err := s.blobs.PublishBook(deadline, staged, format); err != nil {
		cleanup()
		state.err = fmt.Errorf("publish cloud fetch: %w", err)
		return
	}
	cleanup()
	state.ready = true
	s.logger.InfoContext(ctx, "fetched cold book from cloud", "target", target, "sha256", sha, "bytes", size)
}
