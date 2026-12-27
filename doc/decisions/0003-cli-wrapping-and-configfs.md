# D-0003 CLI wrapping and direct configfs

**Status:** DECIDED
**Area:** TRANSPORTS

## Context

ZFSilo must manage ZFS volumes, iSCSI targets, NVMe-oF TCP targets, initiator sessions, filesystems and mounts on Linux Hosts (T-01, EP-02). It also needs uniform execution across local and remote Hosts plus mockable unit tests.

## Decision

- Wrap standard OS CLIs (`zfs`, `targetcli`, `nvmetcli`, `iscsiadm`, `nvme`, `mkfs.ext4`, `blkid`, `resize2fs`, `mount`, `umount`) inside typed packages under `app/internal/command/` over `lib/command.Executor`, as described in [TRANSPORTS](../engineering/11_TRANSPORTS.md#execution).
- Configure NVMe-oF TCP DH-HMAC-CHAP ACLs and keys through direct configfs writes instead of `nvmetcli`.

## Code to change

- `lib/command.RemoteExecutor` stores `RunAsRoot` but never prepends `sudo` when running remote commands.
- `app/internal/command.ExecutorFactory.BuildExecutor` creates a fresh `RemoteExecutor` per call without pooling or calling `Shutdown`, leaking SSH connections.
- `app/internal/converter/iface/host.go` (`ConvertHostConnectionFromAPIToDB`) dereferences a nil `dest.Local` pointer for `LOCAL` Host connections.

## Why

- Direct configfs writes for NVMe-oF auth avoid `nvmetcli` version compatibility issues with DH-HMAC-CHAP (recorded in `app/internal/command/nvmeof/nvmeof.go`).
- Not recorded for the broader choice to wrap OS CLIs rather than use C or kernel bindings.

## Consequences

- Target Hosts must install the required userland CLIs and kernel modules listed in [OPERATIONS](../engineering/10_OPERATIONS.md#infrastructure).
- Service code remains testable with `MockExecutor`, while real-kernel behavior is exercised in the MicroVM dev stack (T-03).
- Shell-template execution requires strict input validation on IDs, dataset paths and mount paths.

## Deferrals

- [DF-0002 SSH key authentication and host-key verification](../deferrals/0002-ssh-key-auth-and-host-keys.md)
