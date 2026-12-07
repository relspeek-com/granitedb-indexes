package collection

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/binary"
	"fmt"
	"io"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/relspeek-com/granitedb-indexes/errors"

	"github.com/DanielSvub/stream"
)

const MaxUint = ^uint64(0)
const MinUint = 0
const MaxInt = int(MaxUint >> 1)
const MinInt = -MaxInt - 1

type ramCollectionIndexer interface {
	Get(any) ([]CId, error)
	Add(any, CId) error
	Del(any, CId) error
}

// addFreshIndexEntry uses an append path where supported. The caller must ensure
// that id is absent from the collection and its indexes.
func addFreshIndexEntry(idx ramCollectionIndexer, value any, id CId) error {
	if fresh, ok := idx.(interface{ addFresh(any, CId) error }); ok {
		return fresh.addFresh(value, id)
	}
	return idx.Add(value, id)
}

// RAM COLLECTION IMPL
type RamCollectionConf struct {
	SchemaConf
	MaxMemory  uint64
	CommitFile string
}

type RamCollection struct {
	param            RamCollectionConf
	autoincrement    CId
	lastPersisted    CId
	rows             map[CId][]any
	pendingActions   map[CId]pendingCommitRecord
	indexes          map[string][]ramCollectionIndexer // FIXME: make array of indexes for fields not one index as max
	compositeIndexes []*compositeIndexer
	primaryIndex     *primaryIndexer
	mutex            *sync.RWMutex
}

type commitAction uint8

const (
	commitActionInsert commitAction = 1
	commitActionUpdate commitAction = 2
	commitActionDelete commitAction = 3
)

type pendingCommitRecord struct {
	Action      commitAction
	Cols        []any
	ChangedCols []int
}

/*
Creates new RamCollection.

Parameters:
  - rc - RamCollection Conf.

Returns:
  - pointer to a new instance of RamCollection.
*/
func NewRamCollection(rc RamCollectionConf) *RamCollection {
	if len(rc.SchemaConf.FieldsNaming) != len(rc.SchemaConf.Fields) {
		return nil // Fatal log || panic?
	}

	ego := new(RamCollection)

	for _, field := range rc.Fields {
		if _, err := ego.InterpretField(field); err != nil {
			panic(errors.NewNotImplError(ego))
		}
	}

	ego.param = rc
	ego.mutex = new(sync.RWMutex)
	ego.rows = make(map[CId][]any, 0)
	ego.pendingActions = make(map[CId]pendingCommitRecord, 0)
	ego.indexes = make(map[string][]ramCollectionIndexer, 0)
	// TODO: implement id index as default one ego.indexes["id"] = idIndexerNew() // must be present in every collection

	if err := ego.registerIndexes(); err != nil {
		return nil // Fatal log || panic?
	}

	if err := ego.loadFromCommitFile(); err != nil {
		return nil
	}
	return ego
}

/*
Interprets the Record passed in the parameter.

Parameters:
  - rc - Configuration of Record.

Returns:
  - Slice of values from a row,
  - error, if any.
*/
func (ego *RamCollection) InterpretRecord(rc RecordConf) ([]any, error) {
	ret := make([]any, 0)

	for _, c := range rc.Cols {
		rf, err := ego.InterpretField(c)
		if err != nil {
			return nil, err
		}

		ret = append(ret, rf)
	}

	return ret, nil
}

/*
Deinterprets the values of the row passed in the parameter.

Parameters:
  - r - Values of row.

Returns:
  - Configuration of Record,
  - error, if any.
*/
func (ego *RamCollection) DeinterpretRecord(r []any) (RecordConf, error) {
	ret := RecordConf{
		Cols: make([]FielderConf, len(ego.param.SchemaConf.Fields)),
	}

	for i := range ego.param.SchemaConf.Fields {

		field, err := ego.DeinterpretField(r[i], i)
		if err != nil {
			return RecordConf{}, err
		}

		ret.Cols[i] = field
	}

	return ret, nil
}

/*
Adds to the RamCollection the record whose configuration is passed by the parameter,
and adds it to the lookup indexes.

Parameters:
  - rc - Configuration of the Record.

Returns:
  - CId of newly added record,
  - error, if any.
*/
func (ego *RamCollection) AddRecord(rc RecordConf) (CId, error) {
	ego.mutex.Lock()
	defer ego.mutex.Unlock()

	cid := rc.Id
	if !cid.ValidP() {
		// need to generate a new one
		ego.autoincrement++
		cid = ego.autoincrement
	} else {
		// have from the user
		if cid >= ego.autoincrement {
			// move id generator behind user defined cid
			ego.autoincrement = cid + 1
		}
	}

	if cid == CId(MaxUint) {
		return 0, errors.NewValueError(ego, errors.LevelFatal, "Id pool depleted!")
	}
	if _, found := ego.rows[cid]; found {
		return 0, errors.NewValueError(ego, errors.LevelFatal, "Can not reuse id!")
	}

	// TODO: Check mandatory fields
	// TODO: Update default fields

	// Add to main index
	record, err := ego.InterpretRecord(rc)

	if err != nil {
		return 0, err
	}
	if err := ego.validateRowTypes(record); err != nil {
		return 0, err
	}

	ego.rows[cid] = record

	// Add to lookup indexes
	for i, name := range ego.param.FieldsNaming {
		if colidx, found := ego.indexes[name]; found {
			for _, idx := range colidx {
				if err := addFreshIndexEntry(idx, record[i], cid); err != nil {
					return 0, err //FIXME: inconsitent state if any call of Add fails
				}
			}
		}
	}
	ego.updateCompositeIndexes(nil, record, cid)
	if err := ego.queuePendingAction(cid, commitActionInsert, record); err != nil {
		return 0, err
	}
	return cid, nil
}

