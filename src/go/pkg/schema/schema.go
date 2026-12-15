package schema

import (
	"errors"
	"fmt"
	"maps"
	"reflect"
	"slices"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/iceberg-go"
	"github.com/apache/iceberg-go/table"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
)

// A TableDef declares one Iceberg table: its schema, value checks,
// partitioning, sort order and properties, and how rows are validated
// against it. The SFG tables are declared with it in tables.go.

// StreamEDID names the stream_edid column every table declares first:
// the rows' stream EDID, which parsers fill. It is the only identity
// column: network, station, campaign, file type and log source are its
// fields, not columns of their own.
const StreamEDID = "stream_edid"

// partitionFieldIDStart is the first partition field ID, by Iceberg convention.
const partitionFieldIDStart = 1000

// streamPartitions is the default partitioning: one partition per stream.
// A stream EDID starts network.station., so its partitions nest within
// each network and station.
var streamPartitions = []PartitionKey{
	{Source: StreamEDID, Transform: iceberg.IdentityTransform{}},
}

// Check is the value constraint of one column, enforced at ingest by
// Validate.
type Check struct {
	// Inclusive (Ge, Le) and exclusive (Gt, Lt) bounds; nil means unbounded.
	Ge, Le, Gt, Lt *float64
	// IsIn lists the allowed values of a string column; nil allows any.
	IsIn []string
}

// PartitionKey is one partition field: a transform applied to a source column.
type PartitionKey struct {
	Source    string
	Transform iceberg.Transform
	Name      string // defaults to Source
}

// External is a complete table definition owned by another library: the
// schema, partition spec, sort order and properties it creates the table
// with, used as they are.
type External struct {
	Schema     *iceberg.Schema
	Spec       iceberg.PartitionSpec
	SortOrder  table.SortOrder
	Properties iceberg.Properties
}

// TableDef is an Iceberg table definition: name, schema and layout. It says
// nothing of where the table lives: a DatabaseDef lists it, and the same
// definition can be in several databases (levels).
type TableDef struct {
	Name string
	Doc  string
	// Schema is the table's Iceberg schema; nil when External is set (use
	// IcebergSchema). Iceberg tracks columns by field ID, so a new column
	// must only be appended, taking the next ID.
	Schema *iceberg.Schema
	// Checks are value constraints by column name, enforced by Validate.
	Checks map[string]Check
	// PartitionBy defaults to identity on stream_edid, or to
	// External's spec. Set on an External table, it overrides that spec;
	// keys name columns of External's schema.
	PartitionBy []PartitionKey
	// SortBy names the columns of the table's ascending sort order.
	SortBy []string
	// External, when set, supplies the whole table definition from the
	// library that owns it (see schema.GNSSObs); Schema, Checks and
	// SortBy are then unused, and PartitionBy, if set, overrides its
	// partition spec. An External table is never evolved: its schema is
	// the other library's to change.
	External *External
	// TimeColumn is the timestamp column that orders a stream's rows.
	// The Iceberg Writer replaces existing rows by (stream_edid,
	// TimeColumn window), so re-ingesting a file does not duplicate its
	// rows.
	TimeColumn string
	// Sources are the log sources whose rows the parsers write into this
	// definition's Level 0 placement (declared by earthscope; fileparse's
	// parsers stamp them). Empty for definitions no parser fills. A
	// definition shared with product databases (CommunityStandard in
	// gnssa_l2) carries the same list, which does not apply there.
	Sources []fileid.LogSource

	// RowType is the Go row struct of the table, the R of Define[R] or
	// DefineExternal[R]; nil for a TableDef built by hand. With BuildAny it
	// lets a caller holding rows of unknown static type (e.g. a
	// fileparse.ParseResults) find the table's rows by type and build it
	// (registry.Build).
	RowType reflect.Type

	// build is Table[R].Build with its rows type-erased; set by Define and
	// DefineExternal. See BuildAny.
	build func(rows []any, scope fileid.Scope) (arrow.Table, error)
}

// BuildAny is Table[R].Build for rows held as any, each of which must be
// d.RowType: the rows of a table found by its RowType. It is an error for a
// TableDef not made by Define or DefineExternal, or for a row of another
// type.
func (d TableDef) BuildAny(rows []any, scope fileid.Scope) (arrow.Table, error) {
	if d.build == nil {
		return nil, fmt.Errorf("%s: no row type; define it with schema.Define", d.Name)
	}
	return d.build(rows, scope)
}

// IcebergSchema is the table's Iceberg schema: Schema, or External's.
func (t TableDef) IcebergSchema() (*iceberg.Schema, error) {
	if t.External != nil {
		return t.External.Schema, nil
	}
	if t.Schema == nil {
		return nil, fmt.Errorf("%s: no schema", t.Name)
	}
	return t.Schema, nil
}

// PartitionSpec is built from PartitionBy when set, against External's
// schema for an External table; otherwise it is External's spec, or
// stream_edid identity.
func (t TableDef) PartitionSpec() (iceberg.PartitionSpec, error) {
	if t.External != nil {
		if t.PartitionBy == nil {
			return t.External.Spec, nil
		}
		return t.buildSpec(t.External.Schema, t.PartitionBy)
	}
	keys := t.PartitionBy
	if keys == nil {
		keys = streamPartitions
	}
	schema, err := t.IcebergSchema()
	if err != nil {
		return iceberg.PartitionSpec{}, err
	}
	return t.buildSpec(schema, keys)
}

