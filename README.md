[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](https://opensource.org/licenses/MIT)

# ZFSilo

_A ZFS-based network storage layer over iSCSI and NVMe-oF TCP with CSI integration._

## Description

ZFSilo is a control plane for managing ZFS volumes and exporting them as block devices or filesystems via iSCSI and NVMe-oF TCP. Designed for self-hosted and homelab Kubernetes clusters, it exposes standard Linux storage primitives behind one small API and a stateless CSI driver.

The project is split into two primary components:

- **`app`**: The centralized control-plane server. It stores host and volume state in SQLite and executes ZFS, target, initiator and mount commands on both storage servers and client nodes (locally or over SSH).
- **`csi`**: The thin stateless Container Storage Interface driver. It translates CSI v1 gRPC requests into ConnectRPC calls to `app`.

Built with [Go](https://go.dev/) and [ConnectRPC](https://connectrpc.com/), using [Nix](https://nixos.org/) for reproducible builds and a MicroVM-based dev stack for real-kernel testing. See the [project documents](doc/README.md) for the full design and [CONTRIBUTING.md](CONTRIBUTING.md) to get started.

## Usage

ZFSilo requires both the control plane (`app`) and the CSI driver (`csi`) to be configured and running.

### Running the App

To start `app` with the example configuration:

```bash
nix run .#app -- start --config=./app/config.json
```

Or using `just`:

```bash
just app
```

### Running the CSI Driver

To start `csi`:

```bash
nix run .#csi -- start --config=./csi/config.json
```

Or using `just`:

```bash
just csi
```

### Configuration

Both components use JSON configuration files to define service addresses, authentication tokens and storage or node parameters. See the example `config.json` files in `app/` and `csi/` for available options.

## Build

ZFSilo uses [Nix](https://nixos.org/) for tool and dependency management and [just](https://github.com/casey/just) as a command runner.

### Environment

Enter the reproducible development shell (or run `direnv allow` once) to access all tools (Go, Buf, Wire, Goverter, `golangci-lint`, `alloy6`, OpenSpec and more):

```bash
nix develop
```

### Common Commands

Once inside the development shell, use `just` for common tasks:

- **Run all checks**: `just check`
- **Format source files**: `just format`
- **Run an Alloy model**: `just model <name>`
- **Build all components**: `just build`
- **Run unit tests**: `just test_short`
- **Run integration tests**: `just test` (requires `just dev` and a running `app`)
- **Lint the codebase**: `just lint`
- **Launch the Dev Stack**: `just dev` (starts the `give` and `take` MicroVMs)

### Architecture

The project is organized as a Go workspace:

- `api/`: Protobuf definitions and generated ConnectRPC and OpenAPI code.
- `app/`: Centralized control-plane server and OS CLI wrappers.
- `csi/`: Thin stateless CSI v1 driver.
- `lib/`: Shared libraries for command execution, cryptography and utilities.
- `nix/`: Shared Nix dependency caches and NixOS MicroVM dev stack definitions.
- `doc/`: Product, engineering, decision and deferral documentation.
- `openspec/`: Detailed specifications and change proposals.
