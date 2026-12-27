# DF-0003 Non-root filesystem mount permissions

**Builds on:** [D-0010 Homelab security posture](../decisions/0010-homelab-security-posture.md)
**Users notice:** Yes

## What it adds

Today, `MountVolume` and `VolumeSyncer.syncMount` run `chmod 0777` on mounted `FILESYSTEM` Target Paths so unprivileged containers can write to freshly formatted `ext4` volumes. Replacing that with proper UID/GID or `fsGroup`-aware ownership (or passing permissions through CSI volume capabilities) would follow least privilege on shared worker nodes.

## When

Worth doing when running multi-user or hardened Kubernetes workloads with strict pod security standards that disallow world-writable mount roots.
