This file describes how ZFSilo knows who is calling and what they may do. It covers control-plane authentication, host execution credentials, storage data-plane authentication and access checks.

## At a glance

Authentication operates at three independent boundaries. This diagram shows where credentials are checked along the path from a caller to a mounted block device.

```mermaid
flowchart LR
  Caller["CSI or API caller"] -- "Bearer token" --> App["app server"]
  App -- "Local sudo or SSH" --> Server["SERVER Host (hst_give)"]
  App -- "Local sudo or SSH" --> Client["CLIENT Host (hst_take)"]
  Server <-- "Mutual CHAP or DH-HMAC-CHAP" --> Client
```

## Authentication

Each boundary verifies identity using credentials configured by the operator.

- **Control-plane API.** Every RPC on `Service`, `HostService` and `VolumeService` requires an `Authorization` header with a `Bearer` token. The auth interceptor compares the presented token in constant time against the `service.keys` list in `app`'s JSON configuration and attaches the matched `identity` string to the request context and logger. The `csi` driver attaches its `service.secret` value as a Bearer token on every outbound request to `app`.
- **CSI gRPC endpoint.** The `csi` server has no RPC-level authentication interceptor. In Kubernetes it binds to a local Unix socket or runs within the cluster network boundary.
- **Host execution.** To execute commands on a Host, `app` either runs locally (with optional `sudo` when `run_as_root` is set) or opens an SSH connection using the `username` and `password` stored on that Host's `REMOTE` connection record.
- **Storage data plane.** During `ConnectVolume`, `app` derives per-direction authentication between the `SERVER` Host's key and the `CLIENT` Host's key (C-04). For `ISCSI`, `targetcli` and `iscsiadm` enforce mutual CHAP using each Host's IQN as username and its `Host.Key` as password. For `NVMEOF_TCP`, ZFSilo derives DH-HMAC-CHAP keys formatted as `DHHC-1:00:<base64(sha256(key) || crc32le)>:` and writes them to configfs and `nvme connect`.

## Permissions

ZFSilo applies uniform full access at the control plane and strict per-volume isolation on the data plane.

- **API authorization.** Any valid Bearer token in `service.keys` can call every authenticated RPC across all Hosts and Volumes. There are no per-user roles or namespace scopes.
- **Target ACLs.** Every published target disables open access (`generate_node_acls = 0` and `authentication = 1` for `ISCSI`, `allow_any_host = 0` for `NVMEOF_TCP`). Only the single connected `CLIENT` Host's IQN or NQN receives an ACL entry for that Volume, such as `hst_take` connecting to `vol_pgdata` on `hst_give` (C-02, C-04).

## Decisions

- [D-0004 Dual transports for iSCSI and NVMe-oF TCP](../decisions/0004-dual-transports-iscsi-and-nvmeof.md)
- [D-0009 Static Bearer auth and config host sync](../decisions/0009-static-bearer-auth-and-host-sync.md)
- [D-0010 Homelab security posture](../decisions/0010-homelab-security-posture.md)
