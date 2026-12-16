package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	_ "time/tzdata"

	"pandalibrary/internal/app"
	"pandalibrary/internal/auth"
	"pandalibrary/internal/backup"
	"pandalibrary/internal/blobstore"
	"pandalibrary/internal/buildinfo"
	"pandalibrary/internal/cloud"
	"pandalibrary/internal/config"
	"pandalibrary/internal/db"
	"pandalibrary/internal/db/migrations"

	"golang.org/x/term"
)

func main() {
	if err := run(os.Args[1:], os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 || strings.HasPrefix(args[0], "-") {
		return runServe(args, stderr)
	}
	switch args[0] {
	case "serve":
		return runServe(args[1:], stderr)
	case "healthcheck":
		return runHealthcheck(args[1:], stderr)
	case "version":
		if len(args) != 1 {
			return fmt.Errorf("version does not accept arguments")
		}
		return writeVersion(stdout, buildinfo.Current)
	case "user":
		return runUser(args[1:], stdout, stderr)
	case "migrate":
		return runMigrate(args[1:], stdout)
	case "restore":
		return runRestore(args[1:], stdout, stderr)
	case "cloud":
		return runCloud(args[1:], stdout, stderr)
	default:
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func writeVersion(stdout io.Writer, resolve func() (buildinfo.Info, error)) error {
	info, err := resolve()
	if err != nil {
		return fmt.Errorf("version unavailable: %w", err)
	}
	_, err = fmt.Fprintln(stdout, info.Display())
	return err
}

func runServe(args []string, stderr io.Writer) error {
	cfg, err := config.Parse(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewJSONHandler(stderr, &slog.HandlerOptions{Level: cfg.LogLevel}))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := app.Run(ctx, cfg, logger); err != nil {
		if errors.Is(err, app.ErrRestartRequested) {
			return restartProcess()
		}
		return err
	}
	return nil
}

func runHealthcheck(args []string, stderr io.Writer) error {
	listen, err := config.ParseHealthcheckListen(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}
	return app.Healthcheck(context.Background(), listen)
}

type passwordPrompt func(string) (string, error)

func runUser(args []string, stdout, stderr io.Writer) error {
	return runUserWithPrompt(args, stdout, stderr, readPasswordFromTerminal)
}

func runUserWithPrompt(args []string, stdout, stderr io.Writer, prompt passwordPrompt) (returnErr error) {
	if len(args) == 0 {
		return errors.New("usage: pandalibrary user create|reset-password")
	}
	command := args[0]
	if command != "create" && command != "reset-password" {
		return fmt.Errorf("unknown user command %q", command)
	}
	flags := flag.NewFlagSet("user "+command, flag.ContinueOnError)
	flags.SetOutput(stderr)
	username := flags.String("username", "", "username to create or reset")
	admin := flags.Bool("admin", false, "create an administrator")
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected user arguments: %s", strings.Join(flags.Args(), " "))
	}
	if *username == "" {
		return errors.New("user command requires --username")
	}
	if command == "reset-password" && *admin {
		return errors.New("--admin is only valid with user create")
	}

	password, err := prompt("New password")
	if err != nil {
		return err
	}
	confirmationPrompt := "Confirm password"
	if command == "reset-password" {
		confirmationPrompt = "Confirm new password"
	}
	confirmation, err := prompt(confirmationPrompt)
	if err != nil {
		return err
	}
	if password != confirmation {
		return errors.New("passwords do not match")
	}

	ctx := context.Background()
	dataLock, err := backup.Acquire(filepath.Dir(databasePath()))
	if err != nil {
		return err
	}
	defer func() { returnErr = errors.Join(returnErr, dataLock.Close()) }()
	databases, err := db.Open(ctx, databasePath())
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer func() {
		if err := databases.Close(); err != nil {
			returnErr = errors.Join(returnErr, fmt.Errorf("close database: %w", err))
		}
	}()
	migrationRunner, err := migrations.NewRunner(
		databases.Writer, databasePath(), migrations.Files(), migrations.DefaultOptions(),
	)
	if err != nil {
		return fmt.Errorf("configure migrations: %w", err)
	}
	if err := migrationRunner.Run(ctx); err != nil {
		return fmt.Errorf("run migrations: %w", err)
	}
	service, err := auth.NewService(ctx, databases.Writer, databases.Reader, false)
	if err != nil {
		return fmt.Errorf("configure authentication: %w", err)
	}
	if command == "reset-password" {
		if err := service.ResetPassword(ctx, *username, password); err != nil {
			return fmt.Errorf("reset password: %w", err)
		}
		_, err := fmt.Fprintf(stdout, "Password reset for %s.\n", strings.TrimSpace(*username))
		return err
	}
	role := "user"
	if *admin {
		role = "admin"
	}
	user, err := service.CreateUser(ctx, auth.CreateUserInput{
		Username: *username, Password: password, Role: role, Locale: "en",
	})
	if err != nil {
		return fmt.Errorf("create user: %w", err)
	}
	_, err = fmt.Fprintf(stdout, "Created %s user %s (id %d).\n", user.Role, user.Username, user.ID)
	return err
}

func readPassphraseFile(name string) (string, error) {
	file, err := os.Open(name) // #nosec G304 -- path is the operator-supplied --passphrase-file flag; read bounded by MaxPassphraseBytes
	if err != nil {
		return "", fmt.Errorf("read passphrase file: %w", err)
	}
	defer file.Close()
	data, err := io.ReadAll(io.LimitReader(file, backup.MaxPassphraseBytes+3))
	if err != nil {
		return "", fmt.Errorf("read passphrase file: %w", err)
	}
	if len(data) > backup.MaxPassphraseBytes+2 {
		return "", errors.New("passphrase file is too large")
	}
	passphrase := strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	if passphrase == "" {
		return "", errors.New("passphrase file is empty")
	}
	if len(passphrase) > backup.MaxPassphraseBytes {
		return "", errors.New("passphrase file is too large")
	}
	return passphrase, nil
}

func readPasswordFromTerminal(prompt string) (string, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) {
		return "", errors.New("secure password input requires an interactive terminal")
	}
	if _, err := fmt.Fprintf(os.Stderr, "%s: ", prompt); err != nil {
		return "", err
	}
	password, err := term.ReadPassword(int(os.Stdin.Fd()))
	_, writeErr := fmt.Fprintln(os.Stderr)
	if err != nil {
		clear(password)
		return "", fmt.Errorf("read password securely: %w", err)
	}
	if writeErr != nil {
		clear(password)
		return "", writeErr
	}
	result := string(password)
	clear(password)
	return result, nil
}

func runMigrate(args []string, stdout io.Writer) (returnErr error) {
	if len(args) == 2 && args[0] == "new" {
		path, err := migrations.CreateSQLMigration(filepath.Join("internal", "db", "migrations"), args[1])
		if err != nil {
			return err
		}
		fmt.Fprintln(stdout, path)
		return nil
	}
	if len(args) == 1 && args[0] == "sum" {
		if err := migrations.GenerateSum(filepath.Join("internal", "db", "migrations")); err != nil {
			return err
		}
		return nil
	}
	if len(args) == 0 {
		return errors.New("usage: pandalibrary migrate status|up|down-to <version>")
	}

	command := args[0]
	switch command {
	case "status", "up":
		if len(args) != 1 {
			return errors.New("usage: pandalibrary migrate status|up")
		}
	case "down-to":
		if len(args) != 2 {
			return errors.New("usage: pandalibrary migrate down-to <version>")
		}
	default:
		return fmt.Errorf("unknown migrate command %q", command)
	}

	dataLock, err := backup.Acquire(filepath.Dir(databasePath()))
	if err != nil {
		return err
	}
	defer func() { returnErr = errors.Join(returnErr, dataLock.Close()) }()
	databases, err := db.Open(context.Background(), databasePath())
	if err != nil {
		return err
	}
	defer func() {
		if err := databases.Close(); err != nil {
			returnErr = errors.Join(returnErr, err)
		}
	}()
	options := migrations.DefaultOptions()
	runner, err := migrations.NewRunner(databases.Writer, databasePath(), migrations.Files(), options)
	if err != nil {
		return err
	}
	ctx := context.Background()
	switch command {
	case "status":
		current, latest, err := runner.Status(ctx)
		if err != nil {
			return err
		}
		state := "up to date"
		if current < latest {
			state = "pending"
		} else if current > latest {
			state = "database is newer than binary"
		}
		_, err = fmt.Fprintf(stdout, "Current version: %d\nLatest version: %d\nStatus: %s\n", current, latest, state)
		return err
	case "up":
		if err := runner.Up(ctx); err != nil {
			return err
		}
		fmt.Fprintln(stdout, "Migrations are up to date.")
		return nil
	case "down-to":
		version, err := strconv.ParseInt(args[1], 10, 64)
		if err != nil || version < 0 {
			return fmt.Errorf("invalid migration version %q; expected a non-negative integer", args[1])
		}
		if err := runner.DownTo(ctx, version); err != nil {
			return err
		}
		fmt.Fprintf(stdout, "Migrated down to version %d.\n", version)
		return nil
	default:
		return fmt.Errorf("unsupported migration command %q", command)
	}
}

func databasePath() string {
	dataDir := os.Getenv("PANDA_DATA_DIR")
	if dataDir == "" {
		dataDir = "/data"
	}
	return filepath.Join(dataDir, "pandalibrary.db")
}

func runRestore(args []string, stdout, stderr io.Writer) error {
	return runRestoreWithPrompt(args, stdout, stderr, readPasswordFromTerminal)
}

func runRestoreWithPrompt(args []string, stdout, stderr io.Writer, prompt passwordPrompt) (returnErr error) {
	flags := flag.NewFlagSet("restore", flag.ContinueOnError)
	flags.SetOutput(stderr)
	var files []string
	flags.Func("file", "database archive (.tar.gz.age) or media volume (.tar); repeatable", func(value string) error {
		files = append(files, value)
		return nil
	})
	dataDir := flags.String("data-dir", filepath.Dir(databasePath()), "target data directory")
	passphraseFile := flags.String("passphrase-file", "", "read the backup passphrase from this file")
	confirm := flags.Bool("confirm", false, "confirm replacement of all app data on next startup")
	if err := flags.Parse(args); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	if len(files) == 0 || !*confirm || flags.NArg() != 0 {
		return errors.New("usage: pandalibrary restore --file <archive.tar.gz.age> [--file <media.tar>…] --data-dir <directory> --confirm [--passphrase-file <file>] (server must be stopped)")
	}
	encrypted := false
	for _, name := range files {
		value, err := backup.IsEncryptedFile(name)
		if err != nil {
			return err
		}
		encrypted = encrypted || value
	}
	var passphrase string
	if *passphraseFile != "" {
		value, err := readPassphraseFile(*passphraseFile)
		if err != nil {
			return err
		}
		passphrase = value
	} else if encrypted {
		value, err := prompt("Backup passphrase")
		if err != nil {
			return err
		}
		passphrase = value
	}
	cfg, err := config.Parse([]string{"--data-dir", *dataDir}, stderr)
	if err != nil {
		return err
	}
	lock, err := backup.Acquire(cfg.DataDir)
	if err != nil {
		return err
	}
	defer func() { returnErr = errors.Join(returnErr, lock.Close()) }()
	service, err := backup.New(cfg, nil, nil)
	if err != nil {
		return err
	}
	// Database archives first so the restore is queued before media volumes.
	ordered := make([]string, 0, len(files))
	for _, name := range files {
		base := strings.ToLower(filepath.Base(name))
		if strings.HasSuffix(base, ".tar") && !strings.HasSuffix(base, ".tar.gz") {
			continue
		}
		ordered = append(ordered, name)
	}
	for _, name := range files {
		base := strings.ToLower(filepath.Base(name))
		if strings.HasSuffix(base, ".tar") && !strings.HasSuffix(base, ".tar.gz") {
			ordered = append(ordered, name)
		}
	}
	for _, name := range ordered {
		if err := restoreFile(service, name, passphrase, stdout); err != nil {
			return err
		}
	}
	_, err = fmt.Fprintln(stdout, "Restore validated and staged. Restart required: start PandaLibrary with the same data/drop/bookheap configuration to apply it.")
	return err
}

func restoreFile(service *backup.Service, name, passphrase string, stdout io.Writer) (returnErr error) {
	file, err := os.Open(name) // #nosec G304 -- path is the operator-supplied restore --file flag, not remote input
	if err != nil {
		return err
	}
	defer func() { returnErr = errors.Join(returnErr, file.Close()) }()
	base := strings.ToLower(filepath.Base(name))
	if strings.HasSuffix(base, ".tar") && !strings.HasSuffix(base, ".tar.gz") {
		result, err := service.StageMedia(context.Background(), file)
		if err != nil {
			return err
		}
		_, err = fmt.Fprintf(stdout, "Media volume merged: %d added, %d already present.\n", result.Added, result.Skipped)
		return err
	}
	if _, err := service.Stage(context.Background(), file, passphrase); err != nil {
		return err
	}
	return nil
}

// runCloud restores cloud-backed blobs into a stopped data directory.
func runCloud(args []string, stdout, stderr io.Writer) error {
	usage := "usage: pandalibrary cloud restore --target <onedrive|baidu> [--data-dir <directory>] (server must be stopped)"
	if len(args) == 0 || args[0] != "restore" {
		return errors.New(usage)
	}
	flags := flag.NewFlagSet("cloud restore", flag.ContinueOnError)
	flags.SetOutput(stderr)
	target := flags.String("target", "", "cloud target to restore from")
	dataDir := flags.String("data-dir", filepath.Dir(databasePath()), "data directory")
	if err := flags.Parse(args[1:]); errors.Is(err, flag.ErrHelp) {
		return nil
	} else if err != nil {
		return err
	}
	if *target == "" || flags.NArg() != 0 {
		return errors.New(usage)
	}
	cfg, err := config.Parse([]string{"--data-dir", *dataDir}, stderr)
	if err != nil {
		return err
	}
	if !cfg.CloudEnabled {
		return errors.New("cloud backup is not enabled: set PANDA_CLOUD_ENABLED and the target credentials")
	}
	lock, err := backup.Acquire(cfg.DataDir)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	databases, err := db.Open(ctx, filepath.Join(cfg.DataDir, "pandalibrary.db"))
	if err != nil {
		return err
	}
	defer func() { _ = databases.Close() }()
	blobs, err := blobstore.New(cfg.DataDir)
	if err != nil {
		return err
	}
	logger := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelInfo}))
	targets := make([]cloud.Target, 0, len(cfg.CloudTargets))
	for _, configured := range cfg.CloudTargets {
		targets = append(targets, cloud.Target{
			Name: configured.Name, BaseURL: configured.BaseURL, User: configured.User,
			Password: configured.Password, MaxBytes: configured.MaxBytes,
		})
	}
	service, err := cloud.New(cloud.Options{
		Writer: databases.Writer, Reader: databases.Reader, Blobs: blobs, DataDir: cfg.DataDir,
		Targets: targets, Concurrency: cfg.CloudConcurrency, DBSnapshots: cfg.CloudDBSnapshots,
		HotWindow: cfg.TierHotWindow, EvictAfter: cfg.TierEvictAfter,
		FetchBlock: cfg.TierFetchBlock, CacheBytes: cfg.TierCacheBytes,
		TierEnabled: cfg.TierEnabled, Logger: logger,
	})
	if err != nil {
		return err
	}
	report, err := service.RestoreTarget(ctx, *target)
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "restored %d objects, skipped %d already present, %d failed\n",
		report.Restored, report.Skipped, report.Failed)
	if report.Failed > 0 {
		return errors.New("some cloud objects could not be restored")
	}
	return nil
}
