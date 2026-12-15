package schema

import (
	"fmt"
	"math"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/iceberg-go"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
)

// DefaultStreamDoc is the doc of the stream_edid column unless StreamDoc
// overrides it.
const DefaultStreamDoc = "Stream EDID, network.station.campaign.file_type.log_source"

// Row is embedded in every table struct. Parsers set LogSource, and the
// builder stamps the stream_edid column as fileid.NewStream(scope, LogSource).
type Row struct{ LogSource fileid.LogSource }

// Source is the row's log source.
func (r Row) Source() fileid.LogSource { return r.LogSource }

// Table is a table definition together with its row type R, from Define or
// DefineExternal. Build turns rows of R into Arrow tables of the definition.
type Table[R any] struct {
	def   TableDef
	plan  *plan                                                   // nil for DefineExternal
	build func(rows []R, scope fileid.Scope) (arrow.Table, error) // DefineExternal's builder
}

// Def is the table's definition.
func (t Table[R]) Def() TableDef { return t.def }

// Option sets a TableDef field that the row struct does not declare.
type Option func(*TableDef)

// Time sets TableDef.TimeColumn.
func Time(column string) Option { return func(d *TableDef) { d.TimeColumn = column } }

// Sources sets TableDef.Sources.
func Sources(srcs ...fileid.LogSource) Option { return func(d *TableDef) { d.Sources = srcs } }

// PartitionBy sets TableDef.PartitionBy.
func PartitionBy(keys ...PartitionKey) Option { return func(d *TableDef) { d.PartitionBy = keys } }

// SortBy sets TableDef.SortBy.
func SortBy(columns ...string) Option { return func(d *TableDef) { d.SortBy = columns } }

// StreamDoc sets the doc of the stream_edid column (DefaultStreamDoc
// otherwise). It applies to Define only: an External table's schema is
// the other library's.
func StreamDoc(doc string) Option {
	return func(d *TableDef) {
		if d.Schema == nil {
			panic(fmt.Sprintf("schema: %s: StreamDoc on a table with no schema", d.Name))
		}
		fields := d.Schema.Fields()
		fields[0].Doc = doc
		d.Schema = iceberg.NewSchema(d.Schema.ID, fields...)
	}
}

// Define declares the table name with row type R, a Go struct: "the struct
// is the table". Its schema and checks come from R's fields, the rest from
// opts. It panics, naming the table and the field, when R is not a valid
// table struct, so a bad declaration fails at package init.
//
//	type INSPVA struct {
//		schema.Row
//		Time time.Time `col:"time" doc:"Epoch, UTC"`
//		Lat  float64   `col:"lat" doc:"Geodetic latitude [deg]" check:"-90..90"`
//		...
//	}
//	var INSPVATable = schema.Define[INSPVA]("inspva", "...", schema.Time("time"))
//
// The columns are stream_edid (field ID 1), stamped from the embedded Row's
// LogSource, then the struct's fields in declaration order (IDs 2, 3, ...).
// Field types map to Iceberg types as string→string, bool→boolean,
// int32→int, float32→float, float64→double and time.Time→timestamptz
// (microseconds). A pointer to one of these is a nullable column (nil is
// null); a plain value is required.
//
// Tags: col (the column name) is required on every field but the embedded
// Row; doc is the column doc; check is the column's value check, either
// in=A|B|C (an allowed set, for a string column) or a comma-separated list
// of bounds, each one of lo..hi (>= lo and <= hi), >=v, <=v, >v or <v, e.g.
// check:"0..100" or check:">=0,<360".
//
// Bounds apply to int32, float32 and float64 fields, in= to string fields;
// a check on any other field is a declaration error. The time column
// (Time) must be a required (non-pointer) time.Time field.
func Define[R any](name, doc string, opts ...Option) Table[R] {
	p, err := newPlan(reflect.TypeFor[R]())
	if err != nil {
		panic(fmt.Sprintf("schema.Define(%s): %v", name, err))
	}
	fields := []iceberg.NestedField{{
		ID: 1, Name: StreamEDID, Type: iceberg.PrimitiveTypes.String, Required: true, Doc: DefaultStreamDoc,
	}}
	var checks map[string]Check
	for i, f := range p.fields {
		fields = append(fields, iceberg.NestedField{
			ID: i + 2, Name: f.col, Type: f.kind.typ, Required: !f.nullable, Doc: f.doc,
		})
		if f.check != nil {
			if checks == nil {
				checks = map[string]Check{}
			}
			checks[f.col] = *f.check
		}
	}
	def := TableDef{Name: name, Doc: doc, Schema: iceberg.NewSchema(0, fields...), Checks: checks}
	for _, o := range opts {
		o(&def)
	}
	if def.TimeColumn != "" {
		f, ok := p.field(def.TimeColumn)
		if !ok {
			panic(fmt.Sprintf("schema.Define(%s): time column %q: no such field", name, def.TimeColumn))
		}
		if f.kind != &timeKind || f.nullable {
			panic(fmt.Sprintf("schema.Define(%s): field %s: time column %q is not a required time.Time field", name, f.name, def.TimeColumn))
		}
	}
	return withRowType(Table[R]{def: def, plan: p})
}

