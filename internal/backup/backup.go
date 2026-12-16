// Package backup creates full-data archives and stages offline restores.
package backup

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/config"
	"pandalibrary/internal/db/migrations"

	_ "modernc.org/sqlite"
)

const (
	MaxArchiveBytes = int64(16 << 30)
	maxDataBytes    = int64(64 << 30)
	maxFileBytes    = int64(16 << 30)
	maxEntries      = 100000
	maxManifest     = 32 << 20

	pendingArchiveName  = ".pending-restore.tar.gz"
	pendingDatabaseName = ".pending-restore.db"
	pendingMetaName     = ".pending-restore.json"

	failureName = ".restore-failure.json"
)

var (
	ErrInvalid  = errors.New("invalid or unsupported backup")
	ErrPending  = errors.New("a restore is already pending")
	ErrNotFound = errors.New("backup not found")
	ErrBusy     = errors.New("a backup operation is already running")

	// ErrRejected marks a staged restore whose content failed validation and may be quarantined.
	ErrRejected = errors.New("staged restore rejected")
)

// roots lists every managed directory; mediaRoots and databaseRoots decide
// which archive (or snapshot tree) holds each of them.
var roots = []string{"files", "covers", "assets", "tmp", "bookheap", "drop"}

type record struct {
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// manifest describes one archive. Version 2 archives declare their kind, set
// and roots; version 1 archives carry the legacy full-data layout.
type manifest struct {
	Version int               `json:"version"`
	Kind    string            `json:"kind,omitempty"`
	Set     string            `json:"set,omitempty"`
	Roots   []string          `json:"roots,omitempty"`
	Files   map[string]record `json:"files"`
}

// MediaInfo describes the hardlink snapshot that accompanies an archive.
type MediaInfo struct {
	Entries  int   `json:"entries"`
	Bytes    int64 `json:"bytes"`
	Linked   bool  `json:"linked"`
	Parts    int   `json:"parts"`
	PartSize int64 `json:"part_size"`
}

type Info struct {
	Name      string     `json:"name"`
	Set       string     `json:"set,omitempty"`
	SizeBytes int64      `json:"size_bytes"`
	CreatedAt time.Time  `json:"created_at"`
	Encrypted bool       `json:"encrypted"`
	Media     *MediaInfo `json:"media,omitempty"`
}

// Service shares Gate with HTTP requests and all background data writers.
// Only Create takes its exclusive side; callers must not hold its read side.
type Service struct {
	DataDir string
	Dirs    map[string]string
	Writer  *sql.DB
	Gate    *sync.RWMutex
	mu      sync.Mutex

	progressMu sync.Mutex
	progress   Progress

	mediaMu    sync.Mutex
	mediaSet   string
	mediaCache *mediaIndex
}

func New(cfg config.Config, writer *sql.DB, gate *sync.RWMutex) (*Service, error) {
	data, err := filepath.Abs(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	dirs := make(map[string]string)
	for _, name := range roots {
		dirs[name] = filepath.Join(data, name)
	}
	if cfg.BookheapDir != "" {
		dirs["bookheap"], err = filepath.Abs(cfg.BookheapDir)
		if err != nil {
			return nil, err
		}
	}
	if cfg.DropDir != "" {
		dirs["drop"], err = filepath.Abs(cfg.DropDir)
		if err != nil {
			return nil, err
		}
	}
	// Each managed root must be independent: replacing overlapping directories
	// could remove the database, backups, or another managed root.
	guarded := map[string]string{"data": data, "backups": filepath.Join(data, "backups")}
	for name, dir := range dirs {
		guarded[name] = dir
	}
	for name, dir := range dirs {
		for other, target := range guarded {
			if name == other {
				continue
			}
			if inside(target, dir) || other != "data" && inside(dir, target) {
				return nil, fmt.Errorf("backup requires independent managed directories: %s overlaps %s", name, other)
			}
		}
	}
	service := &Service{DataDir: data, Dirs: dirs, Writer: writer, Gate: gate}
	service.progress.State = StateIdle
	service.cleanStaleWork()
	return service, nil
}

// cleanStaleWork removes work directories abandoned by a crash. It runs once at
// startup, never from prepare(), so a running creation keeps its directory.
func (s *Service) cleanStaleWork() {
	dir := filepath.Join(s.DataDir, "backups")
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.IsDir() || !safePath(name) {
			continue
		}
		if strings.HasPrefix(name, ".create-") || strings.HasPrefix(name, ".stage-") || strings.HasPrefix(name, ".apply-") {
			_ = os.RemoveAll(filepath.Join(dir, name))
		}
	}
}

func inside(child, parent string) bool {
	rel, err := filepath.Rel(parent, child)
	return err == nil && (rel == "." || filepath.IsLocal(rel))
}

func (s *Service) directory() string { return filepath.Join(s.DataDir, "backups") }

func token() string {
	var value [16]byte
	if _, err := rand.Read(value[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(value[:])
}

func validName(name string) bool {
	if !strings.HasPrefix(name, "full-") ||
		(!strings.HasSuffix(name, ".tar.gz") && !encryptedName(name)) || len(name) > 104 {
		return false
	}
	for _, c := range name {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '.') {
			return false
		}
	}
	return true
}

func realDirectory(dir string) error {
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return err
	}
	info, err := os.Lstat(absolute)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("%s must be a real directory, not a link", dir)
	}
	resolved, err := filepath.EvalSymlinks(absolute)
	if err != nil {
		return err
	}
	if resolved != absolute && (runtime.GOOS != "windows" || !strings.EqualFold(resolved, absolute)) {
		return errors.New("managed directory has symlink ancestors")
	}
	return nil
}

