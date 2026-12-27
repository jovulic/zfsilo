# Contributing

How to find your way around ZFSilo and make a change. Each section points to where the detail lives.

## Getting started

- Read the [README](README.md), then the [product](doc/product/01_PRODUCT.md) and [engineering](doc/engineering/01_OVERVIEW.md) documents it links to.
- Every tool comes from the Nix dev shell. Run `direnv allow` once to load it on entering the repository, or use `nix develop`. SOURCE covers the [tools](doc/engineering/08_SOURCE.md#tooling) and [local development](doc/engineering/08_SOURCE.md#local-development).

## Making a change

- A change to behavior or code is planned and built as an OpenSpec change, as SOURCE [describes](doc/engineering/08_SOURCE.md#layout). A change to the documents alone is made directly, following the documents' [Maintenance](doc/README.md#maintenance) section.
- Run `just check` before opening a pull request. SOURCE's [Testing](doc/engineering/08_SOURCE.md#testing) covers the kinds of tests.
- Each change is reviewed before apply and before archive, as SOURCE's [Change reviews](doc/engineering/08_SOURCE.md#change-reviews) sets out.
- Pull requests merge to `main` after checks pass, and releases run automatically through `release-please`, as [DELIVERY](doc/engineering/09_DELIVERY.md#releases) describes.

## Commits

Commit messages follow SOURCE's [Commits](doc/engineering/08_SOURCE.md#commits).
