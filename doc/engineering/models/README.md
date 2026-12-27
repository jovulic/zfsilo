# Models

Formal [Alloy](https://alloytools.org/) specifications that check ZFSilo's domain invariants, state transitions and lifecycle rules. Run a model with `just model <name>`, which writes its receipt and solutions to `.alloy/<name>/`.

| Model | Covers | Verifies |
| --- | --- | --- |
| [`volume-lifecycle.als`](volume-lifecycle.als) | [DOMAIN](../03_DOMAIN.md) and [TRANSPORTS](../11_TRANSPORTS.md) for the five-state Volume lifecycle, pinned Zvol ownership and Host referential safety | C-01, C-02, C-05, C-06, J-01, J-02, J-03, EP-05 |
