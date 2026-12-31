# D-0005 SQLite, GORM and field encryption

**Status:** DECIDED
**Area:** STORAGE

## Context

The `app` control plane needs persistent storage for `Host` records, `Volume` lifecycle state and encryption metadata without deploying an external database server (EP-04). Stored records include sensitive Host keys, SSH passwords and Transport passwords (C-04).

## Decision

- Use embedded SQLite through GORM compiled with the `json1` build tag, storing structured fields as JSON columns and running transactional `AutoMigrate` on startup, as described in [STORAGE](../engineering/05_STORAGE.md). Transactional `AutoMigrate` prevents concurrent startup DDL races, and SQLite ignores GORM's `RunWithoutForeignKey` toggle inside an active transaction, which is safe while no declared foreign keys exist.
- Append default query parameters directly to the raw DSN (`_busy_timeout=5000`, `_journal_mode=WAL`, `_txlock=immediate` for `BEGIN IMMEDIATE`, and `_foreign_keys=on`) while preserving caller parameters verbatim. Reject empty pragma values, duplicate pragma keys, conflicting canonical and alias keys, non-lowercase `file:` URI prefixes (matching `go-sqlite3`'s case-sensitive check), or URI fragments. Cap in-memory DSNs (requiring exact lowercase `file:` for URI forms) to a single open connection before initialization. Note `_foreign_keys=on` enforces declared SQLite foreign keys only, while application transactions enforce C-05.
- Encrypt sensitive fields in single-pass GORM `BeforeSave`, `AfterSave` and `AfterFind` hooks (without `BeforeUpdate` or `AfterUpdate`) using Argon2id key derivation (with a random salt of at least 16 bytes persisted in `system_settings` via conflict-safe insert) and AES-256-GCM, clearing plaintext byte slices on return, as described in [SECURITY](../engineering/07_SECURITY.md#encryption).
- Scope the derived key per `*gorm.DB` through a one-time immutable `gorm.Plugin` (`InitCrypto` rejects re-initialization). Stage field mutations atomically in local variables with cloned nested struct pointers so partial errors never mix plaintext and ciphertext.
- Strip SQL trace bind parameters via `gorm.ParamsFilter` while retaining parameterized SQL on error and slow-query warning logs.
- Persist zero-value updates through `Select("*").Omit("create_time").Updates(...)` (and explicit targeted-column `Select` in `UpdateHost`, `UpdateVolume` and `PublishVolume` `server_host` pin/unpin) while checking `rowsAffected == 0`, preserving `create_time` and unrelated or unrecognized columns while avoiding `db.Save` upserts.

## Why

- Not recorded for choosing SQLite, GORM, Argon2id or AES-256-GCM specifically.
- Raw DSN defaults apply consistently to every pooled connection without reordering caller text, and `_txlock=immediate` avoids read-to-write upgrade lock errors in WAL mode.
- Capping in-memory DSNs to one open connection avoids split anonymous databases and shared-cache locking errors.
- A one-time immutable plugin matches startup-only key loading while isolating separate database handles cleanly.
- `Select("*").Omit("create_time").Updates(...)` persists cleared fields, runs struct encryption hooks on the updated value, preserves creation timestamps and never performs unhooked inserts.
- `ParamsFilter` keeps encryption salts and unencrypted credentials out of structured SQL logs without losing error or slow-query diagnostics.

## Options considered

- **Post-open `PRAGMA` statements or `url.Values.Encode()` DSN rewriting.** Rejected because per-connection pragmas miss pooled connections, `_txlock=immediate` cannot be set by a `PRAGMA`, and `Encode()` reorders or re-encodes caller parameters.
- **`db.Save` or column-map updates.** Rejected because GORM's `Save` falls back to an unhooked `Create` on zero affected rows (risking plaintext inserts), and column maps bypass struct encryption hooks.
- **Package-global encryption key or mutable runtime key rotation.** Rejected because global state leaks across database instances and secret rotation already requires restarting `app`.

## Consequences

- Running `app` requires a writable local directory on a local filesystem for SQLite WAL sidecar files (`-wal` and `-shm`), or an in-memory DSN for testing, plus `database.encryptionKey`.
- If a write fails after `BeforeSave` encrypts fields in place, GORM skips `AfterSave` and the in-memory struct remains encrypted, so callers discard failed structs immediately.
- `_txlock=immediate` acquires write locks at transaction start, so Volume lifecycle handlers run read-only lookups and host OS commands outside write transactions and commit state changes in short detached `BEGIN IMMEDIATE` transactions (D-0006).
- With `SetMaxOpenConns(1)` on `app/config.json`'s `file::memory:?cache=shared` DSN, concurrent reads also block for the full duration of an active write transaction.
- Losing the SQLite file or `encryptionKey` renders stored credentials unrecoverable.
- Schema changes beyond additive columns require manual migration steps because there are no versioned SQL migration files.
