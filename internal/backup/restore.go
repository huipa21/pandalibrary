package backup

import (
	"archive/tar"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const journalName = ".restore-journal.json"

// StageResult reports what Stage queued for the next restart.
type StageResult struct {
	Set     string `json:"set,omitempty"`
	Kind    string `json:"kind"`
	Missing int    `json:"missing"`
	Total   int    `json:"total"`
}

// MediaResult reports one applied media volume.
type MediaResult struct {
	Added   int `json:"added"`
	Skipped int `json:"skipped"`
}

type pendingMeta struct {
	Version  int       `json:"version"`
	Set      string    `json:"set,omitempty"`
	StagedAt time.Time `json:"staged_at"`
	Error    string    `json:"error,omitempty"`
}

// Kind reports which restore strategy the staged archive needs.
func (m pendingMeta) Kind() string {
	if m.Version == 2 {
		return "database"
	}
	return "full"
}

type replacement struct {
	Target string `json:"target"`
	New    string `json:"new"`
	Old    string `json:"old"`
	HadOld bool   `json:"had_old"`
}

type journal struct {
	Committed bool          `json:"committed"`
	Entries   []replacement `json:"entries"`
}

func (s *Service) pendingMetaPath() string { return filepath.Join(s.directory(), pendingMetaName) }

// PendingMeta returns the staged restore description, if any.
func (s *Service) PendingMeta() (pendingMeta, bool, error) {
	data, err := os.ReadFile(s.pendingMetaPath())
	if errors.Is(err, os.ErrNotExist) {
		return pendingMeta{}, false, nil
	}
	if err != nil {
		return pendingMeta{}, false, err
	}
	var meta pendingMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return pendingMeta{}, false, err
	}
	return meta, true, nil
}

func (s *Service) savePendingMeta(meta pendingMeta) error {
	return s.writeJSON(s.pendingMetaPath(), meta)
}

// writeJSON durably replaces name with the encoded value: temp file, fsync,
// rename, and directory fsync.
func (s *Service) writeJSON(name string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(name+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) // #nosec G304 -- service-owned path: fixed name, own MkdirTemp stage, or an allowlisted archive entry; opened O_EXCL 0600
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
	return syncDirectory(s.directory())
}

func removeIfExists(name string) error {
	if err := os.Remove(name); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// Failure describes a staged restore that failed validation and was quarantined.
type Failure struct {
	At    time.Time `json:"at"`
	Error string    `json:"error"`
}

func (s *Service) failurePath() string { return filepath.Join(s.directory(), failureName) }

// Failure returns the recorded rejection of a staged restore, if any.
func (s *Service) Failure() (Failure, bool, error) {
	data, err := os.ReadFile(s.failurePath())
	if errors.Is(err, os.ErrNotExist) {
		return Failure{}, false, nil
	}
	if err != nil {
		return Failure{}, false, err
	}
	var failure Failure
	if err := json.Unmarshal(data, &failure); err != nil {
		return Failure{}, false, err
	}
	return failure, true, nil
}

// ClearFailure removes the rejection marker. A missing marker is not an error.
func (s *Service) ClearFailure() error {
	if err := removeIfExists(s.failurePath()); err != nil {
		return err
	}
	return syncDirectory(s.directory())
}

// Quarantine moves an unusable staged restore aside, records why it was
// rejected, and leaves the live data untouched. Moving every staged file is a
// precondition: when one rename fails nothing is removed and no failure is
// recorded, so the rejection stays diagnosable and startup aborts instead of
// silently dropping the evidence.
func (s *Service) Quarantine(reason error) error {
	if reason == nil {
		reason = ErrRejected
	}
	if err := s.prepare(); err != nil {
		return err
	}
	stamp := time.Now().UTC().Unix()
	var moveErr error
	for _, target := range []struct{ staged, failed string }{
		{pendingDatabaseName, fmt.Sprintf(".failed-restore-%d.db", stamp)},
		{pendingArchiveName, fmt.Sprintf(".failed-restore-%d.tar.gz", stamp)},
	} {
		source := filepath.Join(s.directory(), target.staged)
		if _, err := os.Lstat(source); err != nil {
			if !errors.Is(err, os.ErrNotExist) {
				moveErr = errors.Join(moveErr, err)
			}
			continue
		}
		if err := os.Rename(source, filepath.Join(s.directory(), target.failed)); err != nil {
			moveErr = errors.Join(moveErr, fmt.Errorf("quarantine %s: %w", target.staged, err))
		}
	}
	if moveErr != nil {
		return moveErr
	}
	if err := removeIfExists(s.pendingMetaPath()); err != nil {
		return err
	}
	marker := Failure{At: time.Now().UTC(), Error: reason.Error()}
	if err := s.writeJSON(s.failurePath(), marker); err != nil {
		return err
	}
	return s.pruneQuarantine(stamp)
}

// quarantineStamp parses the unix second of a .failed-restore-<unix>.<ext>
// artifact name.
func quarantineStamp(name string) (int64, bool) {
	const prefix = ".failed-restore-"
	if !strings.HasPrefix(name, prefix) {
		return 0, false
	}
	digits, _, ok := strings.Cut(strings.TrimPrefix(name, prefix), ".")
	if !ok {
		return 0, false
	}
	stamp, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0, false
	}
	return stamp, true
}

