## MODIFIED Requirements

### Requirement: Zero-value field persistence, pinned ServerHost, and missing-row safety

`SyncHosts` and Volume lifecycle transition handlers SHALL persist zero-value fields (`""`, `false`, empty slices, and empty JSON values) using full-column updates that omit `create_time` (`Select("*").Omit("create_time").Updates(...)`), preserving `CreateTime` and refreshing `UpdateTime` ([STORAGE](/doc/engineering/05_STORAGE.md), [D-0005](/doc/decisions/0005-sqlite-gorm-field-encryption.md), C-06, J-01, J-03). `UpdateHost` SHALL run inside `s.database.WithContext(ctx).Transaction(...)` using a scratch `*zfsilov1.Host` populated from `ConvertHostConnectionFromDBToAPI`, `hostdb.Identifiers`, and `hostdb.Key`, copying back only fields present in `req.Msg.Host.GetFields()`, and updating only the mutable columns present in `req.Msg.Host.GetFields()` (`connection`, `identifiers`, `key`) via `Select` for `Updates(ctx, hostdb)` (skipping `Updates` when no mutable fields are provided) so unrecognized or partial `Role` and `Connection` JSON remain untouched while cleared mutable fields persist and `CreateTime` is preserved. Record updates SHALL NOT fall back to an unhooked insert when no row matches the primary key.

`UnpublishVolume` SHALL NOT clear `volumedb.ServerHost`, and `PublishVolume` SHALL reject with `connect.CodeInvalidArgument` any attempt to publish an `INITIAL` Volume with a non-empty `ServerHost` to a different `SERVER` Host, keeping `ServerHost` pinned per C-06 and [D-0006](/doc/decisions/0006-volume-lifecycle-and-reconciliation.md).

`DeleteHost` and `DeleteVolume` SHALL select only non-secret columns (`id`, `name` for `DeleteHost` and `id`, `status`, `server_host`, `dataset_id`, `update_time` for `DeleteVolume`) so corrupt or stale-key ciphertext never blocks deletion. `DeleteHost` SHALL execute its `First`, Volume-reference `Count` (enforcing C-05), and `Delete` inside a single `s.database.WithContext(ctx).Transaction(...)` after acquiring `HostCoordinator.BeginDelete("hosts/" + req.Msg.Id)` (released on return), mapping `rowsAffected == 0` to `connect.CodeNotFound`. When `ServerHost == ""`, `DeleteVolume` SHALL delete directly in one short `BEGIN IMMEDIATE` transaction; when `ServerHost != ""`, `DeleteVolume` SHALL use the narrow non-secret `Select` in both Phase 1 and Tx 2.

Every `Updates` call in `HostService` and `VolumeService` SHALL check `rowsAffected == 0` and return `NotFound` (`gorm.ErrRecordNotFound` inside transactions, mapped to `connect.CodeNotFound` by all handlers including `UnpublishVolume`, `UnstageVolume`, and `UnmountVolume`) without executing OS mutations. `VolumeService` lifecycle handlers SHALL perform read-only Phase 1 lookups directly on `s.database` (outside `BEGIN IMMEDIATE`) before executing OS commands and SHALL re-verify `current.UpdateTime.Equal(expectedUpdateTime)` inside detached Tx 2 `BEGIN IMMEDIATE` (`context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`), returning `connect.CodeNotFound` if concurrently deleted or `connect.CodeAborted` if concurrently modified. `UnstageVolume` SHALL also preserve `connect.CodeOf(err)` before falling back to `connect.CodeInternal`.

`SyncHosts` SHALL check and return any error from its Volume-reference `Count` query and SHALL execute the reference check and `Delete` inside `db.WithContext(ctx).Transaction(...)` (C-05).

#### Scenario: Volume lifecycle clears optional string and slice fields
- **WHEN** a `Volume` update via `Select("*").Omit("create_time").Updates(...)` clears `ClientHost`, `StagingPath`, or removes the final entry from `TargetPaths`
- **THEN** SQLite persists empty string or empty JSON slice values rather than retaining the previous values, and subsequent reads reflect the cleared fields

#### Scenario: ServerHost stays pinned across UnpublishVolume and PublishVolume
- **WHEN** `UnpublishVolume` transitions a `PUBLISHED` Volume back to `INITIAL` and `PublishVolume` is subsequently called with a different `SERVER` Host
- **THEN** `UnpublishVolume` persists `Transport` as `UNSPECIFIED` and `Status` as `INITIAL` while keeping `ServerHost` pinned, and `PublishVolume` rejects the different `SERVER` Host with `InvalidArgument`

#### Scenario: Host updates persist cleared fields and preserve unrecognized Role or Connection JSON
- **WHEN** `UpdateHost` or `SyncHosts` clears `Host.Key` or `Host.Identifiers` or sets `RunAsRoot` to `false` on an existing `Host`, or `UpdateHost` updates only `key` on a `Host` carrying unrecognized `Role` or `Connection` JSON
- **THEN** the zeroed values are persisted in SQLite, `CreateTime` remains unchanged from creation, `UpdateTime` is refreshed, and unrecognized `Role` and `Connection` JSON columns remain unchanged

#### Scenario: Deleting a Host or INITIAL Volume succeeds when ciphertext is corrupt
- **WHEN** `DeleteHost` deletes an unreferenced `Host` with corrupt `key` or `connection` ciphertext, or `DeleteVolume` deletes an `INITIAL` `Volume` (`ServerHost == ""`) with corrupt `transport` ciphertext
- **THEN** `AfterFind` does not block deletion and the row is deleted without error

#### Scenario: Updating or deleting a missing primary key returns NotFound and inserts no row
- **WHEN** `UpdateHost`, `DeleteHost`, `UpdateVolume`, or a lifecycle `Updates` call targets a `Host` or `Volume` ID that does not exist in SQLite
- **THEN** zero rows are affected, no new (unhooked or plaintext) row is inserted, and `HostService`/`VolumeService` return `NotFound` before executing OS commands

#### Scenario: Host deletion enforces C-05 atomically
- **WHEN** `SyncHosts` or `HostService.DeleteHost` checks a Host and the Volume-reference `Count` runs inside a transaction returning either a non-zero count or a database error
- **THEN** the Host is not deleted, and any query error is returned