/*
Checks, if CId is valid.

Returns:
  - True, if CId is valid, false otherwise.
*/
func (c CId) ValidP() bool {
	return c > 0
}

/*
Deletes from the RamCollection the record whose configuration is passed by the parameter,
and deletes it from lookup indexes.

Parameters:
  - rc - Configuration of the Record.

Returns:
  - Error, if any.
*/
func (ego *RamCollection) DeleteRecord(rc RecordConf) error {
	cid := rc.Id

	if !cid.ValidP() {
		return errors.NewMisappError(ego, "Invalid Id field in record.")
	}

	ego.mutex.Lock()
	defer ego.mutex.Unlock()

	record, found := ego.rows[cid]

	if !found {
		return errors.NewNotFoundError(ego, errors.LevelWarning, fmt.Sprintf("Record with id %d not found.", cid))
	}

	// Delete from lookup indices
	for i, name := range ego.param.FieldsNaming {
		if colidx, found := ego.indexes[name]; found {
			for _, idx := range colidx {
				if err := idx.Del(record[i], cid); err != nil {
					return err //FIXME: inconsitent state if any call of Del fails
				}
			}
		}
	}

	ego.updateCompositeIndexes(record, nil, cid)
	delete(ego.rows, cid)

	if pending, found := ego.pendingActions[cid]; found && pending.Action == commitActionInsert {
		// Insert followed by delete in the same transaction window is a no-op.
		delete(ego.pendingActions, cid)
	} else {
		if err := ego.queuePendingAction(cid, commitActionDelete, nil); err != nil {
			return err
		}
	}

	return nil
}

/*
Filters the matching rows according to the given query.
It then deletes them from the RamCollection and deletes
them from the search indexers.

Parameters:
  - q - Configuration of the query.

Returns:
  - Error, if any.
*/
func (ego *RamCollection) DeleteByFilter(fa FilterArgument) error {
	if qq, ok := fa.QueryConf.(QueryAndConf); ok && len(qq.Context) == 0 {
		ego.mutex.Lock()
		defer ego.mutex.Unlock()
		ego.rows = make(map[CId][]any)
		ego.pendingActions = make(map[CId]pendingCommitRecord)
		ego.indexes = make(map[string][]ramCollectionIndexer)
		if err := ego.registerIndexes(); err != nil {
			return err
		}
		ego.autoincrement = 1
		return nil
	}

	if stream, err := ego.Filter(fa); err != nil {
		return err
	} else {
		for {
			rec, valid, err := stream.Get()
			if err != nil {
				return err
			}
			if !valid {
				break
			}

			err = ego.DeleteRecord(RecordConf{Id: rec.Id})
			if err != nil {
				return err
			}

		}
	}
	return nil
}

/*
Edits the RamCollection record whose configuration is passed by the parameter
and modifies it in the lookup indexes.

Parameters:
  - rc - Configuration of Record.

Returns:
  - Error, if any.
*/
func (ego *RamCollection) EditRecord(rc RecordConf) error {
	cid := rc.Id

	if !cid.ValidP() {
		return errors.NewMisappError(ego, "Invalid Id field in record.")
	}

	ego.mutex.Lock()
	defer ego.mutex.Unlock()

	record, found := ego.rows[cid]
	if !found {
		return errors.NewNotFoundError(ego, errors.LevelWarning, fmt.Sprintf("Record with id %d not found.", cid))
	}

	if len(rc.Cols) != len(record) {
		return errors.NewNotFoundError(ego, errors.LevelWarning, "Wrong number of columns")
	}

	updated, err := ego.InterpretRecord(rc)
	if err != nil {
		return err
	}
	if err := ego.validateRowTypes(updated); err != nil {
		return err
	}
	changedCols := make([]int, 0, len(updated))
	for col, val := range updated {
		if cmpFullmatchValues(val, record[col]) == 0 {
			updated[col] = record[col]
			continue
		}

		name := ego.param.FieldsNaming[col]
		// Modify lookup indexes
		if colidx, found := ego.indexes[name]; found {
			for _, idx := range colidx {
				if err = idx.Del(record[col], cid); err != nil {
					return err //FIXME: inconsitent state if any call of Del fails
				}
				if err = idx.Add(val, cid); err != nil {
					return err //FIXME: inconsitent state if any call of Del fails
				}
			}

		}
		changedCols = append(changedCols, col)
	}
	if len(changedCols) == 0 {
		return nil
	}
	ego.updateCompositeIndexes(record, updated, cid)
	ego.rows[cid] = updated

	if pending, found := ego.pendingActions[cid]; found && pending.Action == commitActionInsert {
		if err := ego.queuePendingAction(cid, commitActionInsert, ego.rows[cid]); err != nil {
			return err
		}
	} else {
		if err := ego.queuePendingUpdateAction(cid, ego.rows[cid], changedCols); err != nil {
			return err
		}
	}

	return nil
}

type CIdSet map[CId]bool

/*
Creates a CId set from the CId slice.

Parameters:
  - s - CId slice.

Returns:
  - New CId set.
*/
func CIdSetFromSlice(s []CId) CIdSet {
	ret := make(CIdSet, 0)

	for _, v := range s {
		ret[v] = true
	}

	return ret
}

