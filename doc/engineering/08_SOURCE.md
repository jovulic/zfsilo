This file describes ZFSilo's source. It covers how the repository is laid out, the tools used to build and check it, how it runs locally, how it is tested and the conventions contributors follow.

## At a glance

ZFSilo is a Go multi-module workspace managed with Nix flakes and `just`. Every check runs through `just check`, source formatting runs through `just format` and formal Alloy models run through `just model <name>`.

## Layout

The repository separates the API schema, the two server binaries, shared libraries, Nix environments, design documents and OpenSpec artifacts at the top level.

```text
zfsilo/
├── api/                Protobuf definitions, Buf config and generated Go/OpenAPI code
├── app/                Central storage control-plane server and OS CLI wrappers
├── csi/                Thin stateless CSI v1 gRPC adapter
├── lib/                Shared Go packages (command, cryptoutil, selfcert, helpers)
├── nix/                Shared Nix dependency caches and nested MicroVM dev stack
├── doc/                High-level product, engineering, decision and deferral docs
├── openspec/           Detailed specs and active or archived changes
├── flake.nix           Nix dev shell, package builds, OCI images, checks and apps
├── justfile            Root command runner with check, format, model and dev recipes
├── AGENTS.md           Repository map and rules for coding agents
├── CONTRIBUTING.md     Entry guide for human contributors
└── README.md           Project summary and quick-start commands
```

The `openspec/` directory holds the exact behavioral specifications and change proposals that the high-level documents leave out. Changes follow OpenSpec's explore, propose, apply and archive workflow.

## Tooling

Every tool comes from the Nix dev shell defined in `flake.nix` for `x86_64-linux` and `aarch64-linux` and pinned by `flake.lock` (D-0012). Running `direnv allow` loads the shell automatically via `.envrc`. Agents run local recipes through `nix develop -c just <recipe>`, while CI runs `nix flake check --option sandbox true` directly.

The flake's `perSystem.checks` builds `api`, `app`, `app-img`, `csi` and `csi-img`, and runs `api-gen-diff`, `fmt`, `openspec`, `buf-lint`, `go-test-{app,csi,lib}` and `go-lint-{app,csi,lib}`. Nix flake checks read only git-tracked files, so new files must be staged with `git add` before running `just check`. Local enforcement of `--option sandbox true` relies on the Nix daemon configuration or membership in `trusted-users`.

The dev shell provides Go, `buf`, `protoc-gen-go`, `protoc-gen-connect-go`, `protoc-gen-connect-openapi`, `wire`, `goverter`, `sqlite`, `golangci-lint`, `nixfmt`, `alloy6`, `just`, `openspec` (with telemetry disabled via `OPENSPEC_TELEMETRY=0`), `openssh`, `podman` and `toybox`. Formatting runs `nixfmt-tree` via `nix fmt` plus `go fmt` across all four Go modules.

The root `justfile` exposes these common recipes.

| Recipe | Purpose |
| --- | --- |
| `just check` | Warns on untracked files and runs `nix flake check --option sandbox true` |
| `just format` | Runs `nix fmt` and `go fmt` across `api`, `app`, `csi` and `lib` |
| `just model <name>` | Runs `alloy6 exec` on `doc/engineering/models/<name>.als` and writes receipts to `.alloy/<name>/` |
| `just test_short` | Runs unit tests across `app` (with `-tags "json1"`), `lib` and `csi` without MicroVMs |
| `just test` | Runs full unit, integration and CSI sanity tests against running MicroVMs |
| `just build` | Compiles `app` (which requires the `json1` build tag, D-0005) and `csi` |
| `just lint` | Runs `buf lint` in `api` and `golangci-lint` across `app`, `csi` and `lib` |
| `just dev` | Starts the nested MicroVM dev stack via `process-compose` |
| `just dev_build` | Builds the dev VM host NixOS configuration without launching it |
| `just app` / `just csi` | Runs `app` or `csi` with its example `config.json` |

## Local development

