# D-0007 Configurable capacity pool

**Status:** DECIDED
**Area:** API

## Context

`Service.GetCapacity` currently queries available space from the hardcoded ZFS pool name `"tank"` on every `SERVER` Host, even though `Volume.dataset_id` and CSI `parent_dataset_id` accept any pool or dataset path. The maintainer confirmed `"tank"` should become configurable with both a server default and optional per-request overrides.

## Decision

- Store a default capacity pool or dataset on `Host.Role.Server` so bare `GetCapacity` calls work without extra parameters.
- Accept optional dataset and server-host override filters on `GetCapacityRequest`, wired from CSI `GetCapacityRequest` parameters `parent_dataset_id` and `storage_host`, as described in [API](../engineering/04_API.md#reads) and [CSI](../engineering/12_CSI.md#sending).

## Code to change

- Add the default capacity pool or dataset field to `Host.Role.Server` across `api/src/zfsilo/v1/zfsilo.proto`, `app/internal/config/config.go`, `app/internal/database/host.go` and the Host converter.
- Add optional dataset and server-host filters to `GetCapacityRequest` in `api/src/zfsilo/v1/zfsilo.proto` and regenerate `api/gen/`.
- Update `Service.GetCapacity` in `app/internal/service/service.go` to remove hardcoded `"tank"` and honor the request overrides and server defaults.
- Forward CSI `parent_dataset_id` and `storage_host` parameters in `csi/internal/service/service.go` (`GetCapacity`).

## Why

- Server defaults keep bare direct API calls (P-02) working when callers do not target a specific pool or host.
- Per-request overrides let CSI StorageClasses with distinct `parent_dataset_id` or `storage_host` values report accurate free space for each class.

## Consequences

- Operators can report accurate free capacity for clusters whose ZFS pools are not named `tank`.
- StorageClasses targeting different pools or servers on the same cluster can query scoped capacity independently.