// DefineExternal declares the table name whose definition ext supplies
// (TableDef.External) and whose rows build turns into Arrow tables. R must
// embed Row; its other fields are not read.
func DefineExternal[R any](name, doc string, ext *External,
	build func(rows []R, scope fileid.Scope) (arrow.Table, error), opts ...Option) Table[R] {
	if _, err := rowIndex(reflect.TypeFor[R]()); err != nil {
		panic(fmt.Sprintf("schema.DefineExternal(%s): %v", name, err))
	}
	def := TableDef{Name: name, Doc: doc, External: ext}
	for _, o := range opts {
		o(&def)
	}
	return withRowType(Table[R]{def: def, build: build})
}

// withRowType is t with its definition's RowType and type-erased builder
// (see TableDef.BuildAny) set.
func withRowType[R any](t Table[R]) Table[R] {
	t.def.RowType = reflect.TypeFor[R]()
	typed := t // Build reads only plan and build, not def.build
	t.def.build = func(rows []any, scope fileid.Scope) (arrow.Table, error) {
		rs := make([]R, len(rows))
		for i, r := range rows {
			v, ok := r.(R)
			if !ok {
				return nil, fmt.Errorf("%s: row %d is %T, want %s", t.def.Name, i, r, t.def.RowType)
			}
			rs[i] = v
		}
		return typed.Build(rs, scope)
	}
	return t
}

// plan is how a row struct maps onto its columns: computed once by Define.
type plan struct {
	row    []int // field index of the embedded Row
	fields []fieldPlan
}

// fieldPlan is one struct field's column.
type fieldPlan struct {
	index    int    // struct field index
	name     string // struct field name, for errors
	col, doc string
	nullable bool
	kind     *kind
	check    *Check
}

func (p *plan) field(col string) (fieldPlan, bool) {
	for _, f := range p.fields {
		if f.col == col {
			return f, true
		}
	}
	return fieldPlan{}, false
}

// kind is a supported Go field type: its Iceberg type and how a value of
// it is appended to its Arrow column.
type kind struct {
	typ     iceberg.Type
	numeric bool // bounds checks apply
	// bind returns the append func of a field of this kind (dereferencing
	// first when nullable) into b, or an error when b is of the wrong type.
	bind func(b array.Builder, nullable bool) (func(v reflect.Value), error)
}

var (
	stringKind  = kind{iceberg.PrimitiveTypes.String, false, binder[*array.StringBuilder](reflect.Value.String)}
	boolKind    = kind{iceberg.PrimitiveTypes.Bool, false, binder[*array.BooleanBuilder](reflect.Value.Bool)}
	int32Kind   = kind{iceberg.PrimitiveTypes.Int32, true, binder[*array.Int32Builder](func(v reflect.Value) int32 { return int32(v.Int()) })}
	float32Kind = kind{iceberg.PrimitiveTypes.Float32, true, binder[*array.Float32Builder](func(v reflect.Value) float32 { return float32(v.Float()) })}
	float64Kind = kind{iceberg.PrimitiveTypes.Float64, true, binder[*array.Float64Builder](reflect.Value.Float)}
	timeKind    = kind{iceberg.PrimitiveTypes.TimestampTz, false, binder[*array.TimestampBuilder](func(v reflect.Value) arrow.Timestamp {
		// v is addressable (a slice element's field), so this reads the
		// time without copying it into an interface.
		return arrow.Timestamp(v.Addr().Interface().(*time.Time).UnixMicro())
	})}
)

// kinds are the supported field types (pointers to them are nullable).
var kinds = map[reflect.Type]*kind{
	reflect.TypeFor[string]():    &stringKind,
	reflect.TypeFor[bool]():      &boolKind,
	reflect.TypeFor[int32]():     &int32Kind,
	reflect.TypeFor[float32]():   &float32Kind,
	reflect.TypeFor[float64]():   &float64Kind,
	reflect.TypeFor[time.Time](): &timeKind,
}