Setup and quick-start steps live in the root [README](../../README.md). Environment details for the nested `give` and `take` MicroVMs live in [OPERATIONS](10_OPERATIONS.md#environments).

## Testing

Tests run at two levels so fast checks stay hermetic and storage behavior is still verified against real Linux kernels (T-03).

- **Unit tests.** `just test_short` runs tests in `app/internal/database`, `app/internal/converter`, `app/internal/command/*` pure helpers, `app/internal/service`, `csi/internal/service` and `lib/*` with no external infrastructure required.
- **Integration and CSI conformance tests.** `just test` runs against the `give` and `take` MicroVMs started by `just dev` plus a running `app` instance. It exercises live ZFS, iSCSI, NVMe-oF TCP, filesystem and mount wrappers and runs the official Kubernetes `csi-test` sanity suite for both `ISCSI` and `NVMEOF_TCP` transports (C-01, C-02, C-03).

## Code

These rules hold across the Go workspace so components stay consistent and safe.

- **Single control plane.** Keep persisted state and OS command execution inside `app`, leaving `csi` stateless (EP-01).
- **Typed command wrappers.** Place every shell invocation inside a package under `app/internal/command/` accepting `lib/command.Executor` (EP-02).
- **Tagged union safety.** Always check `.Type` on `database.HostRole` and `database.HostConnection` before dereferencing `.Server`, `.Client`, `.Local` or `.Remote` pointers.
- **Server connection helper.** Use `getServerConnection(host)` in `app/internal/service/service_volume.go` only for `SERVER` Hosts. Read `host.Key` directly for `CLIENT` Hosts.
- **SQLite JSON fields.** Model nested JSON columns using GORM `datatypes.JSONType` or `datatypes.JSONSlice`, and remember the `json1` build tag when compiling `app`.
- **Generated code.** Never hand-edit `api/gen/`, `wire_gen.go`, `app/internal/converter/impl/` or `*_string.go`. Regenerate them with `buf generate`, `wire`, `goverter` or `go generate` (EP-03).
- **Secret wrapping.** Wrap configuration secrets in `config.SecretValue` so logs and JSON dumps stay redacted (C-04).

## Commits

A commit message is one short lowercase line using a bare three-letter type (adding an optional scope only when needed for disambiguation), matching `release-please-config.json` and [D-0011](../decisions/0011-repository-tooling-and-commits.md). Leave out extended commit bodies unless explicitly requested. For example, `fix: keep SyncVolumes workers running on internal timeouts` or `spc: propose configurable capacity pool`. Prefer multiple focused commits whose messages describe what changed rather than bundling unrelated edits under generic labels such as `"address review findings"`. A `!` after the type or scope marks a breaking change. The `spc` type is omitted from `release-please-config.json` so OpenSpec planning commits stay out of `CHANGELOG.md`.

| Type | Use for |
| --- | --- |
| `ftr` | Behavior of ZFSilo, new or changed |
| `fix` | Behavior that was wrong, made right |
| `ref` | Code changed, with behavior the same |
| `tst` | Tests alone |
| `doc` | Documents and guides |
| `spc` | OpenSpec proposals and specs, committed on their own |
| `dev` | Tooling and development environment |
| `bld` | Build system and packaging changes |
| `dpl` | Deployment and release workflow changes |
| `sty` | Formatting and style alone |
| `rvt` | Reverting an earlier commit |
| `rmv` | Removing obsolete files or features |
| `add`, `upd`, `del` | Changes no type above fits, named by what they do |

## Change reviews

OpenSpec changes go through two review gates run by fresh subagents who receive only the change's name. A pre-apply review checks whether the proposed design, specs and tasks hold up before code is written (skipped only for small mechanical changes, noted in chat). A pre-archive review runs as the final task group in `tasks.md` to confirm the built code, specs and documents still agree. The `review-change` skill defines the reviewers and their instructions, and the maintainer decides each finding. Accepted review fixes are split into focused commits describing each change directly because no separate review file is kept beside the change.

## Decisions

- [D-0005 SQLite, GORM and field encryption](../decisions/0005-sqlite-gorm-field-encryption.md)
- [D-0011 Repository tooling and commits](../decisions/0011-repository-tooling-and-commits.md)
- [D-0012 Nix delivery and MicroVM stack](../decisions/0012-nix-delivery-and-microvm-stack.md)
- [D-0013 Code generation boundaries](../decisions/0013-code-generation-boundaries.md)
