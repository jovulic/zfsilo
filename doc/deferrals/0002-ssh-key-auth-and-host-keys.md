# DF-0002 SSH key authentication and host-key verification

**Builds on:** [D-0010 Homelab security posture](../decisions/0010-homelab-security-posture.md), [D-0003 CLI wrapping and direct configfs](../decisions/0003-cli-wrapping-and-configfs.md)
**Users notice:** Yes

## What it adds

Today, `lib/command.RemoteExecutor` connects to `REMOTE` Hosts using SSH password authentication only and ignores server host keys (`ssh.InsecureIgnoreHostKey`). Adding SSH private key authentication (with optional passphrase) and `known_hosts` or pinned host-key verification would eliminate shared root passwords and protect against man-in-the-middle interception on SSH connections.

## When

Worth doing when operators manage Hosts outside a single trusted homelab network or disable SSH password login on cluster nodes.