/*
Creates a CId slice from the CId set.

Returns:
  - New CId slice.
*/
func (ego CIdSet) ToSlice() []CId {
	out := make([]CId, len(ego))
	i := 0
	for k := range ego {
		out[i] = k
		i++
	}

	return out
}

// func CIdSetToSlice(u CIdSet) []CId {
// 	keys := make([]CId, len(u))
// 	i := 0

// 	for k := range u {
// 		keys[i] = k
// 		i++
// 	}

// 	return keys
// }

/*
Merges two CId sets.

Parameters:
  - s - Set to be merged.
*/
func (ego CIdSet) Merge(s CIdSet) {
	for k, v := range s {
		ego[k] = v
	}
}

/*
Makes the intersection of two CId sets.

Parameters:
  - s - One of the CId sets.

Returns:
  - Newly created CId set by intersection.
*/
func (ego CIdSet) Intersect(s CIdSet) CIdSet {
	lesser := ego
	greater := s

	if len(greater) < len(lesser) {
		lesser = s
		greater = ego
	}

	out := make(CIdSet, len(lesser))

	for i := range lesser {

		if greater[i] {
			out[i] = true
		}
	}
	return out
}

/*
Returns the indexer that is bound to the given column in the query, if any.

Parameters:
  - q - Query.

Returns:
  - Indexer, if any, nil otherwise.
*/
func (ego *RamCollection) getIndex(q QueryAtomConf) ramCollectionIndexer {
	if idxcol, found := ego.indexes[q.Name]; found {
		// index for that name found
		// try cast to the required index
		for _, idx := range idxcol {
			if cmpIndexKind(q.MatchType, idx) {
				return idx
			}
		}
	}

	return nil
}

/*
Returns the index of the column with the name specified in parameter.
If such a column does not exist, returns -1.

Parameters:
  - name - Name of the searched column.

Returns:
  - Column index, if it doesn't exist, returns -1.
*/
func (ego *RamCollection) getFieldIndex(name string) int {

	for i, n := range ego.param.SchemaConf.FieldsNaming {
		if n == name {
			return i
		}
	}

	return -1
}

/*
Creates an array as long as the number of columns.
The array is filled with nil. The value being searched
for is at the index of the column being searched.

Parameters:
  - q - Query,
  - index - where the value will be stored.

Returns:
  - array filled with nil, except on index of the searched column.
*/
func (ego *RamCollection) primaryValue(q QueryAtomConf, index int) []any {
	anys := make([]any, len(ego.param.SchemaConf.FieldsNaming))
	anys[index] = q.Value
	return anys
}

/*
Creates a CId set and sets all existing row indexes to true.

Returns:
  - New CId set.
*/
func (ego *RamCollection) setAllRows() CIdSet {
	ids := make(CIdSet, len(ego.rows))

	for key := range ego.rows {
		ids[key] = true
	}

	return ids
}

/*
Returns:
  - Empty set of CIds
*/
func (ego *RamCollection) noRowsSet() CIdSet {
	return make(CIdSet, len(ego.rows))
}

/*
Depending on the query type, it sends the query
and RamCollection to the corresponding evaluation function.

Parameters:
  - q - Query.

Returns:
  - The set of CIds that match the given query,
  - error, if any.
*/
func (ego *RamCollection) filterQueryEval(q QueryConf) (CIdSet, error) {
	switch v := q.(type) {
	case QueryAndConf:
		return v.eval(ego)
	case QueryOrConf:
		return v.eval(ego)
	case QueryImplicationConf:
		return v.eval(ego)
	case QueryAtomConf:
		return v.eval(ego)
	case QueryConf:
		return ego.setAllRows(), nil
	default:
		return nil, errors.NewMisappError(ego, "Unknown collection filter query.")
	}
}

/*
Returns:
  - RamCollection's rows
*/
func (ego *RamCollection) Rows() map[CId][]any {
	return ego.rows
}

func (ego *RamCollection) Inspect() {
	fmt.Printf("\nTable Name: %s\n", ego.param.Name)

	print("ID, ")
	for _, r := range ego.param.SchemaConf.FieldsNaming {
		print(r, ", ")
	}

	print("\n")

	for i, r := range ego.rows {
		print(i)
		for _, c := range r {
			fmt.Printf(", %+v", c)
		}
		print("\n")
	}
	print("\n")
}

/*
Filters rows based on the type and content of the query
and writes them to the stream.

Parameters:
  - fa - Filter argument.

Returns:
  - Readable Output Streamer,
  - error, if any.
*/
func (ego *RamCollection) Filter(fa FilterArgument) (stream.Producer[RecordConf], error) {
	defer ego.mutex.RUnlock()
	ego.mutex.RLock()

	retFilter, err := ego.filterQueryEval(fa.QueryConf)
	if err != nil {
		return nil, err
	}

	ret, err := ego.makeItSorted(retFilter, fa)
	if err != nil {
		return nil, err
	}

	sbuf := stream.NewChanneledInput[RecordConf](0)

	fetchRows := func() {
		for _, i := range ret { // i == CId
			ego.mutex.RLock()
			rec, err := ego.DeinterpretRecord(ego.rows[i.Id])
			ego.mutex.RUnlock()
			rec.Id = i.Id

			if err != nil {
				// FIXME: sbuf.SetError() pass error! return nil, err
				panic(err)
			}

			if _, err := sbuf.Write(rec); err != nil {
				panic(err)
			}
		}
		sbuf.Close()
	}

	go fetchRows()
	return sbuf, nil
}

