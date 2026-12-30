This file describes how ZFSilo protects credentials, stored metadata and the Linux hosts it controls. It covers secrets, encryption, network exposure and audit logging.

## At a glance

ZFSilo protects operator secrets at rest and isolates target access on the data plane while keeping deployment simple for self-hosted Kubernetes clusters.

| Threat or concern | Defense | Covered in |
| --- | --- | --- |
| Credentials exposed in SQLite file | Argon2id key derivation and AES-256-GCM field encryption | [Encryption](#encryption) |
| Secrets leaked in config logs | `SecretValue` redacts `String()` and `MarshalJSON()` output | [Secrets](#secrets) |
| Unauthorized target mounting | Target ACLs with mutual CHAP or DH-HMAC-CHAP | [AUTH](06_AUTH.md#authentication) |
| Malformed IDs, paths or shell fields | `protovalidate` regex and CEL rules on API requests | [Exposure](#exposure) |
| Untraced API mutations | Structured `slog` logging with ULID `requestId` and `identity` | [Audit](#audit) |

## Secrets

Configuration files carry sensitive fields wrapped in the `SecretValue` type, including `service.keys[].token`, `database.encryptionKey`, `hosts[].key`, `hosts[].connection.remote.password` and `csi`'s `service.secret`. Both `String()` and `MarshalJSON()` emit `REDACTED` so startup config logs never reveal those values. Operators manage secret rotation by updating the JSON config files and restarting `app` or `csi`.

## Encryption

When `database.encryptionKey` is non-empty, `app` generates a 16-byte random salt on first start or loads a stored salt of at least 16 bytes from `system_settings` under `encryption_salt` and derives a 32-byte key using Argon2id (1 iteration, 64 MiB memory, 4 threads). Every sensitive stored field is encrypted with AES-256-GCM using a fresh random nonce, encoded as Base64, and the plaintext slice is cleared before returning (C-04).

Encrypted fields include `Host.Key`, `Host.Connection.Remote.Password` and the target and initiator passwords inside `Volume.Transport`.

## Exposure

ZFSilo runs inside trusted self-hosted or homelab networks with a small set of exposed ports (D-0010).

- **`app` server.** Listens on `service.bindAddress` (default `:8080`) with HTTP/2 and an ephemeral self-signed TLS certificate generated at startup.
- **`csi` server.** Listens on a Unix socket or TCP port (default `:9090`, self-signed TLS when TCP).
- **Linux Hosts.** Expose SSH (`22`), iSCSI (`3260`) and NVMe-oF TCP (`4420`) on the cluster network. `app` connects to `REMOTE` Hosts over SSH using password auth without host-key pinning, and `csi` dials `app` with TLS verification disabled.
- **Filesystem mounts.** Mounted `FILESYSTEM` Target Paths currently set mode `0777` so non-root containers can write without UID mapping.
- **Input validation.** `protovalidate` enforces CEL consistency (`name == 'hosts/' + id` and `name == 'volumes/' + id`), ID prefixes (`hst_`, `vol_`), dataset path characters, non-negative capacity and absolute mount path patterns before handlers run.

Commands are executed via shell templates under `app/internal/command/` (EP-02), so strict validation of IDs, dataset paths and mount paths is critical before reaching handlers.

## Audit

Both `app` and `csi` attach a ULID `requestId` and procedure or method name to every RPC using `slog` structured logging. In `app`, the auth interceptor also attaches the authenticated `identity`. Start time, completion or error status and duration are recorded for every call. SQLite query trace logs omit bind parameters so encryption salts and unencrypted credentials never appear in logs, as [D-0005](../decisions/0005-sqlite-gorm-field-encryption.md) records (C-04). No separate audit log table or long-term retention store exists.

## Decisions

- [D-0005 SQLite, GORM and field encryption](../decisions/0005-sqlite-gorm-field-encryption.md)
- [D-0009 Static Bearer auth and config host sync](../decisions/0009-static-bearer-auth-and-host-sync.md)
- [D-0010 Homelab security posture](../decisions/0010-homelab-security-posture.md)
