This file describes ZFSilo's network API. It covers paths and resources, access, reads, writes, errors and versions.

## At a glance

The `app` server exposes the `zfsilo.v1` API over ConnectRPC on HTTP/2 with TLS, which also speaks gRPC natively. It serves gRPC health, gRPC reflection, an embedded OpenAPI v3 YAML document at `/v1` and a `grpcui` explorer at `/`. The `csi` binary serves a separate CSI v1 gRPC API described in [CSI](12_CSI.md). The exact message definitions live in `api/src/zfsilo/v1/zfsilo.proto` and generated specs in `api/gen/`.

| Service | Example path | What it covers |
| --- | --- | --- |
| `Service` | `/zfsilo.v1.Service/GetCapacity` | Reports free storage bytes across `SERVER` Hosts |
| `HostService` | `/zfsilo.v1.HostService/GetHost` | Manages [Host](03_DOMAIN.md#cluster) registrations (`hst_give`, `hst_take`) |
| `VolumeService` | `/zfsilo.v1.VolumeService/PublishVolume` | Manages [Volume](03_DOMAIN.md#storage) CRUD, lifecycle transitions, stats and sync (`vol_pgdata`) |

## Paths

ConnectRPC routes follow `/zfsilo.v1.<Service>/<Method>` using POST requests with protobuf or JSON payloads. Resource-bearing requests pass either a bare ID (such as `hst_give` or `vol_pgdata`) for lookup RPCs or a canonical resource name (`hosts/hst_give` or `volumes/vol_pgdata`) for cross-resource references, matching the rules in [DOMAIN](03_DOMAIN.md#patterns).

## Access

Every RPC on `Service`, `HostService` and `VolumeService` passes through logging, Bearer token authentication and `protovalidate` interceptors in that order. Details of token verification and caller identity live in [AUTH](06_AUTH.md). The gRPC health check, reflection endpoints, `/v1` OpenAPI route and `/` `grpcui` route are served without Bearer token auth.

## Reads

Single-resource lookups (`GetHost`, `GetVolume`) read by immutable ID. List RPCs (`ListHosts`, `ListVolumes`) order results by `create_time desc` and paginate with an opaque Base64-encoded JSON offset and limit token (default page size 25, maximum 100). A `next_page_token` is returned when the page is full. Server-side `filter` and `order_by` fields are defined on the list messages but are not yet implemented, as [D-0008](../decisions/0008-api-contract-options-and-listing.md) records.

`GetCapacity` queries available bytes from each `SERVER` Host's default capacity pool or dataset and supports optional dataset and server-host filters on the request, as [D-0007](../decisions/0007-configurable-capacity-pool.md) records. `StatsVolume` reads byte usage from ZFS properties for `BLOCK` Volumes and byte plus inode usage from `df` on the Staging Path for `FILESYSTEM` Volumes.

## Writes

Create and delete RPCs manage stored records and backing storage safely.

- **Create.** `CreateHost` inserts a Host record. `CreateVolume` inserts a Volume record in `INITIAL` state without creating its Zvol yet (C-06).
- **Partial update.** `UpdateHost` and `UpdateVolume` accept a `google.protobuf.Struct` containing `id` plus mutable fields only. `UpdateHost` rejects `by_config = true` Hosts with `FailedPrecondition` (D-0009) and otherwise updates `connection`, `ids` and `key`. `UpdateVolume` updates `struct`, `capacity_bytes` and `options` (D-0008), then pushes `volsize` and properties to ZFS and triggers client rescan and online resize when connected.
- **Delete.** `DeleteHost` rejects `by_config = true` Hosts (D-0009) and Hosts still referenced by any Volume (C-05). `DeleteVolume` requires `INITIAL` state and destroys the backing Zvol when `server_host` is pinned (C-06).
- **Lifecycle and sync.** `PublishVolume`, `UnpublishVolume`, `ConnectVolume`, `DisconnectVolume`, `StageVolume`, `UnstageVolume`, `MountVolume` and `UnmountVolume` advance or reverse one step of the five-state lifecycle and succeed idempotently when already in the target state or a matching higher state (C-01). Per-volume in-memory locks serialize mutations on the same Volume while allowing operations on distinct Volumes to run concurrently, and waiting callers honor context cancellation. `SyncVolume` and `SyncVolumes` run [Reconciliation](11_TRANSPORTS.md#reconciliation) on demand, with `SyncVolumes` bounding concurrency across workers and skipping concurrently deleted Volumes.

## Errors

Handlers return ConnectRPC error codes mapped directly from validation, state and backend outcomes.

| Code | When returned |
| --- | --- |
| `InvalidArgument` | Request fails `protovalidate` rules, malformed page token, wrong field type in update struct, invalid Host role, missing `SERVER` endpoint, or invalid lifecycle state transition |
| `Unauthenticated` | Missing, malformed or unknown Bearer token |
| `NotFound` | Referenced Host or Volume does not exist |
| `AlreadyExists` | Create conflicts with an existing Host or Volume ID |
| `FailedPrecondition` | `UpdateHost` or `DeleteHost` on a `by_config = true` Host (D-0009), `DeleteHost` while referenced by Volumes or during an in-flight `ConnectVolume` attachment (C-05), `ConnectVolume` when already connected to a different `CLIENT` Host (C-02, C-03), or `DeleteVolume` when ZFS reports `dataset is busy` |
| `Aborted` | Optimistic `update_time` check detects a concurrent Volume or Host modification during a lifecycle commit |
| `Canceled` / `DeadlineExceeded` | Caller context is canceled or expires while waiting on a lock or running sync |
| `Internal` | Unexpected database, executor, missing nested transport detail or OS command failure |

## Versions

The API is package-versioned under `zfsilo.v1`, and the repository is still pre-`v1.0`. Buf enforces `STANDARD` lint rules (excluding vendored `src/gnostic`) and `FILE`-level breaking-change checks in `api/buf.yaml`. Callers should pin compatible `app` and `csi` versions together while the API remains on `v0.x`.

## Decisions

- [D-0001 Go and ConnectRPC](../decisions/0001-go-and-connectrpc.md)
- [D-0007 Configurable capacity pool](../decisions/0007-configurable-capacity-pool.md)
- [D-0008 API contract for options and listing](../decisions/0008-api-contract-options-and-listing.md)
