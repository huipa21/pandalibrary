# Files

- [Backups, Restore, and Data Locking](backup-and-restore.md) - The PandaLibrary data directory lock, full-data archive format with manifest and checksums, age passphrase encryption, VACUUM INTO snapshots taken behind the exclusive gate, and the staged offline restore with journal recovery.
- [Deployment and Configuration](deployment-and-configuration.md) - PandaLibrary runtime configuration (flags over PANDA_* environment defaults), the data directory contract, the scratch container image with provenance stamping, compose plus Caddy deployment guidance, and the native dev hot-reload loop.
- [Scheduler and Maintenance Jobs](maintenance-jobs.md) - The in-process scheduler and the maintenance jobs it runs — what each job deletes or rewrites, how runs are bounded, serialized against snapshots, guarded against user-content directories, and triggered on demand.
