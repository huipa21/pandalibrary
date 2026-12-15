package backup

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

const tarBlock = int64(512)

// mediaMember is one file known to be present in a snapshot tree.
type mediaMember struct {
	path string
	size int64
}

// mediaEntry is one tar member with its exact byte position. The layout is
// fully determined by the member list and the set creation time, so the same
// bytes are produced for every request and byte ranges stay valid.
type mediaEntry struct {
	name      string
	size      int64
	headerLen int64
	start     int64
	end       int64
	isDir     bool
}

// mediaIndex is an immutable, shareable description of one snapshot tree.
type mediaIndex struct {
	root      string
	set       string
	created   time.Time
	entries   []mediaEntry
	total     int64
	partSize  int64
	partStart []int
}

func padded(size int64) int64 {
	if size <= 0 {
		return 0
	}
	return (size + tarBlock - 1) / tarBlock * tarBlock
}

// tarHeaderBytes renders exactly the header a tar.Writer would emit. It is
// used both to measure the layout and to stream the header bytes later.
func tarHeaderBytes(entry mediaEntry, created time.Time) ([]byte, error) {
	var buffer bytes.Buffer
	writer := tar.NewWriter(&buffer)
	header := &tar.Header{
		Name: entry.name, Mode: 0o600, Size: entry.size, ModTime: created,
		Typeflag: tar.TypeReg, Format: tar.FormatPAX,
	}
	if entry.isDir {
		header.Mode = 0o700
		header.Typeflag = tar.TypeDir
	}
	if err := writer.WriteHeader(header); err != nil {
		return nil, err
	}
	return buffer.Bytes(), nil
}

func newMediaIndex(root, set string, created time.Time, members []mediaMember, partSize int64) (*mediaIndex, error) {
	directories := map[string]bool{}
	names := make([]string, 0, len(members)+16)
	for _, member := range members {
		names = append(names, member.path)
		for parent := path.Dir(member.path); parent != "." && parent != "/"; parent = path.Dir(parent) {
			if directories[parent] {
				break
			}
			directories[parent] = true
		}
	}
	for name := range directories {
		names = append(names, name)
	}
	sizes := make(map[string]int64, len(members))
	for _, member := range members {
		sizes[member.path] = member.size
	}
	sort.Strings(names)

	index := &mediaIndex{root: root, set: set, created: created, partSize: partSize}
	var offset int64
	for _, name := range names {
		entry := mediaEntry{name: name, size: sizes[name], isDir: directories[name], start: offset}
		header, err := tarHeaderBytes(entry, created)
		if err != nil {
			return nil, err
		}
		entry.headerLen = int64(len(header))
		entry.end = entry.start + entry.headerLen + padded(entry.size)
		offset = entry.end
		index.entries = append(index.entries, entry)
	}
	index.total = offset + 2*tarBlock
	index.partStart = index.split(partSize)
	return index, nil
}

// split groups whole entries into volumes. An entry never straddles two parts;
// a single large file simply occupies its own oversized part.
func (m *mediaIndex) split(partSize int64) []int {
	if len(m.entries) == 0 {
		return []int{0}
	}
	if partSize <= 0 {
		partSize = defaultPartSize
	}
	starts := []int{0}
	var current int64
	for position, entry := range m.entries {
		length := entry.end - entry.start
		last := starts[len(starts)-1]
		if position > last && current+length > partSize {
			starts = append(starts, position)
			current = 0
		}
		current += length
	}
	return starts
}

func (m *mediaIndex) PartCount() int { return len(m.partStart) }

// Set returns the set id this index belongs to.
func (m *mediaIndex) Set() string { return m.set }

// Created is the fixed modification time used for every tar header.
func (m *mediaIndex) Created() time.Time { return m.created }

// Total is the size of the complete media tar.
func (m *mediaIndex) Total() int64 { return m.total }

// PartBounds returns the entry range covered by a 1-based part number.
func (m *mediaIndex) PartBounds(part int) (int, int, bool) {
	if part < 1 || part > len(m.partStart) {
		return 0, 0, false
	}
	begin := m.partStart[part-1]
	end := len(m.entries)
	if part < len(m.partStart) {
		end = m.partStart[part]
	}
	return begin, end, true
}

