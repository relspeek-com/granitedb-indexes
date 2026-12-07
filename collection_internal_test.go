package collection

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

func newInternalCollection(t *testing.T, commitFile string, withFullmatch bool) *RamCollection {
	t.Helper()

	conf := RamCollectionConf{
		SchemaConf: SchemaConf{
			Name:         "InternalTable",
			FieldsNaming: []string{"col0"},
			Fields: []FielderConf{
				FieldConf[string]{},
			},
			Indexes: [][]IndexerConf{{}},
		},
		MaxMemory:  1024 * 1024 * 1024,
		CommitFile: commitFile,
	}
	if withFullmatch {
		conf.SchemaConf.Indexes = [][]IndexerConf{{
			FullmatchIndexConf[string]{Name: "col0"},
		}}
	}

	rmc := NewRamCollection(conf)
	if rmc == nil {
		t.Fatal("expected non-nil collection")
	}
	return rmc
}

func allTypesCollectionConf(commitFile string) RamCollectionConf {
	return RamCollectionConf{
		SchemaConf: SchemaConf{
			Name: "AllTypesTable",
			FieldsNaming: []string{
				"s", "i", "i8", "i16", "i32", "i64",
				"u", "u8", "u16", "u32", "u64",
				"f32", "f64", "ts",
				"ss", "si", "si8", "si16", "si32", "si64",
				"su", "su8", "su16", "su32", "su64",
				"sf32", "sf64",
			},
			Fields: []FielderConf{
				FieldConf[string]{},
				FieldConf[int]{},
				FieldConf[int8]{},
				FieldConf[int16]{},
				FieldConf[int32]{},
				FieldConf[int64]{},
				FieldConf[uint]{},
				FieldConf[uint8]{},
				FieldConf[uint16]{},
				FieldConf[uint32]{},
				FieldConf[uint64]{},
				FieldConf[float32]{},
				FieldConf[float64]{},
				FieldConf[time.Time]{},
				FieldConf[[]string]{},
				FieldConf[[]int]{},
				FieldConf[[]int8]{},
				FieldConf[[]int16]{},
				FieldConf[[]int32]{},
				FieldConf[[]int64]{},
				FieldConf[[]uint]{},
				FieldConf[[]uint8]{},
				FieldConf[[]uint16]{},
				FieldConf[[]uint32]{},
				FieldConf[[]uint64]{},
				FieldConf[[]float32]{},
				FieldConf[[]float64]{},
			},
			Indexes: [][]IndexerConf{},
		},
		MaxMemory:  1024 * 1024 * 1024,
		CommitFile: commitFile,
	}
}

func allTypesRecord() (RecordConf, []any) {
	ts := time.Date(2024, time.December, 31, 23, 59, 58, 123456789, time.UTC)
	cols := []FielderConf{
		FieldConf[string]{Value: "hello"},
		FieldConf[int]{Value: -123456},
		FieldConf[int8]{Value: -12},
		FieldConf[int16]{Value: -1234},
		FieldConf[int32]{Value: -1234567},
		FieldConf[int64]{Value: -1234567890},
		FieldConf[uint]{Value: 123456},
		FieldConf[uint8]{Value: 12},
		FieldConf[uint16]{Value: 1234},
		FieldConf[uint32]{Value: 1234567},
		FieldConf[uint64]{Value: 1234567890},
		FieldConf[float32]{Value: 3.25},
		FieldConf[float64]{Value: -9.5},
		FieldConf[time.Time]{Value: ts},
		FieldConf[[]string]{Value: []string{"aa", "bb"}},
		FieldConf[[]int]{Value: []int{-1, 0, 1}},
		FieldConf[[]int8]{Value: []int8{-8, 8}},
		FieldConf[[]int16]{Value: []int16{-1600, 1600}},
		FieldConf[[]int32]{Value: []int32{-3200, 3200}},
		FieldConf[[]int64]{Value: []int64{-6400, 6400}},
		FieldConf[[]uint]{Value: []uint{1, 2, 3}},
		FieldConf[[]uint8]{Value: []uint8{0, 1, 2, 255}},
		FieldConf[[]uint16]{Value: []uint16{16, 32}},
		FieldConf[[]uint32]{Value: []uint32{32, 64}},
		FieldConf[[]uint64]{Value: []uint64{64, 128}},
		FieldConf[[]float32]{Value: []float32{1.5, -2.5}},
		FieldConf[[]float64]{Value: []float64{10.25, -11.75}},
	}
	want := []any{
		"hello",
		int(-123456),
		int8(-12),
		int16(-1234),
		int32(-1234567),
		int64(-1234567890),
		uint(123456),
		uint8(12),
		uint16(1234),
		uint32(1234567),
		uint64(1234567890),
		float32(3.25),
		float64(-9.5),
		ts,
		[]string{"aa", "bb"},
		[]int{-1, 0, 1},
		[]int8{-8, 8},
		[]int16{-1600, 1600},
		[]int32{-3200, 3200},
		[]int64{-6400, 6400},
		[]uint{1, 2, 3},
		[]uint8{0, 1, 2, 255},
		[]uint16{16, 32},
		[]uint32{32, 64},
		[]uint64{64, 128},
		[]float32{1.5, -2.5},
		[]float64{10.25, -11.75},
	}
	return RecordConf{Cols: cols}, want
}

