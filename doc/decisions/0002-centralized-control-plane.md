# D-0002 Centralized control plane

**Status:** DECIDED
**Area:** OVERVIEW

## Context

Storage operations touch both ZFS `SERVER` Hosts and initiator `CLIENT` Hosts. Earlier documentation described `csi` executing local initiator and mount commands directly on worker nodes, whereas the implementation routes all OS execution through `app`. The maintainer confirmed the centralized topology is the intended design (EP-01).

## Decision

- Run `app` as the centralized control plane that persists all state and executes OS commands on both `SERVER` and `CLIENT` Hosts, as described in [OVERVIEW](../engineering/01_OVERVIEW.md).
- Keep `csi` as a thin stateless gRPC adapter translating CSI v1 calls onto `zfsilo.v1` ConnectRPC requests, as described in [CSI](../engineering/12_CSI.md).

## Code to change

- Update CLI descriptions in `app/main.go`, `csi/main.go`, `flake.nix` and `api/src/zfsilo/v1/zfsilo.proto` that still describe ZFSilo as iSCSI-only instead of covering both iSCSI and NVMe-oF TCP.

## Why

- Keeps all persisted state, credentials and storage execution in one place instead of splitting logic across node daemons.
- Lets `csi` restart cleanly without holding local state files or direct SSH/storage privileges.

## Options considered

- **Node-local execution in `csi`.** Earlier docs described this layout, but it would duplicate command execution and state coordination across `app` and `csi`.

## Consequences

- Direct API callers (P-02) can execute the full Volume lifecycle without going through Kubernetes or `csi`.
- `app` must have network reachability (SSH or local access) to every `SERVER` and `CLIENT` Host it manages.
