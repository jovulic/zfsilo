This file says what ZFSilo is, who it is for, why it exists, what it promises and what it leaves out. The [engineering documents](../engineering/01_OVERVIEW.md) say how it is built.

## Summary

ZFSilo is a ZFS-based network storage control plane for self-hosted and homelab Kubernetes clusters. It exposes ZFS volumes over iSCSI or NVMe-oF TCP and connects them to Linux worker nodes through a Container Storage Interface (CSI) driver. It does three things.

1. **Manage hosts.** Operators register Linux storage servers and client nodes once, with their protocol identifiers, connection settings and keys.
2. **Provision and attach volumes.** Callers create ZFS-backed volumes, export them over iSCSI or NVMe-oF TCP, attach them to one node, format them and mount them.
3. **Operate and reconcile storage.** Callers expand volumes online, change ZFS properties, inspect capacity and usage, and reconcile host state to match stored intent.

## Problem

Running stateful workloads on self-hosted Kubernetes clusters requires network-attached persistent volumes with reliable backing storage. ZFS provides thin provisioning, checksumming and flexible volume properties, while the Linux kernel provides iSCSI and NVMe-oF TCP targets and initiators.

Without a control plane, operators must manually create zvols, configure target ACLs, log in from worker nodes, format block devices and track which node owns each volume. Heavy distributed storage systems replace ZFS instead of using it, and node-local drivers duplicate coordination logic across the cluster. ZFSilo bridges ZFS and standard Linux network block protocols behind one small control plane and a thin CSI driver.

## Users

Three users interact with ZFSilo or are affected by its guarantees.

| ID | User | Who they are | Needs |
| --- | --- | --- | --- |
| P-01 | Container orchestrator | Kubernetes or another CSI v1 caller talking to `csi` | Conforming, idempotent volume lifecycle, expansion, modification and usage stats |
| P-02 | Direct API caller | Automation or an operator calling ConnectRPC or `grpcui` on `app` | Validated host and volume CRUD, explicit lifecycle RPCs and capacity queries |
| P-03 | Cluster operator | The person running `app`, `csi` and the Linux hosts | Simple config-driven host setup, encrypted credentials, clear logs and drift recovery |

## Overview

ZFSilo models a cluster as Linux hosts connected to a central control plane that manages ZFS-backed volumes. These concepts appear in the order a user meets them.

- A **Host** is a Linux machine registered with ZFSilo, acting as either a `SERVER` that stores and exports volumes or a `CLIENT` that connects and mounts them.
- A **Config-managed Host** is a Host declared in `app`'s configuration file and synchronized into stored state on startup.
- A **Volume** is a named storage resource backed by a ZFS block device that moves through a five-state lifecycle from `INITIAL` to `MOUNTED`.
- A **Zvol** is the underlying ZFS block volume created on a `SERVER` Host when a Volume is first published.
- A **Transport** is the network storage protocol (`ISCSI` or `NVMEOF_TCP`) carrying a Volume between its `SERVER` Host and its `CLIENT` Host, along with its derived identifiers and credentials.
- A **Staging Path** is the single node-level path on a `CLIENT` Host where a connected Volume is formatted (for `FILESYSTEM` mode) and mounted once.
- A **Target Path** is a workload mount path on a `CLIENT` Host bind-mounted from the Volume's Staging Path.
- **Reconciliation** is the on-demand process that converges OS state on `SERVER` and `CLIENT` Hosts to match the stored state of a Volume.

The [domain document](../engineering/03_DOMAIN.md) gives the full definitions, invariants and lifecycle rules for these concepts.

This diagram shows how callers reach ZFSilo and how ZFSilo exchanges storage operations with Linux hosts.

```mermaid
flowchart LR
  K8s["Kubernetes (P-01)"] --> CSI["csi driver"]
  API["Direct caller (P-02)"] --> App["app control plane"]
  Op["Operator (P-03)"] --> App
  CSI --> App
  App -- "ZFS and target commands" --> Server["SERVER Host (hst_give)"]
  App -- "Initiator and mount commands" --> Client["CLIENT Host (hst_take)"]
  Server -- "iSCSI or NVMe-oF TCP" --> Client
```

## Journeys

Users interact with ZFSilo through six end-to-end journeys.

| ID | Journey | Who | Outcome |
| --- | --- | --- | --- |
| J-01 | Register and manage hosts | P-03, P-02 | Storage servers and client nodes are stored, updated or safely deleted when unreferenced |
| J-02 | Provision, attach, stage and mount a volume | P-01, P-02 | A Volume is created, backed by a Zvol, exported, connected, staged and mounted at one or more Target Paths |
| J-03 | Unmount, unstage, disconnect, unpublish and delete a volume | P-01, P-02 | Mounts, sessions, exports, the backing Zvol and the Volume record are cleanly removed |
| J-04 | Expand a volume online | P-01, P-02 | Backing Zvol size increases, the `CLIENT` Host rescans the device and a `FILESYSTEM` Volume resizes online |
| J-05 | Modify volume ZFS properties | P-01, P-02 | Mutable ZFS properties are persisted and applied on the Volume's `SERVER` Host |
| J-06 | Query capacity, inspect stats and reconcile drift | P-01, P-02, P-03 | Callers read available pool space or Volume usage, and operators reconcile OS state to match stored intent |

## Tenets

Tenets break ties when a design choice is not obvious.

