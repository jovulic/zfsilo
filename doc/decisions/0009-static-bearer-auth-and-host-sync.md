# D-0009 Static Bearer auth and config host sync

**Status:** DECIDED
**Area:** AUTH

## Context

`app` needs to authenticate callers over ConnectRPC/gRPC and allow operators to declare cluster Hosts declaratively while also supporting runtime registration through `HostService` (J-01). The maintainer confirmed config-file authority over `by_config = true` Hosts and optional SSH passwords for `REMOTE` Hosts.

## Decision

- Authenticate `Service`, `HostService` and `VolumeService` RPCs with static Bearer tokens from `app`'s JSON configuration using constant-time comparison, as described in [AUTH](../engineering/06_AUTH.md).
- Synchronize Config-managed Hosts (`by_config = true`) on `app` startup, refusing to delete any Host still referenced by a Volume (C-05).
- Reject `UpdateHost` and `DeleteHost` on `by_config = true` Hosts with `FailedPrecondition` so `app`'s config file stays authoritative, as described in [API](../engineering/04_API.md#writes).
- Treat `REMOTE` Host SSH passwords as optional in `app` config validation to match `lib/command.RemoteExecutorConfig` and passwordless `just dev` tunnels.

## Code to change

- Stop logging plaintext RPC request bodies (which can include `Host.key` and SSH passwords) at `INFO` level in `app/internal/service/interceptor.log.go`.
- Reject `UpdateHost` and `DeleteHost` on `by_config = true` Hosts with `FailedPrecondition` in `app/internal/service/service_host.go`.
- Remove `validate:"required"` from `ConfigHostConnectionRemote.Password` in `app/internal/config/config.go` so `app/config.json` validates and passwordless `just dev` SSH tunnels keep working.

## Why

- Rejecting API mutations on `by_config = true` Hosts prevents silent overwrites on the next startup `SyncHosts` run (T-02).
- Making `Remote.Password` optional matches `lib/command` and keeps `process-compose` SSH tunnels in `just dev` working without interactive password prompts.
- Not recorded for choosing static Bearer tokens and startup `by_config` host sync.

## Consequences

- Rotating API tokens requires editing `app` and `csi` config files and restarting both services.
- All valid tokens have uniform full-API access (matching the non-goal against multi-tenant RBAC).
- Startup host sync preserves referential integrity by skipping referenced Hosts that were removed from config (C-05).
- Operators change Config-managed Hosts by editing `app`'s configuration file and restarting `app`.