// ETag is a strong validator: sets are immutable and the layout is deterministic.
func (m *mediaIndex) ETag(part int) string {
	return fmt.Sprintf(`"%s-%d-%d-%d"`, m.set, len(m.entries), m.total, part)
}

// listMediaMembers walks a snapshot tree. summary.json is metadata, not content.
func listMediaMembers(root string) ([]mediaMember, error) {
	var members []mediaMember
	err := filepath.WalkDir(root, func(name string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if entry.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, name)
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(rel)
		if slash == mediaSummaryName {
			return nil
		}
		if !safePath(slash) {
			return fmt.Errorf("%w: unsupported snapshot path %s", ErrInvalid, slash)
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() {
			return fmt.Errorf("%w: unsupported snapshot file %s", ErrInvalid, slash)
		}
		members = append(members, mediaMember{path: slash, size: info.Size()})
		return nil
	})
	return members, err
}

// mediaReader streams one snapshot window (a whole set or one part) and
// supports random access so http.ServeContent can answer byte ranges.
type mediaReader struct {
	index  *mediaIndex
	begin  int64
	end    int64
	pos    int64
	loaded int
	file   *os.File
	header []byte
}

func (m *mediaIndex) reader(begin, end int) *mediaReader {
	reader := &mediaReader{index: m, loaded: -1}
	if begin < len(m.entries) && begin < end {
		reader.begin = m.entries[begin].start
		reader.end = m.entries[end-1].end
	} else {
		reader.begin = m.total - 2*tarBlock
		reader.end = reader.begin
	}
	reader.pos = reader.begin
	return reader
}

func (m *mediaIndex) Whole() *mediaReader { return m.reader(0, len(m.entries)) }

func (m *mediaIndex) Part(part int) (*mediaReader, bool) {
	begin, end, ok := m.PartBounds(part)
	if !ok {
		return nil, false
	}
	return m.reader(begin, end), true
}

// Size is the number of bytes this window serves, including its own trailer.
func (r *mediaReader) Size() int64 { return r.end - r.begin + 2*tarBlock }

func (r *mediaReader) Close() error {
	if r.file != nil {
		err := r.file.Close()
		r.file = nil
		return err
	}
	return nil
}

// find returns the entry containing the absolute offset, or -1.
func (r *mediaReader) find(offset int64) int {
	low, high := 0, len(r.index.entries)-1
	for low <= high {
		middle := (low + high) / 2
		entry := r.index.entries[middle]
		switch {
		case offset < entry.start:
			high = middle - 1
		case offset >= entry.end:
			low = middle + 1
		default:
			return middle
		}
	}
	return -1
}

func (r *mediaReader) open(position int) (*os.File, error) {
	if r.loaded == position && r.file != nil {
		return r.file, nil
	}
	if r.file != nil {
		if err := r.file.Close(); err != nil {
			return nil, err
		}
		r.file = nil
	}
	entry := r.index.entries[position]
	file, err := os.Open(filepath.Join(r.index.root, filepath.FromSlash(entry.name)))
	if err != nil {
		return nil, err
	}
	r.file = file
	r.loaded = position
	r.header = nil
	return file, nil
}

func (r *mediaReader) headerBytes(position int, entry mediaEntry) ([]byte, error) {
	if r.loaded != position || r.header == nil {
		header, err := tarHeaderBytes(entry, r.index.created)
		if err != nil {
			return nil, err
		}
		r.loaded = position
		r.header = header
	}
	return r.header, nil
}