func (ego *RamCollection) MatchId(id CId) (RecordConf, error) {
	if !id.ValidP() {
		return RecordConf{}, errors.NewMisappError(ego, "Invalid Id field.")
	}

	ego.mutex.RLock()
	defer ego.mutex.RUnlock()

	row, found := ego.rows[id]
	if !found {
		return RecordConf{}, errors.NewNotFoundError(ego, errors.LevelWarning, fmt.Sprintf("Record with id %d not found.", id))
	}

	rec, err := ego.DeinterpretRecord(row)
	if err != nil {
		return RecordConf{}, err
	}
	rec.Id = id
	return rec, nil
}

/*
Sorts the results according to the specifications given in FilterArgument.
If it is not specified which column to sort by, the results are sorted by CId.
Unless otherwise stated, results will be listed in ascending order.

Parameters:
  - retFilter - Results to sort,
  - fa - filter arguments.

Returns:
  - Sorted results,
  - error, if any.
*/
func (ego *RamCollection) makeItSorted(retFilter CIdSet, fa FilterArgument) ([]RecordConf, error) {

	ret := []RecordConf{}

	if len(retFilter) == 0 {
		return ret, nil
	}

	for i := range retFilter {
		rec, err := ego.DeinterpretRecord(ego.rows[i])
		if err != nil {
			return ret, err
		}
		rec.Id = i
		ret = append(ret, rec)
	}

	if len(fa.Sort) == 0 {
		slices.SortStableFunc(ret, func(a, b RecordConf) int {
			if fa.SortOrder == DESC {
				return cmp.Compare(b.Id, a.Id)
			}
			return cmp.Compare(a.Id, b.Id)
		})
	} else {
		idx := ego.getFieldIndex(fa.Sort[0])
		slices.SortStableFunc(ret, func(a, b RecordConf) int {
			fieldA, _ := ego.InterpretField(a.Cols[idx])
			fieldB, _ := ego.InterpretField(b.Cols[idx])
			if fa.SortOrder == DESC {
				return cmpFullmatchValues(fieldB, fieldA)
			}
			return cmpFullmatchValues(fieldA, fieldB)
		})
	}

	start := fa.Skip
	end := len(ret)
	if (fa.Limit != -1) && (fa.Skip+fa.Limit) < len(ret) {
		end = fa.Skip + fa.Limit
	}

	return ret[start:end], nil
}

// Mapping columns names to a structure containing fielders and indexers.
type cols map[string]colTuple

type colTuple struct {
	fc       FielderConf
	indexers uint16 // The individual bits represent individual indexers.
}

const prefixIndexBit = 0    // 0th bit
const fullmatchIndexBit = 1 // 1st bit

/*
Checks if a column with this name exists.
If it does, it checks to see if we are about to
bind a duplicate indexer to FielderConf.
If not, it sets the nth (by indexer type) bit of Fielder.

Parameters:
  - name - name of the column,
  - nthBit - represent individual indexers.

Returns:
  - True, if the indexer is correctly bound, false otherwise.
*/
func (ego *cols) checkNum(name string, nthBit int) bool {
	if tuple, found := (*ego)[name]; found {
		if (tuple.indexers & (1 << nthBit)) != 0 {
			return false
		}
		tuple.indexers = (1 << nthBit) | tuple.indexers
		(*ego)[name] = tuple
		return true
	}
	return false
}

/*
Checks if a column named <name> exists in the RamCollection.

Parameters:
  - name - name to be chacked in RamCollection.

Returns:
  - True, if exists, false otherwise.
*/
func (ego *RamCollection) checkName(name string) bool {
	return slices.Contains(ego.param.FieldsNaming, name)
}

/*
Serializes RamCollection.

Returns:
  - configuration of the Gobject.
*/
func (ego *RamCollection) Serialize() any {
	return ego.param
}

/*
Returns:
  - error, if any.
*/
func (ego *RamCollection) Commit() error {
	ego.mutex.Lock()
	defer ego.mutex.Unlock()

	if len(ego.pendingActions) == 0 {
		return nil
	}

	path := ego.param.CommitFile
	if path == "" {
		path = fmt.Sprintf("%s.bin", ego.param.Name)
	}

	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}
	defer f.Close()
	w := bufio.NewWriter(f)

	ids := make([]CId, 0, len(ego.pendingActions))
	for id := range ego.pendingActions {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	for _, id := range ids {
		pending := ego.pendingActions[id]
		recordBytes, err := ego.encodePendingRecord(id, pending)
		if err != nil {
			return err
		}
		if _, err := w.Write(recordBytes); err != nil {
			return err
		}
	}
	if err := w.Flush(); err != nil {
		return err
	}

	ego.lastPersisted = 0
	ego.pendingActions = make(map[CId]pendingCommitRecord, 0)
	return nil
}

