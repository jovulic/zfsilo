# D-0001 Go and ConnectRPC

**Status:** DECIDED
**Area:** API

## Context

ZFSilo needs a typed, cross-language RPC framework for its control-plane API (`app`) and a matching implementation language for both servers (`app` and `csi`). The API must serve both Go clients and standard gRPC tooling such as `grpchealth`, reflection and `grpcui`.

## Decision

- Implement `app`, `csi` and shared packages (`lib`) in Go using a multi-module `go.work` workspace.
- Define the `zfsilo.v1` network API in Protobuf and serve it over ConnectRPC, with `protovalidate` request validation, embedded OpenAPI v3 YAML and `grpcui`, as described in [API](../engineering/04_API.md).

## Why

- Not recorded. The repository code and git history show Go and ConnectRPC in use from the initial commits without recorded trade-offs.

## Consequences

- ConnectRPC handlers serve HTTP/1.1, HTTP/2 and standard gRPC clients from one handler tree.
- Generating Go stubs, Connect clients and OpenAPI v3 specs from one `.proto` schema keeps API docs and handlers synchronized (EP-03).
- Pre-`v1.0` changes can evolve `zfsilo.v1` under Buf `FILE` breaking checks while keeping `app` and `csi` pinned together.
