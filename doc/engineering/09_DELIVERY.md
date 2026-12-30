This file describes how ZFSilo is built, checked and released as binaries and container images.

## At a glance

A commit moves from local checks to GitHub Actions, automated versioning via `release-please` and Nix-built OCI images pushed to GitHub Container Registry (GHCR). This diagram shows the release pipeline.

```mermaid
flowchart LR
  Commit["Commit on branch"] --> Check["check.yaml (nix flake check --option sandbox true)"]
  Check --> Main["Merge to main"]
  Main --> RP["release-please PR and tag"]
  RP --> Build["Nix OCI image build"]
  Build --> GHCR["Push to ghcr.io/jovulic"]
```

## Build

Nix derivations in `api/default.nix`, `app/default.nix` and `csi/default.nix` target `x86_64-linux` and `aarch64-linux` and produce the API artifacts, the `zfsilo` binary, the `zfsilo-csi` binary and OCI container images for both servers. The `app`, `app-img`, `csi` and `csi-img` outputs are stamped with `<version>-<shortRev>`, reading the base version from `version.txt`, while `api` uses `<version>` alone so unrelated commits do not rebuild it. Both Go builds pass `-trimpath` and inject the version string via `-ldflags` (`app` also passes `-tags "json1"`, D-0005), and both OCI images omit wall-clock `created` timestamps while bundling `pkgs.cacert` and `pkgs.iana-etc`.

All builds run hermetically inside the Nix sandbox without network access or `__noChroot = true`, using shared fixed-output dependency caches in `nix/go-modules.nix` and `nix/buf-cache.nix` (D-0012).

## Checks

GitHub Actions workflow `.github/workflows/check.yaml` runs on push without a GitHub Actions Nix store cache (D-0012). It installs Nix with `sandbox = true` and executes `nix flake check --option sandbox true`, running the flake checks listed in [SOURCE](08_SOURCE.md#tooling). The flake declares both `x86_64-linux` and `aarch64-linux`, while CI currently exercises `x86_64-linux` only.

## Releases

Merging commits to `main` triggers `.github/workflows/release.yaml` using `release-please` configured by `release-please-config.json`. Commit types from [SOURCE](08_SOURCE.md#commits) drive version bumps in `version.txt` and changelog sections in `CHANGELOG.md`.

The workflow serializes runs with a `concurrency` group so back-to-back merges cannot race tags. When `release-please` creates the exact `v<major>.<minor>.<patch>` tag, both the tag step and the publish job check out that tag, and the tag step updates the floating `v<major>` and `v<major>.<minor>` git tags together in a single atomic force-push. The publish job builds both OCI images with Nix sandboxing enabled (`sandbox = true`) and pushes them to `ghcr.io/jovulic/zfsilo` and `ghcr.io/jovulic/zfsilo-csi`, tagged with both `:<version>` and `:<version>-<shortRev>`.

## Decisions

- [D-0011 Repository tooling and commits](../decisions/0011-repository-tooling-and-commits.md)
- [D-0012 Nix delivery and MicroVM stack](../decisions/0012-nix-delivery-and-microvm-stack.md)