func (ego *RamCollection) Consolidate() error {
	ego.mutex.Lock()
	defer ego.mutex.Unlock()

	path := ego.param.CommitFile
	if path == "" {
		path = fmt.Sprintf("%s.bin", ego.param.Name)
	}
	backupPath := path + ".bak"

	hadOriginal := false
	if _, err := os.Stat(path); err == nil {
		hadOriginal = true
		if err := os.Remove(backupPath); err != nil && !os.IsNotExist(err) {
			return err
		}
		if err := os.Rename(path, backupPath); err != nil {
			return err
		}
	} else if !os.IsNotExist(err) {
		return err
	}

	success := false
	defer func() {
		if success || !hadOriginal {
			return
		}
		_ = os.Remove(path)
		_ = os.Rename(backupPath, path)
	}()

	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0644)
	if err != nil {
		return err
	}

	ids := make([]CId, 0, len(ego.rows))
	for id := range ego.rows {
		ids = append(ids, id)
	}
	slices.Sort(ids)

	for _, id := range ids {
		recordBytes, err := ego.encodePendingRecord(id, pendingCommitRecord{
			Action: commitActionInsert,
			Cols:   ego.rows[id],
		})
		if err != nil {
			return err
		}
		if _, err := f.Write(recordBytes); err != nil {
			_ = f.Close()
			return err
		}
	}

	if err := f.Sync(); err != nil {
		_ = f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}

	success = true
	if hadOriginal {
		if err := os.Remove(backupPath); err != nil {
			return err
		}
	}

	ego.lastPersisted = 0
	ego.pendingActions = make(map[CId]pendingCommitRecord, 0)
	return nil
}

func (ego *RamCollection) loadFromCommitFile() error {
	path := ego.param.CommitFile
	if path == "" {
		path = fmt.Sprintf("%s.bin", ego.param.Name)
	}

	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	defer f.Close()
	r := bufio.NewReader(f)

	maxID := ego.autoincrement
	for {
		record, err := ego.decodeCommitRecord(r)
		if err != nil {
			if err == io.EOF {
				break
			}
			return err
		}

		if record.Id > maxID {
			maxID = record.Id
		}

		switch record.Action {
		case commitActionInsert:
			if err := ego.applyInsertFromCommit(record.Id, record.Cols); err != nil {
				return err
			}
		case commitActionUpdate:
			if err := ego.applyUpdateFromCommit(record.Id, record.Cols); err != nil {
				return err
			}
		case commitActionDelete:
			if err := ego.applyDeleteFromCommit(record.Id); err != nil {
				return err
			}
		default:
			return errors.NewMisappError(ego, fmt.Sprintf("Unknown commit action code: %d", record.Action))
		}
	}

	ego.autoincrement = maxID
	ego.lastPersisted = 0
	ego.pendingActions = make(map[CId]pendingCommitRecord, 0)
	return nil
}

func (ego *RamCollection) applyInsertFromCommit(id CId, row []any) error {
	if !id.ValidP() {
		return errors.NewMisappError(ego, "Invalid id in commit record")
	}
	if len(row) != len(ego.param.FieldsNaming) {
		return errors.NewMisappError(ego, "Invalid row length in commit insert")
	}
	if _, found := ego.rows[id]; found {
		return errors.NewStateError(ego, errors.LevelFatal, fmt.Sprintf("Duplicate insert for id %d in commit log", id))
	}

	ego.rows[id] = cloneRow(row)
	for i, name := range ego.param.FieldsNaming {
		if colidx, found := ego.indexes[name]; found {
			for _, idx := range colidx {
				if err := addFreshIndexEntry(idx, row[i], id); err != nil {
					return err
				}
			}
		}
	}
	ego.updateCompositeIndexes(nil, row, id)
	return nil
}

func (ego *RamCollection) applyUpdateFromCommit(id CId, row []any) error {
	if len(row) != len(ego.param.FieldsNaming) {
		return errors.NewMisappError(ego, "Invalid row length in commit update")
	}

	oldRow, found := ego.rows[id]
	if !found {
		return errors.NewNotFoundError(ego, errors.LevelFatal, fmt.Sprintf("Update for missing id %d in commit log", id))
	}

	for i, name := range ego.param.FieldsNaming {
		if colidx, found := ego.indexes[name]; found {
			for _, idx := range colidx {
				if err := idx.Del(oldRow[i], id); err != nil {
					return err
				}
				if err := idx.Add(row[i], id); err != nil {
					return err
				}
			}
		}
	}

	ego.updateCompositeIndexes(oldRow, row, id)
	ego.rows[id] = cloneRow(row)
	return nil
}

func (ego *RamCollection) applyDeleteFromCommit(id CId) error {
	oldRow, found := ego.rows[id]
	if !found {
		return errors.NewNotFoundError(ego, errors.LevelFatal, fmt.Sprintf("Delete for missing id %d in commit log", id))
	}

	for i, name := range ego.param.FieldsNaming {
		if colidx, found := ego.indexes[name]; found {
			for _, idx := range colidx {
				if err := idx.Del(oldRow[i], id); err != nil {
					return err
				}
			}
		}
	}

	ego.updateCompositeIndexes(oldRow, nil, id)
	delete(ego.rows, id)
	return nil
}

func (ego *RamCollection) queuePendingAction(id CId, action commitAction, cols []any) error {
	if action == commitActionUpdate {
		changedCols := make([]int, len(cols))
		for i := range cols {
			changedCols[i] = i
		}
		return ego.queuePendingUpdateAction(id, cols, changedCols)
	}
	if err := ego.validatePendingValues(action, cols, nil); err != nil {
		return err
	}
	ego.pendingActions[id] = pendingCommitRecord{
		Action: action,
		Cols:   cloneRow(cols),
	}
	return nil
}