// buildSpec is the partition spec of keys over schema's columns.
func (t TableDef) buildSpec(schema *iceberg.Schema, keys []PartitionKey) (iceberg.PartitionSpec, error) {
	opts := make([]iceberg.PartitionOption, len(keys))
	for i, k := range keys {
		name := k.Name
		if name == "" {
			name = k.Source
		}
		// Iceberg reserves IDs >= 1000 for partition fields (as in the Python TableDef).
		id := partitionFieldIDStart + i
		opts[i] = iceberg.AddPartitionFieldByName(k.Source, name, k.Transform, schema, &id)
	}
	spec, err := iceberg.NewPartitionSpecOpts(opts...)
	if err != nil {
		return iceberg.PartitionSpec{}, fmt.Errorf("%s: partition spec: %w", t.Name, err)
	}
	return spec, nil
}

// SortOrder is External's sort order, or an ascending, nulls-first sort on
// SortBy; unsorted when empty.
func (t TableDef) SortOrder() (table.SortOrder, error) {
	if t.External != nil {
		return t.External.SortOrder, nil
	}
	if len(t.SortBy) == 0 {
		return table.UnsortedSortOrder, nil
	}
	schema, err := t.IcebergSchema()
	if err != nil {
		return table.SortOrder{}, err
	}
	fields := make([]table.SortField, len(t.SortBy))
	for i, name := range t.SortBy {
		f, ok := schema.FindFieldByName(name)
		if !ok {
			return table.SortOrder{}, fmt.Errorf("%s: unknown sort column %q", t.Name, name)
		}
		fields[i] = table.SortField{
			SourceIDs: []int{f.ID}, Transform: iceberg.IdentityTransform{},
			Direction: table.SortASC, NullOrder: table.NullsFirst,
		}
	}
	return table.NewSortOrder(table.InitialSortOrderID, fields)
}

// Properties are the table properties to create the table with: External's
// plus the table doc as "comment".
func (t TableDef) Properties() (iceberg.Properties, error) {
	props := iceberg.Properties{}
	if t.External != nil {
		maps.Copy(props, t.External.Properties)
	}
	props["comment"] = t.Doc
	return props, nil
}

// ArrowSchema is the Arrow schema of a full row, for building write batches.
func (t TableDef) ArrowSchema() (*arrow.Schema, error) {
	sc, err := t.IcebergSchema()
	if err != nil {
		return nil, err
	}
	return table.SchemaToArrowSchema(sc, nil, true, false)
}

// Validate checks rows against t: every schema column present, no nulls in
// required columns, and every value inside its column's Check bounds and
// IsIn set (tables defined by External carry no checks). It reports one
// error per offending column.
func (t TableDef) Validate(rows arrow.Table) error {
	schema, err := t.IcebergSchema()
	if err != nil {
		return err
	}
	sc := rows.Schema()
	column := func(name string) *arrow.Column {
		if idx := sc.FieldIndices(name); len(idx) > 0 {
			return rows.Column(idx[0])
		}
		return nil
	}
	var errs []error
	for _, f := range schema.Fields() {
		col := column(f.Name)
		switch {
		case col == nil:
			errs = append(errs, fmt.Errorf("%s.%s: missing column", t.Name, f.Name))
		case f.Required && col.NullN() > 0:
			errs = append(errs, fmt.Errorf("%s.%s: %d nulls in a required column", t.Name, f.Name, col.NullN()))
		}
	}
	for _, name := range slices.Sorted(maps.Keys(t.Checks)) {
		c := t.Checks[name]
		col := column(name)
		if col == nil || (c.Ge == nil && c.Le == nil && c.Gt == nil && c.Lt == nil && c.IsIn == nil) {
			continue
		}
		bad, first, err := countViolations(c, col.Data().Chunks())
		if err != nil {
			errs = append(errs, fmt.Errorf("%s.%s: %w", t.Name, name, err))
		} else if bad > 0 {
			errs = append(errs, fmt.Errorf("%s.%s: %d values out of range, first %v", t.Name, name, bad, first))
		}
	}
	return errors.Join(errs...)
}

func (c Check) inBounds(v float64) bool {
	return (c.Ge == nil || v >= *c.Ge) && (c.Le == nil || v <= *c.Le) &&
		(c.Gt == nil || v > *c.Gt) && (c.Lt == nil || v < *c.Lt)
}

func countViolations(c Check, chunks []arrow.Array) (bad int, first any, err error) {
	check := func(ok bool, v any) {
		if !ok {
			if bad == 0 {
				first = v
			}
			bad++
		}
	}
	for _, chunk := range chunks {
		for i := 0; i < chunk.Len(); i++ {
			if chunk.IsNull(i) {
				continue
			}
			switch a := chunk.(type) {
			case *array.Float64:
				check(c.inBounds(a.Value(i)), a.Value(i))
			case *array.Float32:
				check(c.inBounds(float64(a.Value(i))), a.Value(i))
			case *array.Int32:
				check(c.inBounds(float64(a.Value(i))), a.Value(i))
			case *array.Int64:
				check(c.inBounds(float64(a.Value(i))), a.Value(i))
			case *array.String:
				check(c.IsIn == nil || slices.Contains(c.IsIn, a.Value(i)), a.Value(i))
			default:
				return 0, nil, fmt.Errorf("no constraint check for type %s", chunk.DataType())
			}
		}
	}
	return bad, first, nil
}