// binder is the bind func of a kind whose values get reads and B appends.
func binder[B interface {
	array.Builder
	Append(T)
}, T any](get func(reflect.Value) T) func(array.Builder, bool) (func(reflect.Value), error) {
	return func(ab array.Builder, nullable bool) (func(reflect.Value), error) {
		b, ok := ab.(B)
		if !ok {
			return nil, fmt.Errorf("builder is %T", ab)
		}
		if !nullable {
			return func(v reflect.Value) { b.Append(get(v)) }, nil
		}
		return func(v reflect.Value) {
			if v.IsNil() {
				b.AppendNull()
			} else {
				b.Append(get(v.Elem()))
			}
		}, nil
	}
}

var rowType = reflect.TypeFor[Row]()

// rowIndex is the field index of the Row embedded in struct type rt.
func rowIndex(rt reflect.Type) ([]int, error) {
	if rt.Kind() == reflect.Struct {
		for i := range rt.NumField() {
			if f := rt.Field(i); f.Anonymous && f.Type == rowType {
				return f.Index, nil
			}
		}
	}
	return nil, fmt.Errorf("%v does not embed schema.Row", rt)
}

// newPlan reads struct type rt's fields into a plan.
func newPlan(rt reflect.Type) (*plan, error) {
	row, err := rowIndex(rt)
	if err != nil {
		return nil, err
	}
	p := &plan{row: row}
	seen := map[string]bool{StreamEDID: true}
	for i := range rt.NumField() {
		sf := rt.Field(i)
		if i == row[0] {
			continue
		}
		f, err := newFieldPlan(sf)
		if err != nil {
			return nil, fmt.Errorf("field %s: %w", sf.Name, err)
		}
		if seen[f.col] {
			return nil, fmt.Errorf("field %s: duplicate column %q", sf.Name, f.col)
		}
		seen[f.col] = true
		p.fields = append(p.fields, f)
	}
	return p, nil
}

func newFieldPlan(sf reflect.StructField) (fieldPlan, error) {
	col, ok := sf.Tag.Lookup("col")
	if !ok || col == "" {
		return fieldPlan{}, fmt.Errorf("no col tag")
	}
	if !sf.IsExported() {
		return fieldPlan{}, fmt.Errorf("not exported")
	}
	f := fieldPlan{index: sf.Index[0], name: sf.Name, col: col, doc: sf.Tag.Get("doc")}
	ft := sf.Type
	if ft.Kind() == reflect.Pointer {
		f.nullable, ft = true, ft.Elem()
	}
	if f.kind = kinds[ft]; f.kind == nil {
		return fieldPlan{}, fmt.Errorf("unsupported type %v", sf.Type)
	}
	if tag, ok := sf.Tag.Lookup("check"); ok {
		c, err := parseCheck(tag)
		if err != nil {
			return fieldPlan{}, fmt.Errorf("check: %w", err)
		}
		if applies := f.kind == &stringKind && c.IsIn != nil || f.kind.numeric && c.IsIn == nil; !applies {
			return fieldPlan{}, fmt.Errorf("check %q does not apply to %v", tag, sf.Type)
		}
		f.check = &c
	}
	return f, nil
}

// parseCheck parses a check tag (see Define).
func parseCheck(tag string) (Check, error) {
	var c Check
	if set, ok := strings.CutPrefix(tag, "in="); ok {
		c.IsIn = strings.Split(set, "|")
		if slices.Contains(c.IsIn, "") {
			return c, fmt.Errorf("in=%s: empty value", set)
		}
		return c, nil
	}
	set := func(dst **float64, s string) error {
		if *dst != nil {
			return fmt.Errorf("bound set twice")
		}
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		if err != nil {
			return err
		}
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return fmt.Errorf("bound %v is not finite", v)
		}
		*dst = &v
		return nil
	}
	for term := range strings.SplitSeq(tag, ",") {
		term = strings.TrimSpace(term)
		var err error
		switch {
		case strings.HasPrefix(term, ">="):
			err = set(&c.Ge, term[2:])
		case strings.HasPrefix(term, "<="):
			err = set(&c.Le, term[2:])
		case strings.HasPrefix(term, ">"):
			err = set(&c.Gt, term[1:])
		case strings.HasPrefix(term, "<"):
			err = set(&c.Lt, term[1:])
		default:
			lo, hi, ok := strings.Cut(term, "..")
			if !ok {
				return c, fmt.Errorf("want lo..hi, >=v, <=v, >v, <v or in=A|B")
			}
			if err = set(&c.Ge, lo); err == nil {
				err = set(&c.Le, hi)
			}
			if err == nil && *c.Ge > *c.Le {
				err = fmt.Errorf("lo > hi")
			}
		}
		if err != nil {
			return c, fmt.Errorf("%q: %w", term, err)
		}
	}
	return c, nil
}
