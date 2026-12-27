This file covers what shapes ZFSilo's design, including the facts that drive it and the principles followed in making it. The [overview](01_OVERVIEW.md) describes the design itself.

## What shapes the design

A small set of project facts drives most architectural decisions.

| Fact | What it means for the design |
| --- | --- |
| Self-hosted and homelab Kubernetes target | Operational simplicity beats multi-region scale or heavy external databases |
| Linux kernel ZFS, LIO and `nvmet` stack | ZFSilo wraps standard OS utilities rather than embedding storage engines (T-01) |
| Solo maintainer | Code generation, one repository workspace and minimal moving parts keep upkeep low |
| Single-node `SINGLE_NODE_WRITER` workloads | Each Volume connects to at most one `CLIENT` Host with exclusive ACLs (C-02, C-04) |
| Kernel behavior cannot be mocked reliably | A reproducible MicroVM stack runs real ZFS, iSCSI and NVMe-oF TCP tests (T-03, C-03) |

## Principles

These principles guide design choices across the codebase. When a decision departs from one, the decision explains why.

### EP-01 Thin stateless CSI adapter

Keep all persisted state and all OS command execution in `app`, never in `csi`.

Because `csi` only validates CSI requests, translates IDs and errors, and calls `zfsilo.v1` RPCs, there is one source of truth for storage state and credentials. A `csi` restart never loses state or orphans local tracking files. See [CSI](12_CSI.md) for the mapping boundary.

### EP-02 Typed OS wrappers over a single executor interface

Put every shell command inside a typed package under `app/internal/command/` that accepts `lib/command.Executor`.

Separating command construction from transport (`LOCAL`, `REMOTE` SSH or mock) lets tests exercise wrappers without SSH and lets `app` target any registered Linux Host uniformly. Avoid invoking `os/exec` directly inside service handlers. See [TRANSPORTS](11_TRANSPORTS.md#execution).

### EP-03 Code-generated boundaries

Generate RPC stubs, OpenAPI docs, DB-to-API converters and dependency injection wiring from source schemas rather than hand-maintaining boilerplate.

Buf produces Go ConnectRPC types and OpenAPI v3 specs from Protobuf, Goverter produces Host and Volume converters, and Google Wire connects service constructors. Hand-written glue drifts silently when schemas change. See [SOURCE](08_SOURCE.md#code).

### EP-04 Minimal runtime footprint

Ship self-contained binaries with an embedded SQLite database and no mandatory external coordinator or message broker.

Self-hosted clusters benefit from deploying `app` and `csi` as single binaries or small Nix-built OCI images configured with one JSON file. See [STORAGE](05_STORAGE.md) and [DELIVERY](09_DELIVERY.md).

### EP-05 Reconciliation over distributed rollback

Persist intended Volume state explicitly and converge host OS state through `VolumeSyncer` instead of maintaining multi-host undo stacks.

Storage mutations span SQLite, a `SERVER` Host and a `CLIENT` Host, where a network drop can leave rollback itself failing halfway. An explicit five-state lifecycle plus repeatable `SyncVolume` reconciliation handles partial failures cleanly without brittle compensating code. See [TRANSPORTS](11_TRANSPORTS.md#reconciliation).
