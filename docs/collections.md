# Collection engine reference

[Project overview](../README.md) · [Testing guide](testing.md)

## 1. Overview

The library provides:

- schema-based collections (`RamCollection`)
- typed record fields (`FieldConf[T]`)
- fullmatch and prefix indexes
- query evaluation using logical contexts (`AND`, `OR`, implication)
- commit-log persistence into a binary file
- automatic replay from the log on startup
- snapshot compaction with backup safety (`Consolidate()`)

## 2. Module and Version

The module targets Go 1.21. The [module path](../go.mod) identifies the
repository, while the Go package name is `collection`. Run `go list -m`
from the repository root to see the import path.

## 3. Architecture

### Main runtime parts

- `RamCollection`:
  - holds in-memory rows
  - manages indexes
  - tracks pending actions before commit
  - provides filtering, CRUD, commit, and consolidation
- indexers:
  - fullmatch indexers
  - prefix indexers
  - fallback primary scan indexer
- query evaluators:
  - atom
  - logical contexts
  - implication

### Internal state (high-level)

- `rows map[CId][]any`: main in-memory storage by record ID
- `indexes map[string][]ramCollectionIndexer`: registered indexes by field name
- `pendingActions map[CId]pendingCommitRecord`: pending serialized action records for commit
- `autoincrement CId`: ID generator state

Thread-safety is provided using `sync.RWMutex`.

## 4. Data Model

### Schema

Collection schema is declared by:

- `SchemaConf.Name`
- `SchemaConf.FieldsNaming []string`
- `SchemaConf.Fields []FielderConf`
- `SchemaConf.Indexes [][]IndexerConf`

`FieldsNaming` and `Fields` lengths must match.

### Records

A record is represented by:

- `RecordConf.Id` (optional for insert; auto-generated when empty)
- `RecordConf.Cols []FielderConf`

### Supported field types

Current implementation supports:

- scalars: `string`, `int`, `int8`, `int16`, `int32`, `int64`, `uint`, `uint8`, `uint16`, `uint32`, `uint64`, `float32`, `float64`, `time.Time`
- slices: `[]string`, `[]int`, `[]int8`, `[]int16`, `[]int32`, `[]int64`, `[]uint`, `[]uint8`, `[]uint16`, `[]uint32`, `[]uint64`, `[]float32`, `[]float64`

## 5. Indexes

Three index families are available:

- `FullmatchIndexConf[T]{Name: "..."}`
- `PrefixIndexConf[T]{Name: "..."}`
- `CompositeIndexConf{Fields: []string{"...", "..."}}` (RAM collections)

Indexes are bound to fields by name and type. Invalid combinations are rejected during collection creation.

If no suitable index is found for a query atom, evaluation falls back to primary scan logic.

### Composite equivalence indexes

For node equivalence on `(value, label)`, configure one composite index in the
node collection's schema:

```go
Indexes: [][]collection.IndexerConf{{
	collection.CompositeIndexConf{Fields: []string{"value", "label"}},
}},
```

For edge equivalence, configure the edge collection with:

```go
Indexes: [][]collection.IndexerConf{{
	collection.CompositeIndexConf{Fields: []string{"from", "to", "label"}},
}},
```

Existing `AND` queries use the composite index automatically when they include a
typed fullmatch atom for every indexed field. For example, for `uint64` endpoints
and a `string` label:

```go
query := collection.QueryAndConf{
	QueryContextConf: collection.QueryContextConf{
		Context: []collection.QueryConf{
			collection.QueryAtomConf{Name: "from", Value: uint64(10), MatchType: collection.FullmatchIndexConf[uint64]{}},
			collection.QueryAtomConf{Name: "to", Value: uint64(20), MatchType: collection.FullmatchIndexConf[uint64]{}},
			collection.QueryAtomConf{Name: "label", Value: "knows", MatchType: collection.FullmatchIndexConf[string]{}},
		},
	},
}
results, err := edges.Filter(collection.FilterArgument{QueryConf: query, Limit: collection.NO_LIMIT})
```

Atom order does not matter. Nested `AND` contexts and extra predicates are
supported. The widest fully covered composite index supplies candidates; other
predicates still filter the results. Partial tuples and prefix queries use
available single-field indexes or the primary scan.

Composite indexes store a 64-bit hash and record IDs, reusing field values from
the stored rows. Matching candidates are checked against all tuple fields, so hash
collisions do not cause false matches. Duplicate tuples return all matching IDs;
this index does not enforce uniqueness. Indexes stay synchronized through inserts,
edits, deletes, commit replay, and consolidation. They require at least two
distinct existing fields and support all RAM field types. Remove single-field
indexes used only for equivalence searches to realize the memory savings; keep
those needed for independent field lookups. Memory savings depend on the data.

