# D-0006 Volume lifecycle and reconciliation

**Status:** DECIDED
**Area:** DOMAIN

## Context

Earlier documentation claimed ZFSilo used `lib/try` for reversible multi-step OS mutations, while the codebase left `lib/try` unused and ran OS calls inside SQLite transactions that roll back only DB writes. In addition, `UnpublishVolume` cleared `server_host`, which could orphan a backing Zvol when `DeleteVolume` ran afterward. The maintainer confirmed the intended lifecycle and recovery model (T-02, C-06, EP-05).

## Decision

- Model every Volume with the five ordered states (`INITIAL`, `PUBLISHED`, `CONNECTED`, `STAGED`, `MOUNTED`) defined in [DOMAIN](../engineering/03_DOMAIN.md#lifecycle).
- Defer `zfs create` until first `PublishVolume` and keep `server_host` pinned across `UnpublishVolume` so `DeleteVolume` always destroys the Zvol (C-06).
- Run `PublishVolume` preflight checks (`getServerConnection`, `getTargetID`, executor construction and `zfs.VolumeExists`) before pinning only `server_host`, preserving any creation-time `Transport` preference. Unpin a newly pinned `server_host` only when a follow-up `VolumeExists` confirms Zvol absence after a `zfs create` failure, and retain the pin on ambiguous failures (C-06).
- Enforce the three-tier in-memory lock hierarchy documented in [API](../engineering/04_API.md#writes) in strict deadlock-free order (per-volume lock, in-flight Host attachment guard and deduplicated lexicographically sorted per-host OS locks).
- Separate SQLite writes from host OS execution as described in [STORAGE](../engineering/05_STORAGE.md#sqlite). Run read-only Phase 1 lookups outside `BEGIN IMMEDIATE`, run check-before-mutate idempotent OS commands using shared probes, and commit state changes in short detached five-second `BEGIN IMMEDIATE` transactions guarded by optimistic `update_time` checks. Re-verify `server_host` in `PublishVolume` and `client_host` in `ConnectVolume`, running best-effort detached cleanup if an OS step or commit transaction aborts.
- Use `VolumeSyncer` (`SyncVolume` and `SyncVolumes`) reconciliation as described in [TRANSPORTS](../engineering/11_TRANSPORTS.md#reconciliation) instead of multi-step OS undo stacks, and retire unused `lib/try` (EP-05). Clean lingering deterministic IQN and NQN targets on pinned `INITIAL` Volumes during both `syncPublish` and `DeleteVolume`.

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
