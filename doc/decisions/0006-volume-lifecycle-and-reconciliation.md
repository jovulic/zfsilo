# D-0006 Volume lifecycle and reconciliation

**Status:** DECIDED
**Area:** DOMAIN

## Context

Earlier documentation claimed ZFSilo used `lib/try` for reversible multi-step OS mutations, while the codebase left `lib/try` unused and ran OS calls inside SQLite transactions that roll back only DB writes. In addition, `UnpublishVolume` cleared `server_host`, which could orphan a backing Zvol when `DeleteVolume` ran afterward. The maintainer confirmed the intended lifecycle and recovery model (T-02, C-06, EP-05).

## Decision

- Model every Volume with the five ordered states (`INITIAL`, `PUBLISHED`, `CONNECTED`, `STAGED`, `MOUNTED`) defined in [DOMAIN](../engineering/03_DOMAIN.md#lifecycle).
- Defer `zfs create` until first `PublishVolume` and keep `server_host` pinned across `UnpublishVolume` so `DeleteVolume` always destroys the Zvol (C-06).
- Use `VolumeSyncer` (`SyncVolume` and `SyncVolumes`) reconciliation as the recovery model instead of multi-step OS undo stacks, and retire unused `lib/try` (EP-05).

## Code to change

- `UnpublishVolume` in `app/internal/service/service_volume.go` clears `volumedb.ServerHost = ""`, violating C-06 and preventing `DeleteVolume` from destroying the Zvol.
- `DisconnectVolume` in `app/internal/service/service_volume.go` rejects `MOUNTED` volumes but fails to reject `STAGED` volumes, risking disconnecting a mounted staging filesystem.
- `VolumeSyncer` in `app/internal/service/sync.go` reads `publishHost.Connection.Data().Remote.Address` instead of `Host.Role.Server.Endpoint` (which panics on `LOCAL` Hosts), and `syncMount` attempts to mount `TargetPaths` even when `!volumedb.IsMounted()`.
- Remove the unused `lib/try` package.

## Why

- Pinning `server_host` ensures Zvols are never leaked after unpublish and keeps `DeleteVolume` deterministic.
- On-demand reconciliation handles crashes and partial failures across two Hosts without fragile distributed rollback logic.

## Options considered

- **Wire up `lib/try` for OS rollback.** Rejected because network failures during undo across two Hosts leave state ambiguous anyway, while `VolumeSyncer` converges state directly.
- **Create the Zvol eagerly during `CreateVolume`.** Rejected in favor of deferring creation until `PublishVolume` supplies `server_host`.

## Consequences

- The formal Alloy specification in [volume-lifecycle.als](../engineering/models/volume-lifecycle.als) checks C-01, C-02, C-05 and C-06 against this exact transition model.
- Service handlers remain safe to retry after partial OS failures, relying on idempotency and `SyncVolume`.
