This file describes how ZFSilo works with Kubernetes through the Container Storage Interface (CSI) v1 specification. It covers concept mapping, RPC translation, idempotency and error handling.

## At a glance

The `csi` binary implements the [CSI v1](https://github.com/container-storage-interface/spec/blob/master/spec.md) Identity, Controller and Node gRPC services and delegates every storage operation to `app` over ConnectRPC (EP-01, C-03). This diagram shows the adapter boundary.

```mermaid
flowchart LR
  K8s["Kubernetes (kubelet / sidecars)"] -- "CSI v1 gRPC" --> CSI["csi adapter"]
  CSI -- "zfsilo.v1 ConnectRPC + Bearer" --> App["app control plane"]
```

| Direction | What | When |
| --- | --- | --- |
| To `app` | `CreateVolume`, `DeleteVolume`, `GetVolume`, `ListVolumes`, `UpdateVolume` | CSI controller CRUD, validation, expansion and modification |
| To `app` | `GetHost` | CSI `ControllerPublishVolume` node verification |
| To `app` | `PublishVolume`, `UnpublishVolume`, `ConnectVolume`, `DisconnectVolume` | CSI `ControllerPublishVolume`, `ControllerUnpublishVolume` and `NodeStageVolume` / `NodeUnstageVolume` |
| To `app` | `StageVolume`, `UnstageVolume`, `MountVolume`, `UnmountVolume`, `StatsVolume` | CSI Node staging, bind mounting and volume stats |
| To `app` | `GetCapacity` | CSI `GetCapacity` |
| From `app` | `Volume`, `Host`, `Stats` and ConnectRPC errors | Mapped to CSI responses and gRPC status codes |

## Linking

`csi` maps CSI identifiers, StorageClass parameters and node IDs deterministically onto ZFSilo concepts.

| CSI concept | ZFSilo counterpart | Example |
| --- | --- | --- |
| Volume name | `vol_<name>` ID and `volumes/vol_<name>` name | `pgdata` becomes `vol_pgdata` |
| `parent_dataset_id` parameter | Prefix for `Volume.dataset_id` | `tank` + `vol_pgdata` becomes `tank/vol_pgdata` |
| `storage_host` parameter | `server_host` passed via `VolumeContext` to `PublishVolume` | `hosts/hst_give` |
| `transport` parameter | `Volume.transport` and `VolumeContext["transport"]` (`iscsi` default, or `nvmeof` / `nvmeof_tcp`) | `TRANSPORT_ISCSI` |
| `sparse` parameter | `Volume.sparse` (`"true"` enables thin provisioning) | `true` |
| `o_<key>` parameters | `Volume.options` mutable ZFS properties | `o_compression=lz4` |
| CSI Node ID | `Host.name` resolved from `node.host` config | `hosts/hst_take` |
| Access mode and type | `SINGLE_NODE_WRITER` only, `Mount` (`FILESYSTEM`) or `Block` (`BLOCK`) | `MODE_FILESYSTEM` |

## Sending

`csi` advertises `CONTROLLER_SERVICE`, online volume expansion, create/delete, publish/unpublish, list, capacity, modify, stage/unstage and stats capabilities. Snapshot RPCs (`CreateSnapshot`, `DeleteSnapshot`, `ListSnapshots`, `GetSnapshot`) are intentionally unimplemented and return `InvalidArgument`.

- **Identity.** Returns plugin name `zfsilo-csi`, build version and readiness `true`.
- **Controller.** `CreateVolume` defaults to `FILESYSTEM` mode and 1 GiB when unset, and records `transport` in `VolumeContext` alongside `storage_host`. `GetCapacity` forwards `parent_dataset_id` and `storage_host` parameters to `Service.GetCapacity` (D-0007). `ControllerPublishVolume` verifies the node exists through `HostService.GetHost`, then calls `PublishVolume` (falling back to the Volume's pinned `server_host` when `storage_host` is unset, and preferring `Volume.transport`, then `VolumeContext["transport"]`, then `TRANSPORT_ISCSI`) and `ConnectVolume` (C-03). `ControllerUnpublishVolume` reverses them via `DisconnectVolume` then `UnpublishVolume`. `ControllerExpandVolume` calls `UpdateVolume` with the new `capacity_bytes` and sets `NodeExpansionRequired = true`. `ControllerModifyVolume` sends `o_*` mutable parameters to `UpdateVolume`.
- **Node.** `NodeStageVolume` ensures the Volume is connected to `csi`'s own Host ID and calls `StageVolume`. `NodeUnstageVolume` unstages and disconnects if connected to this node. `NodePublishVolume` and `NodeUnpublishVolume` call `MountVolume` and `UnmountVolume`. `NodeGetVolumeStats` verifies `volume_path` is in `target_paths` and calls `StatsVolume`. `NodeExpandVolume` returns the updated `capacity_bytes` already resized by `UpdateVolume`.

## Keeping in step

Idempotency checks in `csi` match CSI v1 retry expectations (C-01, C-03). On `AlreadyExists` during `CreateVolume`, `csi` fetches the existing Volume and succeeds if `capacity_bytes` and `dataset_id` match, otherwise returning `AlreadyExists`. `ControllerPublishVolume` verifies `client_host` matches the requested node ID (C-02). `ControllerUnpublishVolume` returns success if the Volume is missing or attached to a different node. `NodeStageVolume` succeeds when already staged at the same path and fails with `FailedPrecondition` for a different path.

## Failures

`csi/internal/service/validate.go` rejects invalid names, negative ranges, unsupported access modes and unknown mutable parameter prefixes (anything without `o_`) with gRPC `InvalidArgument`. `csi/internal/service/error.go` maps ConnectRPC codes one-to-one to gRPC status codes and inspects the unwrapped Connect error message (excluding the code prefix) when detecting malformed ID errors so other `InvalidArgument` errors keep their code. When `app` rejects a malformed Volume or Host ID with `InvalidArgument`, `csi` maps it to `NotFound` for lookups or treats it as idempotent success on delete, unpublish, unstage and unmount, satisfying the `csi-test` sanity suite (C-03).

## Decisions

- [D-0002 Centralized control plane](../decisions/0002-centralized-control-plane.md)
- [D-0008 API contract for options and listing](../decisions/0008-api-contract-options-and-listing.md)