// pruneQuarantine keeps the newest quarantine on disk (the one written by this
// call, or a newer copy if the clock moved backwards) and removes the rest.
// Removal failures are reported but never undo a recorded rejection.
func (s *Service) pruneQuarantine(stamp int64) error {
	entries, err := os.ReadDir(s.directory())
	if err != nil {
		return err
	}
	newest := stamp
	for _, entry := range entries {
		if value, ok := quarantineStamp(entry.Name()); ok && value > newest {
			newest = value
		}
	}
	var returnErr error
	pruned := false
	for _, entry := range entries {
		name := entry.Name()
		if value, ok := quarantineStamp(name); !ok || value == newest {
			continue
		}
		if err := os.Remove(filepath.Join(s.directory(), name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			returnErr = errors.Join(returnErr, err)
			continue
		}
		pruned = true
	}
	if pruned {
		returnErr = errors.Join(returnErr, syncDirectory(s.directory()))
	}
	return returnErr
}

// Discard deletes the staged restore and its metadata without touching live
// data or an interrupted-replacement journal. It serializes with Stage on mu,
// so a stage can never publish files into a restore that is being discarded;
// Busy is read inside that lock for the same reason. Holding mu while taking
// the progress lock matches Stage, which already nests them in that order.
func (s *Service) Discard() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Busy() {
		return ErrBusy
	}
	if err := s.prepare(); err != nil {
		return err
	}
	returnErr := errors.Join(
		removeIfExists(filepath.Join(s.directory(), pendingDatabaseName)),
		removeIfExists(filepath.Join(s.directory(), pendingArchiveName)),
		removeIfExists(s.pendingMetaPath()),
	)
	return errors.Join(returnErr, syncDirectory(s.directory()))
}

