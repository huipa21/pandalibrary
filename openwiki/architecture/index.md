# Files

- [Authentication and Access Control](authentication.md) - How PandaLibrary establishes identity end to end — argon2id password credentials, database-backed browser sessions, first-run setup, rate limiting, device app passwords for OPDS and KOReader, and administrator guard rails.
- [Database, Schema, and Migrations](data-and-migrations.md) - How PandaLibrary opens SQLite, separates writer and reader pools, layers generated sqlc queries over the schema, and applies embedded goose migrations with checksum verification and pre-migration backups.
- [HTTP API and Router](http-api.md) - How PandaLibrary composes its chi router, orders global middleware, mounts domain APIs with session or device authentication, returns RFC 9457 problems, and serves the embedded SPA with a per-request CSP nonce.
- [System Overview](overview.md) - Runtime composition of the PandaLibrary binary — how configuration, the data lock, migrations, the domain service graph, HTTP mounts, background workers, and the snapshot gate fit together from process start to graceful shutdown.
- [Storage Layout and Content-Addressed Blobs](storage-and-blobs.md) - The PandaLibrary data directory contract — how book files, covers, and annotation assets are staged, hashed, published without overwriting, shared across catalog records, and reclaimed by the orphan sweep.