func assertRowEqual(t *testing.T, got []any, want []any) {
	t.Helper()
	if len(got) != len(want) {
		t.Fatalf("row length mismatch: got=%d want=%d", len(got), len(want))
	}
	for i := range want {
		if !reflect.DeepEqual(got[i], want[i]) {
			t.Fatalf("col[%d] mismatch: got=%#v want=%#v", i, got[i], want[i])
		}
	}
}

// Verifies replay failure path when commit log contains an unknown action.
func TestNewRamCollection_FailsOnUnknownReplayAction(t *testing.T) {
	commitFile := filepath.Join(t.TempDir(), "unknown_action.bin")
	rmc := newInternalCollection(t, filepath.Join(t.TempDir(), "unknown_action_init.bin"), false)
	recordBytes, err := rmc.encodePendingRecord(1, pendingCommitRecord{
		Action: commitAction(255),
		Cols:   []any{"x"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(commitFile, recordBytes, 0644); err != nil {
		t.Fatal(err)
	}

	conf := RamCollectionConf{
		SchemaConf: SchemaConf{
			Name:         "ReplayUnknown",
			FieldsNaming: []string{"col0"},
			Fields:       []FielderConf{FieldConf[string]{}},
			Indexes:      [][]IndexerConf{{}},
		},
		CommitFile: commitFile,
	}
	if got := NewRamCollection(conf); got != nil {
		t.Fatal("expected nil collection on unknown commit action")
	}
}

// Verifies AddRecord returns an error when auto-increment reaches MaxUint.
func TestAddRecord_ReturnsErrorWhenIDPoolDepleted(t *testing.T) {
	rmc := newInternalCollection(t, filepath.Join(t.TempDir(), "idpool.bin"), false)
	rmc.autoincrement = CId(MaxUint - 1)

	_, err := rmc.AddRecord(RecordConf{
		Cols: []FielderConf{FieldConf[string]{Value: "x"}},
	})
	if err == nil {
		t.Fatal("expected id pool depletion error")
	}
}

// Covers helper branches for generic QueryConf handling, set intersection, and bit checks.
func TestFilterQueryEval_ReturnsAllRowsForGenericQueryConfAndCoversHelpers(t *testing.T) {
	rmc := newInternalCollection(t, filepath.Join(t.TempDir(), "helpers.bin"), false)

	all, err := rmc.filterQueryEval(struct{}{})
	if err != nil {
		t.Fatalf("expected nil error for empty QueryConf, got %v", err)
	}
	if len(all) != len(rmc.rows) {
		t.Fatalf("expected setAllRows branch, got len=%d rows=%d", len(all), len(rmc.rows))
	}

	a := CIdSet{1: true, 2: true, 3: true}
	b := CIdSet{2: true}
	out := a.Intersect(b)
	if len(out) != 1 || !out[2] {
		t.Fatalf("unexpected intersect output: %+v", out)
	}

	c := cols{}
	if c.checkNum("missing", 0) {
		t.Fatal("expected false for missing column")
	}
	c["col"] = colTuple{indexers: 0}
	if !c.checkNum("col", 1) {
		t.Fatal("expected first checkNum to pass")
	}
	if c.checkNum("col", 1) {
		t.Fatal("expected duplicate index bit check to fail")
	}
}

// Verifies commit-replay apply paths (insert/update/delete) keep row/index state consistent.
func TestReplayApply_UpdateAndDeleteKeepIndexConsistent(t *testing.T) {
	rmc := newInternalCollection(t, filepath.Join(t.TempDir(), "apply.bin"), true)

	if err := rmc.applyInsertFromCommit(1, []any{"a"}); err != nil {
		t.Fatal(err)
	}
	if err := rmc.applyUpdateFromCommit(1, []any{"b"}); err != nil {
		t.Fatal(err)
	}
	if got := rmc.rows[1][0]; got != "b" {
		t.Fatalf("expected updated value b, got %v", got)
	}

	idx := rmc.getIndex(QueryAtomConf{
		Name:      "col0",
		MatchType: FullmatchIndexConf[string]{},
	})
	if idx == nil {
		t.Fatal("expected fullmatch index")
	}
	ids, err := idx.Get("b")
	if err != nil || len(ids) != 1 || ids[0] != 1 {
		t.Fatalf("expected id 1 in updated index, ids=%+v err=%v", ids, err)
	}
	idsOld, err := idx.Get("a")
	if err != nil {
		t.Fatal(err)
	}
	if len(idsOld) != 0 {
		t.Fatalf("expected old key to be removed from index, got %+v", idsOld)
	}

	if err := rmc.applyDeleteFromCommit(1); err != nil {
		t.Fatal(err)
	}
	if _, found := rmc.rows[1]; found {
		t.Fatal("expected row removed after delete")
	}
	idsAfterDelete, err := idx.Get("b")
	if err != nil {
		t.Fatal(err)
	}
	if len(idsAfterDelete) != 0 {
		t.Fatalf("expected no ids after delete, got %+v", idsAfterDelete)
	}
}

// Covers implication branch where left side is empty and right side is returned directly.
func TestQueryImplication_ReturnsRightWhenLeftIsEmpty(t *testing.T) {
	rmc := newInternalCollection(t, filepath.Join(t.TempDir(), "impl.bin"), true)

	if _, err := rmc.AddRecord(RecordConf{Cols: []FielderConf{FieldConf[string]{Value: "x"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := rmc.AddRecord(RecordConf{Cols: []FielderConf{FieldConf[string]{Value: "y"}}}); err != nil {
		t.Fatal(err)
	}

	q := QueryImplicationConf{
		Left: QueryAtomConf{
			Name:      "col0",
			Value:     "not-found",
			MatchType: FullmatchIndexConf[string]{},
		},
		Right: QueryAtomConf{
			Name:      "col0",
			Value:     "x",
			MatchType: FullmatchIndexConf[string]{},
		},
	}

	out, err := q.eval(rmc)
	if err != nil {
		t.Fatal(err)
	}
	if len(out) != 1 || !out[1] {
		t.Fatalf("expected right side set when left is empty, got %+v", out)
	}
}

// Covers load/apply error branches: corrupted record and invalid insert/update/delete replay operations.
func TestRamInternal_LoadAndApplyErrors(t *testing.T) {
	commitFile := filepath.Join(t.TempDir(), "internal.bin")
	rmc := newInternalCollection(t, commitFile, false)

	// corrupted zero-sized record
	f, err := os.Create(commitFile)
	if err != nil {
		t.Fatal(err)
	}
	if err := binary.Write(f, binary.LittleEndian, uint32(0)); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if err := rmc.loadFromCommitFile(); err == nil {
		t.Fatal("expected corrupted record error")
	}

	if err := rmc.applyInsertFromCommit(0, []any{"x"}); err == nil {
		t.Fatal("expected invalid id error")
	}
	if err := rmc.applyInsertFromCommit(1, []any{}); err == nil {
		t.Fatal("expected invalid row length error")
	}
	rmc.rows[1] = []any{"x"}
	if err := rmc.applyInsertFromCommit(1, []any{"x"}); err == nil {
		t.Fatal("expected duplicate insert error")
	}

	if err := rmc.applyUpdateFromCommit(1, []any{}); err == nil {
		t.Fatal("expected invalid update row length error")
	}
	if err := rmc.applyUpdateFromCommit(2, []any{"x"}); err == nil {
		t.Fatal("expected missing id update error")
	}

	if err := rmc.applyDeleteFromCommit(2); err == nil {
		t.Fatal("expected missing id delete error")
	}
}

// Covers serialization failure branches for pending-action queueing helpers.
func TestRamInternal_EncodeAndQueueErrors(t *testing.T) {
	commitFile := filepath.Join(t.TempDir(), "internal2.bin")
	rmc := newInternalCollection(t, commitFile, false)

	bad := map[chan int]int{}
	if err := rmc.queuePendingAction(1, commitActionInsert, []any{bad}); err == nil {
		t.Fatal("expected queuePendingAction encode error")
	}
	if _, err := rmc.encodePendingRecord(1, pendingCommitRecord{
		Action: commitActionInsert,
		Cols:   []any{bad},
	}); err == nil {
		t.Fatal("expected encodeCommitRecord error")
	}
}

// Verifies Consolidate restores the original file from backup when snapshot write fails.
func TestRamInternal_ConsolidateRestoreBackupOnFailure(t *testing.T) {
	commitFile := filepath.Join(t.TempDir(), "restore.bin")
	rmc := newInternalCollection(t, commitFile, false)

	original := []byte("original-content")
	if err := os.WriteFile(commitFile, original, 0644); err != nil {
		t.Fatal(err)
	}

	// Inject unencodable runtime value to force consolidate failure after backup.
	rmc.rows[1] = []any{map[chan int]int{}}
	if err := rmc.Consolidate(); err == nil {
		t.Fatal("expected consolidate error")
	}

	got, err := os.ReadFile(commitFile)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(original) {
		t.Fatalf("expected original file restored, got %q", string(got))
	}
	if _, err := os.Stat(commitFile + ".bak"); !os.IsNotExist(err) {
		t.Fatalf("backup should not remain after restore, stat err: %v", err)
	}
}

func TestRamInternal_CommitRoundTrip_AllFieldTypes(t *testing.T) {
	commitFile := filepath.Join(t.TempDir(), "all_types_commit.bin")
	conf := allTypesCollectionConf(commitFile)
	rmc := NewRamCollection(conf)
	if rmc == nil {
		t.Fatal("expected non-nil collection")
	}

	rec, want := allTypesRecord()
	id, err := rmc.AddRecord(rec)
	if err != nil {
		t.Fatal(err)
	}
	if id != 1 {
		t.Fatalf("expected id 1, got %d", id)
	}
	if err := rmc.Commit(); err != nil {
		t.Fatal(err)
	}

	reloaded := NewRamCollection(conf)
	if reloaded == nil {
		t.Fatal("expected reloaded collection")
	}
	got, found := reloaded.rows[1]
	if !found {
		t.Fatal("expected row id 1 after reload")
	}
	assertRowEqual(t, got, want)
}

func TestRamInternal_ConsolidateRoundTrip_AllFieldTypes(t *testing.T) {
	commitFile := filepath.Join(t.TempDir(), "all_types_consolidate.bin")
	conf := allTypesCollectionConf(commitFile)
	rmc := NewRamCollection(conf)
	if rmc == nil {
		t.Fatal("expected non-nil collection")
	}

	rec, want := allTypesRecord()
	if _, err := rmc.AddRecord(rec); err != nil {
		t.Fatal(err)
	}
	if err := rmc.Consolidate(); err != nil {
		t.Fatal(err)
	}

	reloaded := NewRamCollection(conf)
	if reloaded == nil {
		t.Fatal("expected reloaded collection")
	}
	got, found := reloaded.rows[1]
	if !found {
		t.Fatal("expected row id 1 after reload")
	}
	assertRowEqual(t, got, want)
}