func (s *Service) prepare() error {
	if err := os.MkdirAll(s.directory(), 0o700); err != nil {
		return err
	}
	if err := realDirectory(s.DataDir); err != nil {
		return err
	}
	return realDirectory(s.directory())
}

func (s *Service) List() ([]Info, error) {
	if err := s.prepare(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(s.directory())
	if err != nil {
		return nil, err
	}
	items := []Info{}
	for _, entry := range entries {
		if !validName(entry.Name()) || !entry.Type().IsRegular() {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		item := Info{
			Name: entry.Name(), Set: setFromName(entry.Name()), SizeBytes: info.Size(),
			CreatedAt: info.ModTime().UTC(), Encrypted: encryptedName(entry.Name()),
		}
		if item.Set != "" {
			if summary, err := readMediaSummary(item.Set, s.setDirectory(item.Set)); err == nil {
				item.Media = &MediaInfo{
					Entries: summary.Entries, Bytes: summary.Bytes, Linked: summary.Linked,
					Parts: summary.Parts, PartSize: summary.PartSize,
				}
			}
		}
		items = append(items, item)
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].CreatedAt.Equal(items[j].CreatedAt) {
			return items[i].Name > items[j].Name
		}
		return items[i].CreatedAt.After(items[j].CreatedAt)
	})
	return items, nil
}

func (s *Service) Open(name string) (*os.File, error) {
	if !validName(name) {
		return nil, ErrInvalid
	}
	if err := s.prepare(); err != nil {
		return nil, err
	}
	root, err := os.OpenRoot(s.directory())
	if err != nil {
		return nil, err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, ErrInvalid
	}
	return root.Open(name)
}

// Delete removes one archive together with its media snapshot, if any. It never
// touches the staged restore or a running creation.
func (s *Service) Delete(name string) error {
	if !validName(name) {
		return ErrInvalid
	}
	if s.Busy() {
		return ErrBusy
	}
	if err := s.prepare(); err != nil {
		return err
	}
	root, err := os.OpenRoot(s.directory())
	if err != nil {
		return err
	}
	defer root.Close()
	info, err := root.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	if !info.Mode().IsRegular() {
		return ErrInvalid
	}
	if err := root.Remove(name); err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return ErrNotFound
		}
		return err
	}
	set := setFromName(name)
	if set != "" {
		s.forgetMediaIndex(set)
		if err := os.RemoveAll(s.setDirectory(set)); err != nil {
			return err
		}
		if err := syncDirectory(s.setsDirectory()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return syncDirectory(s.directory())
}

func (s *Service) Pending() bool {
	_, err := os.Lstat(filepath.Join(s.directory(), pendingMetaName))
	return err == nil
}

func (s *Service) PendingStatus() (bool, error) {
	for _, name := range []string{pendingMetaName, pendingArchiveName} {
		_, err := os.Lstat(filepath.Join(s.directory(), name))
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, os.ErrNotExist) {
			return false, err
		}
	}
	return false, nil
}

