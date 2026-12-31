This file describes how ZFSilo executes storage operations on Linux Hosts. It covers command execution, ZFS backing volumes, target export and authorization, client staging and mounting, and reconciliation.

## At a glance

Users see a Volume move reliably between `INITIAL`, `PUBLISHED`, `CONNECTED`, `STAGED` and `MOUNTED` across either `ISCSI` or `NVMEOF_TCP`, with drift healed on demand (C-01, C-02, C-04, C-06, J-02, J-03, J-04, J-05, J-06). Every OS interaction flows through typed CLI wrappers under `app/internal/command/` over a single executor interface (EP-02).

This diagram shows the pipeline from a Volume transition to OS state on both Hosts.

```mermaid
flowchart LR
  Exec["Execution (ExecutorFactory)"] --> ZFS["ZFS backing"]
  ZFS --> Target["Target export and auth"]
  Target --> Client["Client staging and mount"]
  Sync["Reconciliation (VolumeSyncer)"] -. "converges" .-> ZFS
  Sync -. "converges" .-> Target
  Sync -. "converges" .-> Client
```

| Step | Reads | Writes |
| --- | --- | --- |
| [Execution](#execution) | `Host.Connection` | Local process or SSH session |
| [ZFS backing](#zfs-backing) | `Volume.DatasetID`, `Options`, `CapacityBytes`, `Sparse` | Zvol on `SERVER` Host |
| [Target export and authorization](#target-export-and-authorization) | `Volume.Transport`, `Host.Identifiers`, `Host.Key` | LIO or `nvmet` target, ACLs and initiator session |
| [Client staging and mounting](#client-staging-and-mounting) | `Volume.Mode`, `StagingPath`, `TargetPaths` | Device format, Staging Path mount and Target Path bind mounts |
| [Reconciliation](#reconciliation) | Stored `Volume` and `Host` records | Missing or stale OS state on both Hosts |

## Execution

`ExecutorFactory` inspects `Host.Connection.Type` and builds either a `LocalExecutor` (`sh -c`, prefixed with `sudo` when `run_as_root` is true) or a `RemoteExecutor` (SSH client dialing `address:port` with `username` and `password`) (D-0003). Both satisfy `lib/command.Executor`. `RemoteExecutor` retries session creation once on closed-connection errors (`io.EOF`, `syscall.ECONNRESET`, `syscall.EPIPE` and `net.ErrClosed`) to handle dropped SSH connections.

## ZFS backing

The `zfs` wrapper manages Zvols on a Volume's pinned `SERVER` Host (C-06). `CreateVolume` does not run `zfs create`. Instead, the first `PublishVolume` checks `VolumeExists` and runs `zfs create -V <bytes> <dataset_id>` (adding `-s` when `sparse` is true and `-o key=value` for each option).

`UpdateVolume` runs `zfs set volsize=<bytes>` and `zfs set key=value` for each mutable option (J-05, D-0008). `GetProperty` reads `avail` for `GetCapacity` and `used`/`usedds` for `BLOCK` Volume stats (J-06). `DeleteVolume` runs `zfs destroy` using the pinned `server_host` once the Volume is back in `INITIAL` (C-06, J-03). Mutating ZFS commands retry up to five times with a one-second delay when ZFS reports `dataset is busy`.

## Target export and authorization

Both transports enforce initiator ACLs and per-direction authentication derived from `Host.Key` (C-04, D-0004). Target identifiers append `:{volume_id}` to the `SERVER` Host's IQN or NQN, lowercased with underscores replaced by hyphens, such as `iqn.2006-01.org.linux-iscsi.give:vol-pgdata`.

| Aspect | `ISCSI` | `NVMEOF_TCP` |
| --- | --- | --- |
| Target tool | `targetcli` (LIO) | `nvmetcli` on TCP port `4420` |
| ACL and auth tool | `targetcli` TPG ACLs with mutual CHAP | Direct configfs writes for DH-HMAC-CHAP keys (D-0003) |
| Client tool | `iscsiadm` login, logout, delete and rescan | `nvme connect`, `disconnect` and `ns-rescan` |
| Client device path | Glob `/dev/disk/by-path/*-iscsi-<iqn>-lun-0` | Stable `/dev/disk/by-id/nvme-Linux_<serial>_1` |
| Device identity | IQN + LUN 0 glob avoids hostname/IP mismatch | First 20 hex chars of SHA-256 of `Volume.ID` |

`PublishVolume` creates the backstore/subsystem and disables open access (`generate_node_acls=0`, `authentication=1` for `ISCSI`, `allow_any_host=0` for `NVMEOF_TCP`). `ConnectVolume` authorizes the single `CLIENT` Host on the `SERVER` Host and logs in from the `CLIENT` Host (C-02). `DisconnectVolume` logs out on the `CLIENT` Host and removes the ACL on the `SERVER` Host. `UnpublishVolume` deletes the target and backstore while keeping `server_host` pinned and the Zvol intact (C-06).

## Client staging and mounting

When staging `vol_pgdata` on `hst_take`, `StageVolume` polls up to 30 seconds for the client block device path to appear. For `FILESYSTEM` mode, it runs `blkid` and formats unformatted devices with `mkfs.ext4 -F -m0`, then creates the Staging Path and mounts it as `ext4`. For `BLOCK` mode, it bind-mounts the block device directly onto the Staging Path.

`MountVolume` prepares each Target Path (directory for `FILESYSTEM`, file via `install /dev/null` for `BLOCK`) and bind-mounts from the Staging Path (C-02). `UnmountVolume` removes one bind mount and transitions back to `STAGED` when the last Target Path is removed. `UnstageVolume` unmounts the Staging Path.

During online expansion (`UpdateVolume` while connected, J-04), `app` rescans the target on the `CLIENT` Host and, for `FILESYSTEM` mode, runs `resize2fs` against the resolved block device. For `StatsVolume` on `FILESYSTEM` mode, `app` runs `df -BK` against the Staging Path for byte and inode counts (J-06).

## Reconciliation

`VolumeSyncer` implements `SyncVolume` and `SyncVolumes` to converge actual OS state to match stored SQLite state without distributed undo stacks (EP-05, D-0006, J-06). It runs two passes on each Volume so lower layers are never torn down beneath active mounts. Pass one tears down layers above the stored status top-down (`Mount`, `Stage`, `Connect`, `Publish`), and pass two reconciles layers up to the stored status bottom-up (`ZFS`, `Publish`, `Connect`, `Stage`, `Mount`).

- **ZFS.** Creates the Zvol on `server_host` if missing.
- **Publish.** Probes configfs (`test -d`) under the host OS lock, publishes missing targets when `IsPublished()`, and probes both deterministic IQN and NQN target paths to unpublish lingering targets on pinned `INITIAL` Volumes.
- **Connect.** Reads target endpoints from `Host.Role.Server.Endpoint`, checks configfs ACLs and exact session tokens from unpiped `iscsiadm -m session` or `nvme list-subsys` under sorted host OS locks, and reconciles both directions to match `IsConnected()`.
- **Stage.** Checks quoted `mountpoint -q` at `staging_path`, loads the `SERVER` Host from SQLite only when mounting is needed, waits for the client block device (`WaitForDevice`), formats unformatted `FILESYSTEM` devices, and mounts or unmounts to match `IsStaged()`.
- **Mount.** Unmounts stale `target_paths` when not `MOUNTED` (even when `staging_path` is empty) and bind-mounts missing `target_paths` only when `MOUNTED`.

`SyncVolumes` reconciles Volumes using a bounded four-worker pool, acquiring each per-volume lock, reloading fresh records, skipping concurrently deleted Volumes and honoring context cancellation promptly. The state transitions and invariants this reconciliation upholds are formally modeled in [volume-lifecycle.als](models/volume-lifecycle.als).

## Decisions

- [D-0003 CLI wrapping and direct configfs](../decisions/0003-cli-wrapping-and-configfs.md)
- [D-0004 Dual transports for iSCSI and NVMe-oF TCP](../decisions/0004-dual-transports-iscsi-and-nvmeof.md)
- [D-0006 Volume lifecycle and reconciliation](../decisions/0006-volume-lifecycle-and-reconciliation.md)
