# DF-0004 Server-side list filtering and sorting

**Builds on:** [D-0008 API contract for options and listing](../decisions/0008-api-contract-options-and-listing.md)
**Users notice:** Yes

## What it adds

Today, `ListHosts` and `ListVolumes` accept `filter` and `order_by` fields in `zfsilo.v1` but ignore them, always ordering by `create_time desc`. Implementing safe query parsing, field allowlisting and SQL ordering would let callers filter by role, status or host and customize page order on the server.

## When

Worth doing when clusters grow past a few pages of Hosts or Volumes and client-side filtering becomes cumbersome or slow.