// Create builds a set synchronously. Tests and the CLI use it; the HTTP API
// uses CreateAsync so the request can return immediately.
func (s *Service) Create(ctx context.Context, passphrase string) (Info, error) {
	if err := ValidatePassphrase(passphrase); err != nil {
		return Info{}, err
	}
	if err := s.begin("create"); err != nil {
		return Info{}, err
	}
	info, err := s.create(ctx, passphrase)
	s.finish(info, err)
	return info, err
}

// CreateAsync starts a creation in the background and returns immediately.
func (s *Service) CreateAsync(ctx context.Context, passphrase string) error {
	if err := ValidatePassphrase(passphrase); err != nil {
		return err
	}
	if err := s.begin("create"); err != nil {
		return err
	}
	detached := context.WithoutCancel(ctx)
	go func() {
		info, err := s.create(detached, passphrase)
		s.finish(info, err)
	}()
	return nil
}

func (s *Service) create(ctx context.Context, passphrase string) (_ Info, returnErr error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Gate != nil {
		if !s.lockGate(ctx) {
			return Info{}, ErrBusy
		}
		defer s.Gate.Unlock()
	}
	if s.Writer == nil {
		return Info{}, errors.New("backup database is not configured")
	}
	if err := s.prepare(); err != nil {
		return Info{}, err
	}
	started := time.Now().UTC()
	set := token()
	s.update(func(p *Progress) { p.Set = set })
	work, err := os.MkdirTemp(s.directory(), ".create-")
	if err != nil {
		return Info{}, err
	}
	defer func() { returnErr = errors.Join(returnErr, os.RemoveAll(work)) }()

	s.step(PhaseSnapshotting, "database", 4)
	snapshot := filepath.Join(work, "pandalibrary.db")
	if _, err := s.Writer.ExecContext(ctx, "VACUUM INTO ?", snapshot); err != nil {
		return Info{}, fmt.Errorf("snapshot database: %w", err)
	}

	files, err := s.scanMedia(ctx)
	if err != nil {
		return Info{}, err
	}
	var mediaBytes int64
	for _, file := range files {
		mediaBytes += file.size
	}
	tree := filepath.Join(work, "tree")
	if err := os.MkdirAll(tree, 0o700); err != nil {
		return Info{}, err
	}
	linked, err := s.linkMedia(ctx, tree, files, func(done int, bytes int64, current string) {
		s.step(PhaseLinking, "media", scale(bytes, mediaBytes, 8, 60))
		s.count(done, len(files), bytes, mediaBytes, current)
	})
	if err != nil {
		return Info{}, err
	}
	index, err := buildMediaIndex(tree, set, started, files, defaultPartSize)
	if err != nil {
		return Info{}, err
	}
	summary := mediaSummary{
		Version: 1, Kind: "media", Set: set, CreatedAt: started, Roots: mediaRoots,
		Linked: linked, Entries: len(files), Bytes: mediaBytes,
		Parts: index.PartCount(), PartSize: defaultPartSize,
	}
	if err := writeMediaSummary(tree, summary); err != nil {
		return Info{}, err
	}

	s.step(PhaseVerifying, "database", 70)
	missing, total, err := validateDatabase(ctx, snapshot, treeLookup(files))
	if err != nil {
		return Info{}, fmt.Errorf("verify database snapshot: %w", err)
	}
	if missing > 0 {
		return Info{}, fmt.Errorf("%w: %d of %d referenced media files are missing", ErrInvalid, missing, total)
	}

	s.step(PhasePackaging, "database", 78)
	archive, dbManifest, err := s.writeDatabaseArchive(ctx, work, snapshot, set, passphrase)
	if err != nil {
		return Info{}, err
	}
	s.step(PhaseVerifying, "database", 88)
	verified, _, err := s.verifyStream(ctx, archive, work, passphrase, func(read, total int64) {
		s.step(PhaseVerifying, "database", scale(read, total, 88, 96))
	})
	if err != nil {
		return Info{}, err
	}
	if verified.Version != dbManifest.Version || verified.Set != set || !reflect.DeepEqual(verified.Files, dbManifest.Files) {
		return Info{}, fmt.Errorf("%w: archive read-back mismatch", ErrInvalid)
	}

	s.step(PhasePublishing, "database", 97)
	if err := os.MkdirAll(s.setsDirectory(), 0o700); err != nil {
		return Info{}, err
	}
	targetSet := s.setDirectory(set)
	if err := os.Rename(tree, targetSet); err != nil {
		return Info{}, err
	}
	name := "full-" + started.Format("20060102-150405") + "-" + set + EncryptedSuffix
	destination := filepath.Join(s.directory(), name)
	if err := os.Rename(archive, destination); err != nil {
		return Info{}, errors.Join(err, os.RemoveAll(targetSet))
	}
	if err := errors.Join(syncDirectory(s.directory()), syncDirectory(s.setsDirectory())); err != nil {
		return Info{}, err
	}
	stat, err := os.Stat(destination)
	if err != nil {
		return Info{}, err
	}
	return Info{
		Name: name, Set: set, SizeBytes: stat.Size(), CreatedAt: stat.ModTime().UTC(), Encrypted: true,
		Media: &MediaInfo{
			Entries: summary.Entries, Bytes: summary.Bytes, Linked: summary.Linked,
			Parts: summary.Parts, PartSize: summary.PartSize,
		},
	}, nil
}

