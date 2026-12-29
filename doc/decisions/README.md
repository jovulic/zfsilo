# Decisions

Each decision says what was chosen for one part of ZFSilo, and why. A decision lists its choices briefly and links to where they are described.

Each has a Status, Area, Context, Decision, Why and Consequences. Code to change, Options considered, Notes, Deferrals and Open questions follow only if needed.

| ID | Decision | Area | Status | Summary |
| --- | --- | --- | --- | --- |
| [D-0001](0001-go-and-connectrpc.md) | Go and ConnectRPC | API | DECIDED | Implement `app`, `csi` and `lib` in Go and expose `zfsilo.v1` via ConnectRPC, Protobuf, `protovalidate`, OpenAPI and `grpcui`. |
| [D-0002](0002-centralized-control-plane.md) | Centralized control plane | OVERVIEW | DECIDED | Run `app` as the central control plane executing on both `SERVER` and `CLIENT` Hosts, keeping `csi` stateless. |
| [D-0003](0003-cli-wrapping-and-configfs.md) | CLI wrapping and direct configfs | TRANSPORTS | DECIDED | Wrap OS CLIs over `lib/command.Executor` and use direct configfs writes for NVMe-oF DH-HMAC-CHAP ACLs. |
| [D-0004](0004-dual-transports-iscsi-and-nvmeof.md) | Dual transports for iSCSI and NVMe-oF TCP | TRANSPORTS | DECIDED | Support both `ISCSI` (default) and `NVMEOF_TCP` with truncated SHA-256 NVMe serials and glob-based iSCSI device paths. |
| [D-0005](0005-sqlite-gorm-field-encryption.md) | SQLite, GORM and field encryption | STORAGE | DECIDED | Persist state in embedded SQLite via GORM (`json1`) with Argon2id and AES-256-GCM field encryption. |
| [D-0006](0006-volume-lifecycle-and-reconciliation.md) | Volume lifecycle and reconciliation | DOMAIN | DECIDED | Use a five-state lifecycle with lazy Zvol creation, pinned `server_host` and `VolumeSyncer` reconciliation instead of `lib/try`. |
| [D-0007](0007-configurable-capacity-pool.md) | Configurable capacity pool | API | DECIDED | Add a default capacity pool or dataset on `Host.Role.Server` with optional per-request `GetCapacityRequest` overrides. |
| [D-0008](0008-api-contract-options-and-listing.md) | API contract for options and listing | API | DECIDED | Treat `Volume.options` as mutable and defer server-side `ListHosts` and `ListVolumes` `filter` and `order_by`. |
| [D-0009](0009-static-bearer-auth-and-host-sync.md) | Static Bearer auth and config host sync | AUTH | DECIDED | Authenticate API calls with static Bearer tokens, make `by_config` Hosts read-only via API and allow optional SSH passwords. |
| [D-0010](0010-homelab-security-posture.md) | Homelab security posture | SECURITY | DECIDED | Accept ephemeral self-signed TLS, password SSH without host-key pinning and `0777` mounts for homelab use, deferring hardening. |
| [D-0011](0011-repository-tooling-and-commits.md) | Repository tooling and commits | SOURCE | DECIDED | Use the Linux Nix flake dev shell, `direnv`, `just check` via `nix flake check`, `just` (linting `api`, `app`, `csi` and `lib`), OpenSpec and `release-please` commit types plus hidden `spc`. |
| [D-0012](0012-nix-delivery-and-microvm-stack.md) | Nix delivery and MicroVM stack | DELIVERY | DECIDED | Build deterministic binaries and OCI images hermetically with Linux Nix FOD caches and no GHA Nix cache, release via `release-please` to GHCR and test on nested QEMU MicroVMs. |
| [D-0013](0013-code-generation-boundaries.md) | Code generation boundaries | SOURCE | DECIDED | Use Buf, Goverter, Google Wire and `stringer` to generate RPC stubs, OpenAPI docs, converters and wiring. |
