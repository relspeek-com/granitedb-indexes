package collection

import (
	"fmt"
	"math"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
	"time"
)

func compositeTestConf(path string) RamCollectionConf {
	return RamCollectionConf{
		SchemaConf: SchemaConf{
			Name: "Edges", FieldsNaming: []string{"from", "to", "label", "weight"},
			Fields:  []FielderConf{FieldConf[uint64]{}, FieldConf[uint64]{}, FieldConf[string]{}, FieldConf[int]{}},
			Indexes: [][]IndexerConf{{CompositeIndexConf{Fields: []string{"from", "to", "label"}}}},
		},
		CommitFile: path,
	}
}

func compositeTestRecord(id CId, from, to uint64, label string, weight int) RecordConf {
	return RecordConf{Id: id, Cols: []FielderConf{
		FieldConf[uint64]{Value: from}, FieldConf[uint64]{Value: to},
		FieldConf[string]{Value: label}, FieldConf[int]{Value: weight},
	}}
}

func compositeAtom[T any](name string, value T) QueryAtomConf {
	return QueryAtomConf{Name: name, Value: value, MatchType: FullmatchIndexConf[T]{}}
}

func compositeAnd(context ...QueryConf) QueryAndConf {
	return QueryAndConf{QueryContextConf{Context: context}}
}

func compositeEdgeQuery(from, to uint64, label string) QueryAndConf {
	// Order deliberately differs from the configured field order.
	return compositeAnd(compositeAtom("label", label), compositeAtom("to", to), compositeAtom("from", from))
}

func assertCompositeIDs(t *testing.T, rc *RamCollection, query QueryConf, want ...CId) {
	t.Helper()
	got, err := rc.filterQueryEval(query)
	if err != nil {
		t.Fatal(err)
	}
	ids := got.ToSlice()
	slices.Sort(ids)
	if !slices.Equal(ids, want) {
		t.Fatalf("got IDs %v, want %v", ids, want)
	}
}

