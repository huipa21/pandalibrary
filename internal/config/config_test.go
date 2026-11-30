package config

import (
	"io"
	"log/slog"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func clearEnvironment(t *testing.T) {
	t.Helper()
	for _, key := range []string{
		"PANDA_DATA_DIR", "PANDA_LISTEN", "PANDA_DROP_DIR", "PANDA_BASE_URL",
		"PANDA_TRUSTED_ORIGINS", "PANDA_TRUSTED_PROXIES", "PANDA_MAX_UPLOAD_MB",
		"PANDA_LOG_LEVEL", "PANDA_DROP_POLL", "PANDA_BOOKHEAP_DIR",
		"PANDA_DEV_FRONTEND_PORT", "PANDA_METADATA_ONLY_IMPORT",
	} {
		t.Setenv(key, "")
	}
}

func TestParseDefaultsAndOverrides(t *testing.T) {
	clearEnvironment(t)
	cfg, err := Parse(nil, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir != "/data" || cfg.Listen != ":8080" ||
		cfg.DropDir != filepath.Join("/data", "drop") ||
		cfg.MaxUploadBytes != 1024*bytesPerMiB || cfg.MetadataOnlyImport ||
		cfg.LogLevel != slog.LevelInfo || cfg.BaseURL != nil || len(cfg.TrustedOrigins) != 0 || len(cfg.TrustedProxies) != 0 ||
		cfg.DevFrontendPort != "" {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	t.Setenv("PANDA_DATA_DIR", "environment-data")
	t.Setenv("PANDA_LISTEN", ":9000")
	t.Setenv("PANDA_TRUSTED_PROXIES", "10.1.2.3/8, 2001:db8::1/32")
	t.Setenv("PANDA_TRUSTED_ORIGINS", "http://127.0.0.1:5173,https://dev.example")
	t.Setenv("PANDA_DEV_FRONTEND_PORT", "5173")
	cfg, err = Parse([]string{
		"--data-dir", "flag-data", "--listen", "127.0.0.1:1234",
		"--base-url", "https://books.example/path", "--max-upload-mb", "2",
		"--metadata-only-import", "true", "--log-level", "debug",
	}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.DataDir != "flag-data" || cfg.DropDir != filepath.Join("flag-data", "drop") ||
		cfg.Listen != "127.0.0.1:1234" || cfg.BaseURL.String() != "https://books.example/path" ||
		cfg.MaxUploadBytes != 2*bytesPerMiB || !cfg.MetadataOnlyImport || cfg.LogLevel != slog.LevelDebug {
		t.Fatalf("unexpected overrides: %+v", cfg)
	}
	if len(cfg.TrustedProxies) != 2 || cfg.TrustedProxies[0].String() != "10.0.0.0/8" ||
		cfg.TrustedProxies[1].String() != "2001:db8::/32" {
		t.Fatalf("unexpected proxy CIDRs: %v", cfg.TrustedProxies)
	}
	if len(cfg.TrustedOrigins) != 2 || cfg.TrustedOrigins[0].String() != "http://127.0.0.1:5173" ||
		cfg.TrustedOrigins[1].String() != "https://dev.example" || cfg.DevFrontendPort != "5173" {
		t.Fatalf("unexpected trusted origins or dev port: %+v", cfg)
	}
}

func TestParseRejectsInvalidSettings(t *testing.T) {
	clearEnvironment(t)
	tests := []struct {
		args []string
		want string
	}{
		{[]string{"--data-dir", ""}, "data directory"},
		{[]string{"--listen", "localhost"}, "listen address"},
		{[]string{"--listen", ":+80"}, "listen port"},
		{[]string{"--listen", ":65536"}, "listen port"},
		{[]string{"--base-url", "ftp://example.com"}, "base URL"},
		{[]string{"--base-url", "https://user:pass@example.com"}, "base URL"},
		{[]string{"--trusted-proxies", "10.0.0.1"}, "proxy CIDR"},
		{[]string{"--trusted-proxies", "10.0.0.0/8,"}, "proxy CIDR"},
		{[]string{"--max-upload-mb", "0"}, "upload size"},
		{[]string{"--max-upload-mb", "8796093022208"}, "upload size"},
		{[]string{"--log-level", "quiet"}, "log level"},
		{[]string{"--metadata-only-import", "maybe"}, "metadata-only import"},
		{[]string{"--trusted-origins", "https://example.com/path"}, "trusted origin"},
		{[]string{"--trusted-origins", "ftp://example.com"}, "trusted origin"},
		{[]string{"--dev-frontend-port", "0"}, "frontend port"},
		{[]string{"--dev-frontend-port", "70000"}, "frontend port"},
		{[]string{"extra"}, "unexpected serve arguments"},
	}
	for _, test := range tests {
		_, err := Parse(test.args, io.Discard)
		if err == nil || !strings.Contains(err.Error(), test.want) {
			t.Errorf("Parse(%q) error = %v, want %q", test.args, err, test.want)
		}
	}
	_, err := Parse([]string{"--base-url", "https://user:secret@example.com"}, io.Discard)
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("base URL validation exposed credentials: %v", err)
	}
}

func TestMetadataOnlyImportEnvironment(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("PANDA_METADATA_ONLY_IMPORT", "true")
	cfg, err := Parse(nil, io.Discard)
	if err != nil || !cfg.MetadataOnlyImport {
		t.Fatalf("metadata-only environment = %v, %v", cfg.MetadataOnlyImport, err)
	}
}

func TestParseHealthcheckListen(t *testing.T) {
	clearEnvironment(t)
	t.Setenv("PANDA_LISTEN", ":9000")
	listen, err := ParseHealthcheckListen([]string{"--listen", "[::1]:8080"}, io.Discard)
	if err != nil || listen != "[::1]:8080" {
		t.Fatalf("ParseHealthcheckListen() = %q, %v", listen, err)
	}
	if _, err := ParseHealthcheckListen([]string{"extra"}, io.Discard); err == nil {
		t.Fatal("unexpected argument accepted")
	}
}

func TestBookheapDirDefaultsAndOverrides(t *testing.T) {
	clearEnvironment(t)
	data := t.TempDir()
	cfg, err := Parse([]string{"--data-dir", data}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(data, "bookheap"); cfg.BookheapDir != want || !filepath.IsAbs(cfg.BookheapDir) {
		t.Fatalf("default bookheap dir = %q, want %q", cfg.BookheapDir, want)
	}
	environment := filepath.Join(t.TempDir(), "heap-env")
	t.Setenv("PANDA_BOOKHEAP_DIR", environment)
	if cfg, err = Parse([]string{"--data-dir", data}, io.Discard); err != nil || cfg.BookheapDir != environment {
		t.Fatalf("environment bookheap dir = %q, %v", cfg.BookheapDir, err)
	}
	flagDir := filepath.Join(t.TempDir(), "heap-flag")
	if cfg, err = Parse([]string{"--data-dir", data, "--bookheap-dir", flagDir}, io.Discard); err != nil || cfg.BookheapDir != flagDir {
		t.Fatalf("flag bookheap dir = %q, %v", cfg.BookheapDir, err)
	}
	t.Setenv("PANDA_BOOKHEAP_DIR", "")
	if cfg, err = Parse([]string{"--data-dir", data, "--bookheap-dir", "relative-heap"}, io.Discard); err != nil || !filepath.IsAbs(cfg.BookheapDir) {
		t.Fatalf("relative bookheap dir = %q, %v", cfg.BookheapDir, err)
	}
}

func TestValidateBookheapDirRejectsOverlaps(t *testing.T) {
	clearEnvironment(t)
	root := t.TempDir()
	data := filepath.Join(root, "data")
	drop := filepath.Join(root, "drop")
	valid := []string{
		filepath.Join(data, "bookheap"),
		filepath.Join(root, "heap"),
		filepath.Join(data, "heap", "nested"),
	}
	for _, heap := range valid {
		if err := ValidateBookheapDir(data, drop, heap); err != nil {
			t.Errorf("ValidateBookheapDir(%q) = %v, want nil", heap, err)
		}
	}
	invalid := map[string]string{
		data:                                     "data directory",
		root:                                     "data directory",
		drop:                                     "drop directory",
		filepath.Join(drop, "heap"):              "drop directory",
		filepath.Join(data, "files"):             "files",
		filepath.Join(data, "covers", "ab"):      "covers",
		filepath.Join(data, "assets", "ab"):      "assets",
		filepath.Join(data, "tmp"):               "tmp",
		filepath.Join(data, "backups", "x", "y"): "backups",
	}
	for heap, want := range invalid {
		err := ValidateBookheapDir(data, drop, heap)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("ValidateBookheapDir(%q) = %v, want error mentioning %q", heap, err, want)
		}
	}
	// A heap that contains the drop directory is rejected too.
	if err := ValidateBookheapDir(data, filepath.Join(root, "heap", "drop"), filepath.Join(root, "heap")); err == nil {
		t.Error("heap containing the drop directory was accepted")
	}
	if _, err := Parse([]string{"--data-dir", data, "--bookheap-dir", filepath.Join(data, "covers")}, io.Discard); err == nil ||
		!strings.Contains(err.Error(), "bookheap") {
		t.Fatalf("Parse accepted an overlapping bookheap directory: %v", err)
	}
}

func TestDropPollDefaultsValidationAndOverrides(t *testing.T) {
	clearEnvironment(t)
	cfg, err := Parse(nil, io.Discard)
	if err != nil || cfg.DropPoll != 0 {
		t.Fatalf("default poll %v %v", cfg.DropPoll, err)
	}
	t.Setenv("PANDA_DROP_POLL", "5s")
	cfg, err = Parse(nil, io.Discard)
	if err != nil || cfg.DropPoll != 5*time.Second {
		t.Fatalf("environment poll %v %v", cfg.DropPoll, err)
	}
	cfg, err = Parse([]string{"--drop-poll", "1m"}, io.Discard)
	if err != nil || cfg.DropPoll != time.Minute {
		t.Fatalf("flag poll %v %v", cfg.DropPoll, err)
	}
	for _, value := range []string{"-1s", "100ms", "bad", "5", "999999999999h"} {
		if _, err := Parse([]string{"--drop-poll", value}, io.Discard); err == nil {
			t.Errorf("accepted polling interval %q", value)
		}
	}
}
