# DF-0001 TLS verification and custom certificates

**Builds on:** [D-0010 Homelab security posture](../decisions/0010-homelab-security-posture.md)
**Users notice:** Yes

## What it adds

Today, both `app` and `csi` generate ephemeral self-signed TLS certificates at startup, and `csi` (plus `grpcui` loopback) disables certificate verification with `InsecureSkipVerify`. Adding custom certificate configuration would let operators supply CA-signed or cert-manager certificates on `app` and `csi` TCP listeners and enable full TLS verification (plus optional mTLS) on the `csi`-to-`app` connection.

## When

Worth doing when ZFSilo runs across untrusted networks, outside a single private homelab LAN, or when cluster policy forbids `InsecureSkipVerify`.