func (ego *RamCollection) queuePendingUpdateAction(id CId, cols []any, changedCols []int) error {
	if err := ego.validatePendingValues(commitActionUpdate, cols, changedCols); err != nil {
		return err
	}
	ego.pendingActions[id] = pendingCommitRecord{
		Action:      commitActionUpdate,
		Cols:        cloneRow(cols),
		ChangedCols: slices.Clone(changedCols),
	}
	return nil
}

type decodedCommitRecord struct {
	Action commitAction
	Id     CId
	Cols   []any
}

const (
	commitFlagMaskPresent byte = 1 << 2
	commitActionMask      byte = 0x03
)

func (ego *RamCollection) encodePendingRecord(id CId, pending pendingCommitRecord) ([]byte, error) {
	if err := ego.validatePendingValues(pending.Action, pending.Cols, pending.ChangedCols); err != nil {
		return nil, err
	}

	var payload bytes.Buffer
	op := byte(pending.Action) & commitActionMask
	maskBytes := buildChangedMask(len(ego.param.SchemaConf.Fields), pending.ChangedCols)
	if pending.Action == commitActionUpdate && len(maskBytes) > 0 && len(pending.ChangedCols) < len(ego.param.SchemaConf.Fields) {
		op |= commitFlagMaskPresent
	}
	if err := payload.WriteByte(op); err != nil {
		return nil, err
	}

	if err := writeUvarint(&payload, uint64(id)); err != nil {
		return nil, err
	}

	switch pending.Action {
	case commitActionInsert:
		for i, fc := range ego.param.SchemaConf.Fields {
			if err := encodeFieldValue(&payload, fc, pending.Cols[i]); err != nil {
				return nil, err
			}
		}
	case commitActionUpdate:
		if op&commitFlagMaskPresent != 0 {
			if err := writeUvarint(&payload, uint64(len(maskBytes))); err != nil {
				return nil, err
			}
			if _, err := payload.Write(maskBytes); err != nil {
				return nil, err
			}
			for _, idx := range pending.ChangedCols {
				if err := encodeFieldValue(&payload, ego.param.SchemaConf.Fields[idx], pending.Cols[idx]); err != nil {
					return nil, err
				}
			}
		} else {
			for i, fc := range ego.param.SchemaConf.Fields {
				if err := encodeFieldValue(&payload, fc, pending.Cols[i]); err != nil {
					return nil, err
				}
			}
		}
	case commitActionDelete:
	default:
		// forward compatibility for action-code test path
	}

	payloadBytes := payload.Bytes()
	out := make([]byte, 4+len(payloadBytes))
	binary.LittleEndian.PutUint32(out[:4], uint32(len(payloadBytes)))
	copy(out[4:], payloadBytes)
	return out, nil
}

func (ego *RamCollection) decodeCommitRecord(r *bufio.Reader) (decodedCommitRecord, error) {
	out := decodedCommitRecord{}

	var payloadLen uint32
	if err := binary.Read(r, binary.LittleEndian, &payloadLen); err != nil {
		return out, err
	}
	if payloadLen == 0 {
		return out, errors.NewMisappError(ego, "Corrupted commit log: zero-sized record")
	}

	payload := make([]byte, payloadLen)
	if _, err := io.ReadFull(r, payload); err != nil {
		return out, err
	}

	pr := bufio.NewReader(bytes.NewReader(payload))
	op, err := pr.ReadByte()
	if err != nil {
		return out, err
	}
	action := commitAction(op & commitActionMask)
	maskPresent := (op & commitFlagMaskPresent) != 0

	rawID, err := binary.ReadUvarint(pr)
	if err != nil {
		if err == io.EOF {
			return out, io.ErrUnexpectedEOF
		}
		return out, err
	}
	if rawID == 0 {
		return out, errors.NewMisappError(ego, "Invalid id in commit record")
	}
	id := CId(rawID)
	out.Action = action
	out.Id = id

	switch action {
	case commitActionInsert:
		cols, err := ego.decodeAllFields(pr)
		if err != nil {
			return out, err
		}
		out.Cols = cols
	case commitActionUpdate:
		if !maskPresent {
			cols, err := ego.decodeAllFields(pr)
			if err != nil {
				return out, err
			}
			out.Cols = cols
			return out, nil
		}

		row, found := ego.rows[id]
		if !found {
			return out, errors.NewNotFoundError(ego, errors.LevelFatal, fmt.Sprintf("Update for missing id %d in commit log", id))
		}
		cols := cloneRow(row)

		maskLen, err := binary.ReadUvarint(pr)
		if err != nil {
			return out, err
		}
		maskBytes := make([]byte, maskLen)
		if _, err := io.ReadFull(pr, maskBytes); err != nil {
			return out, err
		}
		for _, idx := range changedColumnsFromMask(maskBytes, len(ego.param.SchemaConf.Fields)) {
			v, err := decodeFieldValue(pr, ego.param.SchemaConf.Fields[idx])
			if err != nil {
				return out, err
			}
			cols[idx] = v
		}
		out.Cols = cols
	case commitActionDelete:
	default:
		return out, errors.NewMisappError(ego, fmt.Sprintf("Unknown commit action code: %d", action))
	}

	return out, nil
}

func (ego *RamCollection) decodeAllFields(r io.Reader) ([]any, error) {
	cols := make([]any, len(ego.param.SchemaConf.Fields))
	for i, fc := range ego.param.SchemaConf.Fields {
		v, err := decodeFieldValue(r, fc)
		if err != nil {
			return nil, err
		}
		cols[i] = v
	}
	return cols, nil
}

