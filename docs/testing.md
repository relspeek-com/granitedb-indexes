# Testing granitedb-indexes

[Project overview](../README.md) · [Collection engine reference](collections.md)

This document maps existing tests to the areas they validate.

## 1. Core Collection Behavior

[collection_test.go](../collection_test.go)

Main entrypoint:
- `TestCollection`

Subtests and focus areas:
- `filterArgument`: sorting, skip/limit, default query behavior
- `usage`: common CRUD workflow
- `serialization`: `Serialize()` output consistency
- `basicWithoutIndexer`: filtering without explicit lookup indexes
- `basicFullmatchIndexer`: fullmatch query path
- `basicPrefixIndexer`: prefix query path for slice values
- `basicStringPrefix`: prefix query path for strings
- `basicPrefixLookupWithoutIndexer`: prefix matching through primary scan
- `editRecord`: edit validation and update flow
- `typesPrimaryPrefix`: primary prefix matching over multiple field types
- `typesPrimaryFM`: primary fullmatch behavior over multiple field types
- `typesWfullmatch`: fullmatch indexes over wide type matrix
- `typesWprefix`: prefix indexes over wide type matrix
- `removalWithoutIndexer`: delete without indexes
- `removalFMindexer`: delete with fullmatch indexes
- `removalPrefixIndexer`: delete with prefix indexes
- `removalByFilter`: bulk delete via filter
- `and`: logical AND query behavior
- `or`: logical OR query behavior
- `implication`: implication query behavior
- `error`: error-path checks for misuse/invalid operations
- `notValidFields`: schema/field definition validation
- `notValidIndex`: invalid index configuration handling
- `notValidQuery`: invalid query handling
- `commit`: binary commit log write + replay behavior
- `consolidate`: snapshot compaction and backup handling

## 2. Internal Collection Edge Cases

[collection_internal_test.go](../collection_internal_test.go)

Tests and focus areas:
- `TestNewRamCollection_FailsOnUnknownReplayAction`:
  replay failure on unknown persisted action
- `TestAddRecord_ReturnsErrorWhenIDPoolDepleted`:
  ID generator overflow protection
- `TestFilterQueryEval_ReturnsAllRowsForGenericQueryConfAndCoversHelpers`:
  generic query fallback and internal helpers (`Intersect`, `checkNum`)
- `TestReplayApply_UpdateAndDeleteKeepIndexConsistent`:
  replay-apply logic consistency for insert/update/delete + index updates
- `TestQueryImplication_ReturnsRightWhenLeftIsEmpty`:
  implication branch when left side is empty
- `TestRamInternal_LoadAndApplyErrors`:
  corrupted frame and invalid apply paths (insert/update/delete)
- `TestRamInternal_EncodeAndQueueErrors`:
  encode/queue failures for non-serializable values
- `TestRamInternal_ConsolidateRestoreBackupOnFailure`:
  restore original file from backup on failed consolidate

## 3. Error Package

[errors/errors_test.go](../errors/errors_test.go)

Tests and focus areas:
- `TestNewAndSerializeRoundTrip`: `ErrorConf` -> error -> `Serialize` roundtrip
- `TestWrapUnwrapJoinIsAs`: wrapper chain behavior and stdlib compatibility
- `TestTracebackAndNoTracebackPaths`: traceback behavior for wrapped/non-wrapped errors
- `TestSerializeNilAndOfTypeNonGonatus`: non-gonatus fallback paths
- `TestConvenienceConstructorsAndSourceWrapper`: convenience constructors and source wrapping
- `TestNew_WithProvidedTracebackAndWrappedPriority`: provided traceback and wrapped priority

## 4. Meta Package

[meta/meta_test.go](../meta/meta_test.go)

Tests and focus areas:
- `TestMetaConstantsAndInterface`:
  constant value check and `Serializer` contract verification

## 5. Persistence Benchmarks

[persistence_benchmark_test.go](../persistence_benchmark_test.go)

Benchmarks and focus areas:
- `BenchmarkRamCollectionCommit`:
  measures writing pending actions to binary commit log (`Commit`)
- `BenchmarkRamCollectionConsolidate`:
  measures full snapshot compaction into binary file (`Consolidate`)
- `BenchmarkRamCollectionLoadFromBinary`:
  measures replay/loading collection state from binary commit file (`NewRamCollection` + replay)

Run:
- `go test -run '^$' -bench 'BenchmarkRamCollection(Commit|Consolidate|LoadFromBinary)$' -benchmem`
- `go test -run '^$' -bench 'BenchmarkRamCollection(Commit|Consolidate|LoadFromBinary)$' -benchmem > benchmark.txt`

## 6. Composite Indexes

[index_composite_test.go](../index_composite_test.go)

- Node and edge tuples, nested conjunctions, extra predicates, partial tuples,
  prefix fallback, and multiple composite indexes
- Covered queries without a primary scan, sorting and pagination
- Duplicate tuples, hash collision verification, and bucket cleanup
- Insert, edit, delete, clearing, commit replay, and consolidation
- Schema validation, failed edits, supported field types, and equality normalization
