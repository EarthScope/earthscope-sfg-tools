package files

import (
	"context"
	"fmt"
	"io"
	"sync"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/ipc"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
)

// StreamWriter writes the rows of one table to out as one Arrow IPC stream
// (the streaming format, not the file format), as they arrive: what the
// arrow sink sends to standard output.
//
// It accepts the first table asked about and refuses any other. The stream's
// schema is the first batch's; when no batch has rows, Close still sends
// empty, so a reader always gets the table's schema.
type StreamWriter struct {
	out   io.Writer
	empty *arrow.Schema

	mu     sync.Mutex
	ref    *schema.TableRef
	w      *ipc.Writer
	schema *arrow.Schema // the stream's, once started
	rows   int64
	closed bool
}

// NewStreamWriter is a StreamWriter to out. empty is the schema sent when no
// rows arrive: the table's, with the selected columns.
func NewStreamWriter(out io.Writer, empty *arrow.Schema) *StreamWriter {
	return &StreamWriter{out: out, empty: empty}
}

// Accepts the first table asked about, and only that one.
func (s *StreamWriter) Accepts(ref schema.TableRef) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ref == nil {
		s.ref = &ref
		return true
	}
	return s.ref.String() == ref.String()
}

// Write sends b's rows. A batch without rows sends nothing.
func (s *StreamWriter) Write(_ context.Context, b storage.Batch) error {
	if b.Table == nil {
		return fmt.Errorf("%s: batch has no table", b.Ref)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return fmt.Errorf("%s: write after close", b.Ref)
	}
	if b.Table.NumRows() == 0 {
		return nil
	}
	if s.w == nil {
		s.schema = b.Table.Schema()
		s.w = ipc.NewWriter(s.out, ipc.WithSchema(s.schema))
	}
	rdr := array.NewTableReader(b.Table, -1)
	defer rdr.Release()
	for rdr.Next() {
		rec := rdr.RecordBatch()
		// Batches from different files may differ in schema metadata only.
		out := array.NewRecordBatch(s.schema, rec.Columns(), rec.NumRows())
		err := s.w.Write(out)
		out.Release()
		if err != nil {
			return fmt.Errorf("%s: %w", b.Ref, err)
		}
	}
	if err := rdr.Err(); err != nil {
		return fmt.Errorf("%s: %w", b.Ref, err)
	}
	s.rows += b.Table.NumRows()
	return nil
}

// Close ends the stream, sending the empty schema first if no rows came, and
// returns the one output: the table's rows, at path "-".
func (s *StreamWriter) Close() ([]storage.Output, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return s.outputs(), nil
	}
	s.closed = true
	if s.w == nil {
		if s.empty == nil {
			return nil, fmt.Errorf("arrow stream: no rows and no schema to send")
		}
		s.w = ipc.NewWriter(s.out, ipc.WithSchema(s.empty))
	}
	return s.outputs(), s.w.Close()
}

func (s *StreamWriter) outputs() []storage.Output {
	if s.ref == nil {
		return nil
	}
	return []storage.Output{{Ref: *s.ref, Kind: "arrow", Path: "-", Rows: s.rows}}
}
