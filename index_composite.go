package collection

import (
	"encoding/binary"
	"fmt"
	"hash/maphash"
	"math"
	"reflect"
	"slices"
	"time"
)

// A bucket stores its first ID inline. Only duplicate tuples and hash collisions
// need entries in next, avoiding a slice allocation for every distinct tuple.
// Values remain in the collection rows and are checked on every lookup.
type compositeIndexer struct {
	fields []int
	types  []reflect.Type
	seed   maphash.Seed
	heads  map[uint64]CId
	next   map[CId]CId
}

// Validate before mutating indexes, without serializing a second copy of a row.
func (rc *RamCollection) validateRowTypes(row []any) error {
	if len(row) != len(rc.param.Fields) {
		return fmt.Errorf("invalid row length: got %d, want %d", len(row), len(rc.param.Fields))
	}
	for col, field := range rc.param.Fields {
		value, err := rc.InterpretField(field)
		if err != nil {
			return err
		}
		if reflect.TypeOf(row[col]) != reflect.TypeOf(value) {
			return fmt.Errorf("invalid value type for field %q: %T", rc.param.FieldsNaming[col], row[col])
		}
	}
	return nil
}

func (rc *RamCollection) registerCompositeIndex(conf CompositeIndexConf) error {
	if len(conf.Fields) < 2 {
		return fmt.Errorf("composite index requires at least two fields")
	}
	idx := &compositeIndexer{
		seed: maphash.MakeSeed(), heads: make(map[uint64]CId), next: make(map[CId]CId),
	}
	for _, name := range conf.Fields {
		col := rc.getFieldIndex(name)
		if col < 0 {
			return fmt.Errorf("composite index: unknown field %q", name)
		}
		if slices.Contains(idx.fields, col) {
			return fmt.Errorf("composite index: repeated field %q", name)
		}
		value, err := rc.InterpretField(rc.param.Fields[col])
		if err != nil {
			return err
		}
		idx.fields = append(idx.fields, col)
		idx.types = append(idx.types, reflect.TypeOf(value))
	}
	for _, existing := range rc.compositeIndexes {
		if len(existing.fields) != len(idx.fields) {
			continue
		}
		duplicate := true
		for _, col := range idx.fields {
			duplicate = duplicate && slices.Contains(existing.fields, col)
		}
		if duplicate {
			return fmt.Errorf("duplicate composite index on %v", conf.Fields)
		}
	}
	rc.compositeIndexes = append(rc.compositeIndexes, idx)
	return nil
}

func (idx *compositeIndexer) hash(row []any) uint64 {
	var h maphash.Hash
	h.SetSeed(idx.seed)
	for _, col := range idx.fields {
		hashCompositeValue(&h, reflect.ValueOf(row[col]))
	}
	return h.Sum64()
}

func hashCompositeUint(h *maphash.Hash, v uint64) {
	var b [8]byte
	binary.LittleEndian.PutUint64(b[:], v)
	h.Write(b[:])
}

// Length framing prevents ambiguity between adjacent strings or slices. Float
// normalization matches fullmatch comparisons for signed zero and scalar NaNs.
// Times use the instant, independent of location and persistence representation.
func hashCompositeValue(h *maphash.Hash, v reflect.Value) {
	switch v.Kind() {
	case reflect.String:
		s := v.String()
		hashCompositeUint(h, uint64(len(s)))
		h.WriteString(s)
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		hashCompositeUint(h, uint64(v.Int()))
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		hashCompositeUint(h, v.Uint())
	case reflect.Bool:
		var b uint64
		if v.Bool() {
			b = 1
		}
		hashCompositeUint(h, b)
	case reflect.Float32, reflect.Float64:
		f := v.Float()
		var bits uint64
		if math.IsNaN(f) {
			bits = 0x7ff8000000000000
		} else if f != 0 {
			bits = math.Float64bits(f)
		}
		hashCompositeUint(h, bits)
	case reflect.Slice:
		hashCompositeUint(h, uint64(v.Len()))
		for i := 0; i < v.Len(); i++ {
			hashCompositeValue(h, v.Index(i))
		}
	case reflect.Struct:
		t := v.Interface().(time.Time)
		hashCompositeUint(h, uint64(t.Unix()))
		hashCompositeUint(h, uint64(t.Nanosecond()))
	}
}

func (idx *compositeIndexer) add(hash uint64, id CId) {
	if head := idx.heads[hash]; head != 0 {
		idx.next[id] = head
	}
	idx.heads[hash] = id
}

func (idx *compositeIndexer) del(hash uint64, id CId) {
	var prev CId
	for curr := idx.heads[hash]; curr != 0; curr = idx.next[curr] {
		if curr != id {
			prev = curr
			continue
		}
		next := idx.next[curr]
		if prev == 0 {
			if next == 0 {
				delete(idx.heads, hash)
			} else {
				idx.heads[hash] = next
			}
		} else if next == 0 {
			delete(idx.next, prev)
		} else {
			idx.next[prev] = next
		}
		delete(idx.next, curr)
		return
	}
}

func (rc *RamCollection) updateCompositeIndexes(oldRow, row []any, id CId) {
	for _, idx := range rc.compositeIndexes {
		var oldHash, newHash uint64
		if oldRow != nil {
			oldHash = idx.hash(oldRow)
		}
		if row != nil {
			newHash = idx.hash(row)
		}
		if oldRow != nil && row != nil && oldHash == newHash {
			continue
		}
		if oldRow != nil {
			idx.del(oldHash, id)
		}
		if row != nil {
			idx.add(newHash, id)
		}
	}
}

func (idx *compositeIndexer) get(row []any, rows map[CId][]any) CIdSet {
	result := make(CIdSet)
	for id := idx.heads[idx.hash(row)]; id != 0; id = idx.next[id] {
		match := true
		for _, col := range idx.fields {
			if cmpFullmatchValues(rows[id][col], row[col]) != 0 {
				match = false
				break
			}
		}
		if match {
			result[id] = true
		}
	}
	return result
}

// Nested conjunctions describe the same tuple constraints as flat conjunctions.
func flattenAnd(context []QueryConf) []QueryConf {
	out := make([]QueryConf, 0, len(context))
	for _, q := range context {
		if and, ok := q.(QueryAndConf); ok {
			out = append(out, flattenAnd(and.Context)...)
		} else {
			out = append(out, q)
		}
	}
	return out
}

// Use the widest index fully covered by fullmatch atoms. Remaining predicates
// (including repeated or contradictory atoms) are still evaluated by the caller.
func (rc *RamCollection) compositeCandidates(context []QueryConf) (CIdSet, []bool) {
	var best *compositeIndexer
	var bestRow []any
	var covered []bool
	for _, idx := range rc.compositeIndexes {
		if best != nil && len(idx.fields) <= len(best.fields) {
			continue
		}
		row := make([]any, len(rc.param.Fields))
		used := make([]bool, len(context))
		complete := true
		for f, col := range idx.fields {
			found := false
			for i, query := range context {
				atom, ok := query.(QueryAtomConf)
				if !ok || atom.Name != rc.param.FieldsNaming[col] || !atom.isFullmatch(rc, col) || reflect.TypeOf(atom.Value) != idx.types[f] {
					continue
				}
				row[col], used[i], found = atom.Value, true, true
				break
			}
			if !found {
				complete = false
				break
			}
		}
		if complete {
			best, bestRow, covered = idx, row, used
		}
	}
	if best == nil {
		return nil, nil
	}
	return best.get(bestRow, rc.rows), covered
}
