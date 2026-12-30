## Why

Embedded SQLite persistence and model converters in `app` contain defects that corrupt stored credentials, silently drop cleared fields, wipe Volume Transport metadata, risk SQLite lock failures and stale overwrites, and panic or emit invalid API fields on common inputs. Fixing these now establishes reliable encrypted storage and conversion before subsequent lifecycle, sync, and host-hardening changes build on them (C-04, C-05, C-06, EP-04, D-0003, D-0005, D-0006, D-0013).

## What Changes

- Remove duplicate `BeforeUpdate` and `AfterUpdate` hooks on `Host` and `Volume`, scope derived keys per `*gorm.DB` via a one-time immutable GORM plugin (`InitCrypto` rejects re-initialization), stage field encryption atomically in local variables with cloned nested struct pointers, harden `encryption_salt` creation (`OnConflict` plus 16-byte minimum on every path), and strip SQL bind parameters in `SlogContextAdapter` via `ParamsFilter` while preserving SQL diagnostics for `ERROR` and slow-query `WARN` logs (C-04, D-0005).
- Replace struct-based `Updates(...)` calls in `SyncHosts` and Volume lifecycle handlers with `Select("*").Omit("create_time").Updates(...)`, check `rowsAffected == 0` as `NotFound` across update and delete handlers (including mapping `gorm.ErrRecordNotFound` in `UnpublishVolume`, `UnstageVolume`, and `UnmountVolume`), wrap `UpdateHost`, `DeleteHost` (C-05), and `UpdateVolume` inside transactions, update `UpdateHost` (selecting only the mutable columns present among `connection`, `identifiers`, and `key`, skipping the `UPDATE` when none are provided) and `UpdateVolume` (`Select("struct", "capacity_bytes", "options")`) via scratch API structs (preserving unrecognized/partial `Host` `Role` or `Connection` JSON, Volume `Transport`, and server-managed fields), select only non-secret columns in `DeleteHost` (`id`, `name`) and `DeleteVolume` (`id`, `status`, `server_host`, `dataset_id`) so corrupt ciphertext never blocks deletion, map update responses from persisted records, pin `ServerHost` end-to-end by deleting `volumedb.ServerHost = ""` in `UnpublishVolume` and rejecting repinning to a different `SERVER` Host in `PublishVolume` (C-06, D-0006), and fix `SyncHosts` (hooks on updated record, `Select("id")` and `Select("id", "name")` to skip unnecessary `AfterFind`, transactional Volume-reference `Count` error handling for C-05) (C-04, D-0005, J-01, J-03, J-04, J-05).
- Configure SQLite DSN defaults (`_busy_timeout=5000`, `_journal_mode=WAL`, `_txlock=immediate`, `_foreign_keys=on`) in `WireDatabase` while rejecting empty-valued pragma parameters, duplicate pragma keys, conflicting canonical+alias pairs, non-lowercase `file:` URI prefixes, and `#fragment` URIs and preserving non-empty caller parameters verbatim; cap in-memory DSNs (exact lowercase `file:` prefix) to `SetMaxOpenConns(1)` immediately after open; pass `db.WithContext(ctx)` into `InitCrypto`; wrap startup `AutoMigrate` for `system_settings`, `hosts`, and `volumes` in transactions; close `*sql.DB` on init errors; pass `.WithContext(ctx)` to all `Transaction(...)` calls; and pass `tx` into `VolumeService.getExecutorForHost` inside transactions (EP-04, D-0005).
- Fix `HostConverter` (`LOCAL` allocation and mapping empty, unknown, or nil-nested-struct `Connection`/`Role` to `nil`) and `VolumeConverter` (nil/empty/`"null"` `Struct`, `nil` for empty optional `ServerHost`/`ClientHost`/`StagingPath` and empty/`UNSPECIFIED`/unknown `Transport`, non-nil empty `VolumeOptionList` marshaling as `"[]"`), remove unused `VolumeOptionList.Value` and `VolumeOptionList.Scan`, and regenerate Goverter output (D-0003, D-0013, J-01, J-02).
- Update [STORAGE](/doc/engineering/05_STORAGE.md) (including WAL writable local-directory requirement), [SECURITY](/doc/engineering/07_SECURITY.md) (SQL trace bind-parameter redaction), and [D-0005](/doc/decisions/0005-sqlite-gorm-field-encryption.md) (removing `D-0005`'s resolved `Code to change` items), remove the resolved `dest.Local` bullet from [D-0003](/doc/decisions/0003-cli-wrapping-and-configfs.md), and remove the resolved `UnpublishVolume` bullet from [D-0006](/doc/decisions/0006-volume-lifecycle-and-reconciliation.md).

## Capabilities

### New Capabilities

- `storage`: Embedded SQLite configuration, per-database field-level encryption hooks, zero-value-safe record persistence, and API/database model conversion for Host and Volume records.

### Modified Capabilities

None.

## Impact

- Database and wiring: `app/internal/database/{crypto,host,logger,volume,wire}.go` and tests (`app/internal/database/crypto_test.go`, `app/internal/database/export_test.go`, new `app/internal/database/logger_test.go`, new `app/internal/database/wire_test.go`).
- Converters: `app/internal/converter/iface/{converter,host,volume}.go`, Goverter-regenerated `app/internal/converter/impl/volume.go` (`impl/host.go` regenerated with no diff), and tests (new `app/internal/converter/host_test.go`, expanded `app/internal/converter/volume_test.go`).
- Persistence callers: `app/main_app.go`, `app/internal/service/{service_host,service_volume}.go`, and new tests (`app/main_app_test.go`, `app/internal/service/{service_test,service_host_test,service_volume_test,export_test}.go`).
- Documents: [STORAGE](/doc/engineering/05_STORAGE.md), [SECURITY](/doc/engineering/07_SECURITY.md), [D-0003](/doc/decisions/0003-cli-wrapping-and-configfs.md), [D-0005](/doc/decisions/0005-sqlite-gorm-field-encryption.md), and [D-0006](/doc/decisions/0006-volume-lifecycle-and-reconciliation.md).
- No Protobuf schema changes, no Wire graph changes, and no Alloy model changes ([volume-lifecycle.als](/doc/engineering/models/volume-lifecycle.als) models lifecycle state transitions and Host referential safety, not SQLite persistence or converters).