// gateDrainTimeout bounds how long a snapshot waits for in-flight mutations.
const gateDrainTimeout = 15 * time.Second

// lockGate takes the exclusive side of the snapshot gate, giving up instead of
// waiting forever behind a long upload.
func (s *Service) lockGate(ctx context.Context) bool {
	deadline := time.Now().Add(gateDrainTimeout)
	for {
		if s.Gate.TryLock() {
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// writeDatabaseArchive builds age(gzip(tar)) holding the snapshot database and
// the archive manifest. Media lives in the hardlink snapshot tree instead.
func (s *Service) writeDatabaseArchive(ctx context.Context, work, snapshot, set, passphrase string) (string, manifest, error) {
	stat, err := os.Stat(snapshot)
	if err != nil {
		return "", manifest{}, err
	}
	totalBytes := stat.Size()
	name := filepath.Join(work, "archive.age")
	file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- path is service-controlled: fixed name in a MkdirTemp dir or a safePath/allowedPath-validated archive entry, created O_EXCL 0600
	if err != nil {
		return "", manifest{}, err
	}
	encrypted, err := encryptArchive(file, passphrase)
	if err != nil {
		return "", manifest{}, errors.Join(err, file.Close())
	}
	gz, err := gzip.NewWriterLevel(encrypted, gzip.BestSpeed)
	if err != nil {
		return "", manifest{}, errors.Join(err, encrypted.Close(), file.Close())
	}
	tw := tar.NewWriter(gz)
	m := manifest{Version: 2, Kind: "database", Set: set, Roots: databaseRoots, Files: map[string]record{}}
	fail := func(cause error) (string, manifest, error) {
		closeErr := errors.Join(tw.Close(), gz.Close(), encrypted.Close(), file.Sync(), file.Close())
		return "", manifest{}, errors.Join(cause, closeErr)
	}
	workRoot, err := os.OpenRoot(work)
	if err != nil {
		return fail(err)
	}
	err = func() error {
		input, err := workRoot.Open("pandalibrary.db")
		if err != nil {
			return err
		}
		defer input.Close()
		if !safePath("pandalibrary.db") {
			return ErrInvalid
		}
		if err := tw.WriteHeader(&tar.Header{
			Name: "pandalibrary.db", Mode: 0o600, Size: stat.Size(), Typeflag: tar.TypeReg,
			ModTime: stat.ModTime(), Format: tar.FormatPAX,
		}); err != nil {
			return err
		}
		hash := sha256.New()
		n, err := io.CopyN(io.MultiWriter(tw, hash), contextReader{ctx, input}, stat.Size())
		if err != nil {
			return err
		}
		after, err := input.Stat()
		if err != nil || after.Size() != stat.Size() || !after.ModTime().Equal(stat.ModTime()) {
			return errors.Join(errors.New("file changed while creating backup"), err)
		}
		m.Files["pandalibrary.db"] = record{n, hex.EncodeToString(hash.Sum(nil))}
		s.step(PhasePackaging, "database", scale(n, totalBytes, 78, 86))
		s.count(1, 1, n, totalBytes, "pandalibrary.db")
		return nil
	}()
	err = errors.Join(err, workRoot.Close())
	if err == nil {
		var data []byte
		data, err = json.Marshal(m)
		if len(data) > maxManifest {
			err = ErrInvalid
		}
		if err == nil {
			err = tw.WriteHeader(&tar.Header{Name: "manifest.json", Mode: 0o600, Size: int64(len(data)), Typeflag: tar.TypeReg})
		}
		if err == nil {
			_, err = tw.Write(data)
		}
	}
	if err := errors.Join(err, tw.Close(), gz.Close(), encrypted.Close(), file.Sync(), file.Close()); err != nil {
		return "", manifest{}, err
	}
	archive := filepath.Join(work, "archive.age")
	stat, err = os.Stat(archive)
	if err != nil || stat.Size() > MaxArchiveBytes {
		return "", manifest{}, errors.Join(ErrInvalid, err)
	}
	return archive, m, nil
}

type contextReader struct {
	ctx context.Context
	r   io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.r.Read(p)
}

type countingReader struct {
	reader io.Reader
	read   int64
	total  int64
	report func(read, total int64)
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.reader.Read(p)
	c.read += int64(n)
	if c.report != nil {
		c.report(c.read, c.total)
	}
	return n, err
}

type archiveRead struct {
	dbPath     string
	extractDir string
	passphrase string
	report     func(read, total int64)
}

func (s *Service) verifyStream(ctx context.Context, archive, work, passphrase string, report func(read, total int64)) (manifest, string, error) {
	destination := filepath.Join(work, "verify-"+token())
	if err := os.Mkdir(destination, 0o700); err != nil {
		return manifest{}, "", err
	}
	dbPath := filepath.Join(destination, "pandalibrary.db")
	m, err := s.readArchive(ctx, archive, archiveRead{dbPath: dbPath, passphrase: passphrase, report: report})
	return m, dbPath, err
}

// readArchive verifies every entry against the manifest and writes the database
// (and, in legacy mode, every media entry) to disk.
func (s *Service) readArchive(ctx context.Context, archive string, options archiveRead) (_ manifest, returnErr error) {
	if options.dbPath == "" && options.extractDir == "" {
		return manifest{}, errors.New("archive read requires a destination")
	}
	if options.dbPath == "" {
		options.dbPath = filepath.Join(options.extractDir, "pandalibrary.db")
	}
	file, err := os.Open(archive) // #nosec G304 -- path is service-controlled: fixed name in a MkdirTemp dir or a safePath/allowedPath-validated archive entry, created O_EXCL 0600
	if err != nil {
		return manifest{}, err
	}
	defer func() { returnErr = errors.Join(returnErr, file.Close()) }()
	stat, err := file.Stat()
	if err != nil || stat.Size() > MaxArchiveBytes {
		return manifest{}, errors.Join(ErrInvalid, err)
	}
	counter := &countingReader{reader: file, total: stat.Size(), report: options.report}
	decrypted, _, err := decryptReader(counter, options.passphrase)
	if err != nil {
		return manifest{}, err
	}
	buffered := bufio.NewReader(decrypted)
	gz, err := gzip.NewReader(buffered)
	if err != nil {
		return manifest{}, fmt.Errorf("%w: gzip: %v", ErrInvalid, err)
	}
	defer gz.Close()
	gz.Multistream(false)
	limited := &io.LimitedReader{R: contextReader{ctx, gz}, N: maxDataBytes + (maxEntries * 4096) + 1}
	tr := tar.NewReader(limited)
	seen := map[string]bool{}
	seenDir := map[string]bool{}
	canonical := map[string]string{}
	actual := map[string]record{}
	var m manifest
	var total int64
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return manifest{}, fmt.Errorf("%w: tar: %v", ErrInvalid, err)
		}
		name := h.Name
		key := strings.ToLower(name)
		if !safePath(name) || !allowedPath(name) || seen[key] || len(seen) >= maxEntries ||
			h.Size < 0 || h.Size > maxFileBytes ||
			(h.Typeflag != tar.TypeReg && h.Typeflag != tar.TypeDir) {
			return manifest{}, fmt.Errorf("%w: unsupported archive entry", ErrInvalid)
		}
		for field := range h.PAXRecords {
			if field != "path" && field != "mtime" {
				return manifest{}, fmt.Errorf("%w: unsupported extended header", ErrInvalid)
			}
		}
		parts := strings.Split(name, "/")
		for index := range parts {
			component := strings.Join(parts[:index+1], "/")
			folded := strings.ToLower(component)
			if previous, ok := canonical[folded]; ok && previous != component {
				return manifest{}, fmt.Errorf("%w: case-colliding paths", ErrInvalid)
			}
			canonical[folded] = component
		}
		seen[key] = true
		total += h.Size
		if total > maxDataBytes {
			return manifest{}, fmt.Errorf("%w: expanded size limit", ErrInvalid)
		}
		if h.Typeflag == tar.TypeDir {
			if h.Size != 0 || name == "pandalibrary.db" || name == "manifest.json" {
				return manifest{}, ErrInvalid
			}
			seenDir[name] = true
			if options.extractDir != "" {
				if err := os.MkdirAll(filepath.Join(options.extractDir, filepath.FromSlash(name)), 0o700); err != nil {
					return manifest{}, fmt.Errorf("%w: directory collision", ErrInvalid)
				}
			}
			continue
		}
		if name == "manifest.json" {
			if h.Size > maxManifest {
				return manifest{}, ErrInvalid
			}
			data, err := io.ReadAll(tr)
			if err != nil || json.Unmarshal(data, &m) != nil {
				return manifest{}, fmt.Errorf("%w: manifest", ErrInvalid)
			}
			if m.Version != 1 && m.Version != 2 {
				return manifest{}, fmt.Errorf("%w: manifest version", ErrInvalid)
			}
			if m.Version == 2 && (m.Kind != "database" || !validSet(m.Set)) {
				return manifest{}, fmt.Errorf("%w: manifest identity", ErrInvalid)
			}
			continue
		}
		if path.Dir(name) == "." && name != "pandalibrary.db" {
			return manifest{}, ErrInvalid
		}
		hash := sha256.New()
		if name == "pandalibrary.db" {
			if err := os.MkdirAll(filepath.Dir(options.dbPath), 0o700); err != nil {
				return manifest{}, err
			}
			out, err := os.OpenFile(options.dbPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				return manifest{}, err
			}
			n, copyErr := io.Copy(io.MultiWriter(out, hash), tr) // #nosec G110 -- tar reader is bounded by LimitedReader, maxFileBytes, maxEntries and total maxDataBytes
			if err := errors.Join(copyErr, out.Sync(), out.Close()); err != nil {
				return manifest{}, err
			}
			actual[name] = record{n, hex.EncodeToString(hash.Sum(nil))}
			continue
		}
		if options.extractDir != "" {
			target := filepath.Join(options.extractDir, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
				return manifest{}, fmt.Errorf("%w: path collision", ErrInvalid)
			}
			out, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- path is service-controlled: fixed name in a MkdirTemp dir or a safePath/allowedPath-validated archive entry, created O_EXCL 0600
			if err != nil {
				return manifest{}, err
			}
			n, copyErr := io.Copy(io.MultiWriter(out, hash), tr) // #nosec G110 -- tar reader is bounded by LimitedReader, maxFileBytes, maxEntries and total maxDataBytes
			if err := errors.Join(copyErr, out.Sync(), out.Close()); err != nil {
				return manifest{}, err
			}
			if !h.ModTime.IsZero() {
				if err := os.Chtimes(target, h.ModTime, h.ModTime); err != nil {
					return manifest{}, err
				}
			}
			actual[name] = record{n, hex.EncodeToString(hash.Sum(nil))}
			continue
		}
		n, err := io.Copy(hash, tr) // #nosec G110 -- tar reader is bounded by LimitedReader, maxFileBytes, maxEntries and total maxDataBytes
		if err != nil {
			return manifest{}, err
		}
		actual[name] = record{n, hex.EncodeToString(hash.Sum(nil))}
	}
	// Consume the gzip footer too: tar EOF alone does not verify its checksum.
	padding, err := io.ReadAll(io.LimitReader(limited, (1<<20)+1))
	if err != nil || limited.N == 0 || len(padding) > 1<<20 {
		return manifest{}, fmt.Errorf("%w: gzip footer or trailing data", ErrInvalid)
	}
	for _, value := range padding {
		if value != 0 {
			return manifest{}, fmt.Errorf("%w: nonzero tar padding", ErrInvalid)
		}
	}
	if _, err := buffered.ReadByte(); !errors.Is(err, io.EOF) {
		return manifest{}, fmt.Errorf("%w: trailing compressed data", ErrInvalid)
	}
	if !seen["manifest.json"] || !seen["pandalibrary.db"] || !reflect.DeepEqual(actual, m.Files) {
		return manifest{}, fmt.Errorf("%w: missing files or checksum mismatch", ErrInvalid)
	}
	required := m.Roots
	if m.Version == 1 {
		required = roots
	}
	for _, root := range required {
		if !seenDir[root] {
			return manifest{}, fmt.Errorf("%w: missing %s directory", ErrInvalid, root)
		}
	}
	return m, nil
}

// validateDatabase runs SQLite checks and counts referenced media that the
// provided lookup cannot find.
func validateDatabase(ctx context.Context, filename string, media func(string, int64) bool) (missing, total int, returnErr error) {
	database, err := openSnapshot(filename)
	if err != nil {
		return 0, 0, err
	}
	defer func() { returnErr = errors.Join(returnErr, database.Close()) }()
	var integrity string
	if err := database.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		return 0, 0, errors.Join(errors.New("integrity check failed"), err)
	}
	rows, err := database.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return 0, 0, err
	}
	broken := rows.Next()
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return 0, 0, err
	}
	if broken {
		return 0, 0, errors.New("foreign key check failed")
	}
	// Archives deliberately require the same schema as this binary.
	runner, err := migrations.NewRunner(database, filename, migrations.Files(), migrations.DefaultOptions())
	if err != nil {
		return 0, 0, err
	}
	current, latest, err := runner.Status(ctx)
	if err != nil {
		return 0, 0, err
	}
	if current != latest {
		return 0, 0, fmt.Errorf("schema %d does not match binary schema %d", current, latest)
	}
	refs, err := referencedMedia(ctx, database)
	if err != nil {
		return 0, 0, err
	}
	total = len(refs)
	for _, ref := range refs {
		if !media(ref.path, ref.size) {
			missing++
		}
	}
	return missing, total, nil
}

