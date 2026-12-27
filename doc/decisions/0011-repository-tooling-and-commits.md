# D-0011 Repository tooling and commits

**Status:** DECIDED
**Area:** SOURCE

## Context

The repository needs consistent, pinned developer tooling across local shells, agents and CI, plus a single command that validates changes before merge. `release-please-config.json` already configures a three-letter commit type set for automated changelog generation.

## Decision

- Provide every tool (including Go, Buf, Wire, Goverter, `golangci-lint`, `nixfmt`, `alloy6`, `just` and `openspec` with telemetry disabled) from the root Nix flake dev shell loaded by `direnv`, as described in [SOURCE](../engineering/08_SOURCE.md#tooling).
- Use `just check` as the single merge gate, `just format` for formatting and `just model <name>` for running Alloy models, with `just lint` covering `app`, `csi` and `lib`.
- Manage behavioral changes with OpenSpec (`openspec/`), using fresh-subagent change reviews before apply and before archive, as described in [SOURCE](../engineering/08_SOURCE.md#change-reviews).
- Keep the existing three-letter commit types from `release-please-config.json` and add `spc` for OpenSpec proposals and specs, keeping `spc` omitted from `release-please-config.json` so it stays hidden from `CHANGELOG.md`, as described in [SOURCE](../engineering/08_SOURCE.md#commits).

## Code to change

- Fix the six pre-existing `staticcheck QF1012` lint issues in `app/internal/command/mount/mount.go` (lines 38, 42, 45) and `app/internal/command/zfs/zfs.go` (lines 46, 50, 75) so `just check` passes cleanly.
- Fix the five pre-existing lint issues in `lib/` (`mnd` and `testpackage`), add a `lint` recipe to `lib/justfile`, and include `lib` in root `just lint`.

## Why

- The flake, `just` and three-letter commit types are the standard across the team's repositories, keeping Conventional Commits' scopes and `!` while reading evenly in a log.
- Keeping the existing `release-please-config.json` types avoids breaking automated versioning and changelog generation.
- `lib/` already carries `lib/.golangci.yaml` and holds security-critical packages (`cryptoutil`, `command`), so linting it alongside `app` and `csi` keeps checks consistent.
- Omitting `spc` from `release-please-config.json` keeps internal OpenSpec planning commits out of user-facing release notes in `CHANGELOG.md`.

## Consequences

- Agents and CI run commands as `nix develop -c just <recipe>` so versions match local shells.
- A modified `flake.nix` must be staged with `git add` before `nix develop` picks up changes.
