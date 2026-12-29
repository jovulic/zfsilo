## Why

The repository's merge gate (`just check`), Nix derivations and release workflow are currently broken or impure. `just check` fails on six lint errors in `app/`, `api/` and `lib/` are not linted, three Go files are unformatted, `api/`, `app/` and `csi/` Nix builds require `__noChroot = true` to reach the network, `app/default.nix` and root `just test_short` omit the `json1` build tag required for SQLite JSON columns (D-0005, EP-04), `app-img` and `csi-img` set `created = "now"` and omit `-trimpath`, `nix flake check` fails on `nixosConfigurations.dev` and warns on missing app metadata and Darwin deprecation without actually building `packages.*` or checking `api/gen/` drift, and `.github/workflows/release.yaml` invokes removed camelCase flake app names with `sandbox = false`, checks out `main` instead of the release tag, updates floating tags non-atomically and lacks concurrency serialization. Fixing these issues now establishes a clean, hermetic Nix verification and release foundation before functional bug fixes land (D-0011, D-0012, T-03).

## What Changes

- Fix the six `staticcheck QF1012` lint errors in `app/internal/command/mount/mount.go` and `app/internal/command/zfs/zfs.go`, format the three unformatted Go files (`app/internal/converter/volume_test.go`, `app/internal/service/service_volume.go`, `csi/internal/service/util.go`), fix the five lint errors (`mnd` and `testpackage`) in `lib/` without changing Argon2id parameters, disable deprecated `gomodguard` in `{app,csi,lib}/.golangci.yaml`, add `-tags "json1"` to `app/justfile` test recipes and delegate root `just test_short` for `app` to `app/justfile`.
- Exclude vendored `src/gnostic` from `api/buf.yaml` lint checks, add a `lint` recipe to `api/justfile` and `lib/justfile`, and add both `api/` and `lib/` to root `just lint`.
- Remove `__noChroot = true` from `api/default.nix`, `app/default.nix` and `csi/default.nix` by introducing fixed-output dependency caches (`nix/go-modules.nix` and `nix/buf-cache.nix`) instantiated once in `flake.nix`, tighten source filters (keeping `api/api.go` and `api/gen/openapi/zfsilo/v1/` for `app`) and drop unused `nativeBuildInputs`, clean `gen/` and drop `commitHashShort` in `api/default.nix`, pass `-tags "json1"` in `app/default.nix` (D-0005, EP-04), pass `-trimpath` in `app/default.nix` and `csi/default.nix`, and drop `created = "now"` from `app-img` and `csi-img` for deterministic OCI digests.
- Narrow `flake.nix` `systems` to Linux (`x86_64-linux` and `aarch64-linux`), add `meta.description` to generated flake apps, interpolate package derivations directly in image apps rather than shelling out to `nix build`, and flatten `nixosConfigurations.dev` directly to `host.nix` (removing `nix/stacks/dev/cluster.nix` and updating references in `flake.nix` and `justfile`).
- Add `perSystem.checks` in `flake.nix` covering deliverable builds (`api`, `app`, `app-img`, `csi`, `csi-img`), generated-code drift (`api-gen-diff`), `fmt`, `openspec`, `buf-lint`, and per-module `go-test-{app,csi,lib}` and `go-lint-{app,csi,lib}`; refresh committed `api/gen/` with pinned nixpkgs plugins so `api-gen-diff` passes; and have `just check` warn on untracked files before running `nix flake check --option sandbox true`, while keeping fast inner-loop `just` recipes available (D-0011).
- Update `.github/workflows/check.yaml` to run `nix flake check --option sandbox true` directly (with no GitHub Actions Nix store cache) and fix `.github/workflows/release.yaml` to call the kebab-case flake apps (`app-image-build`, `app-image-push`, `csi-image-build`, `csi-image-push`), enforce `sandbox = true`, serialize runs with a workflow-level `concurrency` group, remove the stray `gh-token` remote line pointing to `jovulic/release-please-action.git`, check out the exact release `tag_name`, and update floating major/minor tags atomically with `git push --force --atomic` (D-0012).
- Update `/doc/engineering/04_API.md`, `/doc/engineering/08_SOURCE.md`, `/doc/engineering/09_DELIVERY.md`, `/doc/decisions/0011-repository-tooling-and-commits.md`, `/doc/decisions/0012-nix-delivery-and-microvm-stack.md`, `/doc/decisions/README.md` and `/README.md` to record hermetic Nix builds and checks, Linux-only flake systems, Buf and `lib/` linting, `src/gnostic` lint exclusion, omission of a GitHub Actions Nix cache (weighing upstream-availability and duplicate-publish costs), and the resolved workflow defects.

Developer tooling such as the dev shell, `just` recipes, `nixosConfigurations.dev`, flake app metadata and one-time cleanup items stays documented in `design.md`, `tasks.md` and `/doc/engineering/08_SOURCE.md`, not in `specs/`, matching `/openspec/config.yaml`.

## Capabilities

### New Capabilities
- `delivery`: Hermetic Nix package and OCI image builds, flake build and generated-API drift verification of shipped deliverables, and automated release image publishing to GHCR (D-0012).

### Modified Capabilities
- None.

## Impact

- Go lint, tests and formatting: `app/internal/command/mount/mount.go`, `app/internal/command/zfs/zfs.go`, `app/internal/converter/volume_test.go`, `app/internal/service/service_volume.go`, `app/justfile`, `csi/internal/service/util.go`, `lib/cryptoutil/`, `lib/selfcert/`, `lib/genericutil/`, `lib/structutil/`, `{app,csi,lib}/.golangci.yaml`, `lib/justfile`.
- API linting and generated outputs: `api/buf.yaml`, `api/justfile`, `api/gen/` (refreshed with pinned nixpkgs `protoc-gen-go`, `protoc-gen-connect-go` and `protoc-gen-connect-openapi`).
- Nix packaging and flake checks: `flake.nix`, `nix/go-modules.nix` (new), `nix/buf-cache.nix` (new), `api/default.nix`, `app/default.nix`, `csi/default.nix`, `nix/stacks/dev/cluster.nix` (removed).
- Task runner and CI: `justfile`, `.github/workflows/check.yaml`, `.github/workflows/release.yaml`.
- Documents: `/doc/engineering/04_API.md`, `/doc/engineering/08_SOURCE.md`, `/doc/engineering/09_DELIVERY.md`, `/doc/decisions/0011-repository-tooling-and-commits.md`, `/doc/decisions/0012-nix-delivery-and-microvm-stack.md`, `/doc/decisions/README.md`, `/README.md`.
- No runtime storage, API wire format or database schema changes. `lib/tagged` and `csi/justfile` are kept untouched.
