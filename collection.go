package collection

import (
	"github.com/relspeek-com/granitedb-indexes/meta"

	"github.com/DanielSvub/stream"
)

/* Collection ID */
type CId uint64
type FieldType uint64

type FielderConf interface {
}

type FieldConf[T any] struct {
	FielderConf
	Value T
}

// Just registers Indexer
type IndexerConf interface {
}

type SpatialIndexerConf interface {
}

type PrefixIndexConf[T any] struct {
	IndexerConf
	Name      string
	MinPrefix uint
}

type FullmatchIndexConf[T any] struct {
	IndexerConf
	Name string
}

// CompositeIndexConf configures a RAM fullmatch index over a tuple of fields.
// AND queries containing a fullmatch atom for every field use it automatically.
// Duplicate tuples are allowed; the index does not enforce uniqueness.
type CompositeIndexConf struct {
	Fields []string
}

type SchemaConf struct {
	Name         string
	FieldsNaming []string
	Fields       []FielderConf
	Indexes      [][]IndexerConf
}

type RecordConf struct {
	Id   CId
	Cols []FielderConf
}

type QueryConf interface {
}

const (
	ASC = iota
	DESC
)

const NO_LIMIT = -1

type FilterArgument struct {
	QueryConf
	Sort      []string
	SortOrder int
	Skip      int
	Limit     int
}

type QueryAtomConf struct {
	QueryConf
	MatchType IndexerConf
	Name      string
	Value     any // TODO: Use generic here?
}

type QueryContextConf struct {
	QueryConf
	Context []QueryConf
}

type QueryAndConf struct {
	QueryContextConf
}

type QueryOrConf struct {
	QueryContextConf
}

type QueryNegConf struct {
	QueryAtomConf
}

type QueryImplicationConf struct {
	QueryConf
	Left  QueryAtomConf
	Right QueryAtomConf
}

type QuerySpatialConf interface {
	QueryConf
}

type QueryRange[T any] struct {
	QuerySpatialConf
	Name   string
	Lower  T
	Higher T
}

type Collection interface {
	meta.Serializer
	Filter(FilterArgument) (stream.Producer[RecordConf], error)
	MatchId(CId) (RecordConf, error)
	// Group(QueryConf, GroupQueryConf) (streams.ReadableOutputStreamer[GroupRecordConf], error) // TODO: define grouping
	AddRecord(RecordConf) (CId, error)
	DeleteRecord(RecordConf) error
	DeleteByFilter(FilterArgument) error
	EditRecord(RecordConf) error
	Commit() error
	Consolidate() error
}
