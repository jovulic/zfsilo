This file describes how ZFSilo runs once built. It covers deployments, host prerequisites, environments, rollouts and observability.

## At a glance

ZFSilo targets self-hosted and homelab Kubernetes clusters running on Linux, plus a local NixOS MicroVM stack for development and verification.

| Deployment | Serves | Where it runs |
| --- | --- | --- |
| Homelab or self-hosted cluster | Workloads requesting persistent volumes via Kubernetes CSI | Linux Kubernetes cluster and ZFS storage host(s) |
| Local MicroVM dev stack | Maintainer testing and `just test` verification (T-03) | Local QEMU host running nested `give` and `take` MicroVMs |

## Deployments

Both `app` and `csi` start with `start --config <path>`, accepting either a file path or `-` for stdin. They terminate gracefully on `SIGINT` and `SIGTERM` via `graterm` with a one-minute shutdown timeout.

On startup, `app` opens SQLite, initializes encryption, runs `AutoMigrate`, starts its HTTPS ConnectRPC/gRPC server (plus `grpcui` reflection loopback), and runs `SyncHosts` to reconcile every Config-managed Host in `hosts`. Because `app` uses in-memory locks that do not coordinate across processes (D-0006), Kubernetes deployments must run a single `app` instance with a `Recreate` rollout strategy rather than overlapping `RollingUpdate` pods. The `csi` binary resolves its `node.host` ID from one of three sources configured in `node.host.type`: a literal `VALUE`, an environment variable (`ENV`) or a file (`PATH`).

## Infrastructure

Target Linux machines must provide standard kernel modules and userland tools before ZFSilo manages them (T-01).

- **`SERVER` Host packages and modules.** OpenZFS (`zfs`, `zpool`), `targetcli` (LIO), `nvmetcli`, kernel modules `nvmet` and `nvmet-tcp`, and an existing ZFS pool (such as `tank`).
- **`CLIENT` Host packages and modules.** `open-iscsi` (`iscsiadm`), `nvme-cli`, kernel modules `nvme-tcp` and `nvme-fabrics`, `e2fsprogs` (`mkfs.ext4`, `resize2fs`), `blkid`, `mount`, `umount`, `mountpoint`, `df` and `install`.
- **Network ports.** Allow SSH (`22`) from `app` to `REMOTE` Hosts, iSCSI (`3260`) and NVMe-oF TCP (`4420`) from `CLIENT` Hosts to `SERVER` Hosts, `app` HTTPS (`8080`) from `csi` and operators, and `csi` (`9090` if using TCP instead of a Unix socket).

## Environments

Self-hosted clusters differ from the local dev stack only in how Hosts and config are wired.

The local dev stack in `nix/stacks/dev/` runs a QEMU NixOS `host` VM that manages two nested MicroVMs on bridge `virbr0` (`10.0.0.1/24` with LLMNR hostname resolution). VM `give` acts as the `SERVER` Host with a mirrored ZFS pool `tank` on loopback disk images, LIO and `nvmet`. VM `take` acts as the `CLIENT` Host with `open-iscsi` and `nvme-cli`. Running `just dev` launches `process-compose` to start the VM host and forward SSH tunnels on `127.0.0.1:9000` (`give:22`) and `127.0.0.1:9100` (`take:22`), matching `app/config.json`.

## Releasing

Operators roll out a release produced by [DELIVERY](09_DELIVERY.md#releases) by pulling the new `ghcr.io/jovulic/zfsilo` and `ghcr.io/jovulic/zfsilo-csi` image tags (or Nix binaries) and restarting `app` with a `Recreate` strategy (so old and new pods never overlap) and `csi`. Keeping compatible versions of `app` and `csi` aligned matters while the API is pre-`v1.0`. After a host reboot or service upgrade, operators call `SyncVolumes` to re-verify active exports, sessions and mounts against SQLite (EP-05).

Rolling back means deploying the prior version's images or binaries, provided no incompatible schema changes occurred in SQLite.

## Observability

Both `app` and `csi` emit structured `slog` logs configured via `log.format` (`JSON` or `TEXT`) and `log.level` (`DEBUG`, `INFO`, `WARN` or `ERROR`). Every RPC log carries a ULID `requestId`, procedure or method name and response duration, and `app` includes the authenticated `identity`.

The `app` server exposes unauthenticated gRPC health checks (`grpc.health.v1.Health`) for `Service`, `VolumeService` and `HostService`, gRPC reflection for tooling, the OpenAPI v3 YAML spec at `/v1` and an interactive `grpcui` web UI at `/`. Metrics and alerting are not built in.

## Decisions

- [D-0006 Volume lifecycle and reconciliation](../decisions/0006-volume-lifecycle-and-reconciliation.md)
- [D-0009 Static Bearer auth and config host sync](../decisions/0009-static-bearer-auth-and-host-sync.md)
- [D-0012 Nix delivery and MicroVM stack](../decisions/0012-nix-delivery-and-microvm-stack.md)
