package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"

	"pandalibrary/internal/annotations"
	"pandalibrary/internal/auth"
	"pandalibrary/internal/backup"
	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/bookheap"
	"pandalibrary/internal/catalog"
	"pandalibrary/internal/cloud"
	"pandalibrary/internal/config"
	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"
	"pandalibrary/internal/dictionary"
	"pandalibrary/internal/display"
	notesexport "pandalibrary/internal/export"
	"pandalibrary/internal/httpapi"
	"pandalibrary/internal/importer"
	"pandalibrary/internal/jobs"
	"pandalibrary/internal/kosync"
	"pandalibrary/internal/maintenance"
	"pandalibrary/internal/messages"
	"pandalibrary/internal/metadata"
	"pandalibrary/internal/opds"
	"pandalibrary/internal/reading"
	"pandalibrary/internal/search"
	"pandalibrary/internal/stats"
	"pandalibrary/internal/storage"
	"pandalibrary/internal/trash"
	"pandalibrary/internal/uploads"
	"pandalibrary/internal/wordbooks"
	"pandalibrary/internal/words"
	webui "pandalibrary/web"
)

const shutdownTimeout = 10 * time.Second

// ErrRestartRequested reports a clean shutdown that must be followed by a new
// process so a staged restore is applied by startup.
var ErrRestartRequested = errors.New("restart requested")

// pendingNotifier adapts the uploads service to bookheap's PendingNotifier.
type pendingNotifier struct {
	service *uploads.Service
}

func (n pendingNotifier) SubmissionPending(ctx context.Context, itemID, submitterID int64, title, submitter string) error {
	return n.service.NotifySubmissionPending(ctx, itemID, submitterID, title, submitter)
}

type application struct {
	dataLock    *backup.Lock
	databases   *db.DB
	handler     http.Handler
	scheduler   *jobs.Scheduler
	maintenance *jobs.Maintenance
	mode        *maintenance.Mode
	importer    *importer.Service
	bookheap    *bookheap.Service
	dictCache   *dictionary.Cache
	restart     chan struct{}
	restartOnce sync.Once
	ready       atomic.Bool
	logger      *slog.Logger
}

