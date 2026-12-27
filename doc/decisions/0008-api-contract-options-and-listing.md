# D-0008 API contract for options and listing

**Status:** DECIDED
**Area:** API

## Context

`zfsilo.proto` marks `Volume.options` as immutable, yet `UpdateVolume` and CSI `ControllerModifyVolume` already mutate those ZFS properties. In addition, `ListHosts` and `ListVolumes` expose `filter` and `order_by` fields that the handlers ignore. The maintainer confirmed both intended behaviors.

## Decision

- Treat `Volume.options` as mutable across `zfsilo.v1`, `UpdateVolume` and CSI `ControllerModifyVolume`, as described in [API](../engineering/04_API.md#writes) and [CSI](../engineering/12_CSI.md#linking).
- Leave `ListHosts` and `ListVolumes` `filter` and `order_by` unimplemented for now, ordering by `create_time desc` only.

## Code to change

- Remove "Immutable." from `Volume.options` in `api/src/zfsilo/v1/zfsilo.proto` and regenerate `api/gen/`.
- Add the missing `return nil, ...` in `app/internal/service/interceptor.validate.go` when `req.Any()` is not a `proto.Message`.
- Fix `applyHostUpdate` in `app/internal/service/service_host.go`, which reads `run_as_root` at the outer `connection` struct level instead of inside `local` or `remote`.

## Why

- Mutating ZFS properties online already works via `UpdateVolume` and CSI `ControllerModifyVolume`.
- Deferring `filter` and `order_by` avoids building a query parser before callers need it.

## Consequences

- Callers can safely rely on updating `o_*` ZFS properties after Volume creation (J-05).
- List callers must filter or sort client-side until server-side query support is added.

## Deferrals

- [DF-0004 Server-side list filtering and sorting](../deferrals/0004-list-filtering-and-sorting.md)
