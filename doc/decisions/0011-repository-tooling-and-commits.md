# D-0011 Repository tooling and commits

**Status:** DECIDED
**Area:** SOURCE

## Context

The repository needs consistent, pinned developer tooling across local shells, agents and CI, plus a single command that validates changes before merge. `release-please-config.json` already configures a three-letter commit type set for automated changelog generation.

## Decision

- Provide every tool (including Go, Buf, Wire, Goverter, `golangci-lint`, `nixfmt`, `alloy6`, `just` and `openspec` with telemetry disabled) from the root Nix flake dev shell for `x86_64-linux` and `aarch64-linux` loaded by `direnv`, as described in [SOURCE](../engineering/08_SOURCE.md#tooling) and [D-0012](0012-nix-delivery-and-microvm-stack.md).
- Use `just check` as the single merge gate, warning on untracked files and running `nix flake check --option sandbox true` over deliverables (`api`, `app`, `app-img`, `csi`, `csi-img`), `api-gen-diff`, `fmt`, `openspec`, `buf-lint`, `go-test-{app,csi,lib}` and `go-lint-{app,csi,lib}`.
- Keep `just format` for formatting and `just model <name>` for running Alloy models, run `app` unit tests with `-tags "json1"` in `just test_short` (D-0005), and cover `api` (`buf lint` with `lint.ignore` on `src/gnostic`), `app`, `csi` and `lib` in `just lint`.
- Manage behavioral changes with OpenSpec (`openspec/`), using fresh-subagent change reviews before apply and before archive, as described in [SOURCE](../engineering/08_SOURCE.md#change-reviews).
- Keep the existing three-letter commit types from `release-please-config.json` and add `spc` for OpenSpec proposals and specs, keeping `spc` omitted from `release-please-config.json` so it stays hidden from `CHANGELOG.md`, as described in [SOURCE](../engineering/08_SOURCE.md#commits).

## Why

- The flake, `just` and three-letter commit types are the standard across the team's repositories, keeping Conventional Commits' scopes and `!` while reading evenly in a log.
- Delegating `just check` to `nix flake check --option sandbox true` keeps local and CI verification identical inside the sandbox and verifies deliverable builds alongside lint, format and OpenSpec checks.
- Splitting `go-test` and `go-lint` per module avoids re-running cold CGO SQLite builds for `app` when only `csi` or `lib` changes.
- Excluding vendored `src/gnostic` via `lint.ignore` in `api/buf.yaml` avoids editing third-party protos or relaxing `STANDARD` lint rules globally.
- Keeping the existing `release-please-config.json` types avoids breaking automated versioning and changelog generation.
- `lib/` already carries `lib/.golangci.yaml` and holds security-critical packages (`cryptoutil`, `command`), so linting it alongside `api`, `app` and `csi` keeps checks consistent.
- Omitting `spc` from `release-please-config.json` keeps internal OpenSpec planning commits out of user-facing release notes in `CHANGELOG.md`.

## Consequences

- Agents run local inner-loop recipes as `nix develop -c just <recipe>`, while CI runs `nix flake check --option sandbox true` directly.
- Any untracked file in checked flake inputs (not only `flake.nix`) is ignored by Nix flake evaluation and must be staged with `git add` before `just check` or `nix flake check` sees it.
- macOS developer workstations are unsupported by the flake dev shell because flake outputs target Linux only (D-0012).
