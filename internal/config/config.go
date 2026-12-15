package config

import (
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const bytesPerMiB = 1024 * 1024

// CloudTarget describes one write-through backup destination reached through a
// WebDAV bridge. Credentials are kept out of the URL so they never appear in
// logs or error messages.
type CloudTarget struct {
	Name     string
	BaseURL  *url.URL
	User     string
	Password string
	MaxBytes int64
}

// Config contains the settings used by the server.
type Config struct {
	DataDir            string
	Listen             string
	DropDir            string
	BookheapDir        string
	DropPoll           time.Duration
	BaseURL            *url.URL
	TrustedOrigins     []*url.URL
	TrustedProxies     []netip.Prefix
	MaxUploadBytes     int64
	MetadataOnlyImport bool
	LogLevel           slog.Level
	DevFrontendPort    string

	CloudEnabled     bool
	CloudTargets     []CloudTarget
	CloudConcurrency int
	CloudDBSnapshots int

	TierEnabled    bool
	TierHotWindow  time.Duration
	TierEvictAfter time.Duration
	TierCacheBytes int64
	TierFetchBlock time.Duration
}

// Parse loads environment defaults and applies serve flags.
func Parse(args []string, output io.Writer) (Config, error) {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	flags.SetOutput(output)
	dataDir := flags.String("data-dir", envOr("PANDA_DATA_DIR", "/data"), "runtime data directory")
	listen := flags.String("listen", envOr("PANDA_LISTEN", ":8080"), "HTTP listen address")
	dropDir := flags.String("drop-dir", os.Getenv("PANDA_DROP_DIR"), "import drop directory")
	bookheapDir := flags.String("bookheap-dir", os.Getenv("PANDA_BOOKHEAP_DIR"), "bookheap staging directory (default <data-dir>/bookheap)")
	dropPoll := flags.String("drop-poll", envOr("PANDA_DROP_POLL", "0"), "drop polling fallback interval (0 disables; otherwise at least 1s)")
	baseURL := flags.String("base-url", os.Getenv("PANDA_BASE_URL"), "public base URL")
	trustedOrigins := flags.String("trusted-origins", os.Getenv("PANDA_TRUSTED_ORIGINS"), "comma-separated extra trusted browser origins")
	proxies := flags.String("trusted-proxies", os.Getenv("PANDA_TRUSTED_PROXIES"), "comma-separated trusted proxy CIDRs")
	devFrontendPort := flags.String("dev-frontend-port", os.Getenv("PANDA_DEV_FRONTEND_PORT"), "development-only frontend port for browser redirects (empty disables)")
	maxUpload := flags.String("max-upload-mb", envOr("PANDA_MAX_UPLOAD_MB", "1024"), "maximum request body in MiB")
	metadataOnly := flags.String("metadata-only-import", envOr("PANDA_METADATA_ONLY_IMPORT", "false"), "import book metadata and covers without storing book bytes")
	cloudEnabled := flags.String("cloud-enabled", envOr("PANDA_CLOUD_ENABLED", "false"), "back up blobs and database snapshots to the configured cloud targets")
	cloudConcurrency := flags.String("cloud-concurrency", envOr("PANDA_CLOUD_CONCURRENCY", "1"), "concurrent cloud uploads (1-8)")
	cloudSnapshots := flags.String("cloud-db-snapshots", envOr("PANDA_CLOUD_DB_SNAPSHOTS", "5"), "database snapshots kept in cloud storage (1-50)")
	tierEnabled := flags.String("tier-enabled", envOr("PANDA_TIER_ENABLED", "false"), "evict cold book blobs once every enabled target holds a verified copy")
	tierHotDays := flags.String("tier-hot-days", envOr("PANDA_TIER_HOT_DAYS", "7"), "days after the last read a book stays hot")
	tierEvictDays := flags.String("tier-evict-days", envOr("PANDA_TIER_EVICT_DAYS", "30"), "days after the last read a local book blob may be evicted")
	tierCacheBytes := flags.String("tier-cache-bytes", envOr("PANDA_TIER_CACHE_BYTES", "0"), "local book byte budget enforced by evicting warm blobs (0 disables)")
	tierFetchBlock := flags.String("tier-fetch-block", envOr("PANDA_TIER_FETCH_BLOCK", "5m"), "longest a read waits for a cold blob before retrying (10s-1h)")
	logLevel := flags.String("log-level", envOr("PANDA_LOG_LEVEL", "info"), "log level: debug, info, warn, or error")
	if err := flags.Parse(args); err != nil {
		return Config{}, err
	}
	if flags.NArg() != 0 {
		return Config{}, fmt.Errorf("unexpected serve arguments: %s", strings.Join(flags.Args(), " "))
	}
	if *dataDir == "" {
		return Config{}, errors.New("data directory must not be empty")
	}
	if err := ValidateListen(*listen); err != nil {
		return Config{}, err
	}
	if *dropDir == "" {
		*dropDir = filepath.Join(*dataDir, "drop")
	}
	if *bookheapDir == "" {
		*bookheapDir = filepath.Join(*dataDir, "bookheap")
	}
	heapDir, err := filepath.Abs(*bookheapDir)
	if err != nil {
		return Config{}, fmt.Errorf("resolve bookheap directory: %w", err)
	}
	if err := ValidateBookheapDir(*dataDir, *dropDir, heapDir); err != nil {
		return Config{}, err
	}
	pollInterval, err := time.ParseDuration(*dropPoll)
	if err != nil || pollInterval < 0 || pollInterval > 0 && pollInterval < time.Second {
		return Config{}, errors.New("invalid drop polling interval: expected 0 or a duration of at least 1s")
	}
	publicURL, err := parseBaseURL(*baseURL)
	if err != nil {
		return Config{}, err
	}
	origins, err := parseTrustedOrigins(*trustedOrigins)
	if err != nil {
		return Config{}, err
	}
	if *devFrontendPort != "" {
		port, err := strconv.ParseUint(*devFrontendPort, 10, 16)
		if err != nil || port == 0 {
			return Config{}, fmt.Errorf("invalid development frontend port %q: expected 1-65535", *devFrontendPort)
		}
	}
	trustedProxies, err := parseProxies(*proxies)
	if err != nil {
		return Config{}, err
	}
	uploadMiB, err := strconv.ParseInt(*maxUpload, 10, 64)
	if err != nil || uploadMiB <= 0 || uploadMiB > math.MaxInt64/bytesPerMiB {
		return Config{}, fmt.Errorf("invalid maximum upload size %q: expected a positive MiB value without overflow", *maxUpload)
	}
	metadataOnlyImport, err := strconv.ParseBool(*metadataOnly)
	if err != nil {
		return Config{}, fmt.Errorf("invalid metadata-only import value %q: expected true or false", *metadataOnly)
	}
	level, err := parseLogLevel(*logLevel)
	if err != nil {
		return Config{}, err
	}
	cloudOn, err := strconv.ParseBool(*cloudEnabled)
	if err != nil {
		return Config{}, fmt.Errorf("invalid cloud backup value %q: expected true or false", *cloudEnabled)
	}
	targets, err := parseCloudTargets()
	if err != nil {
		return Config{}, err
	}
	uploads, err := strconv.Atoi(*cloudConcurrency)
	if err != nil || uploads < 1 || uploads > 8 {
		return Config{}, fmt.Errorf("invalid cloud concurrency %q: expected 1-8", *cloudConcurrency)
	}
	snapshots, err := strconv.Atoi(*cloudSnapshots)
	if err != nil || snapshots < 1 || snapshots > 50 {
		return Config{}, fmt.Errorf("invalid cloud database snapshot count %q: expected 1-50", *cloudSnapshots)
	}
	tierOn, err := strconv.ParseBool(*tierEnabled)
	if err != nil {
		return Config{}, fmt.Errorf("invalid tiered storage value %q: expected true or false", *tierEnabled)
	}
	hotDays, err := strconv.Atoi(*tierHotDays)
	if err != nil || hotDays < 0 || hotDays > 3650 {
		return Config{}, fmt.Errorf("invalid hot window %q: expected 0-3650 days", *tierHotDays)
	}
	evictDays, err := strconv.Atoi(*tierEvictDays)
	if err != nil || evictDays < 1 || evictDays > 3650 {
		return Config{}, fmt.Errorf("invalid eviction window %q: expected 1-3650 days", *tierEvictDays)
	}
	if evictDays < hotDays {
		return Config{}, errors.New("invalid eviction window: it must not be shorter than the hot window")
	}
	cacheBytes, err := strconv.ParseInt(*tierCacheBytes, 10, 64)
	if err != nil || cacheBytes < 0 {
		return Config{}, fmt.Errorf("invalid tier cache budget %q: expected a non-negative byte count", *tierCacheBytes)
	}
	fetchBlock, err := time.ParseDuration(*tierFetchBlock)
	if err != nil || fetchBlock < 10*time.Second || fetchBlock > time.Hour {
		return Config{}, fmt.Errorf("invalid cold fetch wait %q: expected a duration between 10s and 1h", *tierFetchBlock)
	}
	if cloudOn && len(targets) == 0 {
		return Config{}, errors.New("cloud backup is enabled but no target URL is configured")
	}
	if tierOn && !cloudOn {
		return Config{}, errors.New("tiered storage requires cloud backup to be enabled")
	}
	if tierOn && len(targets) == 0 {
		return Config{}, errors.New("tiered storage requires at least one cloud target")
	}
	return Config{
		DataDir:            *dataDir,
		Listen:             *listen,
		DropDir:            *dropDir,
		BookheapDir:        heapDir,
		DropPoll:           pollInterval,
		BaseURL:            publicURL,
		TrustedOrigins:     origins,
		TrustedProxies:     trustedProxies,
		MaxUploadBytes:     uploadMiB * bytesPerMiB,
		MetadataOnlyImport: metadataOnlyImport,
		LogLevel:           level,
		DevFrontendPort:    *devFrontendPort,
		CloudEnabled:       cloudOn,
		CloudTargets:       targets,
		CloudConcurrency:   uploads,
		CloudDBSnapshots:   snapshots,
		TierEnabled:        tierOn,
		TierHotWindow:      time.Duration(hotDays) * 24 * time.Hour,
		TierEvictAfter:     time.Duration(evictDays) * 24 * time.Hour,
		TierCacheBytes:     cacheBytes,
		TierFetchBlock:     fetchBlock,
	}, nil
}

// parseCloudTargets reads the two fixed target slots from the environment. A
// slot without a URL is unavailable; credentials without a URL are rejected so
// a typo cannot silently disable backups.
func parseCloudTargets() ([]CloudTarget, error) {
	slots := []struct {
		name       string
		defaultMax int64
	}{
		{name: "onedrive"},
		{name: "baidu", defaultMax: 4 << 30},
	}
	var targets []CloudTarget
	for _, slot := range slots {
		prefix := "PANDA_CLOUD_" + strings.ToUpper(slot.name) + "_"
		rawURL := strings.TrimSpace(os.Getenv(prefix + "URL"))
		user := os.Getenv(prefix + "USER")
		password := os.Getenv(prefix + "PASS")
		if rawURL == "" {
			if user != "" || password != "" {
				return nil, fmt.Errorf("%s cloud target has credentials but no %sURL", slot.name, prefix)
			}
			continue
		}
		parsed, err := parseBaseURL(rawURL)
		if err != nil || parsed == nil {
			return nil, fmt.Errorf("invalid %s cloud target URL: expected an absolute HTTP(S) URL without credentials, query, or fragment", slot.name)
		}
		maxBytes := slot.defaultMax
		if raw := strings.TrimSpace(os.Getenv(prefix + "MAX_BYTES")); raw != "" {
			parsedMax, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || parsedMax <= 0 {
				return nil, fmt.Errorf("invalid %s maximum object size %q: expected a positive byte count", slot.name, raw)
			}
			maxBytes = parsedMax
		}
		if user == "" && password != "" {
			return nil, fmt.Errorf("%s cloud target has a password but no user", slot.name)
		}
		targets = append(targets, CloudTarget{
			Name: slot.name, BaseURL: parsed, User: user, Password: password, MaxBytes: maxBytes,
		})
	}
	return targets, nil
}

// ValidateBookheapDir rejects a heap directory that equals, contains or is inside
// the drop directory or a storage root (<data-dir>/{files,covers,assets,tmp,backups}),
// or that equals or contains the data (database) directory. Existing paths are
// compared after resolving symbolic links.
func ValidateBookheapDir(dataDir, dropDir, heapDir string) error {
	heap, err := resolvePath(heapDir)
	if err != nil {
		return fmt.Errorf("resolve bookheap directory: %w", err)
	}
	data, err := resolvePath(dataDir)
	if err != nil {
		return fmt.Errorf("resolve data directory: %w", err)
	}
	if within(data, heap) {
		return errors.New("invalid bookheap directory: it must not equal or contain the data directory")
	}
	guarded := map[string]string{"drop directory": dropDir}
	for _, name := range []string{"files", "covers", "assets", "tmp", "backups"} {
		guarded["data "+name+" directory"] = filepath.Join(dataDir, name)
	}
	for label, path := range guarded {
		resolved, err := resolvePath(path)
		if err != nil {
			return fmt.Errorf("resolve %s: %w", label, err)
		}
		if within(heap, resolved) || within(resolved, heap) {
			return fmt.Errorf("invalid bookheap directory: it must not equal, contain or be inside the %s", label)
		}
	}
	return nil
}

func resolvePath(path string) (string, error) {
	absolute, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
		return resolved, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", err
	}
	return absolute, nil
}

