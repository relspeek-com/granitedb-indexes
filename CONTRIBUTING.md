# Contributing to GraniteDB

Thank you for helping improve GraniteDB!

For a bug report, include your Go version, storage backend, a minimal graph
and query, and the expected and actual results. Use synthetic data and leave
credentials out of examples.

## Contributor License Agreement (CLA)

GraniteDB is distributed under AGPL-3.0-only and under commercial licenses by Relspeek
(see [LICENSING.md](LICENSING.md)). To make this possible, we need your permission
to include your contribution in both editions.

Before we can merge your first pull request, you need to sign our
[Contributor License Agreement](CLA.md). It takes one comment:

1. Open a pull request.
2. The CLA bot posts a comment with a link to the CLA.
3. Reply with: `I have read the CLA Document and I hereby sign the CLA`

You only need to do this once; the signature is valid for all GraniteDB repositories
(granitedb, granitedb-indexes, granitedb-server). **You keep the copyright to your work**; you grant
Relspeek a license to use it. Relspeek commits to keeping every accepted contribution
available under an open source license. If you contribute on behalf of a company,
contact support@relspeek.eu first for the Corporate CLA.

## Development

Use Go 1.25.0 or later. Run these checks from the repository root:

```sh
go test ./...
go vet ./...
```

Format changed Go files with `gofmt`. Add a focused test for a behavior change.
For an end-to-end example of the public API, see [example_test.go](example_test.go).
To generate Mermaid diagrams of queries and plans, use a dedicated output
directory. The generator replaces previously generated files there.

```sh
go run ./cmd/query_examples --out ./tmp/query-examples
go run ./cmd/investor_examples --out ./tmp/investor-examples
```

### License header

Every new Go source file must start with this header, above the `package` clause:

```go
// Copyright (C) 2024-2026 Relspeek and GraniteDB contributors
// SPDX-License-Identifier: AGPL-3.0-only
//
// This file is part of GraniteDB. It is dual-licensed under the GNU Affero
// General Public License v3.0 only and the Relspeek Commercial License.
// See LICENSING.md in the project root for details.

package example
```

## Where changes belong

- [Session](session.go) coordinates schema registration, queries and mutations.
- [query](query/) defines graph patterns, validation, logical plans and optimization.
  Keep this package independent of storage implementations.
- [execution](execution/) builds and runs physical plans. [graph](graph/)
  defines the public result types.
- [store](store/) defines storage contracts. Keep graph-to-row translation in
  [indexedStore](indexedStore/) and row and index mechanics in
  [granitedb-indexes](https://github.com/relspeek-com/granitedb-indexes).
- [integration](integration/) exercises behavior across these boundaries.

## Testing a local granitedb-indexes change

The default build uses the version pinned in [go.mod](go.mod). To test a
sibling checkout named `granitedb-indexes`, use a temporary replacement:

```sh
indexes=github.com/relspeek-com/granitedb-indexes
go mod edit -replace "$indexes=../granitedb-indexes"
go list -m "$indexes"
go test ./...
```

Remove the replacement and rerun the suite before submitting:

```sh
go mod edit -dropreplace "$indexes"
go test ./...
```

## Third-party code and dependencies

Do not copy code from other projects without checking its license first. Code under
licenses that are incompatible with AGPL-3.0 or that would prevent commercial
licensing (for example GPL-2.0-only, or any copyleft code we cannot relicense) cannot
be accepted. Permissive licenses (MIT, BSD, Apache-2.0) are fine: keep the original
notices and mention the source in your pull request.

The same applies to new modules in [go.mod](go.mod): name each new dependency and its
license in the pull request description.

## Pull requests

Target the default branch. Describe the behavior change, link the relevant issue and
list the checks you ran. Call out any changes to public APIs or persisted data, and
any new dependencies with their licenses. Make sure you have signed the [CLA](CLA.md);
the CLA check must pass before a pull request can be merged.