// mediaRef is one media path referenced by the snapshot database.
type mediaRef struct {
	path string
	size int64
}

// referencedMedia lists every book, cover and annotation asset the database
// references, deduplicated by path.
func referencedMedia(ctx context.Context, database *sql.DB) ([]mediaRef, error) {
	seen := map[string]bool{}
	var refs []mediaRef
	for _, spec := range []struct {
		query  string
		key    func(string, string) (string, error)
		hasLen bool
	}{
		{"SELECT sha256, format, size_bytes FROM book_files", blobstore.BookPath, true},
		{"SELECT cover_sha256, '' FROM books WHERE cover_sha256 IS NOT NULL", func(hash, _ string) (string, error) {
			return blobstore.CoverPath(hash, false)
		}, false},
		{"SELECT sha256, media_type FROM annotation_assets", blobstore.AssetPath, false},
		{"SELECT cover_sha256, '' FROM bookheap_items WHERE cover_sha256 IS NOT NULL", func(hash, _ string) (string, error) {
			return blobstore.CoverPath(hash, false)
		}, false},
	} {
		rows, err := database.QueryContext(ctx, spec.query)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var hash, format string
			var size int64
			if spec.hasLen {
				if err := rows.Scan(&hash, &format, &size); err != nil {
					return nil, errors.Join(err, rows.Close())
				}
			} else if err := rows.Scan(&hash, &format); err != nil {
				return nil, errors.Join(err, rows.Close())
			}
			name, err := spec.key(hash, format)
			if err != nil {
				return nil, errors.Join(err, rows.Close())
			}
			name = filepath.ToSlash(name)
			if seen[name] {
				continue
			}
			seen[name] = true
			refs = append(refs, mediaRef{path: name, size: size})
		}
		if err := errors.Join(rows.Err(), rows.Close()); err != nil {
			return nil, err
		}
	}
	return refs, nil
}

