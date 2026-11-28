package dictionary

import (
	"encoding/json"
	"strings"
	"testing"
	"time"
)

func TestSourceTimestampAcceptsDocumentedRFC3339(t *testing.T) {
	var info SourceInfo
	if err := json.Unmarshal([]byte(`{"importedAt":"2026-01-01T00:00:00Z"}`), &info); err != nil {
		t.Fatal(err)
	}
	if want := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC); !info.ImportedAt.Equal(want) {
		t.Fatalf("importedAt = %v, want %v", info.ImportedAt, want)
	}
	body, err := json.Marshal(info)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(body), `"importedAt":"2026-01-01T00:00:00Z"`) {
		t.Fatalf("marshaled status = %s", body)
	}
}

func TestSourceTimestampAcceptsLegacyMilliseconds(t *testing.T) {
	var info SourceInfo
	if err := json.Unmarshal([]byte(`{"importedAt":1700}`), &info); err != nil {
		t.Fatal(err)
	}
	if !info.ImportedAt.Equal(time.UnixMilli(1700)) {
		t.Fatalf("importedAt = %v", info.ImportedAt)
	}
}

func TestSourceTimestampRejectsMalformedValues(t *testing.T) {
	for _, body := range []string{`{"importedAt":"yesterday"}`, `{"importedAt":{}}`, `{"importedAt":true}`} {
		var info SourceInfo
		if err := json.Unmarshal([]byte(body), &info); err == nil {
			t.Fatalf("%s was accepted", body)
		}
	}
	var info SourceInfo
	if err := json.Unmarshal([]byte(`{"importedAt":null}`), &info); err != nil || !info.ImportedAt.IsZero() {
		t.Fatalf("null importedAt = %v, %v", info.ImportedAt, err)
	}
}
