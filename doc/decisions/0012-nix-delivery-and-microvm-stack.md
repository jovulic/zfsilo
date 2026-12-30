# D-0012 Nix delivery and MicroVM stack

**Status:** DECIDED
**Area:** DELIVERY

## Context

ZFSilo distributes `app` and `csi` binaries and container images via GHCR and needs a reproducible way to test real Linux kernel ZFS, iSCSI and NVMe-oF TCP behavior without external lab hardware (T-03, C-03).

## Decision

- Package `api`, `app`, `csi` and their OCI images hermetically inside the Nix sandbox for `x86_64-linux` and `aarch64-linux`, replacing `__noChroot = true` with shared fixed-output dependency caches in `nix/go-modules.nix` and `nix/buf-cache.nix`, as described in [DELIVERY](../engineering/09_DELIVERY.md).
- Produce deterministic builds by passing `-trimpath` to Go builds, omitting `created = "now"` on OCI images and omitting `commitHashShort` from `api`'s derivation version.
- Enforce `sandbox = true` in `.github/workflows/check.yaml` and `.github/workflows/release.yaml` without a GitHub Actions Nix store cache. Serialize release runs with a `concurrency` group, check out the release tag and update floating `v<major>` and `v<major>.<minor>` tags atomically.
- Maintain a nested QEMU NixOS MicroVM dev stack (`give` and `take`) exposed directly via `nixosConfigurations.dev` (`nix/stacks/dev/host.nix`) and orchestrated by `process-compose` under `nix/stacks/dev/`, as described in [OPERATIONS](../engineering/10_OPERATIONS.md#environments).

## Options considered

- **`pkgs.buildGoModule` with `vendorHash` vs `nix/go-modules.nix`.** Rejected `buildGoModule` because ZFSilo is a four-module `go.work` workspace where `app` and `csi` import sibling modules `api` and `lib`. A single workspace `GOPROXY` fixed-output derivation avoids duplicating vendor hashes across `app`, `csi`, `go-test-*` and `go-lint-*`.
- **Vendoring `protovalidate` vs `nix/buf-cache.nix`.** Rejected vendoring because it duplicates an upstream module already pinned by digest in `api/buf.lock` and forces rewriting `api/buf.gen.yaml` to stop using `module:` matching.
- **GitHub Actions Nix store cache vs no CI cache.** Rejected GitHub Actions caching (`magic-nix-cache-action` or custom `nix copy` plumbing) because full-store caches perform poorly under 10 GB eviction churn and branch-scoping limits, and custom plumbing is not warranted for a solo repository. Cachix is the upgrade path if CI latency or registry reliability later becomes an issue.

## Why

- Not recorded for choosing Nix OCI packaging, `release-please` or the nested QEMU MicroVM stack.
- Narrowing flake outputs to Linux matches ZFSilo's Linux hosts and MicroVMs and removes Nixpkgs 26.05 `x86_64-darwin` deprecation warnings.
- Fixed-output caches allow `nix flake check --option sandbox true` and release builds to run hermetically without disabling sandboxing.
- Deterministic binary and image outputs avoid wall-clock digest churn and prevent unrelated commits from rebuilding `api`.

## Consequences

- Developers and CI reproduce binaries, images and multi-node kernel tests from one flake with Nix sandboxing enforced.
- Updating Go dependencies or `api/buf.lock` (or `pkgs.buf`) requires bumping `outputHash` in `nix/go-modules.nix` or `nix/buf-cache.nix`. Short input hashes in each cache's `name` force a refetch on change, and new Buf dependencies also need a matching import in `nix/buf-cache.nix`'s synthetic `dep.proto` (verified strictly against `api/buf.lock`).
- Because `go.work` resolves divergent dependency versions across modules via MVS, `nix/go-modules.nix` caches only the workspace-selected versions, so offline consumers must keep `go.work` and all four `go.{mod,sum}` files active (never `GOWORK=off`).
- Unhashed `.info` metadata drift on `proxy.golang.org` can trigger `outputHash` mismatches on cacheless CI while warm local stores keep passing. Verify or refresh with `--rebuild` or `lib.fakeHash`.
- Omitting `pkgs.go.version` from `nix/go-modules.nix`'s `name` avoids refetch churn on Go patch bumps, so `flake.lock` bumps affecting `pkgs.go` should be verified locally with `--rebuild`.
- Omitting a CI Nix cache means every `check.yaml` push re-fetches Go and Buf dependencies from `proxy.golang.org` and `buf.build` and rebuilds `protoc-gen-connect-openapi`, while the `release.yaml` matrix legs (`app` and `csi`) only re-fetch Go dependencies from `proxy.golang.org`, coupling CI and releases to upstream registry availability.
