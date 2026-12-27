# D-0012 Nix delivery and MicroVM stack

**Status:** DECIDED
**Area:** DELIVERY

## Context

ZFSilo distributes `app` and `csi` binaries and container images via GHCR and needs a reproducible way to test real Linux kernel ZFS, iSCSI and NVMe-oF TCP behavior without external lab hardware (T-03, C-03).

## Decision

- Package `api`, `app`, `csi` and their OCI images with Nix derivations in `flake.nix`, publishing releases to GHCR via `release-please` and GitHub Actions, as described in [DELIVERY](../engineering/09_DELIVERY.md).
- Maintain a nested QEMU NixOS MicroVM dev stack (`give` and `take`) orchestrated by `process-compose` under `nix/stacks/dev/`, as described in [OPERATIONS](../engineering/10_OPERATIONS.md#environments).

## Code to change

- Update `.github/workflows/release.yaml` to call the renamed kebab-case flake apps (`app-image-build`, `app-image-push`, `csi-image-build`, `csi-image-push`) instead of the old camelCase names (`appImageBuild`, `appImagePush`, `csiImageBuild`, `csiImagePush`) renamed in commit `ac9018b`.
- Remove the unused `gh-token` remote line pointing at `jovulic/release-please-action.git` in `.github/workflows/release.yaml`.

## Why

- Not recorded for choosing Nix OCI packaging, `release-please` or the nested QEMU MicroVM stack.

## Consequences

- Developers and CI can reproduce the exact binaries, images and multi-node kernel test setup from one flake.
- `api`, `app` and `csi` Nix builds currently set `__noChroot = true` so `buf` and Go can access the network during builds.