func TestCompositeIndexQueries(t *testing.T) {
	rc := NewRamCollection(compositeTestConf(filepath.Join(t.TempDir(), "edges.bin")))
	if rc == nil {
		t.Fatal("collection creation failed")
	}
	for _, row := range []RecordConf{
		compositeTestRecord(1, 10, 20, "knows", 1),
		compositeTestRecord(2, 10, 20, "knows", 2),
		compositeTestRecord(3, 20, 10, "knows", 1),
		compositeTestRecord(4, 10, 20, "likes", 1),
	} {
		if _, err := rc.AddRecord(row); err != nil {
			t.Fatal(err)
		}
	}
	// Fully covered queries must succeed without any primary scan index.
	primary := rc.primaryIndex
	rc.primaryIndex = nil
	assertCompositeIDs(t, rc, compositeEdgeQuery(10, 20, "knows"), 1, 2)
	assertCompositeIDs(t, rc, compositeEdgeQuery(10, 99, "knows"))
	assertCompositeIDs(t, rc, compositeAnd(
		compositeAtom("from", uint64(10)),
		compositeAnd(compositeAtom("label", "knows"), compositeAtom("to", uint64(20))),
	), 1, 2)
	rc.primaryIndex = primary

	query := compositeEdgeQuery(10, 20, "knows")
	assertCompositeIDs(t, rc, compositeAnd(query, compositeAtom("weight", 2)), 2)
	assertCompositeIDs(t, rc, compositeAnd(query, compositeAtom("from", uint64(99))))
	assertCompositeIDs(t, rc, compositeAnd(query, query), 1, 2)
	assertCompositeIDs(t, rc, compositeAnd(compositeAtom("from", uint64(10))), 1, 2, 4)
	assertCompositeIDs(t, rc, compositeAnd(
		compositeAtom("from", uint64(10)), compositeAtom("to", uint64(20)),
		QueryAtomConf{Name: "label", Value: "kn", MatchType: PrefixIndexConf[string]{}},
	), 1, 2)
	assertCompositeIDs(t, rc, QueryOrConf{QueryContextConf{Context: []QueryConf{
		query, compositeEdgeQuery(20, 10, "knows"),
	}}}, 1, 2, 3)
	assertCompositeIDs(t, rc, compositeAnd(compositeAnd()), 1, 2, 3, 4)
	// A mismatched query value must not be hashed or panic.
	assertCompositeIDs(t, rc, compositeAnd(
		QueryAtomConf{Name: "from", Value: "10", MatchType: FullmatchIndexConf[uint64]{}},
		compositeAtom("to", uint64(20)), compositeAtom("label", "knows"),
	))

	output, err := rc.Filter(FilterArgument{QueryConf: query, SortOrder: DESC, Skip: 1, Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	buf := make([]RecordConf, 1)
	if n, err := output.Read(buf); err != nil || n != 1 || buf[0].Id != 1 {
		t.Fatalf("paginated filter returned %v, n=%d, err=%v", buf, n, err)
	}
	// Drain the producer so its goroutine can close.
	if rest, err := output.Collect(); err != nil || len(rest) != 0 {
		t.Fatalf("unexpected remaining results: %v, err=%v", rest, err)
	}
}

func TestCompositeIndexMutationsAndReplay(t *testing.T) {
	conf := compositeTestConf(filepath.Join(t.TempDir(), "edges.bin"))
	// Single-field indexes can coexist with a composite index.
	conf.Indexes[0] = append(conf.Indexes[0], FullmatchIndexConf[string]{Name: "label"})
	rc := NewRamCollection(conf)
	if rc == nil {
		t.Fatal("collection creation failed")
	}
	for id := CId(1); id <= 3; id++ {
		if _, err := rc.AddRecord(compositeTestRecord(id, 10, 20, "knows", 1)); err != nil {
			t.Fatal(err)
		}
	}
	if err := rc.Commit(); err != nil {
		t.Fatal(err)
	}
	// Change every tuple field together, then an unrelated field.
	if err := rc.EditRecord(compositeTestRecord(2, 30, 40, "likes", 2)); err != nil {
		t.Fatal(err)
	}
	if err := rc.EditRecord(compositeTestRecord(1, 10, 20, "knows", 5)); err != nil {
		t.Fatal(err)
	}
	if err := rc.DeleteRecord(RecordConf{Id: 3}); err != nil {
		t.Fatal(err)
	}
	assertCompositeIDs(t, rc, compositeEdgeQuery(10, 20, "knows"), 1)
	assertCompositeIDs(t, rc, compositeEdgeQuery(30, 40, "likes"), 2)
	if err := rc.Commit(); err != nil {
		t.Fatal(err)
	}
	rc = NewRamCollection(conf)
	if rc == nil {
		t.Fatal("replay failed")
	}
	assertCompositeIDs(t, rc, compositeEdgeQuery(10, 20, "knows"), 1)
	assertCompositeIDs(t, rc, compositeEdgeQuery(30, 40, "likes"), 2)
	if err := rc.Consolidate(); err != nil {
		t.Fatal(err)
	}
	rc = NewRamCollection(conf)
	if rc == nil {
		t.Fatal("snapshot replay failed")
	}
	assertCompositeIDs(t, rc, compositeEdgeQuery(30, 40, "likes"), 2)
	if err := rc.DeleteByFilter(FilterArgument{QueryConf: compositeEdgeQuery(10, 20, "knows"), Limit: NO_LIMIT}); err != nil {
		t.Fatal(err)
	}
	assertCompositeIDs(t, rc, compositeEdgeQuery(10, 20, "knows"))
	if err := rc.DeleteByFilter(FilterArgument{QueryConf: compositeAnd()}); err != nil {
		t.Fatal(err)
	}
	if len(rc.compositeIndexes) != 1 || len(rc.compositeIndexes[0].heads) != 0 || len(rc.compositeIndexes[0].next) != 0 {
		t.Fatal("clear did not reset composite index")
	}
	if _, err := rc.AddRecord(compositeTestRecord(7, 50, 60, "new", 1)); err != nil {
		t.Fatal(err)
	}
	assertCompositeIDs(t, rc, compositeEdgeQuery(50, 60, "new"), 7)
}

func TestCompositeIndexValidation(t *testing.T) {
	for _, fields := range [][]string{nil, {"from"}, {"from", "missing"}, {"from", "from"}} {
		t.Run(fmt.Sprint(fields), func(t *testing.T) {
			conf := compositeTestConf(filepath.Join(t.TempDir(), "invalid.bin"))
			conf.Indexes = [][]IndexerConf{{CompositeIndexConf{Fields: fields}}}
			if NewRamCollection(conf) != nil {
				t.Fatal("expected invalid composite schema to be rejected")
			}
		})
	}
	conf := compositeTestConf(filepath.Join(t.TempDir(), "duplicates.bin"))
	conf.Indexes = append(conf.Indexes, []IndexerConf{CompositeIndexConf{Fields: []string{"label", "to", "from"}}})
	if NewRamCollection(conf) != nil {
		t.Fatal("expected duplicate composite index to be rejected")
	}
}

func TestCompositeNodeIndexes(t *testing.T) {
	conf := RamCollectionConf{
		SchemaConf: SchemaConf{
			Name: "Nodes", FieldsNaming: []string{"value", "payload", "label"},
			Fields: []FielderConf{FieldConf[string]{}, FieldConf[int]{}, FieldConf[string]{}},
			Indexes: [][]IndexerConf{{
				CompositeIndexConf{Fields: []string{"value", "label"}},
				CompositeIndexConf{Fields: []string{"value", "payload", "label"}},
			}},
		},
		CommitFile: filepath.Join(t.TempDir(), "nodes.bin"),
	}
	rc := NewRamCollection(conf)
	if rc == nil {
		t.Fatal("collection creation failed")
	}
	for _, row := range []RecordConf{
		{Cols: []FielderConf{FieldConf[string]{Value: "ab"}, FieldConf[int]{Value: 1}, FieldConf[string]{Value: "c"}}},
		{Cols: []FielderConf{FieldConf[string]{Value: "a"}, FieldConf[int]{Value: 1}, FieldConf[string]{Value: "bc"}}},
		{Cols: []FielderConf{FieldConf[string]{Value: "a"}, FieldConf[int]{Value: 2}, FieldConf[string]{Value: "bc"}}},
	} {
		if _, err := rc.AddRecord(row); err != nil {
			t.Fatal(err)
		}
	}
	rc.primaryIndex = nil
	assertCompositeIDs(t, rc, compositeAnd(compositeAtom("value", "ab"), compositeAtom("label", "c")), 1)
	pair := compositeAnd(compositeAtom("value", "a"), compositeAtom("label", "bc"))
	assertCompositeIDs(t, rc, pair, 2, 3)
	// The wider index must satisfy payload without a residual primary scan.
	assertCompositeIDs(t, rc, compositeAnd(pair, compositeAtom("payload", 2)), 3)
	if !reflect.DeepEqual(rc.Serialize(), conf) {
		t.Fatal("serialization lost composite index configuration")
	}
	// Failed record validation must leave every index and row unchanged.
	if _, err := rc.AddRecord(RecordConf{Cols: []FielderConf{FieldConf[string]{Value: "short"}}}); err == nil {
		t.Fatal("short row was accepted")
	}
	if err := rc.EditRecord(RecordConf{Id: 3, Cols: []FielderConf{
		FieldConf[string]{Value: "changed"}, FieldConf[string]{Value: "wrong type"}, FieldConf[string]{Value: "bc"},
	}}); err == nil {
		t.Fatal("invalid edit was accepted")
	}
	assertCompositeIDs(t, rc, pair, 2, 3)
	assertCompositeIDs(t, rc, compositeAnd(pair, compositeAtom("payload", 2)), 3)
}

func TestCompositeIndexCollisions(t *testing.T) {
	rc := NewRamCollection(compositeTestConf(filepath.Join(t.TempDir(), "collision.bin")))
	if rc == nil {
		t.Fatal("collection creation failed")
	}
	idx := rc.compositeIndexes[0]
	row := []any{uint64(10), uint64(20), "knows", 1}
	hash := idx.hash(row)
	// Force different tuples into the same bucket to exercise collision checks.
	for id := CId(1); id <= 3; id++ {
		rc.rows[id] = []any{uint64(99), uint64(20), "knows", 1}
		idx.add(hash, id)
	}
	rc.rows[2] = row
	if got := idx.get(row, rc.rows); !reflect.DeepEqual(got, CIdSet{2: true}) {
		t.Fatalf("collision produced false matches: %v", got)
	}
	idx.del(hash, 2) // middle
	idx.del(hash, 1) // tail
	idx.del(hash, 3) // head
	if len(idx.heads) != 0 || len(idx.next) != 0 {
		t.Fatal("collision chain leaked entries")
	}
	idx.add(hash, 1)
	idx.add(hash, 2)
	idx.del(hash, 2) // head with a successor
	if idx.heads[hash] != 1 || len(idx.next) != 0 {
		t.Fatal("head deletion damaged remaining entry")
	}
}

func TestCompositeIndexFieldTypes(t *testing.T) {
	conf := allTypesCollectionConf(filepath.Join(t.TempDir(), "types.bin"))
	conf.FieldsNaming = append(conf.FieldsNaming, "bool")
	conf.Fields = append(conf.Fields, FieldConf[bool]{})
	conf.Indexes = [][]IndexerConf{{CompositeIndexConf{Fields: conf.FieldsNaming}}}
	rc := NewRamCollection(conf)
	if rc == nil {
		t.Fatal("collection creation failed")
	}
	record, values := allTypesRecord()
	record.Cols = append(record.Cols, FieldConf[bool]{Value: true})
	values = append(values, true)
	if _, err := rc.AddRecord(record); err != nil {
		t.Fatal(err)
	}
	// Exercise every supported type through hashing and value verification.
	idx := rc.compositeIndexes[0]
	if got := idx.get(values, rc.rows); !got[1] || len(got) != 1 {
		t.Fatalf("typed tuple lookup failed: %v", got)
	}
	if err := rc.Commit(); err != nil {
		t.Fatal(err)
	}
	reloaded := NewRamCollection(conf)
	if reloaded == nil || !reloaded.compositeIndexes[0].get(values, reloaded.rows)[1] {
		t.Fatal("typed tuple replay failed")
	}

	t.Run("equality normalization", func(t *testing.T) {
		for _, pair := range [][2]any{
			{float64(0), math.Copysign(0, -1)},
			{math.NaN(), math.Float64frombits(0xfff8000000000001)},
			{[]string(nil), []string{}},
			{[]float64{0}, []float64{math.Copysign(0, -1)}},
			{time.Now().UTC(), time.Time{}},
		} {
			if instant, ok := pair[0].(time.Time); ok {
				pair[1] = instant.In(time.FixedZone("other", 3600))
			}
			left, right := []any{pair[0], "label"}, []any{pair[1], "label"}
			idx := &compositeIndexer{fields: []int{0, 1}, seed: rc.compositeIndexes[0].seed}
			if cmpFullmatchValues(pair[0], pair[1]) != 0 || idx.hash(left) != idx.hash(right) {
				t.Fatalf("equivalent %T values hashed differently", pair[0])
			}
		}
	})
}
