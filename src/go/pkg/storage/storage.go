// Package storage holds the types the storage backends (subpackages raw,
// files, rinex, iceberg) share: a Batch of one table's rows, what was
// written (Output), raw file provenance (SourceFile) and time windows.
// Nothing here knows how a backend stores its rows.
//
// Layering: storage and its subpackages do not import convert or cmd.
package storage

import (
	"context"
	"errors"

	"github.com/apache/arrow-go/v18/arrow"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// ErrSkipped is the Err of a Batch for a raw file whose type no parser
// recognises: it is skipped, not a failure.
var ErrSkipped = errors.New("not a recognised raw file")

// A Batch is one piece of one table, e.g. one raw file's rows (per parser).
//
// A Batch with Err set carries no Table: it reports that its piece (the
// file at Source.Path, when Source is set) could not be read, and the run
// goes on. Ref is then the table that was being read, if known.
//
// Ownership of a Batch's Table passes to whoever a backend hands it to (a
// yield callback), whatever that returns: the backend must not use or
// release the Table after the call, and the receiver releases it. A receiver
// that keeps the Table beyond the call must Retain it.
type Batch struct {
	Ref    schema.TableRef
	Table  arrow.Table
	Source *SourceFile // the raw file's path and SHA-256; nil when not from a raw file
	Err    error
}

// Reader yields the batches selected from a storage backend.
type Reader interface {
	Tables() []schema.TableRef
	Read(context.Context, Selection, func(Batch) error) error
}

// Writer takes batches written by a conversion. Close finishes writing and
// returns everything written, in the order it was written, even when it
// also returns an error. A Writer that cannot hold the rows it is given
// together (the selection must be narrowed) returns an error wrapping
// ErrSelection.
type Writer interface {
	Accepts(schema.TableRef) bool
	Write(context.Context, Batch) error
	Close() ([]Output, error)
}

// An Output is something a backend wrote.
type Output struct {
	Ref   schema.TableRef
	Kind  string // "file" when empty; "iceberg" for an Iceberg table; "arrow" for a stream
	Path  string
	Rows  int64
	Bytes int64
}