// Stage validates and durably queues an archive; it never replaces live data.
// A version 2 database archive keeps only the verified snapshot database, so
// startup never needs the passphrase again.
func (s *Service) Stage(ctx context.Context, input io.Reader, passphrase string) (_ StageResult, returnErr error) {
	if err := s.begin("restore"); err != nil {
		return StageResult{}, err
	}
	defer func() { s.finish(Info{}, returnErr) }()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.prepare(); err != nil {
		return StageResult{}, err
	}
	pending, err := s.PendingStatus()
	if err != nil {
		return StageResult{}, err
	}
	if pending {
		return StageResult{}, ErrPending
	}
	work, err := os.MkdirTemp(s.directory(), ".stage-")
	if err != nil {
		return StageResult{}, err
	}
	defer func() { returnErr = errors.Join(returnErr, os.RemoveAll(work)) }()

	s.step(PhaseReceiving, "database", 10)
	raw := filepath.Join(work, "input")
	file, err := os.OpenFile(raw, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- service-owned path: fixed name, own MkdirTemp stage, or an allowlisted archive entry; opened O_EXCL 0600
	if err != nil {
		return StageResult{}, err
	}
	n, copyErr := io.Copy(file, io.LimitReader(contextReader{ctx, input}, MaxArchiveBytes+1))
	if err := errors.Join(copyErr, file.Sync(), file.Close()); err != nil {
		return StageResult{}, err
	}
	if n > MaxArchiveBytes {
		return StageResult{}, fmt.Errorf("%w: compressed size limit", ErrInvalid)
	}
	s.step(PhaseVerifying, "database", 35)
	encrypted, err := IsEncryptedFile(raw)
	if err != nil {
		return StageResult{}, err
	}
	archive := raw
	if encrypted {
		source, err := os.Open(raw) // #nosec G304 -- service-owned path: fixed name, own MkdirTemp stage, or an allowlisted archive entry; opened O_EXCL 0600
		if err != nil {
			return StageResult{}, err
		}
		decrypted, _, err := decryptReader(source, passphrase)
		if err != nil {
			return StageResult{}, errors.Join(err, source.Close())
		}
		archive = filepath.Join(work, "archive")
		out, err := os.OpenFile(archive, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- service-owned path: fixed name, own MkdirTemp stage, or an allowlisted archive entry; opened O_EXCL 0600
		if err != nil {
			return StageResult{}, errors.Join(err, source.Close())
		}
		plainBytes, copyErr := io.Copy(out, io.LimitReader(contextReader{ctx, decrypted}, MaxArchiveBytes+1))
		if copyErr != nil && !errors.Is(copyErr, context.Canceled) && !errors.Is(copyErr, context.DeadlineExceeded) {
			copyErr = fmt.Errorf("%w: decrypt payload: %v", ErrInvalid, copyErr)
		}
		if err := errors.Join(copyErr, out.Sync(), out.Close(), source.Close()); err != nil {
			return StageResult{}, err
		}
		if plainBytes > MaxArchiveBytes {
			return StageResult{}, fmt.Errorf("%w: expanded archive size limit", ErrInvalid)
		}
		if err := os.Remove(raw); err != nil {
			return StageResult{}, err
		}
	}

	m, dbPath, err := s.verifyStream(ctx, archive, work, "", func(read, total int64) {
		s.step(PhaseVerifying, "database", scale(read, total, 35, 85))
	})
	if err != nil {
		return StageResult{}, err
	}
	meta := pendingMeta{Version: 1, StagedAt: time.Now().UTC()}
	result := StageResult{Kind: "full"}
	if m.Version == 2 {
		missing, total, err := validateDatabase(ctx, dbPath, s.liveLookup)
		if err != nil {
			return StageResult{}, fmt.Errorf("%w: database: %v", ErrInvalid, err)
		}
		if missing > 0 {
			// A server-local set can relink blobs it still holds; an uploaded
			// archive with no local tree keeps the missing count for the UI.
			if err := s.fillMedia(ctx, dbPath, m.Set); err != nil {
				return StageResult{}, err
			}
			missing, total, err = validateDatabase(ctx, dbPath, s.liveLookup)
			if err != nil {
				return StageResult{}, fmt.Errorf("%w: database: %v", ErrInvalid, err)
			}
		}
		meta = pendingMeta{Version: 2, Set: m.Set, StagedAt: time.Now().UTC()}
		result = StageResult{Set: m.Set, Kind: "database", Missing: missing, Total: total}
		s.step(PhaseRestoring, "database", 92)
		if err := os.Rename(dbPath, filepath.Join(s.directory(), pendingDatabaseName)); err != nil {
			return StageResult{}, err
		}
	} else {
		missing, total, err := validateDatabase(ctx, dbPath, manifestLookup(m.Files))
		if err != nil {
			return StageResult{}, fmt.Errorf("%w: database: %v", ErrInvalid, err)
		}
		if missing > 0 {
			return StageResult{}, fmt.Errorf("%w: archive media is missing", ErrInvalid)
		}
		result.Total = total
		s.step(PhaseRestoring, "database", 92)
		if err := os.Rename(archive, filepath.Join(s.directory(), pendingArchiveName)); err != nil {
			return StageResult{}, err
		}
	}
	if err := s.savePendingMeta(meta); err != nil {
		return StageResult{}, err
	}
	s.step(PhaseRestoring, "database", 100)
	// A fresh, verified stage replaces any previous rejection marker.
	return result, s.ClearFailure()
}

// StageMedia merges one media volume into the live store. Blobs are immutable
// and content addressed, so an existing file is skipped instead of replaced and
// re-uploading a volume is harmless.
func (s *Service) StageMedia(ctx context.Context, input io.Reader) (_ MediaResult, returnErr error) {
	if err := s.begin("restore"); err != nil {
		return MediaResult{}, err
	}
	defer func() { s.finish(Info{}, returnErr) }()
	if s.Gate != nil {
		s.Gate.RLock()
		defer s.Gate.RUnlock()
	}
	if err := s.prepare(); err != nil {
		return MediaResult{}, err
	}
	s.step(PhaseReceiving, "media", 5)
	tr := tar.NewReader(io.LimitReader(contextReader{ctx, input}, MaxArchiveBytes+1))
	var result MediaResult
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return MediaResult{}, fmt.Errorf("%w: tar: %v", ErrInvalid, err)
		}
		if h.Typeflag == tar.TypeDir {
			continue
		}
		name := h.Name
		if h.Typeflag != tar.TypeReg || !safePath(name) || !mediaPath(name) || h.Size < 0 || h.Size > maxFileBytes {
			return MediaResult{}, fmt.Errorf("%w: unsupported media entry", ErrInvalid)
		}
		root, rest, _ := strings.Cut(name, "/")
		dir, known := s.Dirs[root]
		if !known {
			return MediaResult{}, fmt.Errorf("%w: unsupported media root", ErrInvalid)
		}
		target := filepath.Join(dir, filepath.FromSlash(rest))
		if existing, err := os.Lstat(target); err == nil {
			if !existing.Mode().IsRegular() {
				return MediaResult{}, fmt.Errorf("%w: media target is not a regular file", ErrInvalid)
			}
			if _, err := io.Copy(io.Discard, tr); err != nil { // #nosec G110 -- tr is bounded by MaxArchiveBytes and h.Size <= maxFileBytes; Copy drains one entry
				return MediaResult{}, err
			}
			result.Skipped++
			continue
		} else if !errors.Is(err, os.ErrNotExist) {
			return MediaResult{}, err
		}
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return MediaResult{}, err
		}
		temporary := filepath.Join(filepath.Dir(target), ".incoming-"+token())
		out, err := os.OpenFile(temporary, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- service-owned path: fixed name, own MkdirTemp stage, or an allowlisted archive entry; opened O_EXCL 0600
		if err != nil {
			return MediaResult{}, err
		}
		written, copyErr := io.CopyN(out, contextReader{ctx, tr}, h.Size)
		if err := errors.Join(copyErr, out.Sync(), out.Close()); err != nil {
			return MediaResult{}, errors.Join(err, os.Remove(temporary))
		}
		if written != h.Size {
			return MediaResult{}, errors.Join(ErrInvalid, os.Remove(temporary))
		}
		if err := os.Rename(temporary, target); err != nil {
			return MediaResult{}, errors.Join(err, os.Remove(temporary))
		}
		result.Added++
		s.count(result.Added+result.Skipped, 0, written, 0, name)
	}
	s.step(PhaseRestoring, "media", 100)
	return result, nil
}

