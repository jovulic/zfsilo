This file describes ZFSilo's persistence store. It covers what it holds, how data is encrypted and shaped, how schema changes apply, and how data is kept and recovered.

## At a glance

ZFSilo keeps all control-plane state in a single embedded SQLite database accessed through GORM with the `json1` build tag. Only `app` opens or writes the database (EP-01, EP-04).

| Store | Built on | Holds | Written by |
| --- | --- | --- | --- |
| Primary database | [SQLite and GORM](../decisions/0005-sqlite-gorm-field-encryption.md) | `hosts`, `volumes` and `system_settings` tables | `app` |

The `csi` binary holds no local database or state files and reads or writes solely through `app` (EP-01).

## SQLite

SQLite stores three tables whose structured nested fields use JSON columns via GORM `datatypes`.

The `hosts` table stores registered [Hosts](03_DOMAIN.md#cluster). Example rows use the cluster example world.

| `id` | `name` | `role` | `connection` | `identifiers` | `by_config` |
| --- | --- | --- | --- | --- | --- |
| `hst_give` | `hosts/hst_give` | `{"type":"SERVER","server":{"endpoint":"give"}}` | `{"type":"REMOTE","remote":{...}}` | `["iqn...give","nqn...give"]` | `true` |
| `hst_take` | `hosts/hst_take` | `{"type":"CLIENT","client":{}}` | `{"type":"REMOTE","remote":{...}}` | `["iqn...take","nqn...take"]` | `true` |

The `volumes` table stores provisioned [Volumes](03_DOMAIN.md#storage) and their current lifecycle state.

| `id` | `name` | `dataset_id` | `mode` | `capacity_bytes` | `status` | `server_host` | `client_host` |
| --- | --- | --- | --- | --- | --- | --- | --- |
| `vol_pgdata` | `volumes/vol_pgdata` | `tank/vol_pgdata` | `FILESYSTEM` | `10737418240` | `MOUNTED` | `hosts/hst_give` | `hosts/hst_take` |
| `vol_cache` | `volumes/vol_cache` | `tank/vol_cache` | `BLOCK` | `1073741824` | `INITIAL` | `hosts/hst_give` | `` |

The `system_settings` table stores key-value metadata, currently the 16-byte random `encryption_salt` generated on first start. File-backed SQLite databases default to WAL mode with immediate write transactions. Volume lifecycle handlers run read-only lookups and host OS commands outside write transactions, committing state changes in short detached `BEGIN IMMEDIATE` transactions guarded by optimistic `update_time` checks (D-0005, D-0006). GORM lifecycle hooks encrypt secret fields before writing and decrypt them after writing or reading using an encryption key scoped per database instance (C-04). Updates select columns explicitly (all columns omitting `create_time`, or targeted mutable columns in `UpdateHost`, `UpdateVolume` and `PublishVolume` pin/unpin) to persist cleared zero-value fields while preserving creation timestamps and unrelated columns, as [D-0005](../decisions/0005-sqlite-gorm-field-encryption.md) records. Query filters on JSON fields use SQLite `json_extract` (enabled by the `json1` build tag).

## Migrations

On startup, `app` runs transactional GORM `AutoMigrate` for `system_settings` (during crypto initialization) and then for `hosts` and `volumes`. There are no separate versioned SQL migration files. Additive column changes apply automatically on restart, while destructive renames or type changes require manual migration or database recreation.

## Retention

Host and Volume records persist indefinitely until deleted through the API (C-06). No personal or payment data is stored. On startup, `SyncHosts` updates every Host declared in `app`'s configuration (`by_config = true`) and deletes previously config-managed Hosts absent from the file, skipping any Host still referenced by a Volume (C-05).

## Recovery

When `app` restarts or a Linux Host loses transient OS state (such as target exports, initiator logins or mounts), calling `SyncVolume` or `SyncVolumes` rebuilds host OS state to match SQLite (EP-05). File-backed WAL databases require a writable local directory on a local filesystem for SQLite sidecar files (`-wal` and `-shm`). Operators should take consistent snapshot backups rather than copying only the main database file mid-write, and retain the matching `database.encryptionKey`. Losing either the database or its encryption key prevents ZFSilo from decrypting stored credentials or reconciling existing Volumes.

## Decisions

- [D-0005 SQLite, GORM and field encryption](../decisions/0005-sqlite-gorm-field-encryption.md)
