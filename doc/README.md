This file is the entry point to ZFSilo's documents. It says what each one covers, how they fit together and how to keep them consistent.

## Purpose

The product documents say what ZFSilo is, who it is for, why it exists and what it promises. The engineering documents say how it is built. Decisions record each choice and why it was made, and deferrals record work left for later on purpose. The documents describe the design ZFSilo is built toward, whether or not it is built yet. Detail that matters only to someone writing or testing code lives in `openspec/`, the code and the generated Protobuf and OpenAPI definitions in `api/gen/`.

## Index

Every document is listed below in reading order.

| Pillar | Document | Contents |
| --- | --- | --- |
| Product | [PRODUCT](product/01_PRODUCT.md) | Purpose, users, journeys, tenets, constraints, non-goals and terms |
| Engineering | [OVERVIEW](engineering/01_OVERVIEW.md) | Context, building blocks, main flow and technology choices |
| Engineering | [PRINCIPLES](engineering/02_PRINCIPLES.md) | Facts shaping the design and engineering principles (`EP-01` to `EP-05`) |
| Engineering | [DOMAIN](engineering/03_DOMAIN.md) | `Host`, `Volume`, `Transport`, naming patterns and five-state lifecycle |
| Engineering | [API](engineering/04_API.md) | `zfsilo.v1` ConnectRPC paths, access, paging, writes, errors and versions |
| Engineering | [STORAGE](engineering/05_STORAGE.md) | Embedded SQLite store, JSON columns, migrations, retention and recovery |
| Engineering | [AUTH](engineering/06_AUTH.md) | Bearer tokens, host execution credentials and data-plane CHAP auth |
| Engineering | [SECURITY](engineering/07_SECURITY.md) | Secret redaction, at-rest encryption, exposure and structured audit logs |
| Engineering | [SOURCE](engineering/08_SOURCE.md) | Layout, Nix and `just` tooling, tests, code rules, commits and reviews |
| Engineering | [DELIVERY](engineering/09_DELIVERY.md) | Nix builds, CI checks, `release-please` versioning and GHCR publishing |
| Engineering | [OPERATIONS](engineering/10_OPERATIONS.md) | Deployments, host prerequisites, MicroVM dev stack and observability |
| Engineering | [TRANSPORTS](engineering/11_TRANSPORTS.md) | ZFS, iSCSI, NVMe-oF TCP, filesystem, mount and `VolumeSyncer` execution |
| Engineering | [CSI](engineering/12_CSI.md) | Mapping CSI v1 Identity, Controller and Node RPCs onto `zfsilo.v1` |
| Engineering | [FLOWS](engineering/13_FLOWS.md) | Step-by-step walkthroughs checking `J-01` through `J-06` |
| Engineering | [Models](engineering/models/README.md) | Formal Alloy models verifying domain invariants and lifecycle rules |
| Logs | [Decisions](decisions/README.md) | Every decision, with its status and a one-line summary |
| Logs | [Deferrals](deferrals/README.md) | Work left for later on purpose, and when it would be worth doing |

## Reading paths

Choose a reading path based on what you are doing.

- **Learn ZFSilo.** Read [PRODUCT](product/01_PRODUCT.md), then [OVERVIEW](engineering/01_OVERVIEW.md), then [DOMAIN](engineering/03_DOMAIN.md).
- **Change storage or transports.** Read [OVERVIEW](engineering/01_OVERVIEW.md), [DOMAIN](engineering/03_DOMAIN.md), [TRANSPORTS](engineering/11_TRANSPORTS.md), [Models](engineering/models/README.md) and decisions [D-0003](decisions/0003-cli-wrapping-and-configfs.md), [D-0004](decisions/0004-dual-transports-iscsi-and-nvmeof.md) and [D-0006](decisions/0006-volume-lifecycle-and-reconciliation.md).
- **Change API or CSI.** Read [API](engineering/04_API.md), [CSI](engineering/12_CSI.md), [AUTH](engineering/06_AUTH.md) and decisions [D-0001](decisions/0001-go-and-connectrpc.md), [D-0007](decisions/0007-configurable-capacity-pool.md) and [D-0008](decisions/0008-api-contract-options-and-listing.md).
- **Operate or contribute.** Read [OPERATIONS](engineering/10_OPERATIONS.md), [DELIVERY](engineering/09_DELIVERY.md) and [SOURCE](engineering/08_SOURCE.md).

## Area map