func mediaPath(name string) bool {
	top, _, ok := strings.Cut(name, "/")
	if !ok {
		return false
	}
	for _, root := range mediaRoots {
		if top == root {
			return true
		}
	}
	return false
}

// ApplyPending must run with the process data lock held, before SQLite or any
// worker opens data. An interrupted replacement is rolled back on the next start.
func (s *Service) ApplyPending(ctx context.Context) (returnErr error) {
	if err := s.prepare(); err != nil {
		return err
	}
	journalPath := filepath.Join(s.directory(), journalName)
	data, err := os.ReadFile(journalPath) // #nosec G304 -- service-owned path: fixed name, own MkdirTemp stage, or an allowlisted archive entry; opened O_EXCL 0600
	if err == nil {
		var j journal
		if err := json.Unmarshal(data, &j); err != nil {
			return fmt.Errorf("read restore recovery journal: %w", err)
		}
		if err := s.recover(j); err != nil {
			return fmt.Errorf("recover interrupted restore: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	meta, present, err := s.PendingMeta()
	if err != nil {
		return err
	}
	if !present {
		// Archives staged by an older build have no metadata file.
		if _, err := os.Lstat(filepath.Join(s.directory(), pendingArchiveName)); errors.Is(err, os.ErrNotExist) {
			return nil
		}
		meta = pendingMeta{Version: 1}
	}
	if meta.Version == 2 {
		return s.applyDatabase(ctx, meta)
	}
	return s.applyLegacyArchive(ctx)
}

// applyDatabase replaces the live database with the staged snapshot. Media was
// merged while the server was running, so only the database needs the restart.
func (s *Service) applyDatabase(ctx context.Context, meta pendingMeta) error {
	pending := filepath.Join(s.directory(), pendingDatabaseName)
	info, err := os.Lstat(pending)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: staged restore database is missing", ErrRejected)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: staged restore database must be a regular file", ErrRejected)
	}
	missing, total, err := validateDatabase(ctx, pending, s.liveLookup)
	if err != nil {
		return fmt.Errorf("%w: live data unchanged: %v", ErrRejected, err)
	}
	if missing > 0 {
		// Keep the staged restore so the administrator can upload the missing
		// media volumes, and start on the current data in the meantime.
		meta.Error = fmt.Sprintf("%d of %d referenced media files are missing", missing, total)
		return s.savePendingMeta(meta)
	}
	if err := s.replaceDatabase(pending); err != nil {
		return err
	}
	return errors.Join(removeIfExists(filepath.Join(s.directory(), pendingDatabaseName)), removeIfExists(s.pendingMetaPath()))
}

func (s *Service) replaceDatabase(source string) error {
	targets := []string{"pandalibrary.db", "pandalibrary.db-wal", "pandalibrary.db-shm", "pandalibrary.db-journal"}
	j := journal{}
	id := token()
	for _, name := range targets {
		target := filepath.Join(s.DataDir, name)
		parent := filepath.Dir(target)
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return err
		}
		if err := realDirectory(parent); err != nil {
			return err
		}
		info, err := os.Lstat(target)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return errors.New("restore refuses a symlink target")
		}
		j.Entries = append(j.Entries, replacement{
			Target: target,
			New:    filepath.Join(parent, ".panda-new-"+id+"-"+name),
			Old:    filepath.Join(parent, ".panda-old-"+id+"-"+name),
			HadOld: err == nil,
		})
	}
	if err := s.saveJournal(j); err != nil {
		return err
	}
	fail := func(cause error) error { return errors.Join(cause, s.recover(j)) }
	if err := copyFile(source, j.Entries[0].New); err != nil {
		return fail(err)
	}
	for _, entry := range j.Entries {
		if entry.HadOld {
			if err := os.Rename(entry.Target, entry.Old); err != nil {
				return fail(err)
			}
			if err := syncDirectory(filepath.Dir(entry.Target)); err != nil {
				return fail(err)
			}
		}
		if _, err := os.Lstat(entry.New); err == nil {
			if err := os.Rename(entry.New, entry.Target); err != nil {
				return fail(err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fail(err)
		}
		if err := syncDirectory(filepath.Dir(entry.Target)); err != nil {
			return fail(err)
		}
	}
	j.Committed = true
	if err := s.saveJournal(j); err != nil {
		return fmt.Errorf("commit restore journal; startup recovery required: %w", err)
	}
	return s.recover(j)
}

// applyLegacyArchive keeps the version 1 behaviour: extract and replace the
// database together with every managed media directory.
func (s *Service) applyLegacyArchive(ctx context.Context) (returnErr error) {
	pending := filepath.Join(s.directory(), pendingArchiveName)
	info, err := os.Lstat(pending)
	if errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("%w: staged restore archive is missing", ErrRejected)
	}
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() {
		return fmt.Errorf("%w: pending restore must be a regular archive", ErrRejected)
	}
	work, err := os.MkdirTemp(s.directory(), ".apply-")
	if err != nil {
		return err
	}
	defer func() { returnErr = errors.Join(returnErr, os.RemoveAll(work)) }()
	dataDir := filepath.Join(work, "data")
	if err := os.Mkdir(dataDir, 0o700); err != nil {
		return err
	}
	m, err := s.readArchive(ctx, pending, archiveRead{extractDir: dataDir})
	if err != nil {
		return fmt.Errorf("%w: pending restore rejected; live data unchanged: %w", ErrRejected, err)
	}
	missing, _, err := validateDatabase(ctx, filepath.Join(dataDir, "pandalibrary.db"), manifestLookup(m.Files))
	if err != nil {
		return fmt.Errorf("%w: %w: database: %v", ErrRejected, ErrInvalid, err)
	}
	if missing > 0 {
		return fmt.Errorf("%w: %w: archive media is missing", ErrRejected, ErrInvalid)
	}
	j := journal{}
	targets := []string{"pandalibrary.db", "pandalibrary.db-wal", "pandalibrary.db-shm", "pandalibrary.db-journal"}
	targets = append(targets, roots...)
	id := token()
	for _, name := range targets {
		target := filepath.Join(s.DataDir, name)
		if dir, ok := s.Dirs[name]; ok {
			target = dir
		}
		// Prepare siblings so every replacement uses same-filesystem rename,
		// including externally configured drop and bookheap directories.
		parent := filepath.Dir(target)
		if err := os.MkdirAll(parent, 0o700); err != nil {
			return err
		}
		if err := realDirectory(parent); err != nil {
			return err
		}
		info, err := os.Lstat(target)
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if err == nil && info.Mode()&os.ModeSymlink != 0 {
			return errors.New("restore refuses a symlink target")
		}
		j.Entries = append(j.Entries, replacement{
			Target: target,
			New:    filepath.Join(parent, ".panda-new-"+id+"-"+filepath.Base(target)),
			Old:    filepath.Join(parent, ".panda-old-"+id+"-"+filepath.Base(target)),
			HadOld: err == nil,
		})
	}
	// All preparations are recorded before any live path is moved. Failed
	// preparations are also recoverable and do not leave unknown sibling files.
	if err := s.saveJournal(j); err != nil {
		return err
	}
	fail := func(cause error) error { return errors.Join(cause, s.recover(j)) }
	for index, name := range targets {
		source := filepath.Join(dataDir, name)
		if _, err := os.Stat(source); errors.Is(err, os.ErrNotExist) {
			continue // WAL/SHM/journal must not survive the database replacement.
		} else if err != nil {
			return fail(err)
		}
		if err := copyTree(ctx, source, j.Entries[index].New); err != nil {
			return fail(fmt.Errorf("prepare restore %s: %w", name, err))
		}
	}
	for _, entry := range j.Entries {
		if err := ctx.Err(); err != nil {
			return fail(err)
		}
		if entry.HadOld {
			if err := os.Rename(entry.Target, entry.Old); err != nil {
				return fail(err)
			}
			if err := syncDirectory(filepath.Dir(entry.Target)); err != nil {
				return fail(err)
			}
		}
		if _, err := os.Lstat(entry.New); err == nil {
			if err := os.Rename(entry.New, entry.Target); err != nil {
				return fail(err)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return fail(err)
		}
		if err := syncDirectory(filepath.Dir(entry.Target)); err != nil {
			return fail(err)
		}
	}
	j.Committed = true
	if err := s.saveJournal(j); err != nil {
		// The rename may have succeeded even if directory fsync failed. Do not
		// roll back using an in-memory state that might disagree with disk.
		return fmt.Errorf("commit restore journal; startup recovery required: %w", err)
	}
	if err := s.recover(j); err != nil {
		return err
	}
	return removeIfExists(s.pendingMetaPath())
}

func (s *Service) saveJournal(j journal) error {
	data, err := json.Marshal(j)
	if err != nil {
		return err
	}
	name := filepath.Join(s.directory(), journalName)
	file, err := os.OpenFile(name+".new", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600) // #nosec G304 -- service-owned path: fixed name, own MkdirTemp stage, or an allowlisted archive entry; opened O_EXCL 0600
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
	return syncDirectory(s.directory())
}

func (s *Service) recover(j journal) error {
	if j.Committed {
		if err := os.Remove(filepath.Join(s.directory(), pendingArchiveName)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for i := len(j.Entries) - 1; i >= 0; i-- {
		entry := j.Entries[i]
		if !j.Committed {
			if _, err := os.Lstat(entry.Old); err == nil {
				if err := os.RemoveAll(entry.Target); err != nil {
					return err
				}
				if err := os.Rename(entry.Old, entry.Target); err != nil {
					return err
				}
			} else if !errors.Is(err, os.ErrNotExist) {
				return err
			} else if !entry.HadOld {
				if err := os.RemoveAll(entry.Target); err != nil {
					return err
				}
			}
		}
		if err := errors.Join(os.RemoveAll(entry.New), os.RemoveAll(entry.Old), syncDirectory(filepath.Dir(entry.Target))); err != nil {
			return err
		}
	}
	if err := os.Remove(filepath.Join(s.directory(), journalName)); err != nil {
		return err
	}
	return syncDirectory(s.directory())
}

func copyTree(ctx context.Context, source, destination string) error {
	// Open the parent so a single-file source (the database itself) and a
	// directory source (media roots) both stay inside one root-scoped handle.
	sourceRoot, err := os.OpenRoot(filepath.Dir(source))
	if err != nil {
		return err
	}
	defer sourceRoot.Close()
	sourceBase := filepath.Base(source)
	var directories []string
	err = filepath.WalkDir(source, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		rel, err := filepath.Rel(source, name)
		if err != nil {
			return err
		}
		target := destination
		if rel != "." {
			target = filepath.Join(destination, rel)
		}
		if entry.IsDir() {
			directories = append(directories, target)
			return os.Mkdir(target, 0o700)
		}
		if !entry.Type().IsRegular() {
			return ErrInvalid
		}
		ref := sourceBase
		if rel != "." {
			ref = filepath.ToSlash(filepath.Join(sourceBase, rel))
		}
		input, err := sourceRoot.Open(ref)
		if err != nil {
			return err
		}
		defer input.Close()
		info, err := input.Stat()
		if err != nil {
			return err
		}
		output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- service-owned path: fixed name, own MkdirTemp stage, or an allowlisted archive entry; opened O_EXCL 0600
		if err != nil {
			return err
		}
		_, copyErr := io.Copy(output, contextReader{ctx, input})
		if err := errors.Join(copyErr, output.Sync(), output.Close()); err != nil {
			return err
		}
		return os.Chtimes(target, info.ModTime(), info.ModTime())
	})
	if err != nil {
		return err
	}
	for i := len(directories) - 1; i >= 0; i-- {
		if err := syncDirectory(directories[i]); err != nil {
			return err
		}
	}
	return nil
}
