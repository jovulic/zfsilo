# storage Specification

## Purpose
Embedded SQLite configuration, per-database field-level encryption hooks, zero-value-safe record persistence, and API/database model conversion for Host and Volume records, as described in [STORAGE](/doc/engineering/05_STORAGE.md), [SECURITY](/doc/engineering/07_SECURITY.md#encryption), [D-0005](/doc/decisions/0005-sqlite-gorm-field-encryption.md), and [D-0013](/doc/decisions/0013-code-generation-boundaries.md).
## Requirements
### Requirement: Field-level encryption across create, update, and reload

`Host` and `Volume` database models SHALL encrypt sensitive fields (`Host.Key`, `Host.Connection.Remote.Password`, and `Volume.Transport` `ISCSI`/`NVMEOF` target and initiator passwords) exactly once before persistence (`BeforeSave`), restore plaintext in memory after persistence (`AfterSave`), and decrypt on read (`AfterFind`), as required by C-04 and described in [STORAGE](/doc/engineering/05_STORAGE.md), [SECURITY](/doc/engineering/07_SECURITY.md#encryption), and [D-0005](/doc/decisions/0005-sqlite-gorm-field-encryption.md). Duplicate `BeforeUpdate` and `AfterUpdate` hooks SHALL NOT be registered on `Host` or `Volume`.

`Host.process` and `Volume.process` SHALL snapshot the key once, compute all encrypted or decrypted field values into local variables, clone nested JSON struct pointers (`Remote`, `ISCSI`, `NVMEOF`) before writing, and assign struct fields only after every crypto call succeeds so a partial error leaves no mixed plaintext and ciphertext state and shallow copies held elsewhere remain unaffected.

`InitCrypto(db, secret)` SHALL act as one-time startup configuration per `*gorm.DB` (before concurrent queries begin), registering an immutable `"zfsilo:crypto"` GORM plugin once via `db.Use` (including registering an empty plugin when `secret == ""`). Re-calling `InitCrypto` on an already-initialized `*gorm.DB` SHALL return an error wrapping `gorm.ErrRegistered`, leaving the existing plugin key untouched. An uninitialized `*gorm.DB` (no registered plugin) SHALL behave as plaintext passthrough.

`InitCrypto` SHALL persist a newly generated 16-byte `encryption_salt` and run `AutoMigrate(&SystemSetting{})` inside `db.Transaction(...)`, using conflict tolerance (`OnConflict{DoNothing: true}` followed by re-reading into a fresh `SystemSetting` struct) and SHALL reject any stored `encryption_salt` shorter than 16 bytes on every code path. `WireDatabase` SHALL pass `db.WithContext(ctx)` into `InitCrypto` (keeping `InitCrypto`'s signature unchanged for direct callers without a `ctx`).

`SlogContextAdapter` SHALL implement `gorm.ParamsFilter` returning `(sql, nil)` so SQL trace logs never interpolate `encryption_salt` or unencrypted credentials, and SHALL skip invoking `fc()` only when the event hits the disabled `DEBUG` branch so `ERROR` and slow-query `WARN` logs retain parameterized SQL and row counts.

`SyncHosts` SHALL load only `id` for existence checks and `id`, `name` for deletion scans so `AfterFind` decryption never blocks overwriting or deleting Config-managed Hosts whose stored secrets cannot be decrypted.

#### Scenario: Host create, consecutive updates, and reload preserve single encryption
- **WHEN** a `Host` with non-empty `Key` and `Connection.Remote.Password` is created, updated multiple times via GORM, and reloaded from SQLite
- **THEN** raw SQLite columns store Base64 ciphertext distinct from the plaintext values, the in-memory `Host` retains plaintext after each save, shallow copies of `Connection.Data()` taken before save remain unmodified, and every reload via `AfterFind` decrypts back to the latest plaintext values without error

#### Scenario: Volume create, consecutive updates, and reload preserve single encryption for iSCSI and NVMe-oF
- **WHEN** a `Volume` with populated `Transport.ISCSI` or `Transport.NVMEOF` target and initiator passwords is created, updated multiple times via GORM, and reloaded from SQLite
- **THEN** raw SQLite `transport` JSON contains ciphertext instead of any plaintext password, the in-memory `Volume` retains plaintext after each save, shallow copies of `Transport.Data()` taken before save remain unmodified, and every reload decrypts all target and initiator passwords cleanly

#### Scenario: Partial crypto failure leaves struct fields unchanged
- **WHEN** `Host.AfterFind` or `Volume.AfterFind` loads a row where one encrypted field contains valid ciphertext and another contains corrupt ciphertext
- **THEN** decryption returns an error and leaves the valid field unmutated rather than mixing plaintext and ciphertext on the struct

#### Scenario: SyncHosts encrypts updates and recovers undecryptable stored secrets
- **WHEN** `SyncHosts` updates or deletes an existing Config-managed Host whose stored `Key` or `Connection.Remote.Password` is changed or holds undecryptable ciphertext
- **THEN** `AfterFind` does not block the sync, updated raw SQLite `key` and `connection` columns contain ciphertext instead of plaintext, and reloading returns the updated plaintext secret

#### Scenario: Encryption keys are isolated per database instance and reject re-initialization
- **WHEN** two separate SQLite databases are initialized with different encryption secrets (or one with `""`), or `InitCrypto` is called a second time on the same `*gorm.DB`
- **THEN** writes and reads on each database use only that database's immutable key without affecting the other instance, and the second `InitCrypto` call returns `gorm.ErrRegistered` without altering the active key

#### Scenario: Truncated encryption salt is rejected and concurrent salt init converges
- **WHEN** `InitCrypto` runs with a non-empty secret against a pre-existing `encryption_salt` shorter than 16 bytes, or two `*gorm.DB` handles initialize the same fresh file-backed database concurrently
- **THEN** the short salt is rejected with an error without registering a key, and concurrent initialization converges on the same 16-byte salt with zero errors

#### Scenario: SlogContextAdapter strips bind parameters and skips fc only on disabled DEBUG
- **WHEN** `SlogContextAdapter.ParamsFilter` processes a query with bind parameters, or `Trace` runs with `DEBUG` disabled for a normal query, a non-`ErrRecordNotFound` error, and a slow query
- **THEN** `ParamsFilter` returns `(sql, nil)`, `Trace` skips calling `fc()` on the normal query, and `Trace` invokes `fc()` and logs parameterized SQL on the error and slow-query warning

### Requirement: Zero-value field persistence, pinned ServerHost, and missing-row safety

`SyncHosts` and Volume lifecycle transition handlers SHALL persist zero-value fields (`""`, `false`, empty slices, and empty JSON values) using full-column updates that omit `create_time` (`Select("*").Omit("create_time").Updates(...)`), preserving `CreateTime` and refreshing `UpdateTime` ([STORAGE](/doc/engineering/05_STORAGE.md), [D-0005](/doc/decisions/0005-sqlite-gorm-field-encryption.md), C-06, J-01, J-03). `UpdateHost` SHALL run inside `s.database.WithContext(ctx).Transaction(...)` using a scratch `*zfsilov1.Host` populated from `ConvertHostConnectionFromDBToAPI`, `hostdb.Identifiers`, and `hostdb.Key`, copying back only fields present in `req.Msg.Host.GetFields()`, and updating only the mutable columns present in `req.Msg.Host.GetFields()` (`connection`, `identifiers`, `key`) via `Select` for `Updates(ctx, hostdb)` (skipping `Updates` when no mutable fields are provided) so unrecognized or partial `Role` and `Connection` JSON remain untouched while cleared mutable fields persist and `CreateTime` is preserved. Record updates SHALL NOT fall back to an unhooked insert when no row matches the primary key.

`UnpublishVolume` SHALL NOT clear `volumedb.ServerHost`, and `PublishVolume` SHALL reject with `connect.CodeInvalidArgument` any attempt to publish an `INITIAL` Volume with a non-empty `ServerHost` to a different `SERVER` Host, keeping `ServerHost` pinned per C-06 and [D-0006](/doc/decisions/0006-volume-lifecycle-and-reconciliation.md).

`DeleteHost` and `DeleteVolume` SHALL select only non-secret columns (`id`, `name` for `DeleteHost` and `id`, `status`, `server_host`, `dataset_id`, `update_time` for `DeleteVolume`) so corrupt or stale-key ciphertext never blocks deletion. `DeleteHost` SHALL execute its `First`, Volume-reference `Count` (enforcing C-05), and `Delete` inside a single `s.database.WithContext(ctx).Transaction(...)` after acquiring `HostCoordinator.BeginDelete("hosts/" + req.Msg.Id)` (released on return), mapping `rowsAffected == 0` to `connect.CodeNotFound`. When `ServerHost == ""`, `DeleteVolume` SHALL delete directly in one short `BEGIN IMMEDIATE` transaction; when `ServerHost != ""`, `DeleteVolume` SHALL use the narrow non-secret `Select` in both Phase 1 and Tx 2.

Every `Updates` call in `HostService` and `VolumeService` (including `PublishVolume`'s `Select("server_host")` pin and confirmed-absence unpin updates) SHALL check `rowsAffected == 0` and return `NotFound` (`gorm.ErrRecordNotFound` inside transactions, mapped to `connect.CodeNotFound` by all handlers including `UnpublishVolume`, `UnstageVolume`, and `UnmountVolume`) without executing OS mutations. `VolumeService` lifecycle handlers SHALL perform read-only Phase 1 lookups directly on `s.database` (outside `BEGIN IMMEDIATE`) before executing OS commands and SHALL re-verify `current.UpdateTime.Equal(expectedUpdateTime)` inside detached Tx 2 `BEGIN IMMEDIATE` (`context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`), returning `connect.CodeNotFound` if concurrently deleted or `connect.CodeAborted` if concurrently modified. `UnstageVolume` SHALL also preserve `connect.CodeOf(err)` before falling back to `connect.CodeInternal`.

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

### Requirement: Transactional Volume update preserving server-managed fields and transport metadata

`UpdateVolume` SHALL execute its `First`, update application (using a scratch `*zfsilov1.Volume` populated from `ConvertFromJSONToStruct`, `volumedb.CapacityBytes`, and `ConvertVolumeOptionsFromDBToAPI` rather than round-tripping through `FromDBToAPI`/`FromAPIToDB`), and update inside a single `s.database.WithContext(ctx).Transaction(...)`, updating only `struct`, `capacity_bytes`, and `options` via `Select("struct", "capacity_bytes", "options").Updates(ctx, volumedb)` ([API](/doc/engineering/04_API.md#writes), [STORAGE](/doc/engineering/05_STORAGE.md), C-04, C-06, J-04, J-05). SQLite SHALL NOT rewrite `transport` or lifecycle columns, `UpdateTime` SHALL be refreshed, and `rowsAffected == 0` SHALL return `NotFound`.

`UpdateVolume` and `UpdateHost` responses SHALL be converted from the persisted database record so `update_time` reflects the persisted timestamp.

#### Scenario: Updating a published Volume preserves Transport metadata and credentials
- **WHEN** `UpdateVolume` updates `capacity_bytes`, `struct`, or `options` on a Volume with populated `ISCSI` or `NVMEOF` `Transport` metadata and passwords
- **THEN** all `Transport` fields and server-managed lifecycle fields remain intact in SQLite without rewriting the `transport` column, passwords remain encrypted at rest and decrypt cleanly on reload, and the API response carries the persisted `update_time`

#### Scenario: Clearing Volume options persists JSON array []
- **WHEN** `UpdateVolume` supplies an empty `options` list on a Volume that previously had options
- **THEN** SQLite stores `"[]"` in the `options` column and subsequent reads return no options

### Requirement: SQLite connection configuration and transaction query hygiene

`WireDatabase` SHALL validate the configured SQLite DSN (rejecting empty, whitespace-only, empty-path/`pos == 0`, `#fragment` URIs, non-lowercase `file:` URI prefixes, malformed URL query strings, empty-valued pragma parameters `_busy_timeout`/`_timeout`/`_journal_mode`/`_journal`/`_foreign_keys`/`_fk`/`_txlock`, duplicate pragma keys, and conflicting canonical+alias pairs), preserve non-empty caller-supplied DSN text and ordering verbatim, and append missing defaults `_busy_timeout=5000`, `_journal_mode=WAL`, `_txlock=immediate`, and `_foreign_keys=on` using `?` when no query exists, no separator when ending in `?` or `&`, or `&` otherwise (EP-04, [STORAGE](/doc/engineering/05_STORAGE.md), [D-0005](/doc/decisions/0005-sqlite-gorm-field-encryption.md)). `_foreign_keys=on` enforces declared SQLite foreign keys only; application checks enforce C-05.

For in-memory SQLite DSNs (`base == ":memory:"`, exact lowercase `file::memory:` prefix, or exact lowercase `file:` prefix with parsed `mode=memory` case-insensitively), `WireDatabase` SHALL call `sqlDB.SetMaxOpenConns(1)` immediately after `gorm.Open`, before `InitCrypto` and `AutoMigrate`.

`WireDatabase` SHALL wrap startup `AutoMigrate(&Volume{}, &Host{})` in `db.WithContext(ctx).Transaction(...)`. If `InitCrypto` or `AutoMigrate` fails after `gorm.Open`, `WireDatabase` SHALL close the underlying `*sql.DB` before returning the error.

`app` SHALL pass request context via `.WithContext(ctx)` into `Transaction(...)` calls (or a detached 5-second `context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)` for post-OS lifecycle commit and unpin transactions so caller cancellation cannot orphan completed OS state), and transaction-scoped Host lookups (`VolumeService.loadHost` in `PublishVolume`'s pin and commit transactions and `ConnectVolume`'s commit transaction) SHALL query the active transaction handle (`tx`) while non-transactional `getExecutorForHost` lookups query `s.database`.

#### Scenario: File-backed DSN receives SQLite concurrency and integrity defaults
- **WHEN** `WireDatabase` opens a file-backed SQLite path without query parameters
- **THEN** SQLite runs with `journal_mode=wal`, `busy_timeout=5000`, `foreign_keys=1`, and `BEGIN IMMEDIATE` transactions, allowing concurrent short DB-only writes without `SQLITE_BUSY` errors

#### Scenario: Caller-supplied DSN parameters are preserved verbatim
- **WHEN** `WireDatabase` opens a DSN that specifies non-empty `_busy_timeout`, `_timeout`, `_journal_mode`, `_journal`, `_foreign_keys`, `_fk`, or `_txlock` (without supplying both a canonical name and its alias)
- **THEN** caller-supplied text and ordering are preserved verbatim, live `PRAGMA` queries reflect the caller's values, and defaults are appended only for omitted parameters

#### Scenario: Invalid, empty-valued, duplicate, conflicting, uppercase-file, or fragment DSN is rejected
- **WHEN** `WireDatabase` is called with `""`, `"   "`, `"?_busy_timeout=1000"`, `"app.db#frag"`, `"FILE::MEMORY:"`, `"FILE:mydb?mode=memory"`, malformed query encoding, an empty pragma value such as `"app.db?_foreign_keys="` or `"app.db?_fk="`, duplicate pragma keys such as `"app.db?_foreign_keys=off&_foreign_keys=on"` or `"app.db?_txlock=deferred&_txlock=immediate"`, or conflicting canonical+alias keys such as `"app.db?_foreign_keys=on&_fk=off"`
- **THEN** `WireDatabase` returns a non-nil error without opening a misconfigured database

#### Scenario: In-memory DSN caps open connections before init and avoids transaction deadlock
- **WHEN** `WireDatabase` opens an in-memory DSN (`:memory:`, `:memory:?cache=shared`, `file::memory:?cache=shared`, or `file:name?mode=memory&cache=shared`)
- **THEN** the underlying `*sql.DB` has `MaxOpenConns` set to `1` before `InitCrypto` and `AutoMigrate`, no database files are created on disk, and `VolumeService` lifecycle transactions that call `VolumeService.loadHost` using `tx` complete without self-deadlock

### Requirement: Host and Volume model conversion safety and optional field semantics

`HostConverter` SHALL allocate `database.HostConnectionLocal` when converting `LOCAL` Host connections (preventing nil-pointer dereference) and SHALL map empty, unrecognized, or nil-nested-struct database `HostConnection` and `HostRole` values to `nil` API pointers ([D-0003](/doc/decisions/0003-cli-wrapping-and-configfs.md), [D-0013](/doc/decisions/0013-code-generation-boundaries.md), J-01).

`ConvertFromStructToJSON(nil)` SHALL return `(nil, nil)`. `ConvertFromJSONToStruct` SHALL return `(nil, nil)` for empty, whitespace-only, or `"null"` `datatypes.JSON`, round-trip `{}` and populated JSON objects, and return an error for malformed JSON.

`VolumeConverter.FromDBToAPI` SHALL emit `nil` for optional `Volume` fields `ServerHost`, `ClientHost`, and `StagingPath` when empty (`""`), and SHALL emit `nil` for optional `Volume.Transport` when `Type` is empty, `UNSPECIFIED`, or unrecognized (without requiring nested `ISCSI`/`NVMEOF` pointers to be non-nil), while keeping `Sparse` as a non-nil `*bool` ([API](/doc/engineering/04_API.md), J-02).

`ConvertVolumeOptionsFromAPIToDB` SHALL initialize a non-nil `database.VolumeOptionList` (`make(..., 0, len(source))`) and skip `nil` items so empty or `nil` inputs marshal as JSON `"[]"` rather than `"null"`.

#### Scenario: Local and remote Host connections convert without panic
- **WHEN** `HostConverter` round-trips a `Host` with `LOCAL` (`RunAsRoot: true` and `false`) or `REMOTE` connection details
- **THEN** conversion succeeds without panic and preserves all connection fields

#### Scenario: Unset, unknown, or nil-nested Host connection or role maps to nil
- **WHEN** `HostConverter.FromDBToAPI` converts a `Host` whose `Connection.Type` or `Role.Type` is empty, unrecognized, or paired with a `nil` nested pointer
- **THEN** the resulting API `Connection` or `Role` field is `nil`

#### Scenario: Initial Volume converts optional fields to nil while keeping Sparse populated
- **WHEN** `VolumeConverter.FromDBToAPI` converts an `INITIAL` `Volume` with `Struct: nil`, empty `ServerHost`, `ClientHost`, `StagingPath`, and empty, `UNSPECIFIED`, or unrecognized `Transport`
- **THEN** `Struct`, `ServerHost`, `ClientHost`, `StagingPath`, and `Transport` are `nil` in the API message, while `Sparse` is a non-nil `*bool`

#### Scenario: Populated Volume optional fields convert to non-nil pointers
- **WHEN** `VolumeConverter.FromDBToAPI` converts a `Volume` with non-empty `ServerHost`, `ClientHost`, `StagingPath`, and `ISCSI` or `NVMEOF_TCP` `Transport` (even if the nested `ISCSI`/`NVMEOF` struct pointer is `nil`)
- **THEN** each optional field is returned as a non-nil pointer holding the matching value

#### Scenario: JSON struct converter handles nil, empty, null, empty object, populated, and malformed inputs
- **WHEN** `ConvertFromStructToJSON(nil)` is called, or `ConvertFromJSONToStruct` is called with `nil`, `""`, whitespace, `"null"`, `"{}"`, a populated object, and malformed JSON
- **THEN** `ConvertFromStructToJSON(nil)` and empty/whitespace/`"null"` inputs return `(nil, nil)`, `"{}"` and populated objects round-trip as non-nil `*structpb.Struct`, and malformed JSON returns an error

#### Scenario: Empty or nil Volume options convert to non-nil empty list marshaling as []
- **WHEN** `ConvertVolumeOptionsFromAPIToDB` is called with `nil`, an empty slice, or a slice containing only `nil` items
- **THEN** it returns a non-nil empty `VolumeOptionList` that marshals to JSON `"[]"`