- **T-01 Standard Linux primitives over custom storage daemons.** ZFSilo relies on ZFS, LIO (`targetcli`), `nvmet`, `open-iscsi`, `nvme-cli`, `ext4` and `mount` instead of writing custom block or target engines. When a feature requires choosing between custom code and an existing Linux tool, ZFSilo prefers the Linux tool.
- **T-02 Explicit, reconcilable state over opaque magic.** Every Volume sits in one of five named states and can be converged to match stored intent on demand. When automatic rollback competes with clear state and repeatable reconciliation, ZFSilo chooses explicit state and reconciliation.
- **T-03 Reproducible real-kernel verification.** Storage bugs hide in kernel modules, udev paths and target tools that mocks cannot catch. When a mock would leave transport behavior unproven, ZFSilo verifies it against real Linux MicroVMs.

## Constraints

Testable rules hold across ZFSilo and are cited by ID in designs and reviews.

- **C-01 Idempotent lifecycle operations.** Repeating `Publish`, `Unpublish`, `Connect`, `Disconnect`, `Stage`, `Unstage`, `Mount` or `Unmount`, or their CSI counterparts, succeeds cleanly when the Volume is already in the requested state and refuses conflicting parameters. Details live in [API](../engineering/04_API.md#writes) and [CSI](../engineering/12_CSI.md#keeping-in-step).
- **C-02 Single-node exclusive attachment.** Volumes support `SINGLE_NODE_WRITER` (read-write-once) access only, connecting to at most one `CLIENT` Host at a time. Multiple Target Paths on that same `CLIENT` Host may bind-mount the Volume's Staging Path. Details live in [DOMAIN](../engineering/03_DOMAIN.md#storage).
- **C-03 CSI v1 conformance across both transports.** The `csi` driver passes the Kubernetes `csi-test` sanity suite for both `ISCSI` and `NVMEOF_TCP` transports. Details live in [CSI](../engineering/12_CSI.md) and [SOURCE](../engineering/08_SOURCE.md#testing).
- **C-04 Encrypted credentials at rest and authenticated data plane.** Host keys, remote SSH passwords and Transport passwords are encrypted at rest with Argon2id and AES-256-GCM before storage. Every published target disables open access and enforces initiator ACLs with mutual CHAP (`ISCSI`) or DH-HMAC-CHAP (`NVMEOF_TCP`). Details live in [AUTH](../engineering/06_AUTH.md) and [SECURITY](../engineering/07_SECURITY.md).
- **C-05 Host referential integrity.** A Host cannot be deleted through the API or removed by startup config sync while any Volume references it as `server_host` or `client_host`. Details live in [DOMAIN](../engineering/03_DOMAIN.md#cluster).
- **C-06 Pinned dataset lifecycle and clean deletion.** Once a Volume is published on a `SERVER` Host and its Zvol is created, it stays pinned to that `SERVER` Host across `Unpublish` so `DeleteVolume` always destroys the backing Zvol. ZFSilo stores no personal or payment data and keeps Host and Volume metadata only until explicitly deleted. Details live in [DOMAIN](../engineering/03_DOMAIN.md#lifecycle) and [STORAGE](../engineering/05_STORAGE.md#retention).

## Non-goals

ZFSilo deliberately rules out several adjacent capabilities to keep its scope clear.

- **Not multi-node shared access.** Read-write-many (`RWX`) and read-only-many (`ROX`) attachments conflict with single-node block exports (C-02).
- **Not volume snapshots or cloning.** Snapshot RPCs are unimplemented in `csi` and outside the current Volume lifecycle.
- **Not ZFS pool or RAID management.** Operators provision pools, mirrors and scrubs outside ZFSilo before registering a `SERVER` Host.
- **Not non-Linux hosts.** Both `SERVER` and `CLIENT` Hosts require Linux kernel ZFS, target, initiator and mount tooling.
- **Not multi-tenant RBAC.** Access uses static Bearer tokens with uniform full-API access rather than per-user or per-namespace permissions.
- **Not file-level network protocols.** NFS and SMB exports are excluded in favor of block devices exposed over iSCSI and NVMe-oF TCP.

## Terms

These terms carry a specific meaning across ZFSilo's documents.

| Term | Meaning |
| --- | --- |
| **Host** | A registered Linux machine acting as a `SERVER` or `CLIENT`, defined in [DOMAIN](../engineering/03_DOMAIN.md#cluster) |
| **Config-managed Host** | A Host declared in `app`'s config file and synced on startup, described in [OPERATIONS](../engineering/10_OPERATIONS.md#deployments) |
| **Volume** | A ZFS-backed storage resource with a five-state lifecycle, defined in [DOMAIN](../engineering/03_DOMAIN.md#storage) |
| **Zvol** | A ZFS block volume backing a Volume on its pinned `SERVER` Host, described in [TRANSPORTS](../engineering/11_TRANSPORTS.md#zfs-backing) |
| **Transport** | The `ISCSI` or `NVMEOF_TCP` export configuration for a Volume, defined in [DOMAIN](../engineering/03_DOMAIN.md#storage) |
| **Staging Path** | The single mount point on a `CLIENT` Host where a Volume is prepared, described in [TRANSPORTS](../engineering/11_TRANSPORTS.md#client-staging-and-mounting) |
| **Target Path** | A workload bind-mount path on a `CLIENT` Host pointing at the Staging Path, described in [TRANSPORTS](../engineering/11_TRANSPORTS.md#client-staging-and-mounting) |
| **Reconciliation** | Converging host OS state to match stored Volume state through `SyncVolume` or `SyncVolumes`, described in [TRANSPORTS](../engineering/11_TRANSPORTS.md#reconciliation) |