## 6. Query Model

### Query nodes

- `QueryAtomConf`
- `QueryAndConf`
- `QueryOrConf`
- `QueryImplicationConf`

### Filter input

`FilterArgument` includes:

- `QueryConf` (root query)
- `Sort []string`
- `SortOrder` (`ASC`/`DESC`)
- `Skip`
- `Limit` (`NO_LIMIT` for unlimited)

### Match type in atoms

`QueryAtomConf.MatchType` defines matching strategy and should be one of:

- `FullmatchIndexConf[T]{}`
- `PrefixIndexConf[T]{}`

## 7. Persistence Model

Persistence is append-log based and binary.

### Commit actions

Runtime actions are tracked as:

- `insert`
- `update`
- `delete`

### Commit format

Each committed item is written as:

1. `uint32` little-endian record size
2. binary payload (`gob`) of a commit record `{id, action, cols}`

This record format supports safe append and deterministic replay.

### Startup replay

`NewRamCollection(conf)` automatically:

- opens `CommitFile` (or `<SchemaName>.bin` when omitted)
- replays records in order
- applies insert/update/delete semantics to reconstruct current state
- restores `autoincrement` to match the highest seen ID

### Consolidation

`Consolidate()` creates a compact snapshot:

- backs up current file as `<file>.bak` (if source exists)
- rewrites file from current in-memory rows
- removes backup only after successful completion
- restores original file from backup on failure

## 8. End-to-End Example

```go
package main

import (
	"fmt"

	"github.com/relspeek-com/granitedb-indexes"
)

func main() {
	conf := collection.RamCollectionConf{
		SchemaConf: collection.SchemaConf{
			Name:         "Users",
			FieldsNaming: []string{"name", "surname", "age"},
			Fields: []collection.FielderConf{
				collection.FieldConf[string]{},
				collection.FieldConf[string]{},
				collection.FieldConf[int]{},
			},
			Indexes: [][]collection.IndexerConf{{
				collection.PrefixIndexConf[string]{Name: "name"},
				collection.FullmatchIndexConf[int]{Name: "age"},
			}},
		},
		CommitFile: "Users.bin",
	}

	c := collection.NewRamCollection(conf)
	if c == nil {
		panic("failed to initialize collection")
	}

	id, err := c.AddRecord(collection.RecordConf{
		Cols: []collection.FielderConf{
			collection.FieldConf[string]{Value: "Alice"},
			collection.FieldConf[string]{Value: "Stone"},
			collection.FieldConf[int]{Value: 31},
		},
	})
	if err != nil {
		panic(err)
	}

	err = c.EditRecord(collection.RecordConf{
		Id: id,
		Cols: []collection.FielderConf{
			collection.FieldConf[string]{Value: "Alice"},
			collection.FieldConf[string]{Value: "Stone"},
			collection.FieldConf[int]{Value: 32},
		},
	})
	if err != nil {
		panic(err)
	}

	out, err := c.Filter(collection.FilterArgument{
		Limit: collection.NO_LIMIT,
		QueryConf: collection.QueryAtomConf{
			Name:      "name",
			Value:     "Ali",
			MatchType: collection.PrefixIndexConf[string]{},
		},
	})
	if err != nil {
		panic(err)
	}
	rows, _ := out.Collect()
	fmt.Println("matched rows:", len(rows))

	if err := c.Commit(); err != nil {
		panic(err)
	}
	if err := c.Consolidate(); err != nil {
		panic(err)
	}
}
```

## 9. API Reference

Main interface (`Collection`):

- `Filter(FilterArgument) (stream.Producer[RecordConf], error)`
- `AddRecord(RecordConf) (CId, error)`
- `DeleteRecord(RecordConf) error`
- `DeleteByFilter(FilterArgument) error`
- `EditRecord(RecordConf) error`
- `Commit() error`
- `Consolidate() error`

## 10. Operational Notes

- `Commit()` writes only pending actions; if no changes are pending, it is a no-op.
- `Consolidate()` is useful to shrink long commit logs.
- Replay happens automatically in constructor, so `CommitFile` path stability matters.
- For large datasets, use indexes for queryable fields to avoid primary-scan fallback.

## 11. Testing

Run full test suite:

```bash
go test ./...
```

## 12. Current Limitations

- API and internal format are still evolving.
- Some failure paths are marked in code with `FIXME` comments.
- No explicit versioning marker is currently embedded in commit records.