func newApplication(ctx context.Context, cfg config.Config, logger *slog.Logger) (_ *application, returnErr error) {
	if logger == nil {
		return nil, errors.New("application logger must not be nil")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if cfg.BookheapDir == "" {
		cfg.BookheapDir = filepath.Join(cfg.DataDir, "bookheap")
	}
	dataLock, err := backup.Acquire(cfg.DataDir)
	if err != nil {
		return nil, err
	}
	defer func() {
		if returnErr != nil {
			returnErr = errors.Join(returnErr, dataLock.Close())
		}
	}()
	snapshotGate := &sync.RWMutex{}
	backups, err := backup.New(cfg, nil, snapshotGate)
	if err != nil {
		return nil, fmt.Errorf("configure backups: %w", err)
	}
	mode, err := maintenance.Open(cfg.DataDir, logger)
	if err != nil {
		return nil, fmt.Errorf("open maintenance mode: %w", err)
	}
	if err := backups.ApplyPending(ctx); err != nil {
		if errors.Is(err, backup.ErrRejected) {
			// An unusable staged restore must not block startup: keep the live
			// data, report the rejection through the backups API, and run.
			logger.Error("staged restore rejected; starting on current data", "error", err)
			if qerr := backups.Quarantine(err); qerr != nil {
				return nil, fmt.Errorf("quarantine rejected restore: %w", qerr)
			}
		} else {
			return nil, fmt.Errorf("apply staged restore before startup: %w", err)
		}
	}
	// Any scheduled restart belonged to the staged restore this startup just
	// applied or quarantined. Keeping it would make the fresh process restart
	// itself again on every start while the site stays closed for the operator.
	if !mode.State().RestartsAt.IsZero() {
		if err := mode.CancelRestart(); err != nil {
			return nil, fmt.Errorf("clear scheduled restart: %w", err)
		}
	}
	for _, directory := range []string{
		cfg.DataDir, filepath.Join(cfg.DataDir, "files"), filepath.Join(cfg.DataDir, "covers"), filepath.Join(cfg.DataDir, "assets"),
		filepath.Join(cfg.DataDir, "tmp"), filepath.Join(cfg.DataDir, "backups"), cfg.DropDir, cfg.BookheapDir,
	} {
		if err := os.MkdirAll(directory, 0o750); err != nil {
			return nil, fmt.Errorf("create runtime directory %q: %w", directory, err)
		}
	}
	// Re-check now that every directory exists so symlinks are resolved.
	if err := config.ValidateBookheapDir(cfg.DataDir, cfg.DropDir, cfg.BookheapDir); err != nil {
		return nil, err
	}
	path := filepath.Join(cfg.DataDir, "pandalibrary.db")
	databases, err := db.Open(ctx, path)
	if err != nil {
		return nil, fmt.Errorf("open application database: %w", err)
	}
	backups.Writer = databases.Writer
	var maintenance *jobs.Maintenance
	var bookheapService *bookheap.Service
	var dictionaryCache *dictionary.Cache
	defer func() {
		if returnErr != nil {
			if dictionaryCache != nil {
				if err := dictionaryCache.Close(); err != nil {
					returnErr = errors.Join(returnErr, fmt.Errorf("close dictionary cache after startup failure: %w", err))
				}
			}
			if bookheapService != nil {
				stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
				if err := bookheapService.Close(stopCtx); err != nil {
					returnErr = errors.Join(returnErr, err)
				}
				cancel()
			}
			if maintenance != nil {
				stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
				if err := maintenance.Stop(stopCtx); err != nil {
					returnErr = errors.Join(returnErr, err)
				}
				cancel()
			}
			if err := databases.Close(); err != nil {
				returnErr = errors.Join(returnErr, fmt.Errorf("close application database after startup failure: %w", err))
			}
		}
	}()
	runner, err := migrations.NewRunner(databases.Writer, path, migrations.Files(), migrations.DefaultOptions())
	if err != nil {
		return nil, fmt.Errorf("configure startup migrations: %w", err)
	}
	if err := runner.Run(ctx); err != nil {
		return nil, fmt.Errorf("run startup migrations: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	assets, err := fs.Sub(webui.Files, "build")
	if err != nil {
		return nil, fmt.Errorf("open embedded web assets: %w", err)
	}
	messagesService, err := messages.New(databases.Writer, databases.Reader)
	if err != nil {
		return nil, fmt.Errorf("configure messages: %w", err)
	}
	scheduler, err := jobs.NewScheduler(logger)
	if err != nil {
		return nil, fmt.Errorf("configure scheduler: %w", err)
	}
	authentication, err := auth.NewService(ctx, databases.Writer, databases.Reader,
		cfg.BaseURL != nil && cfg.BaseURL.Scheme == "https")
	if err != nil {
		return nil, fmt.Errorf("configure authentication: %w", err)
	}
	authentication.SetRoleNotifier(messagesService)
	if token := authentication.InitialSetupToken(); token != "" {
		logger.Warn("initial administrator setup is required", "setup_token", token)
	}
	blobs, err := blobstore.New(cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("configure blob storage: %w", err)
	}
	var cloudService *cloud.Service
	if cfg.CloudEnabled {
		cloudService, err = cloud.New(cloud.Options{
			Writer: databases.Writer, Reader: databases.Reader, Blobs: blobs, DataDir: cfg.DataDir,
			Targets:     cloudTargets(cfg.CloudTargets),
			Concurrency: cfg.CloudConcurrency, DBSnapshots: cfg.CloudDBSnapshots,
			HotWindow: cfg.TierHotWindow, EvictAfter: cfg.TierEvictAfter,
			FetchBlock: cfg.TierFetchBlock, CacheBytes: cfg.TierCacheBytes,
			TierEnabled: cfg.TierEnabled, Logger: logger,
		})
		if err != nil {
			return nil, fmt.Errorf("configure cloud backup: %w", err)
		}
		if err := cloudService.Resume(ctx); err != nil {
			return nil, fmt.Errorf("resume cloud backup: %w", err)
		}
	}
	storageService, err := storage.NewService(databases.Writer, databases.Reader, cfg.DataDir)
	if err != nil {
		return nil, fmt.Errorf("configure storage reporting: %w", err)
	}
	maintenance, err = jobs.NewMaintenance(ctx, databases.Writer, databases.Reader, blobs, cfg.DataDir, cfg.DropDir, logger)
	if err != nil {
		return nil, fmt.Errorf("configure maintenance: %w", err)
	}
	maintenance.SetSnapshotGate(snapshotGate)
	maintenance.SetNotifier(messagesService)
	maintenance.SetCloud(cloudService)
	if err := maintenance.Register(scheduler); err != nil {
		return nil, fmt.Errorf("register maintenance jobs: %w", err)
	}
	if err := maintenance.GuardDirectory(cfg.BookheapDir); err != nil {
		return nil, fmt.Errorf("guard bookheap directory: %w", err)
	}
	catalogService, err := catalog.NewService(databases.Writer, databases.Reader, blobs)
	if err != nil {
		return nil, fmt.Errorf("configure catalog: %w", err)
	}
	catalogService.SetQuota(storageService)
	if cloudService != nil {
		catalogService.SetFileFetcher(cloudService)
	}
	if err := catalogService.EnsurePublicLibrary(ctx); err != nil {
		return nil, fmt.Errorf("ensure public library: %w", err)
	}
	metadataService, err := metadata.NewService(databases.Writer, databases.Reader, catalogService)
	if err != nil {
		return nil, fmt.Errorf("configure metadata: %w", err)
	}
	readingService, err := reading.NewService(databases.Writer, databases.Reader)
	if err != nil {
		return nil, fmt.Errorf("configure reading: %w", err)
	}
	annotationAssets, err := annotations.NewService(databases.Writer, databases.Reader, blobs)
	if err != nil {
		return nil, fmt.Errorf("configure annotation assets: %w", err)
	}
	exportService, err := notesexport.NewService(databases.Writer, databases.Reader)
	if err != nil {
		return nil, fmt.Errorf("configure notes export: %w", err)
	}
	kosyncService, err := kosync.NewService(databases.Writer, databases.Reader, readingService, kosync.Options{})
	if err != nil {
		return nil, fmt.Errorf("configure KOReader sync: %w", err)
	}
	searchService, err := search.NewService(databases.Reader)
	if err != nil {
		return nil, fmt.Errorf("configure search: %w", err)
	}
	statsService, err := stats.NewService(databases.Reader)
	if err != nil {
		return nil, fmt.Errorf("configure stats: %w", err)
	}
	coverService, err := display.NewCoverService(databases.Writer, databases.Reader)
	if err != nil {
		return nil, fmt.Errorf("configure book cover defaults: %w", err)
	}
	dictionaryCache, err = dictionary.OpenCache(ctx, dictionary.CachePath(cfg.DataDir))
	if err != nil {
		logger.WarnContext(ctx, "dictionary cache is unavailable; lookups will not be cached", "error", err)
		dictionaryCache = nil
	}
	dictionaries := dictionary.NewService(databases.Writer, databases.Reader, dictionaryCache, logger)
	wordbookService := wordbooks.NewService(databases.Writer, catalogService, dictionaries, logger)
	wordLookupService := words.NewService(databases.Writer, databases.Reader, catalogService, dictionaries)
	opdsMount, err := opds.NewMount(opds.Options{
		Catalog: catalogService, Search: searchService, Auth: authentication,
		Reader: databases.Reader, BaseURL: cfg.BaseURL, Logger: logger,
	})
	if err != nil {
		return nil, fmt.Errorf("configure OPDS: %w", err)
	}
	importService, err := importer.New(importer.Options{
		SnapshotGate: snapshotGate,
		Writer:       databases.Writer, Reader: databases.Reader, Blobs: blobs, Catalog: catalogService,
		DataDir: cfg.DataDir, DropDir: cfg.DropDir, MaxBytes: cfg.MaxUploadBytes,
		MetadataOnlyImport: cfg.MetadataOnlyImport, DropPoll: cfg.DropPoll, Logger: logger,
		Completer: metadataService, Quota: storageService,
		Notifier: messagesService,
	})
	if err != nil {
		return nil, fmt.Errorf("configure importer: %w", err)
	}
	uploadsService, err := uploads.New(databases.Writer, databases.Reader, messagesService)
	if err != nil {
		return nil, fmt.Errorf("configure uploads: %w", err)
	}
	bookheapService, err = bookheap.New(bookheap.Options{
		SnapshotGate: snapshotGate,
		Writer:       databases.Writer, Reader: databases.Reader, Blobs: blobs, Dir: cfg.BookheapDir,
		MaxBytes: cfg.MaxUploadBytes, Logger: logger, Importer: importService, Catalog: catalogService, Quota: storageService,
		Policy: uploadsService, Notifier: uploadsService, PendingNotifier: pendingNotifier{service: uploadsService},
	})
	if err != nil {
		return nil, fmt.Errorf("configure bookheap: %w", err)
	}
	catalogService.SetPublicationRequester(bookheapService)
	app := &application{
		dataLock:    dataLock,
		databases:   databases,
		scheduler:   scheduler,
		maintenance: maintenance,
		mode:        mode,
		importer:    importService,
		bookheap:    bookheapService,
		dictCache:   dictionaryCache,
		restart:     make(chan struct{}),
		logger:      logger,
	}
	app.handler, err = httpapi.NewRouter(httpapi.RouterOptions{
		Database: databases.Reader, Ready: app.ready.Load, Assets: assets, Logger: logger,
		TrustedProxies: cfg.TrustedProxies, MaxBodyBytes: cfg.MaxUploadBytes, BaseURL: cfg.BaseURL,
		TrustedOrigins: cfg.TrustedOrigins, DevFrontendPort: cfg.DevFrontendPort,
		Mounts: []httpapi.Mount{
			httpapi.BackupMount(backups, mode, authentication, logger),
			httpapi.SiteMount(mode, authentication, logger),
			httpapi.AuthMount(authentication, logger),
			httpapi.AdminUsersMount(authentication, logger),
			httpapi.BookCoverMount(coverService, authentication, logger),
			httpapi.CatalogMount(catalogService, authentication, logger),
			httpapi.MetadataMount(metadataService, authentication, logger),
			httpapi.ReadingMount(readingService, authentication, logger),
			httpapi.AnnotationAssetsMount(annotationAssets, authentication, logger),
			httpapi.ExportMount(exportService, authentication, logger),
			httpapi.SearchMount(searchService, authentication, logger),
			httpapi.DictionaryMount(dictionaries, dictionaries, authentication, logger),
			httpapi.WordbookMount(wordbookService, wordLookupService, authentication, logger),
			httpapi.WordsMount(wordLookupService, authentication, logger),
			httpapi.TrashMount(trash.NewService(databases.Writer), authentication, logger),
			httpapi.StorageMount(storageService, authentication, logger),
			httpapi.CloudMount(cloudService, authentication, logger),
			httpapi.ImportMount(importService, catalogService, authentication, logger),
			httpapi.UploadsMount(bookheapService, uploadsService, catalogService, authentication, logger),
			httpapi.MessagesMount(messagesService, catalogService, authentication, logger),
			httpapi.ShelfMount(catalogService, authentication, logger),
			httpapi.ReviewMount(catalogService, authentication, logger),
			httpapi.DashboardMount(catalogService, authentication, logger),
			httpapi.KOSyncMount(kosyncService, authentication, logger),
			httpapi.MaintenanceMount(maintenance, authentication, logger),
			httpapi.StatsMount(statsService, authentication, logger),
			httpapi.VersionMount(logger),
			httpapi.BooksLookupMount(databases.Reader, readingService, authentication, logger),
			opdsMount,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("configure HTTP router: %w", err)
	}
	handler := app.handler
	// Reads keep working during a backup; mutations either fail fast with 503
	// or serialize through the snapshot gate. An enabled maintenance window
	// makes the same gate read-only for the same reason.
	app.handler = writeGate(handler, snapshotGate, backups.Creating, func() (bool, string) {
		state := mode.State()
		return state.Enabled, state.Reason
	}, logger)
	app.ready.Store(true)
	return app, nil
}

func (a *application) close() error {
	a.ready.Store(false)
	stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	defer cancel()
	if err := a.importer.Stop(stopCtx); err != nil {
		return fmt.Errorf("stop importer before closing database: %w", err)
	}
	if err := a.bookheap.Close(stopCtx); err != nil {
		return fmt.Errorf("stop bookheap before closing database: %w", err)
	}
	if err := a.scheduler.Stop(stopCtx); err != nil {
		return err
	}
	if err := a.maintenance.Stop(stopCtx); err != nil {
		return err
	}
	var cacheErr error
	if err := a.dictCache.Close(); err != nil {
		cacheErr = fmt.Errorf("close dictionary cache: %w", err)
	}
	if err := a.databases.Close(); err != nil {
		return errors.Join(cacheErr, fmt.Errorf("close application database: %w", err))
	}
	return errors.Join(cacheErr, a.dataLock.Close())
}

// Run initializes the application before opening the HTTP listener.
func Run(ctx context.Context, cfg config.Config, logger *slog.Logger) error {
	return run(ctx, cfg, logger, net.Listen)
}

func run(ctx context.Context, cfg config.Config, logger *slog.Logger, listen func(string, string) (net.Listener, error)) (returnErr error) {
	app, err := newApplication(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer func() {
		if err := app.close(); err != nil {
			returnErr = errors.Join(returnErr, err)
		}
	}()
	if err := ctx.Err(); err != nil {
		return err
	}
	listener, err := listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("listen on %q: %w", cfg.Listen, err)
	}
	return app.serve(ctx, listener)
}

func (a *application) serve(ctx context.Context, listener net.Listener) error {
	if err := a.scheduler.Start(ctx); err != nil {
		return errors.Join(fmt.Errorf("start scheduler: %w", err), listener.Close())
	}
	if err := a.importer.Start(ctx); err != nil {
		stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		defer cancel()
		return errors.Join(fmt.Errorf("start importer: %w", err), a.scheduler.Stop(stopCtx), listener.Close())
	}
	server := &http.Server{
		Handler:           a.handler,
		ReadHeaderTimeout: 5 * time.Second,
		IdleTimeout:       60 * time.Second,
	}
	serveResult := make(chan error, 1)
	go func() {
		serveResult <- server.Serve(listener)
	}()
	a.logger.Info("HTTP server listening", "address", listener.Addr().String())
	watchDone := make(chan struct{})
	defer close(watchDone)
	go a.watchRestart(ctx, watchDone)

	var serveErr, stopErr error
	restartRequested := false
	// shutdownHTTP drains the serving goroutine so serveResult is consumed
	// exactly once, whichever branch asked for the shutdown.
	shutdownHTTP := func() {
		a.ready.Store(false)
		shutdownCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
		if err := server.Shutdown(shutdownCtx); err != nil {
			stopErr = errors.Join(stopErr, fmt.Errorf("shut down HTTP server: %w", err))
			if closeErr := server.Close(); closeErr != nil {
				stopErr = errors.Join(stopErr, fmt.Errorf("force close HTTP server: %w", closeErr))
			}
		}
		cancel()
		serveErr = <-serveResult
	}
	select {
	case serveErr = <-serveResult:
		a.ready.Store(false)
		if err := server.Close(); err != nil {
			stopErr = errors.Join(stopErr, fmt.Errorf("close HTTP server: %w", err))
		}
	case <-ctx.Done():
		shutdownHTTP()
	case <-a.restart:
		a.logger.Info("restarting after scheduled maintenance")
		restartRequested = true
		shutdownHTTP()
	}
	stopCtx, cancel := context.WithTimeout(context.Background(), shutdownTimeout)
	if err := a.maintenance.Stop(stopCtx); err != nil {
		stopErr = errors.Join(stopErr, err)
	}
	if err := a.importer.Stop(stopCtx); err != nil {
		stopErr = errors.Join(stopErr, err)
	}
	if err := a.bookheap.Close(stopCtx); err != nil {
		stopErr = errors.Join(stopErr, err)
	}
	if err := a.scheduler.Stop(stopCtx); err != nil {
		stopErr = errors.Join(stopErr, err)
	}
	cancel()
	if serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
		stopErr = errors.Join(stopErr, fmt.Errorf("serve HTTP: %w", serveErr))
	}
	if restartRequested {
		return errors.Join(ErrRestartRequested, stopErr)
	}
	return stopErr
}

// watchRestart polls the maintenance state and ends the process once a
// scheduled restart is due. The HTTP handler only records RestartsAt; this
// loop performs the shutdown so the restart is ordered after cleanup.
func (a *application) watchRestart(ctx context.Context, done <-chan struct{}) {
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-done:
			return
		case <-ticker.C:
			state := a.mode.State()
			if state.Enabled && !state.RestartsAt.IsZero() && !time.Now().Before(state.RestartsAt) {
				a.requestRestart()
				return
			}
		}
	}
}

// requestRestart signals the serving loop at most once.
func (a *application) requestRestart() {
	a.restartOnce.Do(func() { close(a.restart) })
}

// cloudTargets maps configured targets into the cloud service types.
func cloudTargets(configured []config.CloudTarget) []cloud.Target {
	targets := make([]cloud.Target, 0, len(configured))
	for _, target := range configured {
		targets = append(targets, cloud.Target{
			Name: target.Name, BaseURL: target.BaseURL, User: target.User,
			Password: target.Password, MaxBytes: target.MaxBytes,
		})
	}
	return targets
}
