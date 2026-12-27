# D-0010 Homelab security posture

**Status:** DECIDED
**Area:** SECURITY

## Context

ZFSilo targets self-hosted and homelab Kubernetes clusters running on trusted private networks. The current implementation generates ephemeral self-signed TLS certificates with verification skipped, uses password-only SSH without host-key verification, and applies `chmod 0777` to mounted `FILESYSTEM` Target Paths. The maintainer confirmed these shortcuts are acceptable for now and should be tracked as deferrals rather than blocking current work.

## Decision

- Accept ephemeral self-signed TLS certificates with `InsecureSkipVerify` for `app` and `csi` TCP listeners, as described in [SECURITY](../engineering/07_SECURITY.md#exposure).
- Accept SSH password authentication without host-key pinning for `REMOTE` Host execution.
- Apply mode `0777` on mounted `FILESYSTEM` Target Paths so non-root containers can write without UID mapping.

## Why

- Self-signed certificates let HTTP/2 with TLS work out of the box without provisioning a CA in local or homelab setups (recorded in `lib/selfcert/selfcert.go`).
- Keeping homelab setup simple avoids blocking core storage work on PKI and pod-security plumbing.

## Consequences

- At-rest SQLite encryption and data-plane CHAP/DH-HMAC-CHAP ACLs still protect stored credentials and target access (C-04).
- Deployments must rely on a trusted private cluster network until TLS, SSH and mount-permission hardening land.

## Deferrals

- [DF-0001 TLS verification and custom certificates](../deferrals/0001-tls-verification-and-custom-certs.md)
- [DF-0002 SSH key authentication and host-key verification](../deferrals/0002-ssh-key-auth-and-host-keys.md)
- [DF-0003 Non-root filesystem mount permissions](../deferrals/0003-non-root-mount-permissions.md)
