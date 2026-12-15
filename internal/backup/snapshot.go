package backup

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	// mediaSummaryName is the small per-set metadata file read by List().
	mediaSummaryName = "summary.json"
	// defaultPartSize keeps one media volume under the default 1 GiB upload cap.
	defaultPartSize = int64(512 << 20)
	// maxMediaFiles bounds a snapshot tree without limiting the archive budget.
	maxMediaFiles = 1_000_000
)

// mediaRoots are the content-addressed and staging directories stored in a media snapshot.
var mediaRoots = []string{"files", "covers", "assets", "bookheap", "drop"}

// databaseRoots lists directories carried inside the encrypted database
// archive. It is intentionally empty: the archive holds only the database, and
// temporary import staging stays live because it is recovered from the database.
var databaseRoots []string

// mediaSummary is the per-set metadata written next to the hardlinked tree.
// The file list is intentionally absent: downloads rebuild it by walking.
type mediaSummary struct {
	Version   int       `json:"version"`
	Kind      string    `json:"kind"`
	Set       string    `json:"set"`
	CreatedAt time.Time `json:"created_at"`
	Roots     []string  `json:"roots"`
	Linked    bool      `json:"linked"`
	Entries   int       `json:"entries"`
	Bytes     int64     `json:"bytes"`
	Parts     int       `json:"parts"`
	PartSize  int64     `json:"part_size"`
}

type mediaFile struct {
	path   string // slash-separated path inside the snapshot: files/ab/<sha>.pdf
	source string // absolute source path on the live tree
	size   int64
	mod    time.Time
}

func validSet(set string) bool {
	if len(set) != 32 || strings.ToLower(set) != set {
		return false
	}
	_, err := hex.DecodeString(set)
	return err == nil
}

func (s *Service) setsDirectory() string { return filepath.Join(s.directory(), "sets") }

func (s *Service) setDirectory(set string) string { return filepath.Join(s.setsDirectory(), set) }

// setFromName extracts the set id from a backup archive name.
func setFromName(name string) string {
	base := strings.TrimPrefix(name, "full-")
	base = strings.TrimSuffix(base, EncryptedSuffix)
	base = strings.TrimSuffix(base, ".tar.gz")
	if index := strings.LastIndex(base, "-"); index >= 0 {
		if set := base[index+1:]; validSet(set) {
			return set
		}
	}
	return ""
}

// scanMedia walks every media root and returns the files a snapshot must contain.
func (s *Service) scanMedia(ctx context.Context) ([]mediaFile, error) {
	var files []mediaFile
	for _, name := range mediaRoots {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		err := error(nil)
		dir := s.Dirs[name]
		if err = realDirectory(dir); err != nil {
			return nil, err
		}
		err = filepath.WalkDir(dir, func(source string, entry fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if err := ctx.Err(); err != nil {
				return err
			}
			if entry.IsDir() {
				return nil
			}
			info, err := entry.Info()
			if err != nil {
				return err
			}
			if !info.Mode().IsRegular() {
				return fmt.Errorf("%w: unsupported file %s", ErrInvalid, source)
			}
			rel, err := filepath.Rel(dir, source)
			if err != nil {
				return err
			}
			archivePath := name + "/" + filepath.ToSlash(rel)
			if !safePath(archivePath) {
				return fmt.Errorf("%w: unsupported path %s", ErrInvalid, archivePath)
			}
			if len(files) >= maxMediaFiles || info.Size() > maxFileBytes {
				return fmt.Errorf("%w: media size limit", ErrInvalid)
			}
			files = append(files, mediaFile{
				path: archivePath, source: source, size: info.Size(), mod: info.ModTime(),
			})
			return nil
		})
		if err != nil {
			return nil, err
		}
	}
	return files, nil
}

// linkMedia builds a snapshot tree out of hardlinks to the live files, copying
// only when the filesystem refuses a link (for example an external mount).
func (s *Service) linkMedia(ctx context.Context, tree string, files []mediaFile, onFile func(done int, bytes int64, current string)) (linked bool, err error) {
	linked = true
	var written int64
	for index, file := range files {
		if err := ctx.Err(); err != nil {
			return false, err
		}
		target := filepath.Join(tree, filepath.FromSlash(file.path))
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return false, err
		}
		if linkErr := os.Link(file.source, target); linkErr != nil {
			if copyErr := copyFile(file.source, target); copyErr != nil {
				return false, errors.Join(linkErr, copyErr)
			}
			linked = false
		}
		written += file.size
		if onFile != nil {
			onFile(index+1, written, file.path)
		}
	}
	return linked, nil
}

func copyFile(source, target string) (returnErr error) {
	input, err := os.Open(source) // #nosec G304 -- source is an existing file found by WalkDir in a configured media directory
	if err != nil {
		return err
	}
	defer func() { returnErr = errors.Join(returnErr, input.Close()) }()
	info, err := input.Stat()
	if err != nil {
		return err
	}
	output, err := os.OpenFile(target, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- target is built from a validated file.path inside a service-created snapshot tree (O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	if err := errors.Join(copyErr, output.Sync(), output.Close()); err != nil {
		return err
	}
	return os.Chtimes(target, info.ModTime(), info.ModTime())
}

func writeMediaSummary(tree string, summary mediaSummary) (returnErr error) {
	data, err := json.Marshal(summary)
	if err != nil {
		return err
	}
	name := filepath.Join(tree, mediaSummaryName)
	file, err := os.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600) // #nosec G304 -- service-created snapshot tree plus the fixed mediaSummaryName
	if err != nil {
		return err
	}
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		return err
	}
	return nil
}

func readMediaSummary(set string, dir string) (*mediaSummary, error) {
	data, err := os.ReadFile(filepath.Join(dir, mediaSummaryName)) // #nosec G304 -- configured set directory plus fixed mediaSummaryName; Version/Kind/Set revalidated after read
	if err != nil {
		return nil, err
	}
	var summary mediaSummary
	if err := json.Unmarshal(data, &summary); err != nil {
		return nil, err
	}
	if summary.Version != 1 || summary.Kind != "media" || summary.Set != set {
		return nil, ErrInvalid
	}
	return &summary, nil
}

// treeLookup reports whether path exists in the freshly built snapshot tree
// with the expected size.
func treeLookup(files []mediaFile) func(string, int64) bool {
	index := make(map[string]int64, len(files))
	for _, file := range files {
		index[file.path] = file.size
	}
	return func(path string, size int64) bool {
		actual, ok := index[path]
		return ok && (size <= 0 || actual == size)
	}
}

// liveLookup reports whether path currently exists on the live tree. It is used
// when a database archive is staged before its media volumes are uploaded.
func (s *Service) liveLookup(path string, size int64) bool {
	if !safePath(path) {
		return false
	}
	root, rest, ok := strings.Cut(path, "/")
	if !ok {
		return false
	}
	dir, known := s.Dirs[root]
	if !known {
		return false
	}
	info, err := os.Lstat(filepath.Join(dir, filepath.FromSlash(rest)))
	if err != nil || !info.Mode().IsRegular() {
		return false
	}
	return size <= 0 || info.Size() == size
}