func (ego *RamCollection) validatePendingValues(action commitAction, cols []any, changedCols []int) error {
	if action == commitActionDelete {
		return nil
	}
	if len(cols) != len(ego.param.SchemaConf.Fields) {
		return errors.NewMisappError(ego, "Invalid row length for commit record")
	}
	indices := changedCols
	if action == commitActionInsert || len(indices) == 0 {
		indices = make([]int, len(cols))
		for i := range cols {
			indices[i] = i
		}
	}
	var scratch bytes.Buffer
	for _, idx := range indices {
		if idx < 0 || idx >= len(cols) {
			return errors.NewMisappError(ego, "Invalid changed column index")
		}
		if err := encodeFieldValue(&scratch, ego.param.SchemaConf.Fields[idx], cols[idx]); err != nil {
			return err
		}
		scratch.Reset()
	}
	return nil
}

func cloneRow(row []any) []any {
	out := make([]any, len(row))
	copy(out, row)
	return out
}

func buildChangedMask(fieldCount int, changedCols []int) []byte {
	if len(changedCols) == 0 || fieldCount == 0 {
		return nil
	}
	maxCol := -1
	for _, idx := range changedCols {
		if idx > maxCol {
			maxCol = idx
		}
	}
	if maxCol < 0 {
		return nil
	}
	mask := make([]byte, (maxCol/8)+1)
	for _, idx := range changedCols {
		if idx < 0 || idx >= fieldCount {
			continue
		}
		mask[idx/8] |= 1 << uint(idx%8)
	}
	return mask
}

func changedColumnsFromMask(mask []byte, fieldCount int) []int {
	out := make([]int, 0)
	for i := 0; i < fieldCount; i++ {
		if i/8 >= len(mask) {
			break
		}
		if (mask[i/8] & (1 << uint(i%8))) != 0 {
			out = append(out, i)
		}
	}
	return out
}

func writeUvarint(w io.Writer, v uint64) error {
	var b [binary.MaxVarintLen64]byte
	n := binary.PutUvarint(b[:], v)
	_, err := w.Write(b[:n])
	return err
}

func encodeFieldValue(buf *bytes.Buffer, field FielderConf, value any) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("invalid value type: %v", r)
		}
	}()

	switch field.(type) {
	case FieldConf[string]:
		return writeString(buf, value.(string))
	case FieldConf[int]:
		return binary.Write(buf, binary.LittleEndian, int64(value.(int)))
	case FieldConf[int8]:
		return binary.Write(buf, binary.LittleEndian, value.(int8))
	case FieldConf[int16]:
		return binary.Write(buf, binary.LittleEndian, value.(int16))
	case FieldConf[int32]:
		return binary.Write(buf, binary.LittleEndian, value.(int32))
	case FieldConf[int64]:
		return binary.Write(buf, binary.LittleEndian, value.(int64))
	case FieldConf[uint]:
		return binary.Write(buf, binary.LittleEndian, uint64(value.(uint)))
	case FieldConf[uint8]:
		return binary.Write(buf, binary.LittleEndian, value.(uint8))
	case FieldConf[uint16]:
		return binary.Write(buf, binary.LittleEndian, value.(uint16))
	case FieldConf[uint32]:
		return binary.Write(buf, binary.LittleEndian, value.(uint32))
	case FieldConf[uint64]:
		return binary.Write(buf, binary.LittleEndian, value.(uint64))
	case FieldConf[float32]:
		return binary.Write(buf, binary.LittleEndian, value.(float32))
	case FieldConf[float64]:
		return binary.Write(buf, binary.LittleEndian, value.(float64))
	case FieldConf[bool]:
		return binary.Write(buf, binary.LittleEndian, value.(bool))
	case FieldConf[time.Time]:
		tb, err := value.(time.Time).MarshalBinary()
		if err != nil {
			return err
		}
		return writeBytes(buf, tb)
	case FieldConf[[]string]:
		return writeStringSlice(buf, value.([]string))
	case FieldConf[[]int]:
		return writeIntSlice(buf, value.([]int))
	case FieldConf[[]int8]:
		return writeNumericSlice(buf, value.([]int8))
	case FieldConf[[]int16]:
		return writeNumericSlice(buf, value.([]int16))
	case FieldConf[[]int32]:
		return writeNumericSlice(buf, value.([]int32))
	case FieldConf[[]int64]:
		return writeNumericSlice(buf, value.([]int64))
	case FieldConf[[]uint]:
		return writeUintSlice(buf, value.([]uint))
	case FieldConf[[]uint8]:
		return writeBytes(buf, value.([]uint8))
	case FieldConf[[]uint16]:
		return writeNumericSlice(buf, value.([]uint16))
	case FieldConf[[]uint32]:
		return writeNumericSlice(buf, value.([]uint32))
	case FieldConf[[]uint64]:
		return writeNumericSlice(buf, value.([]uint64))
	case FieldConf[[]float32]:
		return writeNumericSlice(buf, value.([]float32))
	case FieldConf[[]float64]:
		return writeNumericSlice(buf, value.([]float64))
	default:
		return fmt.Errorf("unsupported field type: %T", field)
	}
}

