# D-0005 SQLite, GORM and field encryption

**Status:** DECIDED
**Area:** STORAGE

## Context

The `app` control plane needs persistent storage for `Host` records, `Volume` lifecycle state and encryption metadata without deploying an external database server (EP-04). Stored records include sensitive Host keys, SSH passwords and Transport passwords (C-04).

## Decision

- Use embedded SQLite through GORM compiled with the `json1` build tag, storing structured fields as JSON columns and migrating on startup via `AutoMigrate`, as described in [STORAGE](../engineering/05_STORAGE.md).
- Encrypt sensitive fields in GORM hooks using Argon2id key derivation (with a 16-byte random salt persisted in `system_settings`) and AES-256-GCM, clearing plaintext byte slices on return, as described in [SECURITY](../engineering/07_SECURITY.md#encryption).

## Code to change

- `app/internal/database/host.go` and `volume.go` register both `BeforeSave` and `BeforeUpdate` (and both `AfterSave` and `AfterUpdate`), causing double encryption or decryption during GORM update flows.
- `gorm.G[T].Updates(ctx, struct)` in `app/internal/service/service_volume.go` skips zero-value struct fields (`""` and empty slices), failing to clear `ClientHost`, `StagingPath` or `TargetPaths` during disconnect, unstage and unmount.

## Why

- Not recorded for choosing SQLite, GORM, Argon2id or AES-256-GCM specifically.

## Consequences

- Running `app` requires only one writable path for SQLite (or in-memory DSN for testing) plus `database.encryptionKey`.
- Losing the SQLite file or `encryptionKey` renders stored credentials unrecoverable.
- Schema changes beyond additive columns require manual migration steps because there are no versioned SQL migration files.