This map links each product journey to the engineering documents that carry it out.

| Journey | Engineering documents |
| --- | --- |
| J-01 Register and manage hosts | [DOMAIN](engineering/03_DOMAIN.md), [API](engineering/04_API.md), [STORAGE](engineering/05_STORAGE.md), [AUTH](engineering/06_AUTH.md), [SECURITY](engineering/07_SECURITY.md), [OPERATIONS](engineering/10_OPERATIONS.md) |
| J-02 Provision, attach, stage and mount a volume | [DOMAIN](engineering/03_DOMAIN.md), [API](engineering/04_API.md), [AUTH](engineering/06_AUTH.md), [TRANSPORTS](engineering/11_TRANSPORTS.md), [CSI](engineering/12_CSI.md), [FLOWS](engineering/13_FLOWS.md) |
| J-03 Unmount, unstage, disconnect, unpublish and delete a volume | [DOMAIN](engineering/03_DOMAIN.md), [API](engineering/04_API.md), [STORAGE](engineering/05_STORAGE.md), [TRANSPORTS](engineering/11_TRANSPORTS.md), [CSI](engineering/12_CSI.md), [FLOWS](engineering/13_FLOWS.md) |
| J-04 Expand a volume online | [API](engineering/04_API.md), [TRANSPORTS](engineering/11_TRANSPORTS.md), [CSI](engineering/12_CSI.md), [FLOWS](engineering/13_FLOWS.md) |
| J-05 Modify volume ZFS properties | [API](engineering/04_API.md), [TRANSPORTS](engineering/11_TRANSPORTS.md), [CSI](engineering/12_CSI.md), [FLOWS](engineering/13_FLOWS.md) |
| J-06 Query capacity, inspect stats and reconcile drift | [API](engineering/04_API.md), [STORAGE](engineering/05_STORAGE.md), [TRANSPORTS](engineering/11_TRANSPORTS.md), [CSI](engineering/12_CSI.md), [FLOWS](engineering/13_FLOWS.md) |

## IDs

Numbered items carry an ID whose prefix says what they are. Cite them in designs, tickets and reviews, such as "violates C-05".

| Prefix | Meaning | Defined in |
| --- | --- | --- |
| `P-nn` | User or persona | [PRODUCT](product/01_PRODUCT.md#users) |
| `J-nn` | Journey | [PRODUCT](product/01_PRODUCT.md#journeys) |
| `T-nn` | Tenet | [PRODUCT](product/01_PRODUCT.md#tenets) |
| `C-nn` | Constraint | [PRODUCT](product/01_PRODUCT.md#constraints) |
| `EP-nn` | Engineering principle | [PRINCIPLES](engineering/02_PRINCIPLES.md#principles) |
| `D-nnnn` | Decision | [Decisions](decisions/README.md) |
| `DF-nnnn` | Deferral | [Deferrals](deferrals/README.md) |

IDs are never reused or renumbered. A moved or removed item keeps its ID as a one-line note of what happened to it.

## Example world

All examples share one two-node cluster. Storage server `hst_give` (`hosts/hst_give`) exposes ZFS pool `tank` at data-plane endpoint `give`, and Kubernetes worker `hst_take` (`hosts/hst_take`) mounts a Postgres workload on volume `vol_pgdata` (`volumes/vol_pgdata`, dataset `tank/vol_pgdata`).

## Maintenance

These rules keep ZFSilo's documents consistent as the project evolves.

- **Where things go.** Product documents hold owner sign-off and every commitment (`C-nn`, `J-nn`), and engineering documents hold how it is built citing those IDs.
- **Each fact once.** Link to where a fact lives rather than restating it.
- **One term per thing,** defined once in bold where first explained and listed in [Terms](product/01_PRODUCT.md#terms).
- **Documents explain, decisions argue.** Documents say what is, while reasons, options, untested figures and code details belong in decisions.
- **Current design only.** Open questions are OPEN decisions, and deferred work is a deferral mentioned only by decisions.
- **One shape per kind of document.** Each opens with a sentence saying what it covers, then At a glance, its own sections, then Decisions.
- **Plain writing.** Short sentences, one idea each, at most one colon per sentence, no semicolons joining clauses, links on the words they explain and IDs as trailing tags.
- **Examples** use the example world, show keys as code, sketch tables with example rows and draw diagrams in Mermaid.
- **Numbering.** Documents are numbered in reading order, and inserting one renumbers later ones with every link updated in the same change.