func decodeFieldValue(r io.Reader, field FielderConf) (any, error) {
	switch field.(type) {
	case FieldConf[string]:
		return readString(r)
	case FieldConf[int]:
		var v int64
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return int(v), nil
	case FieldConf[int8]:
		var v int8
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return v, nil
	case FieldConf[int16]:
		var v int16
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return v, nil
	case FieldConf[int32]:
		var v int32
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return v, nil
	case FieldConf[int64]:
		var v int64
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return v, nil
	case FieldConf[uint]:
		var v uint64
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return uint(v), nil
	case FieldConf[uint8]:
		var v uint8
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return v, nil
	case FieldConf[uint16]:
		var v uint16
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return v, nil
	case FieldConf[uint32]:
		var v uint32
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return v, nil
	case FieldConf[uint64]:
		var v uint64
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return v, nil
	case FieldConf[float32]:
		var v float32
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return v, nil
	case FieldConf[float64]:
		var v float64
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		return v, nil
	case FieldConf[time.Time]:
		b, err := readBytes(r)
		if err != nil {
			return nil, err
		}
		var t time.Time
		if err := t.UnmarshalBinary(b); err != nil {
			return nil, err
		}
		return t, nil
	case FieldConf[bool]:
		var b bool
		if err := binary.Read(r, binary.LittleEndian, &b); err != nil {
			return nil, err
		}
		return b, nil
	case FieldConf[[]string]:
		return readStringSlice(r)
	case FieldConf[[]int]:
		return readIntSlice(r)
	case FieldConf[[]int8]:
		return readNumericSlice[int8](r)
	case FieldConf[[]int16]:
		return readNumericSlice[int16](r)
	case FieldConf[[]int32]:
		return readNumericSlice[int32](r)
	case FieldConf[[]int64]:
		return readNumericSlice[int64](r)
	case FieldConf[[]uint]:
		return readUintSlice(r)
	case FieldConf[[]uint8]:
		return readBytes(r)
	case FieldConf[[]uint16]:
		return readNumericSlice[uint16](r)
	case FieldConf[[]uint32]:
		return readNumericSlice[uint32](r)
	case FieldConf[[]uint64]:
		return readNumericSlice[uint64](r)
	case FieldConf[[]float32]:
		return readNumericSlice[float32](r)
	case FieldConf[[]float64]:
		return readNumericSlice[float64](r)
	default:
		return nil, fmt.Errorf("unsupported field type: %T", field)
	}
}

func writeBytes(buf *bytes.Buffer, b []byte) error {
	if err := binary.Write(buf, binary.LittleEndian, uint32(len(b))); err != nil {
		return err
	}
	_, err := buf.Write(b)
	return err
}

func readBytes(r io.Reader) ([]byte, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(r, b); err != nil {
		return nil, err
	}
	return b, nil
}

func writeString(buf *bytes.Buffer, s string) error {
	return writeBytes(buf, []byte(s))
}

func readString(r io.Reader) (string, error) {
	b, err := readBytes(r)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func writeStringSlice(buf *bytes.Buffer, s []string) error {
	if err := binary.Write(buf, binary.LittleEndian, uint32(len(s))); err != nil {
		return err
	}
	for _, v := range s {
		if err := writeString(buf, v); err != nil {
			return err
		}
	}
	return nil
}

func readStringSlice(r io.Reader) ([]string, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	out := make([]string, n)
	for i := uint32(0); i < n; i++ {
		v, err := readString(r)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func writeIntSlice(buf *bytes.Buffer, s []int) error {
	if err := binary.Write(buf, binary.LittleEndian, uint32(len(s))); err != nil {
		return err
	}
	for _, v := range s {
		if err := binary.Write(buf, binary.LittleEndian, int64(v)); err != nil {
			return err
		}
	}
	return nil
}

func readIntSlice(r io.Reader) ([]int, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	out := make([]int, n)
	for i := uint32(0); i < n; i++ {
		var v int64
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		out[i] = int(v)
	}
	return out, nil
}

func writeUintSlice(buf *bytes.Buffer, s []uint) error {
	if err := binary.Write(buf, binary.LittleEndian, uint32(len(s))); err != nil {
		return err
	}
	for _, v := range s {
		if err := binary.Write(buf, binary.LittleEndian, uint64(v)); err != nil {
			return err
		}
	}
	return nil
}

func readUintSlice(r io.Reader) ([]uint, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	out := make([]uint, n)
	for i := uint32(0); i < n; i++ {
		var v uint64
		if err := binary.Read(r, binary.LittleEndian, &v); err != nil {
			return nil, err
		}
		out[i] = uint(v)
	}
	return out, nil
}

func writeNumericSlice[T ~int8 | ~int16 | ~int32 | ~int64 | ~uint16 | ~uint32 | ~uint64 | ~float32 | ~float64](buf *bytes.Buffer, s []T) error {
	if err := binary.Write(buf, binary.LittleEndian, uint32(len(s))); err != nil {
		return err
	}
	for _, v := range s {
		if err := binary.Write(buf, binary.LittleEndian, v); err != nil {
			return err
		}
	}
	return nil
}

func readNumericSlice[T ~int8 | ~int16 | ~int32 | ~int64 | ~uint16 | ~uint32 | ~uint64 | ~float32 | ~float64](r io.Reader) ([]T, error) {
	var n uint32
	if err := binary.Read(r, binary.LittleEndian, &n); err != nil {
		return nil, err
	}
	out := make([]T, n)
	for i := uint32(0); i < n; i++ {
		if err := binary.Read(r, binary.LittleEndian, &out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}
