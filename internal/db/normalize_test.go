package db

import (
	"context"
	"testing"
)

func TestSearchNormalizerFoldsCaseAndDiacritics(t *testing.T) {
	databases, err := Open(context.Background(), t.TempDir()+"/test.sqlite")
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := databases.Close(); err != nil {
			t.Fatal(err)
		}
	}()
	var normalized, likeNormalized, plainLike string
	if err := databases.Reader.QueryRow(`SELECT pandalibrary_normalize('The Café Odyssey'),
		pandalibrary_normalize('The Café Odyssey') LIKE pandalibrary_normalize('%CAFÉ%') ESCAPE '\',
		'The Café Odyssey' LIKE '%CAFÉ%' ESCAPE '\'`).Scan(&normalized, &likeNormalized, &plainLike); err != nil {
		t.Fatal(err)
	}
	if normalized != "the cafe odyssey" {
		t.Fatalf("normalized = %q", normalized)
	}
	if likeNormalized != "1" || plainLike != "0" {
		t.Fatalf("normalized LIKE = %s, plain LIKE = %s", likeNormalized, plainLike)
	}
}