// collectMediaFromFile opens a snapshot read-only and lists its media
// references. The caller must not modify the file concurrently.
func collectMediaFromFile(ctx context.Context, filename string) ([]mediaRef, error) {
	database, err := openSnapshot(filename)
	if err != nil {
		return nil, err
	}
	defer database.Close()
	return referencedMedia(ctx, database)
}

func openSnapshot(filename string) (*sql.DB, error) {
	uriPath := filepath.ToSlash(filename)
	if !strings.HasPrefix(uriPath, "/") {
		uriPath = "/" + uriPath
	}
	uri := (&url.URL{Scheme: "file", Path: uriPath}).String() + "?mode=ro&immutable=1"
	database, err := sql.Open("sqlite", uri)
	if err != nil {
		return nil, err
	}
	database.SetMaxOpenConns(1)
	return database, nil
}

// fillMedia relinks media that the live store lost from this set's snapshot
// tree. Hardlinks make it free on the same filesystem; blobs are immutable and
// content addressed, so this is idempotent.
func (s *Service) fillMedia(ctx context.Context, dbPath, set string) error {
	if !validSet(set) {
		return nil
	}
	tree := s.setDirectory(set)
	if info, err := os.Lstat(tree); err != nil || !info.IsDir() {
		return nil
	}
	refs, err := collectMediaFromFile(ctx, dbPath)
	if err != nil {
		return err
	}
	for _, ref := range refs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if s.liveLookup(ref.path, ref.size) {
			continue
		}
		root, rest, ok := strings.Cut(ref.path, "/")
		if !ok {
			continue
		}
		dir, known := s.Dirs[root]
		if !known {
			continue
		}
		source := filepath.Join(tree, filepath.FromSlash(ref.path))
		if _, err := os.Lstat(source); err != nil {
			continue
		}
		target := filepath.Join(dir, filepath.FromSlash(rest))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return err
		}
		if linkErr := os.Link(source, target); linkErr != nil {
			if copyErr := copyFile(source, target); copyErr != nil {
				return errors.Join(linkErr, copyErr)
			}
		}
	}
	return nil
}

