# D-0006 Volume lifecycle and reconciliation

**Status:** DECIDED
**Area:** DOMAIN

## Context

Earlier documentation claimed ZFSilo used `lib/try` for reversible multi-step OS mutations, while the codebase left `lib/try` unused and ran OS calls inside SQLite transactions that roll back only DB writes. In addition, `UnpublishVolume` cleared `server_host`, which could orphan a backing Zvol when `DeleteVolume` ran afterward. The maintainer confirmed the intended lifecycle and recovery model (T-02, C-06, EP-05).

## Decision

- Model every Volume with the five ordered states (`INITIAL`, `PUBLISHED`, `CONNECTED`, `STAGED`, `MOUNTED`) defined in [DOMAIN](../engineering/03_DOMAIN.md#lifecycle).
- Defer `zfs create` until first `PublishVolume` and keep `server_host` pinned across `UnpublishVolume` so `DeleteVolume` always destroys the Zvol (C-06).
- Run `PublishVolume` preflight checks (`getServerConnection`, `getTargetID`, executor construction and `zfs.VolumeExists`) before pinning only `server_host`, preserving any creation-time `Transport` preference. Unpin a newly pinned `server_host` only when a follow-up `VolumeExists` confirms Zvol absence after a `zfs create` failure, and retain the pin on ambiguous failures (C-06).
- Enforce a three-tier in-memory lock hierarchy in strict deadlock-free order. Acquire the per-volume lock first (across `UpdateVolume`, `SyncVolume`, `SyncVolumes` and all nine lifecycle handlers), the in-flight Host attachment guard second (coordinating `ConnectVolume` against `HostService.DeleteHost`, C-02, C-05), and deduplicated lexicographically sorted per-host OS locks third around target and initiator CLI mutations (never held across `WaitForDevice` or `mkfs.ext4`).
- Separate SQLite writes from host OS execution. Run read-only Phase 1 lookups outside `BEGIN IMMEDIATE`, run check-before-mutate idempotent OS commands using shared probes, and commit state changes in short detached five-second `BEGIN IMMEDIATE` transactions guarded by optimistic `update_time` checks. Re-verify `client_host` existence, `CLIENT` role and `update_time` inside `ConnectVolume`'s commit transaction, running best-effort detached `DisconnectTarget` and `Unauthorize` cleanup if it aborts.
- Use `VolumeSyncer` (`SyncVolume` and `SyncVolumes`) reconciliation as the recovery model instead of multi-step OS undo stacks, and retire unused `lib/try` (EP-05). Run top-down teardown before bottom-up bring-up, use real-Linux probes (`test -d`, unpiped `iscsiadm -m session`, `nvme list-subsys` with exact whitespace-token matching and quoted `mountpoint -q`), clean lingering deterministic IQN and NQN targets on pinned `INITIAL` Volumes, and bound `SyncVolumes` to four concurrent workers with prompt cancellation.

## Why

- Pinning `server_host` ensures Zvols are never leaked after unpublish and keeps `DeleteVolume` deterministic.
- Preflight-before-pin keeps unreachable Hosts from trapping Volumes, while retaining the pin on ambiguous failures supports safe retries and cleanup.
- Separating short write transactions from host OS execution eliminates SQLite write-lock contention across concurrent Volumes while preserving optimistic consistency.
- In-memory three-tier locking prevents cross-volume CLI races and concurrent `CLIENT` Host deletion without deadlocking.
- On-demand reconciliation handles crashes and partial failures across two Hosts without fragile distributed rollback logic.

## Options considered

- **Wire up `lib/try` for OS rollback.** Rejected because network failures during undo across two Hosts leave state ambiguous anyway, while `VolumeSyncer` converges state directly.
- **Create the Zvol eagerly during `CreateVolume`.** Rejected in favor of deferring creation until `PublishVolume` supplies `server_host`.
- **Keep SQLite `BEGIN IMMEDIATE` transactions around OS calls.** Rejected because slow or remote OS commands stall unrelated reads and writes across the database.

## Consequences

- The formal Alloy specification in [volume-lifecycle.als](../engineering/models/volume-lifecycle.als) checks C-01, C-02, C-05 and C-06 against this exact transition model.
- Service handlers remain safe to retry after partial OS failures, relying on idempotency and `SyncVolume`.
- In-memory locking coordinates within a single `app` process, so Kubernetes deployments must use a `Recreate` rollout strategy rather than overlapping `RollingUpdate` pods (EP-01, D-0002).
