package testutil

import (
	"embed"
	"io/fs"
)

// EPUBFixtures holds the small EPUB packages shared by extractor and bookheap
// tests. Embedding them keeps tests independent of the process working
// directory and avoids parent-directory file access in test code.
//
//go:embed testdata
var EPUBFixtures embed.FS

// EPUBFixture reads one bundled EPUB fixture by slash-separated path, for
// example "testdata/epub2/container.xml". embed.FS rejects traversal and
// absolute paths, so the lookup cannot escape the fixture tree.
func EPUBFixture(name string) ([]byte, error) {
	return fs.ReadFile(EPUBFixtures, name)
}
