# granitedb-indexes

A typed in-memory collection engine for Go. Store rows under a schema, look
them up by exact value or prefix, and replay committed changes from disk.
[GraniteDB](https://github.com/relspeek-com/granitedb) uses these collections
to store nodes and edges. You can also use them directly in a Go application.

## Try a prefix lookup

With Go 1.21 or later, clone the repository and run the collection tests.

```sh
git clone https://github.com/relspeek-com/granitedb-indexes.git
cd granitedb-indexes
go test ./...
```

The package name is `collection`. The [complete Go example](docs/collections.md#8-end-to-end-example)
creates a users collection, adds Alice Stone and updates her age. This filter
then finds her by the first three letters of her name.

```go
out, err := c.Filter(collection.FilterArgument{
    Limit: collection.NO_LIMIT,
    QueryConf: collection.QueryAtomConf{
        Name:      "name",
        Value:     "Ali",
        MatchType: collection.PrefixIndexConf[string]{},
    },
})
```

Running the full example in a fresh directory prints `matched rows: 1` and
writes `Users.bin`. Reopening the same file replays the committed data.

## Documentation

- [Schemas and records](docs/collections.md#4-data-model) define the names and types of columns.
- [Indexes](docs/collections.md#5-indexes) and [queries](docs/collections.md#6-query-model) cover single-field and composite lookups.
- [Persistence](docs/collections.md#7-persistence-model) covers commit logs, replay and consolidation.
- [Testing guide](docs/testing.md) lists coverage by component and persistence benchmarks.

The API and file format are experimental. See [current limitations](docs/collections.md#12-current-limitations)
before storing data across versions.

## Related projects

- [GraniteDB](https://github.com/relspeek-com/granitedb) provides the graph model and Go query API.
- [GraniteDB Server](https://github.com/relspeek-com/granitedb-server) exposes the graph over HTTP.
