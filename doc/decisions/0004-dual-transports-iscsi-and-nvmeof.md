# D-0004 Dual transports for iSCSI and NVMe-oF TCP

**Status:** DECIDED
**Area:** TRANSPORTS

## Context

ZFSilo exports ZFS block devices over TCP to Linux Kubernetes nodes, authenticating both ends of every connection (C-03, C-04). Client nodes must reliably locate the attached block device across DNS/IP changes and kernel naming rules.

## Decision

- Support both `ISCSI` (default) and `NVMEOF_TCP` transports across `app`, `csi` and the MicroVM test suite, as described in [TRANSPORTS](../engineering/11_TRANSPORTS.md#target-export-and-authorization).
- Identify NVMe-oF subsystems with a 20-character truncated SHA-256 hash of `Volume.ID` as the serial number, and locate client iSCSI devices with a `/dev/disk/by-path/*-iscsi-<iqn>-lun-0` glob.

## Why

- The 20-character SHA-256 serial fits NVMe's serial-length limit while producing a deterministic `/dev/disk/by-id/nvme-Linux_<serial>_1` path (recorded in `app/internal/command/nvmeof/nvmeof.go` and commit `f4843e9`).
- Matching iSCSI devices by IQN glob avoids failures when a portal hostname resolves to a different IP inside udev's `by-path` name (recorded in commit `d20cd8d`).
- Not recorded for why both iSCSI and NVMe-oF TCP are supported together.

## Consequences

- `SERVER` and `CLIENT` Hosts need both LIO/`open-iscsi` and `nvmet`/`nvme-cli` stacks if callers select both transports.
- The `csi-test` sanity suite runs twice, once per transport, keeping parity verified (C-03).
- Mutual CHAP (`ISCSI`) and DH-HMAC-CHAP (`NVMEOF_TCP`) both derive credentials from the same `Host.Key` values (C-04).
