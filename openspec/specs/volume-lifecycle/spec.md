# volume-lifecycle Specification

## Purpose
Five-state Volume lifecycle invariants, three-tier in-memory locking, separated SQLite commits and host OS execution, CSI node verification and transport preservation, and VolumeSyncer reconciliation, as described in [DOMAIN](/doc/engineering/03_DOMAIN.md#lifecycle), [API](/doc/engineering/04_API.md#writes), [STORAGE](/doc/engineering/05_STORAGE.md#sqlite), [TRANSPORTS](/doc/engineering/11_TRANSPORTS.md#reconciliation), [CSI](/doc/engineering/12_CSI.md), and [D-0006](/doc/decisions/0006-volume-lifecycle-and-reconciliation.md).

## Requirements
### Requirement: Separated SQLite writes, per-volume/per-host locking, and optimistic commits

`VolumeService` lifecycle handlers (`DeleteVolume`, `PublishVolume`, `UnpublishVolume`, `ConnectVolume`, `DisconnectVolume`, `StageVolume`, `UnstageVolume`, `MountVolume`, `UnmountVolume`) SHALL acquire a ref-counted, context-aware in-memory lock keyed by Volume ID before Phase 1 and release it on return. `UpdateVolume`, `SyncVolume`, and each Volume processed by `SyncVolumes` SHALL acquire the same per-volume lock. `keyedLock` SHALL pre-check `ctx.Err()` before inspecting or inserting into its map, decrement `refs` (deleting on `0`) under the map mutex when `<-ctx.Done()` wins `select`, and wrap its returned unlock callback in `sync.Once`. Waiting callers whose context is canceled or expires SHALL return `connect.CodeCanceled` or `connect.CodeDeadlineExceeded` without mutating state, while operations on different Volume IDs SHALL proceed concurrently.

To prevent cross-volume host CLI races and concurrent `CLIENT` Host deletion (C-02, C-05), `app` SHALL enforce a strict deadlock-free lock order:

1. Per-volume `keyedLock`.
2. In-flight Host attachment guard (`HostCoordinator.AcquireAttach(ctx, clientHostName)` in `ConnectVolume`, waiting honoring `ctx` while `deleting` is active before incrementing `inFlight`, and released on return; `HostService.DeleteHost` calls `BeginDelete("hosts/" + req.Msg.Id)` before its SQLite transaction, failing immediately with `connect.CodeFailedPrecondition` if `inFlight > 0` and otherwise marking `deleting = true` with a deferred `release()` guard held until the transaction finishes).
3. Per-host OS lock (`HostCoordinator.LockHostOS(ctx, hostNames...)`, deduplicated and sorted lexicographically) around target and initiator CLI mutations (`PublishVolume`, `UnpublishVolume`, `ConnectVolume`, `DisconnectVolume`, `syncPublish`, `syncConnect`), never held across `WaitForDevice` or `mkfs.ext4`.

Each lifecycle handler SHALL separate SQLite writes from host OS execution (EP-05, [STORAGE](/doc/engineering/05_STORAGE.md), [D-0005](/doc/decisions/0005-sqlite-gorm-field-encryption.md), [D-0006](/doc/decisions/0006-volume-lifecycle-and-reconciliation.md)):

1. **Phase 1 (read-only lookup):** load the Volume and any participating Host records directly on `s.database` without starting a `BEGIN IMMEDIATE` write transaction (reserving `BEGIN IMMEDIATE` for `PublishVolume`'s pin/unpin writes, single-transaction `DeleteVolume` when `ServerHost == ""`, and Tx 2 commits). Validate preconditions, idempotency, and role/conflict rules, and capture `expectedUpdateTime`.
2. **OS execution (outside any SQLite transaction):** run ZFS, target, initiator, filesystem, and mount commands using check-before-mutate idempotency (checking target presence in `PublishVolume`/`UnpublishVolume`, ACL and session presence in `ConnectVolume`/`DisconnectVolume`, and `mount.IsMounted` in `StageVolume`/`UnstageVolume`/`MountVolume`/`UnmountVolume`, skipping already-completed steps such as `WaitForDevice`/`Format`/`Mount` or `Umount`).
3. **Tx 2 (short `BEGIN IMMEDIATE` commit under detached context):** once OS execution returns `err == nil`, run Tx 2 under `context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)` so caller deadline expiry right after OS completion does not orphan committed OS state. Re-read the Volume row inside `tx`, return `connect.CodeNotFound` if missing, return `connect.CodeAborted` if `!current.UpdateTime.Equal(expectedUpdateTime)`, and persist via `Select("*").Omit("create_time").Updates(ctx, volumedb)` (checking `rowsAffected == 0` -> `gorm.ErrRecordNotFound`), mapping the response from the persisted record. `DeleteVolume` SHALL instead execute narrow non-secret `Select("id", "status", "server_host", "dataset_id", "update_time")` in both Phase 1 and Tx 2 and run `Delete` (`rowsAffected == 0` -> `gorm.ErrRecordNotFound`), returning an empty response; when `ServerHost == ""`, `DeleteVolume` SHALL delete directly in one short `BEGIN IMMEDIATE` transaction.

In `PublishVolume` (`INITIAL` state), preflight validation (`getServerConnection`, `getTargetID`, `BuildExecutor`, and `zfs.VolumeExists` confirming SSH reachability via unpiped `zfs list -H -o name -- '<name>'`, treating exit `1` with `"dataset does not exist"` stderr while `ctx.Err() == nil` as `(false, nil)` and rejecting nil results, `ctx.Err() != nil`, empty/unexpected stderr, or non-zero exit codes as errors) SHALL run before pinning. Only when `newlyPinned := volumedb.ServerHost == ""` SHALL `PublishVolume` commit `Select("server_host").Updates(...)` inside a short `BEGIN IMMEDIATE` transaction (re-verifying `serverHost` exists with `SERVER` role for C-05, matches `expectedServerUpdateTime`, and `current.UpdateTime.Equal(expectedUpdateTime)`, preserving any `Transport` stored at creation such as `NVMEOF_TCP` from `csi.CreateVolume`, and updating `expectedUpdateTime`). If `!exists` and `zfs.CreateVolume` fails on a newly pinned Volume, `PublishVolume` SHALL re-check `zfs.VolumeExists`; if `checkErr == nil && !stillExists`, it SHALL unpin `ServerHost = ""` in a short detached `BEGIN IMMEDIATE` transaction guarded by `UpdateTime` and `Status == INITIAL` (checking `rowsAffected == 0`), otherwise it SHALL retain the pin (C-06). `PublishVolume`'s Tx 2 commit SHALL also re-verify `serverHost` existence, `getServerConnection`, and `expectedServerUpdateTime` (`connect.CodeAborted` on mismatch).

In `ConnectVolume`, while holding `LockHostOS`, if `checkTargetConnected` or `ConnectTarget` fails after authorization runs, `ConnectVolume` SHALL execute best-effort detached `Unauthorize` (`context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`) before unlocking and returning `CodeInternal`. In `ConnectVolume`, Tx 2 SHALL re-verify that `clientHost` still exists (`connect.CodeNotFound`), has `Role.Type == CLIENT` (`connect.CodeInvalidArgument`), and matches `clientHost.UpdateTime.Equal(expectedClientUpdateTime)` (`connect.CodeAborted`). Whenever the OS phase succeeded for `PUBLISHED -> CONNECTED` and Tx 2 aborts, `ConnectVolume` SHALL execute best-effort `DisconnectTarget` and `Unauthorize` under `LockHostOS` with a detached 5-second timeout (`context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)`) using the Phase 1 executors and IDs before returning the error.

In `UpdateVolume`, when `volumedb.Status == INITIAL && volumedb.ServerHost != ""`, `UpdateVolume` SHALL check `zfs.VolumeExists` before calling `zfs.SetProperty` and skip `zfs set` cleanly when the Zvol does not yet exist.

#### Scenario: Concurrent Volume operations do not block on SQLite during slow OS execution
- **WHEN** Volume A runs a lifecycle handler whose mock executor blocks in an OS command, and Volume B concurrently reads or updates SQLite (on both file-backed and single-connection in-memory databases)
- **THEN** Volume B completes immediately without `SQLITE_BUSY` or pool deadlock while Volume A's OS call is still in flight

#### Scenario: Same-Volume operations serialize and honor context cancellation while waiting
- **WHEN** caller 1 holds Volume A's per-volume lock in a blocked OS call and caller 2 calls a lifecycle, update, or sync RPC on Volume A with a cancelable context
- **THEN** caller 2 waits until either caller 1 releases the lock or caller 2's context cancels, returning `Canceled` or `DeadlineExceeded` without executing SQLite writes or OS commands on cancellation

#### Scenario: Host deletion is rejected while ConnectVolume is in flight and Tx 2 guards role and credential swaps
- **WHEN** `HostService.DeleteHost` is called while `ConnectVolume` holds `AcquireAttach` for that `CLIENT` Host, or the Host's `update_time` or `role` changes between `ConnectVolume` Phase 1 and Tx 2
- **THEN** `DeleteHost` returns `FailedPrecondition` immediately without deleting the Host, and `ConnectVolume` Tx 2 aborts (running best-effort `DisconnectTarget` and `Unauthorize` if OS login already succeeded) without committing a stale or non-`CLIENT` Host reference (C-02, C-05)

#### Scenario: PublishVolume pins only server_host after SSH preflight, preserves creation Transport, and unpins on confirmed Zvol absence
- **WHEN** `PublishVolume` fails `VolumeExists` on an unreachable `SERVER` Host, fails `zfs create` deterministically with `VolumeExists == false`, or fails `zfs create`/`targetcli`/`nvmetcli` ambiguously after pinning a CSI-created `NVMEOF_TCP` Volume
- **THEN** an unreachable Host leaves `ServerHost` unpinned; a confirmed `exists == false` `zfs create` failure unpins a newly pinned `ServerHost`; an ambiguous or post-Zvol failure retains `ServerHost` pinned while preserving `Transport = NVMEOF_TCP` so retrying succeeds without downgrading to `ISCSI`

#### Scenario: Caller deadline expiry after OS completion does not abort Tx 2
- **WHEN** a caller's context expires immediately after a lifecycle OS command returns `err == nil`
- **THEN** Tx 2 still commits using the detached 5-second timeout and leaves SQLite consistent with the host OS state

#### Scenario: Optimistic update_time guard rejects concurrent modification or deletion in Tx 2
- **WHEN** a Volume row's `update_time` changes (or the row is deleted) between Phase 1 and Tx 2 during a lifecycle transition
- **THEN** Tx 2 aborts without overwriting the row, returning `Aborted` on concurrent modification or `NotFound` on concurrent deletion

#### Scenario: Cross-volume operations on shared Hosts serialize host CLI mutations safely
- **WHEN** two Volumes sharing a `SERVER` or `CLIENT` Host execute `PublishVolume`/`ConnectVolume`/`Unauthorize` concurrently
- **THEN** host-level target/initiator CLI mutations serialize under `LockHostOS` in lexicographical Host order, and `nvmeof.Unauthorize` tolerates `rmdir` failure when another Volume still references `/sys/kernel/config/nvmet/hosts/<InitiatorNQN>`

### Requirement: Five-state Volume lifecycle invariants, validation order, and CSI node verification

`CreateVolume` SHALL clear any caller-supplied `ServerHost`, `ClientHost`, `StagingPath`, and `TargetPaths` while setting `Status = INITIAL` (preserving `Transport`, which `csi.CreateVolume` stores at creation time).

`VolumeService` SHALL enforce the five-state lifecycle invariants verified by [volume-lifecycle.als](/doc/engineering/models/volume-lifecycle.als) and described in [DOMAIN](/doc/engineering/03_DOMAIN.md#lifecycle) and [API](/doc/engineering/04_API.md#writes) (C-01, C-02, C-03, C-05, C-06), evaluating checks in this exact order:

- **`PublishVolume`:** (1) load Volume (`NotFound`); (2) if `IsPublished()`, succeed idempotently when `server_host` matches (or is empty on repeat) and requested `transport` matches (or is `TRANSPORT_UNSPECIFIED` on repeat), otherwise return `InvalidArgument`; (3) in `INITIAL`, reject empty `server_host` and pinned-host mismatch (`volumedb.ServerHost != "" && volumedb.ServerHost != req.Msg.ServerHost`) with `InvalidArgument` (messages free of the substring `"id"` so `csi` `isErrorID` does not rewrite them to `NotFound`); (4) load `serverHost` (`NotFound`), validate `getServerConnection(serverHost)` (`InvalidArgument`, messages free of `"id"`), compute `targetID`, build executor, and run `zfs.VolumeExists`. On `INITIAL -> PUBLISHED`, if `req.Msg.Transport == TRANSPORT_UNSPECIFIED` and `volumedb.Transport.Data().Type != VolumeTransportTypeUNSPECIFIED`, preserve `volumedb.Transport.Data().Type`; default to `ISCSI` only when both are `UNSPECIFIED` (an explicit `req.Msg.Transport` in `INITIAL` overrides).
- **`UnpublishVolume`:** check highest-to-lowest states (`IsMounted()` -> `IsStaged()` -> `IsConnected()` -> `!IsPublished()`), rejecting `CONNECTED`, `STAGED`, and `MOUNTED` with `InvalidArgument`, succeeding idempotently in `INITIAL`, preferring the persisted target ID from `Volume.Transport` (falling back to `getTargetID` when empty), and clearing `Transport` to `UNSPECIFIED` and `Status` to `INITIAL` while keeping `ServerHost` pinned (C-06).
- **`ConnectVolume`:** (1) load Volume (`NotFound`); (2) reject `!IsPublished()` (`InvalidArgument`); (3) if `IsConnected()`, succeed idempotently when `volumedb.ClientHost == req.Msg.ClientHost` or return `connect.CodeFailedPrecondition` when different without querying `hosts` (C-02, C-03); (4) in `PUBLISHED`, acquire `AcquireAttach(ctx, req.Msg.ClientHost)`, load `clientHost` (`NotFound`), validate `Role.Type == CLIENT` (`InvalidArgument`), load `serverHost`, validate non-nil nested `ISCSI`/`NVMEOF`, compute `clientID`, and build executors.
- **`DisconnectVolume`:** reject `!IsPublished()`, `IsMounted()`, and `IsStaged()` with `InvalidArgument`, succeed idempotently when `Status == PUBLISHED`, prefer the persisted initiator ID from `Volume.Transport` (falling back to `getClientID` when empty), and clear `ClientHost` and initiator transport fields while setting `Status = PUBLISHED`. Error messages SHALL reference disconnection rather than staging.
- **`StageVolume`:** canonicalize `req.Msg.StagingPath` (and stored `StagingPath`) with `path.Clean`; reject canonical `"/"`, `!IsPublished()`, `!IsConnected()`, or already staged/mounted at a different `staging_path` (`InvalidArgument`); and succeed idempotently when `IsStaged()` with matching `staging_path`.
- **`UnstageVolume`:** reject `!IsConnected()` (`INITIAL` or `PUBLISHED`) and `IsMounted()` with `InvalidArgument`, succeed idempotently when `Status == CONNECTED`, and clear `StagingPath` while setting `Status = CONNECTED`.
- **`MountVolume`:** canonicalize `req.Msg.MountPath`, stored `StagingPath`, and `TargetPaths` with `path.Clean`; reject canonical `"/"`, `!IsPublished()`, `!IsConnected()`, `!IsStaged()`, and `mount_path == staging_path` (`InvalidArgument`); succeed idempotently when `mount_path` is already present in `TargetPaths`; and run `chmod 0777` idempotently on `FILESYSTEM` mode even when `mountpoint -q` already reports mounted.
- **`UnmountVolume`:** canonicalize `req.Msg.MountPath` and `TargetPaths` with `path.Clean`; reject canonical `"/"` (`InvalidArgument`); succeed idempotently when `mount_path` is absent from `TargetPaths`, otherwise remove it and transition to `STAGED` when removing the last entry.
- **`DeleteVolume`:** check highest-to-lowest states (`IsMounted()` -> `IsStaged()` -> `IsConnected()` -> `IsPublished()`), rejecting any non-`INITIAL` Volume with `InvalidArgument`, unpublishing any lingering deterministic IQN/NQN target exports under `LockHostOS` and destroying the backing Zvol when `ServerHost != ""` before deleting the SQLite row (C-06), and checking non-secret columns only (`id`, `status`, `server_host`, `dataset_id`, `update_time`).

`getServerConnection(host)` SHALL return `(endpoint string, key string, err error)` and fail cleanly with `InvalidArgument` (without panicking or containing the substring `"id"`) when `host` is nil, `Role.Type != SERVER`, `Role.Server == nil`, or `strings.TrimSpace(host.Role.Server.Endpoint) == ""` (used in `UpdateVolume` and `VolumeSyncer` as well). All lifecycle handlers accessing `Transport.ISCSI` or `Transport.NVMEOF` SHALL check for `nil` pointers (returning `connect.CodeInternal` on missing nested structs) and clone nested structs before mutating initiator fields.

In `csi`, `csi/internal/service/error.go`'s `isErrorID` SHALL inspect `connectErr.Message()` (rather than `err.Error()`, whose `"invalid_argument"` prefix contains `"id"`). `CSIService.CreateVolume` SHALL record `"transport"` in `VolumeContext` alongside `"storage_host"`. `CSIService.ControllerPublishVolume` SHALL prefer `vol.Transport` (when non-nil and non-`UNSPECIFIED`), then `VolumeContext["transport"]` (parsed via `Parameters.Transport()`, rejecting invalid values with `InvalidArgument`), then `TRANSPORT_ISCSI`; SHALL verify `nodeID` exists via `strings.CutPrefix(nodeID, "hosts/")` and `HostService.GetHost` (mapping missing prefix, `NotFound`, or `isErrorID` to gRPC `codes.NotFound`, and any other `GetHost` failure via `mapError(err)`) before calling `PublishVolume`; SHALL map `PublishVolume` errors with `mapError(err)`; and SHALL fall back to `*vol.ServerHost` when `storage_host` is empty in `VolumeContext` (C-03).

#### Scenario: CreateVolume clears caller-supplied lifecycle fields while preserving Transport
- **WHEN** `CreateVolume` receives a request containing non-empty `server_host`, `client_host`, `staging_path`, `target_paths`, and `transport = TRANSPORT_NVMEOF_TCP`
- **THEN** the persisted `INITIAL` Volume has empty `ServerHost`, `ClientHost`, `StagingPath`, and `TargetPaths`, while preserving `Transport = NVMEOF_TCP`

#### Scenario: DisconnectVolume rejects STAGED and MOUNTED, and UnstageVolume rejects INITIAL and PUBLISHED
- **WHEN** `DisconnectVolume` is called on a `STAGED` or `MOUNTED` Volume, or `UnstageVolume` is called on an `INITIAL` or `PUBLISHED` Volume
- **THEN** each returns `InvalidArgument` without executing OS commands or modifying SQLite

#### Scenario: MountVolume rejects canonicalized mount_path equal to staging_path
- **WHEN** `MountVolume` is called with `mount_path` such as `"/mnt/stage/"` or `"/mnt/./stage"` matching the Volume's `staging_path` `"/mnt/stage"`
- **THEN** it returns `InvalidArgument` without executing mount commands or modifying SQLite

#### Scenario: PublishVolume and ConnectVolume enforce check order, roles, conflicts, and higher-state idempotency
- **WHEN** `PublishVolume` or `ConnectVolume` is called with a pinned `INITIAL` Volume and unregistered target host, an empty `server_host` on a higher-state repeat, wrong Host role, nil/empty `Role.Server.Endpoint`, conflicting `server_host`/`transport`, conflicting `client_host` (even if unregistered), or matching parameters while in `CONNECTED`, `STAGED`, or `MOUNTED`
- **THEN** pinned mismatch returns `InvalidArgument` before Host lookup, empty/wrong-role/empty-endpoint/`PublishVolume` conflicts return `InvalidArgument` (without `"id"`), `ConnectVolume` client conflicts return `FailedPrecondition` before Host lookup, and matching higher-state repeats succeed without executing OS mutations (for both `ISCSI` and `NVMEOF_TCP`)

#### Scenario: CSI ControllerPublishVolume returns NotFound for an unregistered nodeID
- **WHEN** `CSIService.ControllerPublishVolume` is called with a missing or unregistered `node_id` and empty `VolumeContext`
- **THEN** `HostService.GetHost` rejects it and `ControllerPublishVolume` returns gRPC `NotFound` without calling `PublishVolume` (C-03)

#### Scenario: Missing nested transport pointer returns error without panic
- **WHEN** a lifecycle handler or `UpdateVolume` encounters a `SERVER` Host with nil `Role.Server` or a Volume whose `Transport.Type` is `ISCSI` or `NVMEOF_TCP` with a nil nested struct pointer
- **THEN** the handler returns an error cleanly instead of panicking

### Requirement: VolumeSyncer reconciliation correctness, error propagation, and ordering

`VolumeSyncer` SHALL reconcile host OS state to match stored SQLite state without distributed undo stacks (EP-05, J-06, [TRANSPORTS](/doc/engineering/11_TRANSPORTS.md#reconciliation), [D-0006](/doc/decisions/0006-volume-lifecycle-and-reconciliation.md)):

- Read target addresses from `Host.Role.Server.Endpoint` via safe `getServerConnection(publishHost)` rather than `publishHost.Connection.Data().Remote.Address`, so `LOCAL` Hosts (with `Remote == nil`) and `REMOTE` Hosts whose SSH address differs from their data-plane endpoint reconcile cleanly without panicking.
- Reuse package-level `getTargetID` and `getClientID` helpers from `service_volume.go` (no shadowing closures).
- Share real-Linux probes via `literal.RunResult` with `VolumeService`:
  - Configfs presence (`checkTargetPublished`, `checkClientAuthorized`): run `test -d '<path>'`, treating exit `0` as `(true, nil)`, exit `1` (with `ctx.Err() == nil`) as `(false, nil)`, and any other exit code (including `126`/`127`), `result == nil`, `ExitCode == 0` with `err != nil`, or `ctx.Err() != nil` as an error.
  - iSCSI session (`checkTargetConnected` for `ISCSI`): run `iscsiadm -m session` directly without a shell pipe, splitting stdout with `strings.Fields` and requiring exact token equality (`token == targetID`) on exit `0`, exit `21` (with `ctx.Err() == nil`) as `(false, nil)`, and any other exit code or error as an error.
  - NVMe-oF session (`checkTargetConnected` for `NVMEOF_TCP`): run `nvme list-subsys` (without the invalid `-n` flag), splitting stdout with `strings.Fields` and requiring exact token equality (`token == "NQN="+targetID`) on exit `0`, and returning an error on any non-zero exit or error.
- Quote `path` in `mount.IsMounted` (`mountpoint -q '%s'`), treat only exit codes `1` and `32` with empty trimmed `Stderr` while `ctx.Err() == nil` as `(false, nil)`, and treat any other exit code (including `2`, `126`, `127`, `137`), non-empty `Stderr`, `result == nil`, non-zero `ExitCode` with `err == nil`, `ExitCode == 0` with `err != nil`, or `ctx.Err() != nil` as errors.
- In `syncPublish`: if `ServerHost == ""`, return `nil` without building an executor; when `!volumedb.IsPublished() && volumedb.ServerHost != ""`, probe BOTH deterministic target paths derivable from `host.VolumeIQN(volumedb.ID)` (if an IQN is configured) and `host.VolumeNQN(volumedb.ID)` (if an NQN is configured) regardless of `volumedb.Transport.Data().Type` and unpublish any lingering target under `LockHostOS`.
- In `syncConnect`: return `nil` only when `!volumedb.IsConnected() && (volumedb.ServerHost == "" || volumedb.ClientHost == "")`, and return an explicit error when `volumedb.IsConnected()` has an empty `ServerHost` or `ClientHost`.
- In `syncStage`: check `volumedb.ClientHost == "" || volumedb.StagingPath == ""` at the top, check `volumedb.ServerHost == ""` and load `publishHost` directly from SQLite (without calling `BuildExecutor` for `ServerHost`) only inside `if volumedb.IsStaged() && !isMounted`, and use `fs.WaitForDevice` (30s timeout, honoring `ctx.Done()` and wrapping `context.Canceled`/`context.DeadlineExceeded` only when the parent `ctx` ended rather than on internal device-wait timeout) rather than one-shot `fs.ResolveDevice`.
- In `syncMount`: check `volumedb.ClientHost == "" || len(volumedb.TargetPaths) == 0` at the top (skipping `BuildExecutor` when empty), check `volumedb.StagingPath == ""` only inside `if volumedb.IsMounted()`, mount `TargetPaths` only when `volumedb.IsMounted()`, and unmount `TargetPaths` in the `else` branch when `!volumedb.IsMounted()`.
- Order `Sync` with the top-down teardown pass FIRST (`syncMount -> syncStage -> syncConnect -> syncPublish` for layers above `volumedb.Status`) and the bottom-up bring-up pass SECOND (`syncZFS -> syncPublish -> syncConnect -> syncStage -> syncMount` for layers up to `volumedb.Status`).
- Acquire the per-volume lock in `SyncVolume` (preserving `connect.CodeCanceled`/`connect.CodeDeadlineExceeded` only when caller `ctx.Err() != nil`, mapping internal sub-timeouts to `connect.CodeInternal`) and per-volume in `SyncVolumes` (reloading fresh Volume rows inside the lock). `SyncVolumes` SHALL list IDs via `Select("id")`, reconcile with a 4-worker bounded concurrency pool, skip concurrently deleted Volumes cleanly, drop errors and exit worker loops only when caller `ctx.Err() != nil` (recording internal child timeouts into `syncErrors` and continuing remaining jobs), and select on `<-ctx.Done()` vs `<-done` (waiting on `wg.Wait()` in a goroutine) so it returns `connect.CodeCanceled` or `connect.CodeDeadlineExceeded` immediately when `ctx` ends without waiting on wedged workers or accumulating into `connect.CodeInternal`.

#### Scenario: VolumeSyncer reconciles LOCAL Hosts and REMOTE Hosts with distinct data-plane endpoints
- **WHEN** `VolumeSyncer.Sync` reconciles a `CONNECTED` or `STAGED` Volume backed by a `LOCAL` `SERVER` Host (`Remote == nil`) or a `REMOTE` `SERVER` Host whose `Role.Server.Endpoint` differs from `Connection.Remote.Address`
- **THEN** `syncConnect` and `syncStage` pass `Host.Role.Server.Endpoint` without panicking for both `ISCSI` and `NVMEOF_TCP`

#### Scenario: syncMount unmounts without StagingPath when not MOUNTED and skips executor when TargetPaths is empty
- **WHEN** `syncMount` runs on a Volume with `!IsMounted()` and non-empty `TargetPaths` (even with `StagingPath == ""`), or with empty `TargetPaths`
- **THEN** `!IsMounted()` only checks and unmounts mounted paths (never creating directories or calling `Mount`), and empty `TargetPaths` returns `nil` without calling `BuildExecutor`

#### Scenario: syncStage waits for udev devices, skips server executor construction, and loads publishHost lazily
- **WHEN** `syncStage` runs on a `STAGED` Volume that needs staging (or is already mounted)
- **THEN** `BuildExecutor` is never called for `ServerHost`, `publishHost` is queried from SQLite only when `IsStaged() && !isMounted`, and device discovery uses `fs.WaitForDevice`

#### Scenario: syncPublish cleans up orphaned deterministic targets on pinned INITIAL Volumes
- **WHEN** `syncPublish` runs on an `INITIAL` Volume with non-empty `ServerHost` (regardless of `Transport.Type`) while a matching IQN or NQN target exists in configfs
- **THEN** `syncPublish` probes both deterministic target paths and unpublishes any lingering target under `LockHostOS`, while unpinned Volumes (`ServerHost == ""`) return `nil` without building an executor

#### Scenario: Sync runs top-down teardown first and bottom-up bring-up second
- **WHEN** `VolumeSyncer.Sync` runs on Volumes in `INITIAL`, `PUBLISHED`, `CONNECTED`, `STAGED`, and `MOUNTED` states
- **THEN** layers above `volumedb.Status` tear down top-down (`Mount -> Stage -> Connect -> Publish`) before layers up to `volumedb.Status` reconcile bottom-up (`ZFS -> Publish -> Connect -> Stage -> Mount`)

#### Scenario: Probes reject command-not-found (127), permission errors (126), invalid flags, and transport failures
- **WHEN** `mount.IsMounted`, `checkTargetPublished`, `checkClientAuthorized`, `checkTargetConnected`, `getTargetID`, or `getClientID` hits exit `126`/`127`, `result == nil`, `ExitCode == 0` with `err != nil`, or an unexpected non-zero exit code (such as `iscsiadm` failing without being masked by `grep`)
- **THEN** `Sync` returns an error instead of silently treating the resource as absent or unmounted

#### Scenario: SyncVolumes skips concurrently deleted Volumes, bounds concurrency, and propagates context cancellation
- **WHEN** `SyncVolumes` iterates Volume IDs from `Select("id")` and one Volume is deleted before reload, one Volume blocks while another is healthy, or the caller's context cancels while waiting on a lock
- **THEN** the deleted Volume is skipped without error, the healthy Volume still reconciles concurrently, and context cancellation returns `Canceled` or `DeadlineExceeded` immediately