// manifestLookup checks references against the file map of an archive.
func manifestLookup(files map[string]record) func(string, int64) bool {
	return func(name string, size int64) bool {
		entry, ok := files[name]
		return ok && (size <= 0 || entry.Size == size)
	}
}

func safePath(name string) bool {
	if len(name) > 1024 || !fs.ValidPath(name) || strings.ContainsAny(name, "\\:\x00") || strings.Count(name, "/") > 32 {
		return false
	}
	for _, part := range strings.Split(name, "/") {
		if !filepath.IsLocal(part) || strings.HasSuffix(part, ".") || strings.HasSuffix(part, " ") {
			return false
		}
		for _, c := range part {
			if c < 32 || strings.ContainsRune("<>\"|?*", c) {
				return false
			}
		}
		base := strings.ToUpper(strings.SplitN(part, ".", 2)[0])
		if base == "CON" || base == "PRN" || base == "AUX" || base == "NUL" ||
			len(base) == 4 && (strings.HasPrefix(base, "COM") || strings.HasPrefix(base, "LPT")) && base[3] >= '0' && base[3] <= '9' {
			return false
		}
	}
	return true
}

func allowedPath(name string) bool {
	if name == "pandalibrary.db" || name == "manifest.json" {
		return true
	}
	top, _, _ := strings.Cut(name, "/")
	for _, root := range roots {
		if top == root {
			return true
		}
	}
	return false
}
