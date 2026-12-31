This file describes the things ZFSilo works with as concepts. For each concept, it says what it is, what identifies it, how it relates to others, how it changes over its life and what must always hold. It says nothing about how each concept is stored.

## At a glance

ZFSilo organizes its concepts into two small groups, Cluster and Storage. In entity diagrams below, `||--o{` means one-to-many optional relationships and `||--o|` means one-to-one optional relationships.

| Concept | Group | What it is |
| --- | --- | --- |
| [Host](#cluster) | Cluster | A registered Linux machine acting as `SERVER` or `CLIENT` |
| [Volume](#storage) | Storage | A ZFS-backed storage resource moving through five lifecycle states |
| [Transport](#storage) | Storage | The `ISCSI` or `NVMEOF_TCP` protocol settings and credentials for a Volume |

## Patterns

Both Host and Volume share resource naming, timestamp and transition rules.

- **Identifiers and names.** Every resource carries an immutable prefixed ID (`hst_<slug>` or `vol_<slug>`) matching `^[a-zA-Z0-9-_]+$` after the prefix, plus a canonical name (`hosts/{id}` or `volumes/{id}`).
- **Timestamps.** Every resource records creation and last-update timestamps managed automatically by the control plane.
- **Idempotent transitions.** Lifecycle operations succeed without side effects when the resource is already in the requested state, and reject incompatible parameters (C-01).

## Cluster

The Cluster group models the Linux machines managed by ZFSilo. This diagram shows how Hosts relate to Volumes in both `SERVER` and `CLIENT` roles.

```mermaid
erDiagram
  HOST ||--o{ VOLUME : "serves as server_host"
  HOST ||--o{ VOLUME : "attaches as client_host"
```

**Host** represents one Linux machine that `app` can control. It is identified by an ID such as `hst_give` and canonical name `hosts/hst_give`. A Host holds one **Role**, either `SERVER` (carrying a data-plane `endpoint` such as `give` and a default capacity pool or dataset such as `tank`) or `CLIENT` (carrying no endpoint). It also holds one **Connection**, either `LOCAL` or `REMOTE` (with SSH address, port, username, optional password and `run_as_root` flag). It carries a list of protocol **Identifiers** (`iqn.*` for iSCSI and `nqn.*` for NVMe-oF TCP), a secret protocol **Key** used for data-plane authentication (C-04) and a read-only `by_config` flag marking a Config-managed Host that is read-only through the API (D-0009).

A Host cannot be deleted while any Volume references it as `server_host` or `client_host` (C-05). This invariant is verified in [volume-lifecycle.als](models/volume-lifecycle.als). When deriving target names for a Volume, ZFSilo appends `:{volume_id}` to the `SERVER` Host's IQN or NQN, lowercased with underscores replaced by hyphens.

## Storage

The Storage group models provisioned volumes and their active network export settings. This diagram shows how a Volume contains an optional Transport configuration alongside its Host references.

```mermaid
erDiagram
  VOLUME ||--o| TRANSPORT : "exposes via"
  VOLUME }o--o| HOST : "pinned to server_host"
  VOLUME }o--o| HOST : "connected to client_host"
```

**Volume** represents a ZFS-backed block or filesystem volume. It is identified by an ID such as `vol_pgdata` and canonical name `volumes/vol_pgdata`. It records an immutable `dataset_id` (such as `tank/vol_pgdata`), an immutable **Mode** (`BLOCK` or `FILESYSTEM`), an immutable `sparse` flag, a positive `capacity_bytes`, mutable ZFS **Options** (key-value pairs) and optional loosely structured metadata (`struct`).

Once published, a Volume references its pinned `server_host` (`SERVER` role) and its chosen **Transport**. When connected, it references at most one `client_host` (`CLIENT` role) (C-02). When staged, it records one absolute `staging_path` on that `CLIENT` Host. When mounted, it records one or more absolute `target_paths` bind-mounted from `staging_path` on that `CLIENT` Host.

**Transport** holds the export protocol for a Volume, either `ISCSI` or `NVMEOF_TCP`. It captures target address, target identifier (IQN or NQN), target password, and—while connected—initiator identifier and initiator password derived from the participating Hosts (C-04). `CreateVolume` may record a creation-time transport preference preserved until first `PublishVolume` (defaulting to `ISCSI` when neither creation nor publish specifies one), while active target details are populated on publish.

## Lifecycle

A Volume moves strictly through five ordered states, with every transition repeatable when already satisfied (C-01). This diagram shows the valid states and transitions.

```mermaid
stateDiagram-v2
  [*] --> INITIAL: CreateVolume
  INITIAL --> PUBLISHED: PublishVolume (create Zvol, pin server_host)
  PUBLISHED --> INITIAL: UnpublishVolume (keep server_host and Zvol)
  PUBLISHED --> CONNECTED: ConnectVolume (single CLIENT Host)
  CONNECTED --> PUBLISHED: DisconnectVolume
  CONNECTED --> STAGED: StageVolume
  STAGED --> CONNECTED: UnstageVolume
  STAGED --> MOUNTED: MountVolume (first Target Path)
  MOUNTED --> MOUNTED: MountVolume / UnmountVolume (additional paths)
  MOUNTED --> STAGED: UnmountVolume (last Target Path)
  INITIAL --> [*]: DeleteVolume (destroy Zvol if present)
```

Each state enforces exact structural invariants verified by the Alloy model in [volume-lifecycle.als](models/volume-lifecycle.als).

- **INITIAL.** No target export, no `client_host`, no `staging_path` and no `target_paths`. Before first publish, `server_host` is empty and the Zvol is absent, except when a first `PublishVolume` pins `server_host` after preflight and fails ambiguously before completing Zvol creation or publish (keeping `server_host` pinned for retry or `DeleteVolume`, C-06). If `zfs create` fails and a follow-up check confirms the Zvol is still absent, `PublishVolume` unpins the newly pinned `server_host`. After unpublish, `server_host` stays pinned and the Zvol remains present until `DeleteVolume` destroys it (C-06).
- **PUBLISHED.** A `SERVER` Host is pinned, its Zvol exists, `transport` is set and the target is exported. `client_host`, `staging_path` and `target_paths` are empty.
- **CONNECTED.** Exactly one `CLIENT` Host is authorized on the target and logged in (C-02). `staging_path` and `target_paths` are empty.
- **STAGED.** One `staging_path` is set and mounted on the `CLIENT` Host. `target_paths` is empty.
- **MOUNTED.** One or more `target_paths` are bind-mounted from `staging_path` on the `CLIENT` Host.

`CreateVolume` clears caller-supplied `server_host`, `client_host`, `staging_path` and `target_paths` while preserving a creation-time `transport` preference. Higher-state idempotent repeats succeed when parameters match (`PublishVolume` from `PUBLISHED` through `MOUNTED`, `ConnectVolume` from `CONNECTED` through `MOUNTED` and `StageVolume` in `STAGED` or `MOUNTED`, C-01). `DeleteVolume` is allowed only in `INITIAL`, unpublishes any lingering deterministic target exports and destroys the backing Zvol when `server_host` is pinned (C-06). `UnpublishVolume` is refused while `CONNECTED`, `STAGED` or `MOUNTED`, `DisconnectVolume` is refused while `STAGED` or `MOUNTED`, `UnstageVolume` is refused while `INITIAL`, `PUBLISHED` or `MOUNTED`, `StageVolume`, `MountVolume` and `UnmountVolume` refuse canonical `"/"`, and `MountVolume` refuses a canonical `mount_path` equal to `staging_path`. A newly pinned `server_host` is unpinned only on confirmed Zvol absence, and stays permanently pinned to that Host once the Zvol exists or an ambiguous failure retains the pin (C-06).

## Decisions

- [D-0006 Volume lifecycle and reconciliation](../decisions/0006-volume-lifecycle-and-reconciliation.md)
- [D-0007 Configurable capacity pool](../decisions/0007-configurable-capacity-pool.md)