// within reports whether path equals or is inside parent.
func within(path, parent string) bool {
	relative, err := filepath.Rel(parent, path)
	return err == nil && (relative == "." || filepath.IsLocal(relative))
}

// ParseHealthcheckListen loads the local listen address for the healthcheck command.
func ParseHealthcheckListen(args []string, output io.Writer) (string, error) {
	flags := flag.NewFlagSet("healthcheck", flag.ContinueOnError)
	flags.SetOutput(output)
	listen := flags.String("listen", envOr("PANDA_LISTEN", ":8080"), "HTTP listen address to probe")
	if err := flags.Parse(args); err != nil {
		return "", err
	}
	if flags.NArg() != 0 {
		return "", fmt.Errorf("unexpected healthcheck arguments: %s", strings.Join(flags.Args(), " "))
	}
	if err := ValidateListen(*listen); err != nil {
		return "", err
	}
	return *listen, nil
}

// ValidateListen validates a TCP host:port address without resolving its host.
func ValidateListen(address string) error {
	host, port, err := net.SplitHostPort(address)
	if err != nil || strings.ContainsAny(host, " \t\r\n/\\?#@") {
		return fmt.Errorf("invalid listen address %q: expected host:port", address)
	}
	if strings.Trim(port, "0123456789") != "" {
		return fmt.Errorf("invalid listen port %q in %q", port, address)
	}
	if _, err := strconv.ParseUint(port, 10, 16); err != nil {
		return fmt.Errorf("invalid listen port %q in %q", port, address)
	}
	return nil
}

