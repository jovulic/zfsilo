This file walks each of the product's journeys through ZFSilo's design, step by step. Its purpose is to check that the design is complete, that every step has a home and that every concept it needs exists.

## At a glance

Each [journey](../product/01_PRODUCT.md#journeys) gets one table tracing actors, concepts and covering documents using the example cluster (`hst_give`, `hst_take`, `tank`, `vol_pgdata`). Routine request logging, `protovalidate` checks and Bearer token verification apply on every `app` RPC and are omitted from individual rows.

| Journey | Summary |
| --- | --- |
| [J-01 Register and manage hosts](#j-01-register-and-manage-hosts) | Create, sync, update and safely delete `Host` records |
| [J-02 Provision, attach, stage and mount a volume](#j-02-provision-attach-stage-and-mount-a-volume) | Move `vol_pgdata` from creation to `MOUNTED` |
| [J-03 Unmount, unstage, disconnect, unpublish and delete a volume](#j-03-unmount-unstage-disconnect-unpublish-and-delete-a-volume) | Tear down `vol_pgdata` and destroy its Zvol |
| [J-04 Expand a volume online](#j-04-expand-a-volume-online) | Grow `vol_pgdata` and resize its filesystem |
| [J-05 Modify volume ZFS properties](#j-05-modify-volume-zfs-properties) | Update mutable `Volume.options` on `hst_give` |
| [J-06 Query capacity, inspect stats and reconcile drift](#j-06-query-capacity-inspect-stats-and-reconcile-drift) | Check space, inspect usage and reconcile OS state |

## J-01 Register and manage hosts

Operators declare Hosts in config or manage them through `HostService`.

| Step | By | Reads | Writes | Covered in |
| --- | --- | --- | --- | --- |
| Sync `hst_give` and `hst_take` on startup | `app` `SyncHosts` | Config file, `Volume` references | `Host` (`by_config = true`) | [OPERATIONS](10_OPERATIONS.md#deployments), [STORAGE](05_STORAGE.md#retention) |
| Create or update a Host via API | P-02 via `HostService` | Request fields | `Host` (encrypted secrets) | [API](04_API.md#writes), [SECURITY](07_SECURITY.md#encryption) |
| Reject delete if referenced by a Volume | `HostService.DeleteHost` | `Volume.server_host`, `client_host` | None (error returned) | [DOMAIN](03_DOMAIN.md#cluster), [API](04_API.md#errors) |
| Delete unreferenced Host | `HostService.DeleteHost` | `Host`, `Volume` | Removes `Host` | [STORAGE](05_STORAGE.md#retention) |

Check: complete.

## J-02 Provision, attach, stage and mount a volume

Kubernetes or a direct caller takes `vol_pgdata` from creation to a mounted Target Path on `hst_take`.

| Step | By | Reads | Writes | Covered in |
| --- | --- | --- | --- | --- |
| Create `vol_pgdata` in `INITIAL` | P-01 (`csi`) -> `VolumeService.CreateVolume` | Parameters (`parent_dataset_id`, `transport`, `storage_host`) | `Volume` (`INITIAL`) | [CSI](12_CSI.md#sending), [API](04_API.md#writes) |
| Publish and create Zvol on `hst_give` | `csi` -> `VolumeService.PublishVolume` | `Volume`, `Host` (`hst_give`) | Zvol `tank/vol_pgdata`, target export, `Volume` (`PUBLISHED`, pinned `server_host`, `Transport`) | [TRANSPORTS](11_TRANSPORTS.md#zfs-backing), [DOMAIN](03_DOMAIN.md#lifecycle) |
| Authorize and connect `hst_take` | `csi` -> `VolumeService.ConnectVolume` | `Host` (`hst_give`, `hst_take`, `Key`) | Target ACL, initiator login, `Volume` (`CONNECTED`, `client_host`, encrypted passwords) | [AUTH](06_AUTH.md#authentication), [TRANSPORTS](11_TRANSPORTS.md#target-export-and-authorization) |
| Format and stage on `hst_take` | `csi` -> `VolumeService.StageVolume` | `Volume.Mode`, `Transport` | `ext4` filesystem, Staging Path mount, `Volume` (`STAGED`) | [TRANSPORTS](11_TRANSPORTS.md#client-staging-and-mounting) |
| Bind-mount Target Path on `hst_take` | `csi` -> `VolumeService.MountVolume` | `Volume.StagingPath`, `Mode` | Target Path bind mount, `Volume` (`MOUNTED`, `target_paths`) | [TRANSPORTS](11_TRANSPORTS.md#client-staging-and-mounting) |

Check: complete.

## J-03 Unmount, unstage, disconnect, unpublish and delete a volume

Callers reverse each layer of `vol_pgdata` down to `INITIAL` and destroy the backing Zvol.

| Step | By | Reads | Writes | Covered in |
| --- | --- | --- | --- | --- |
| Unmount Target Path on `hst_take` | `csi` -> `VolumeService.UnmountVolume` | `Volume.TargetPaths` | Unmount path, `Volume` (`STAGED` when last removed) | [TRANSPORTS](11_TRANSPORTS.md#client-staging-and-mounting) |
| Unstage Staging Path on `hst_take` | `csi` -> `VolumeService.UnstageVolume` | `Volume.StagingPath` | Unmount staging, `Volume` (`CONNECTED`) | [TRANSPORTS](11_TRANSPORTS.md#client-staging-and-mounting) |
| Disconnect `hst_take` and remove ACL | `csi` -> `VolumeService.DisconnectVolume` | `Volume.Transport`, `Host` | Initiator logout, ACL removal, `Volume` (`PUBLISHED`) | [TRANSPORTS](11_TRANSPORTS.md#target-export-and-authorization) |
| Unpublish target on `hst_give` | `csi` -> `VolumeService.UnpublishVolume` | `Volume.Transport`, `Host` | Target removal, `Volume` (`INITIAL`, `server_host` still pinned) | [DOMAIN](03_DOMAIN.md#lifecycle) |
| Destroy Zvol and delete record | `csi` -> `VolumeService.DeleteVolume` | `Volume.ServerHost`, `DatasetID` | Destroys `tank/vol_pgdata`, removes `Volume` | [TRANSPORTS](11_TRANSPORTS.md#zfs-backing), [STORAGE](05_STORAGE.md#retention) |

Check: complete.

## J-04 Expand a volume online

Callers grow `vol_pgdata` while it may still be connected and mounted on `hst_take`.

| Step | By | Reads | Writes | Covered in |
| --- | --- | --- | --- | --- |
| Request larger capacity | P-01 (`csi`) -> `VolumeService.UpdateVolume` | Current `Volume` | Updated `Volume.capacity_bytes` | [CSI](12_CSI.md#sending), [API](04_API.md#writes) |
| Resize Zvol on `hst_give` | `app` `zfs` wrapper | `Volume.ServerHost`, `DatasetID` | `zfs set volsize` on `tank/vol_pgdata` | [TRANSPORTS](11_TRANSPORTS.md#zfs-backing) |
| Rescan and resize filesystem on `hst_take` | `app` transport and `fs` wrappers | `Volume.Mode`, `Transport` | Initiator rescan, `resize2fs` | [TRANSPORTS](11_TRANSPORTS.md#client-staging-and-mounting) |
| Confirm node capacity | `csi` `NodeExpandVolume` | `Volume.capacity_bytes` | None | [CSI](12_CSI.md#sending) |

Check: complete.

## J-05 Modify volume ZFS properties

Callers adjust mutable ZFS properties on `vol_pgdata`.

| Step | By | Reads | Writes | Covered in |
| --- | --- | --- | --- | --- |
| Submit `o_*` mutable options | P-01 (`csi`) or P-02 -> `VolumeService.UpdateVolume` | `Volume` | `Volume.options` | [CSI](12_CSI.md#linking), [API](04_API.md#writes) |
| Apply properties to Zvol | `app` `zfs` wrapper | `Volume.ServerHost`, `DatasetID`, `Options` | `zfs set` on `tank/vol_pgdata` | [TRANSPORTS](11_TRANSPORTS.md#zfs-backing) |

Check: complete.

## J-06 Query capacity, inspect stats and reconcile drift

Callers inspect available pool space or Volume usage, and operators reconcile OS state with SQLite.

| Step | By | Reads | Writes | Covered in |
| --- | --- | --- | --- | --- |
| Query free pool capacity | P-01 (`csi`) or P-02 -> `Service.GetCapacity` | `SERVER` Hosts, configured ZFS pool | None | [API](04_API.md#reads) |
| Fetch Volume usage stats | P-01 (`csi`) or P-02 -> `VolumeService.StatsVolume` | `zfs get` (`BLOCK`) or `df -BK` (`FILESYSTEM`) | None | [API](04_API.md#reads), [TRANSPORTS](11_TRANSPORTS.md#client-staging-and-mounting) |
| Reconcile one or all Volumes | P-02 or P-03 -> `SyncVolume` / `SyncVolumes` | `Volume`, `Host`, OS state | Restores missing Zvol, target, ACL, session or mounts | [TRANSPORTS](11_TRANSPORTS.md#reconciliation) |

Check: complete.