func (r *mediaReader) Read(p []byte) (int, error) {
	trailer := r.end + 2*tarBlock
	if r.pos >= trailer {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	if r.pos >= r.end {
		limit := trailer - r.pos
		if int64(len(p)) > limit {
			p = p[:limit]
		}
		for index := range p {
			p[index] = 0
		}
		r.pos += int64(len(p))
		return len(p), nil
	}
	position := r.find(r.pos)
	if position < 0 {
		return 0, io.ErrUnexpectedEOF
	}
	entry := r.index.entries[position]
	offset := r.pos - entry.start
	if offset < entry.headerLen {
		header, err := r.headerBytes(position, entry)
		if err != nil {
			return 0, err
		}
		copied := copy(p, header[offset:entry.headerLen])
		r.pos += int64(copied)
		return copied, nil
	}
	data := offset - entry.headerLen
	if data < entry.size {
		file, err := r.open(position)
		if err != nil {
			return 0, err
		}
		want := int64(len(p))
		if remaining := entry.size - data; want > remaining {
			want = remaining
		}
		n, err := file.ReadAt(p[:want], data)
		if err != nil && !errors.Is(err, io.EOF) {
			return 0, err
		}
		r.pos += int64(n)
		return n, nil
	}
	limit := entry.end - r.pos
	if int64(len(p)) > limit {
		p = p[:limit]
	}
	for index := range p {
		p[index] = 0
	}
	r.pos += int64(len(p))
	return len(p), nil
}

func (r *mediaReader) Seek(offset int64, whence int) (int64, error) {
	var absolute int64
	switch whence {
	case io.SeekStart:
		absolute = r.begin + offset
	case io.SeekCurrent:
		absolute = r.pos + offset
	case io.SeekEnd:
		absolute = r.end + 2*tarBlock + offset
	default:
		return 0, errors.New("invalid whence")
	}
	if absolute < r.begin {
		absolute = r.begin
	}
	r.pos = absolute
	return r.pos - r.begin, nil
}

// MediaIndex returns the cached layout of a snapshot tree, building it on first use.
func (s *Service) MediaIndex(set string) (*mediaIndex, error) {
	if !validSet(set) {
		return nil, ErrInvalid
	}
	s.mediaMu.Lock()
	defer s.mediaMu.Unlock()
	if s.mediaCache != nil && s.mediaSet == set {
		return s.mediaCache, nil
	}
	root := s.setDirectory(set)
	summary, err := readMediaSummary(set, root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	members, err := listMediaMembers(root)
	if err != nil {
		return nil, err
	}
	index, err := newMediaIndex(root, set, summary.CreatedAt, members, summary.PartSize)
	if err != nil {
		return nil, err
	}
	if index.PartCount() != summary.Parts {
		return nil, fmt.Errorf("%w: snapshot part count mismatch", ErrInvalid)
	}
	s.mediaSet = set
	s.mediaCache = index
	return index, nil
}

func (s *Service) forgetMediaIndex(set string) {
	s.mediaMu.Lock()
	defer s.mediaMu.Unlock()
	if s.mediaSet == set {
		s.mediaSet = ""
		s.mediaCache = nil
	}
}

// MediaDownload is one resumable tar stream: the whole set or a single volume.
type MediaDownload struct {
	Name    string
	ETag    string
	Created time.Time
	reader  *mediaReader
}

func (d *MediaDownload) Read(p []byte) (int, error) { return d.reader.Read(p) }

// Size is the number of bytes this stream serves.
func (d *MediaDownload) Size() int64 { return d.reader.Size() }

func (d *MediaDownload) Seek(offset int64, whence int) (int64, error) {
	return d.reader.Seek(offset, whence)
}

func (d *MediaDownload) Close() error { return d.reader.Close() }

// OpenMedia returns a resumable view of a snapshot; part 0 means the whole set.
func (s *Service) OpenMedia(set string, part int) (*MediaDownload, error) {
	index, err := s.MediaIndex(set)
	if err != nil {
		return nil, err
	}
	parts := index.PartCount()
	name := "full-" + index.Created().Format("20060102-150405") + "-" + set
	var reader *mediaReader
	if part == 0 {
		reader = index.Whole()
	} else {
		next, ok := index.Part(part)
		if !ok {
			return nil, ErrNotFound
		}
		reader = next
	}
	return &MediaDownload{
		Name: mediaDownloadName(name, part, parts), ETag: index.ETag(part),
		Created: index.Created(), reader: reader,
	}, nil
}

// mediaDownloadName is the suggested file name for a whole set or one part.
func mediaDownloadName(name string, part, parts int) string {
	base := strings.TrimSuffix(name, EncryptedSuffix)
	base = strings.TrimSuffix(base, ".tar.gz")
	if parts <= 1 {
		return base + "-media.tar"
	}
	return fmt.Sprintf("%s-media-part%03d-of%03d.tar", base, part, parts)
}

// buildMediaIndex is used at creation time to record the part layout without
// walking the tree again.
func buildMediaIndex(root, set string, created time.Time, files []mediaFile, partSize int64) (*mediaIndex, error) {
	members := make([]mediaMember, 0, len(files))
	for _, file := range files {
		members = append(members, mediaMember{path: file.path, size: file.size})
	}
	return newMediaIndex(root, set, created, members, partSize)
}