func parseBaseURL(value string) (*url.URL, error) {
	if value == "" {
		return nil, nil
	}
	parsed, err := url.Parse(value)
	if err != nil || parsed == nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
		parsed.Hostname() == "" || parsed.User != nil || parsed.ForceQuery || parsed.RawQuery != "" || parsed.Fragment != "" {
		return nil, errors.New("invalid base URL: expected an absolute HTTP(S) URL without credentials, query, or fragment")
	}
	return parsed, nil
}

func parseTrustedOrigins(value string) ([]*url.URL, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var origins []*url.URL
	for _, entry := range strings.Split(value, ",") {
		entry = strings.TrimSpace(entry)
		parsed, err := parseBaseURL(entry)
		if err != nil || parsed == nil || (parsed.Path != "" && parsed.Path != "/") {
			return nil, fmt.Errorf("invalid trusted origin %q: expected an absolute HTTP(S) origin without path, credentials, query, or fragment", entry)
		}
		origins = append(origins, &url.URL{Scheme: parsed.Scheme, Host: parsed.Host})
	}
	return origins, nil
}

func parseProxies(value string) ([]netip.Prefix, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	var prefixes []netip.Prefix
	for _, entry := range strings.Split(value, ",") {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(entry))
		if err != nil {
			return nil, fmt.Errorf("invalid trusted proxy CIDR %q: %w", entry, err)
		}
		prefixes = append(prefixes, prefix.Masked())
	}
	return prefixes, nil
}

func parseLogLevel(value string) (slog.Level, error) {
	switch strings.ToLower(value) {
	case "debug":
		return slog.LevelDebug, nil
	case "info":
		return slog.LevelInfo, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	default:
		return 0, fmt.Errorf("invalid log level %q: expected debug, info, warn, or error", value)
	}
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
