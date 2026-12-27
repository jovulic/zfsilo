# D-0013 Code generation boundaries

**Status:** DECIDED
**Area:** SOURCE

## Context

`zfsilo` translates data across Protobuf API messages, OpenAPI specs, GORM database models and multi-package service constructors (EP-03). Keeping those layers synchronized by hand invites silent drift.

## Decision

- Generate Protobuf messages, ConnectRPC handlers/clients and OpenAPI v3 specs with Buf (`api/buf.yaml`, `api/buf.gen.yaml`).
- Generate `Host` and `Volume` DB-to-API converters with Goverter (`app/internal/converter/iface/`).
- Generate dependency injection graphs for `app` and `csi` with Google Wire (`wire.go` to `wire_gen.go`), and enum stringers with `stringer`.

## Why

- Not recorded for choosing Buf, Goverter and Google Wire over hand-written glue or alternative generators.

## Consequences

- Schema, converter or constructor changes require running `buf generate`, `goverter` or `wire` and committing the regenerated output.
- Generated files (`api/gen/`, `wire_gen.go`, `app/internal/converter/impl/`, `*_string.go`) are never hand-edited.
