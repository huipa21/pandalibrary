-- +goose Up
-- Provider kinds are now owned by the Go catalog. Keep the persisted row generic
-- so adding an adapter does not require another table rebuild.
CREATE TABLE dictionary_providers_v32 (
    id         INTEGER PRIMARY KEY,
    kind       TEXT    NOT NULL CHECK (length(kind) BETWEEN 1 AND 64),
    name       TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    base_url   TEXT,
    api_key    TEXT,
    enabled    INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    verified   INTEGER NOT NULL DEFAULT 0 CHECK (verified IN (0, 1)),
    priority   INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL
);

INSERT INTO dictionary_providers_v32 (id, kind, name, base_url, api_key, enabled, verified, priority, created_at, updated_at)
SELECT id, kind, name, base_url, api_key, enabled,
       CASE WHEN enabled = 1 THEN 1 ELSE 0 END,
       priority, created_at, updated_at
FROM dictionary_providers;

DROP TABLE dictionary_providers;
ALTER TABLE dictionary_providers_v32 RENAME TO dictionary_providers;
CREATE UNIQUE INDEX dictionary_providers_preset ON dictionary_providers(kind) WHERE kind <> 'custom';

-- +goose Down
CREATE TABLE dictionary_providers_v31 (
    id         INTEGER PRIMARY KEY,
    kind       TEXT    NOT NULL CHECK (kind IN ('mw-collegiate', 'mw-thesaurus', 'custom')),
    name       TEXT    NOT NULL CHECK (length(name) BETWEEN 1 AND 200),
    base_url   TEXT,
    api_key    TEXT,
    enabled    INTEGER NOT NULL CHECK (enabled IN (0, 1)),
    priority   INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    CHECK ((kind = 'custom') = (base_url IS NOT NULL)),
    CHECK (enabled = 0 OR kind = 'custom' OR api_key IS NOT NULL)
);

INSERT INTO dictionary_providers_v31 (id, kind, name, base_url, api_key, enabled, priority, created_at, updated_at)
SELECT id, kind, name, base_url, api_key, enabled, priority, created_at, updated_at
FROM dictionary_providers
WHERE kind IN ('mw-collegiate', 'mw-thesaurus', 'custom');

DROP TABLE dictionary_providers;
ALTER TABLE dictionary_providers_v31 RENAME TO dictionary_providers;
CREATE UNIQUE INDEX dictionary_providers_preset ON dictionary_providers(kind) WHERE kind <> 'custom';
