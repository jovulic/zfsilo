This file gives a brief look at the whole of ZFSilo. It covers what surrounds it, the parts it is made of and what it is built with.

ZFSilo runs as two Go binaries, `app` and `csi`. The central `app` server owns persisted metadata, enforces validation and authentication, and executes storage commands on Linux `SERVER` and `CLIENT` Hosts. The `csi` server is a thin stateless adapter translating CSI v1 gRPC calls into ConnectRPC requests to `app`. The [product document](../product/01_PRODUCT.md) covers what ZFSilo does and why, and [PRINCIPLES](02_PRINCIPLES.md) covers what drives its design.

## Context

ZFSilo sits between storage callers and the Linux hosts that hold ZFS pools or mount volumes. This diagram shows the external systems around ZFSilo and what passes between them.

```mermaid
flowchart LR
  K8s["Kubernetes"] -- "CSI gRPC" --> ZFSilo["ZFSilo (csi and app)"]
  Caller["Direct API caller"] -- "ConnectRPC" --> ZFSilo
  ZFSilo -- "ZFS and target CLI" --> Server["SERVER Host (hst_give)"]
  ZFSilo -- "Initiator, fs and mount CLI" --> Client["CLIENT Host (hst_take)"]
  Server -- "iSCSI or NVMe-oF TCP" --> Client
```

| Outside ZFSilo | Owned by | What is exchanged |
| --- | --- | --- |
| Kubernetes | Cluster operator | CSI v1 Identity, Controller and Node RPCs over gRPC |
| Direct API caller | Operator or automation | `zfsilo.v1` ConnectRPC or gRPC requests and JSON/protobuf responses |
| `SERVER` Host (`hst_give`) | Cluster operator | Shell commands over SSH or local exec for ZFS, `targetcli`, `nvmetcli` and configfs |
| `CLIENT` Host (`hst_take`) | Cluster operator | Shell commands over SSH or local exec for `iscsiadm`, `nvme`, `mkfs.ext4`, `mount` and `df` |

## Building blocks

Each part of ZFSilo has one clear responsibility. This diagram shows how the building blocks connect.

```mermaid
flowchart LR
  CSI["CSI adapter"] --> API["API server"]
  API --> Auth["Auth and security"]
  API --> Storage["SQLite store"]
  API --> Transports["Transports and sync"]
  Auth --> Storage
  Transports --> Storage
```

| Block | Responsible for |
| --- | --- |
| [API](04_API.md) | Serves `zfsilo.v1` ConnectRPC and gRPC handlers, validation, health, reflection, OpenAPI and `grpcui` |
| [STORAGE](05_STORAGE.md) | Persists `Host`, `Volume` and system settings in SQLite through GORM with encrypted fields |
| [AUTH](06_AUTH.md) | Verifies Bearer tokens, configures host execution credentials and derives data-plane CHAP keys |
| [SECURITY](07_SECURITY.md) | Redacts config secrets, encrypts credentials at rest, validates inputs and logs requests |
| [TRANSPORTS](11_TRANSPORTS.md) | Runs typed CLI wrappers for ZFS, iSCSI, NVMe-oF TCP, filesystems and mounts, plus `VolumeSyncer` |
| [CSI](12_CSI.md) | Translates CSI v1 RPCs and errors onto `zfsilo.v1` calls without holding state |

## How it works

A typical volume mount flows through every building block once.

- **Register.** Startup config sync or `HostService` stores `SERVER` Host `hst_give` and `CLIENT` Host `hst_take` in [STORAGE](05_STORAGE.md).
- **Create.** Kubernetes calls `csi`, which forwards `CreateVolume` through [CSI](12_CSI.md) and [API](04_API.md) to persist `vol_pgdata` as `INITIAL`.
- **Publish.** `PublishVolume` lazily creates the Zvol on `hst_give`, pins `server_host` and exports an iSCSI or NVMe-oF TCP target in [TRANSPORTS](11_TRANSPORTS.md).
- **Connect.** `ConnectVolume` authorizes `hst_take` on `hst_give` with mutual credentials from [AUTH](06_AUTH.md) and logs in from `hst_take`.
- **Stage and mount.** `StageVolume` formats and mounts the device at the Staging Path on `hst_take`, and `MountVolume` bind-mounts each Target Path.
- **Reconcile.** `SyncVolume` or `SyncVolumes` re-checks each layer on both Hosts and restores missing OS state to match SQLite.

## Technology

These choices shape multiple building blocks across ZFSilo.

| Block or concern | Choice | Decision |
| --- | --- | --- |
| Language and RPC | Go with ConnectRPC, Protobuf, `protovalidate`, OpenAPI and `grpcui` | [D-0001](../decisions/0001-go-and-connectrpc.md) |
| Control-plane topology | Centralized `app` server with thin stateless `csi` adapter | [D-0002](../decisions/0002-centralized-control-plane.md) |
| OS integration | Typed CLI wrappers over `lib/command.Executor` and direct configfs for NVMe-oF auth | [D-0003](../decisions/0003-cli-wrapping-and-configfs.md) |
| Storage protocols | Dual transports supporting `ISCSI` and `NVMEOF_TCP` | [D-0004](../decisions/0004-dual-transports-iscsi-and-nvmeof.md) |
| Persistence and encryption | Embedded SQLite via GORM (`json1`) with Argon2id and AES-256-GCM | [D-0005](../decisions/0005-sqlite-gorm-field-encryption.md) |
| API auth and host sync | Static Bearer tokens in `app` config plus startup `by_config` host sync | [D-0009](../decisions/0009-static-bearer-auth-and-host-sync.md) |
| Tooling and commits | Nix flake dev shell, `direnv`, `just`, OpenSpec and three-letter commit types | [D-0011](../decisions/0011-repository-tooling-and-commits.md) |
| Build, delivery and test env | Nix binaries and OCI images via `release-please`, plus QEMU MicroVM dev stack | [D-0012](../decisions/0012-nix-delivery-and-microvm-stack.md) |
| Code generation | Buf, Goverter and Google Wire | [D-0013](../decisions/0013-code-generation-boundaries.md) |
