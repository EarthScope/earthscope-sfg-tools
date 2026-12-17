package schema

import (
	"fmt"
	"reflect"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
)

// Build turns rows into an Arrow table with the table's full schema
// (ArrowSchema): stream_edid is fileid.NewStream(scope, row.LogSource), and each
// field is appended to its column as is (a nil pointer as null). Rows hold
// UTC times; Build converts no time scale. A DefineExternal table builds
// with its own builder. The caller releases the table.
func (t Table[R]) Build(rows []R, scope fileid.Scope) (arrow.Table, error) {
	if t.build != nil {
		return t.build(rows, scope)
	}
	if t.plan == nil {
		return nil, fmt.Errorf("%s: table not declared with schema.Define", t.def.Name)
	}
	sc, err := t.def.ArrowSchema()
	if err != nil {
		return nil, err
	}
	rb := array.NewRecordBuilder(memory.DefaultAllocator, sc)
	defer rb.Release()
	rb.Reserve(len(rows))

	stream, ok := rb.Field(0).(*array.StringBuilder)
	if !ok {
		return nil, fmt.Errorf("%s.%s: builder is %T", t.def.Name, StreamEDID, rb.Field(0))
	}
	appends := make([]func(reflect.Value), len(t.plan.fields))
	for i, f := range t.plan.fields {
		if appends[i], err = f.kind.bind(rb.Field(i+1), f.nullable); err != nil {
			return nil, fmt.Errorf("%s.%s: %w", t.def.Name, f.col, err)
		}
	}

	rv := reflect.ValueOf(rows)
	for i := range rows {
		row := rv.Index(i)
		src := row.FieldByIndex(t.plan.row).Addr().Interface().(*Row).LogSource
		stream.Append(fileid.NewStream(scope, src).String())
		for j, f := range t.plan.fields {
			appends[j](row.Field(f.index))
		}
	}
	rec := rb.NewRecordBatch()
	defer rec.Release()
	return array.NewTableFromRecords(sc, []arrow.RecordBatch{rec}), nil
}
