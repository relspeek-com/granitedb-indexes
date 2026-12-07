package collection_test

import (
	"fmt"
	"path/filepath"
	"testing"

	. "github.com/relspeek-com/granitedb-indexes"
)

func benchmarkConf(commitFile string) RamCollectionConf {
	return RamCollectionConf{
		SchemaConf: SchemaConf{
			Name:         "BenchPersistence",
			FieldsNaming: []string{"who", "whom"},
			Fields: []FielderConf{
				FieldConf[string]{},
				FieldConf[string]{},
			},
			Indexes: [][]IndexerConf{{
				FullmatchIndexConf[string]{Name: "who"},
				FullmatchIndexConf[string]{Name: "whom"},
			}},
		},
		MaxMemory:  1024 * 1024 * 1024,
		CommitFile: commitFile,
	}
}

func newBenchmarkCollection(tb testing.TB, commitFile string) *RamCollection {
	tb.Helper()

	rmc := NewRamCollection(benchmarkConf(commitFile))
	if rmc == nil {
		tb.Fatal("expected non-nil collection")
	}
	return rmc
}

func seedBenchmarkRows(tb testing.TB, rmc *RamCollection, rows int) {
	tb.Helper()

	for i := 0; i < rows; i++ {
		_, err := rmc.AddRecord(RecordConf{Cols: []FielderConf{
			FieldConf[string]{Value: fmt.Sprintf("row%d_who", i)},
			FieldConf[string]{Value: fmt.Sprintf("row%d_whom", i)},
		}})
		if err != nil {
			tb.Fatalf("add row %d failed: %v", i, err)
		}
	}
}

func BenchmarkRamCollectionCommit(b *testing.B) {
	b.ReportAllocs()

	for _, rows := range []int{1000, 10000, 1000000} {
		rows := rows
		b.Run(fmt.Sprintf("rows=%d", rows), func(b *testing.B) {
			tmpDir := b.TempDir()

			for i := 0; i < b.N; i++ {
				b.StopTimer()
				commitFile := filepath.Join(tmpDir, fmt.Sprintf("commit-%d-%d.bin", rows, i))
				rmc := newBenchmarkCollection(b, commitFile)
				seedBenchmarkRows(b, rmc, rows)
				b.StartTimer()

				if err := rmc.Commit(); err != nil {
					b.Fatalf("commit failed: %v", err)
				}
			}
		})
	}
}

func BenchmarkRamCollectionConsolidate(b *testing.B) {
	b.ReportAllocs()

	for _, rows := range []int{1000, 10000, 1000000} {
		rows := rows
		b.Run(fmt.Sprintf("rows=%d", rows), func(b *testing.B) {
			tmpDir := b.TempDir()

			for i := 0; i < b.N; i++ {
				b.StopTimer()
				commitFile := filepath.Join(tmpDir, fmt.Sprintf("consolidate-%d-%d.bin", rows, i))
				rmc := newBenchmarkCollection(b, commitFile)
				seedBenchmarkRows(b, rmc, rows)
				if err := rmc.Commit(); err != nil {
					b.Fatalf("initial commit failed: %v", err)
				}
				b.StartTimer()

				if err := rmc.Consolidate(); err != nil {
					b.Fatalf("consolidate failed: %v", err)
				}
			}
		})
	}
}

func BenchmarkRamCollectionLoadFromBinary(b *testing.B) {
	b.ReportAllocs()

	for _, rows := range []int{1000, 10000, 1000000} {
		rows := rows
		b.Run(fmt.Sprintf("rows=%d", rows), func(b *testing.B) {
			commitFile := filepath.Join(b.TempDir(), fmt.Sprintf("load-%d.bin", rows))

			src := newBenchmarkCollection(b, commitFile)
			seedBenchmarkRows(b, src, rows)
			if err := src.Commit(); err != nil {
				b.Fatalf("seed commit failed: %v", err)
			}

			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				reloaded := newBenchmarkCollection(b, commitFile)
				if len(reloaded.Rows()) != rows {
					b.Fatalf("unexpected row count after load: got %d want %d", len(reloaded.Rows()), rows)
				}
			}
		})
	}
}
