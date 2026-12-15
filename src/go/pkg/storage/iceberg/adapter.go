package iceberg

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
)

// Adapter is the catalog as a storage.Reader and storage.Writer, for
// convert.Run.
//
// As a Writer it does not commit each batch: it gathers a table's batches
// and commits them together, once the table has flushRows waiting and at
// Close, so a run makes a few commits per table, not one per input file.
// Each table has its own committer, so tables commit at the same time while
// one table's commits stay in order. Write is not safe for concurrent use.
// Close makes the last commits, reports them all and closes the connection;
// a commit that failed is reported there, and its rows are not in the
// catalog.
type Adapter struct {
	ice  *Iceberg
	refs []schema.TableRef

	sinks map[tableKey]*sink
	order []*sink // by first Write
	wg    sync.WaitGroup

	mu      sync.Mutex
	outputs []storage.Output // the commits made
	errs    []error          // the commits that failed
}

// flushRows is how many rows of one table wait before they are committed:
// what a commit costs in memory against how many commits a run makes.
const flushRows = 8 << 20

// sink gathers and commits the batches of one table.
type sink struct {
	ref     schema.TableRef
	live    *LiveTable
	pending *pending
	commits chan *pending // to the table's committer, which takes one at a time
}

// pending are the batches of one table not yet committed.
type pending struct {
	ctx     context.Context
	parts   []arrow.Table // retained
	windows []map[string]storage.Window
	sources []storage.SourceFile
	rows    int64
}

func NewAdapter(ice *Iceberg, def schema.CatalogDef) *Adapter {
	return &Adapter{ice: ice, refs: def.Refs(), sinks: map[tableKey]*sink{}}
}

func (a *Adapter) Tables() []schema.TableRef { return slices.Clone(a.refs) }

func (a *Adapter) Accepts(ref schema.TableRef) bool {
	return slices.ContainsFunc(a.refs, func(candidate schema.TableRef) bool {
		return candidate.Database == ref.Database && candidate.Def.Name == ref.Def.Name
	})
}

// Write adds batch to those waiting for its table, to replace its streams
// over their time span there (LiveTable.replace). The batch is checked now,
// so a batch that cannot be written fails here, and committed later: when
// the table has flushRows waiting, at Close, or before a batch whose
// streams overlap in time one already waiting, so that the later of the two
// still replaces the earlier. Write waits while the table's previous commit
// is under way and another is due.
func (a *Adapter) Write(ctx context.Context, batch storage.Batch) error {
	if batch.Table == nil {
		return fmt.Errorf("%s: batch has no table", batch.Ref)
	}
	key := tableKey{batch.Ref.Database, batch.Ref.Def.Name}
	s, ok := a.sinks[key]
	if !ok {
		live, err := a.ice.lookup(batch.Ref.Database, batch.Ref.Def.Name)
		if err != nil {
			return err
		}
		s = &sink{ref: batch.Ref, live: live, commits: make(chan *pending)}
		a.sinks[key] = s
		a.order = append(a.order, s)
		a.wg.Add(1)
		go a.commit(s)
	}
	if batch.Table.NumRows() == 0 {
		return nil
	}
	windows, err := s.live.windows(batch.Table)
	if err != nil {
		return err
	}
	if s.pending != nil && s.pending.overlaps(windows) {
		s.commits <- s.pending
		s.pending = nil
	}
	if s.pending == nil {
		s.pending = &pending{ctx: ctx}
	}
	p := s.pending
	batch.Table.Retain()
	p.parts = append(p.parts, batch.Table)
	p.windows = append(p.windows, windows)
	p.rows += batch.Table.NumRows()
	if batch.Source != nil {
		p.sources = append(p.sources, *batch.Source)
	}
	if p.rows >= flushRows {
		s.commits <- p
		s.pending = nil
	}
	return nil
}

// overlaps reports whether a stream of windows overlaps in time the same
// stream of a batch already waiting.
func (p *pending) overlaps(windows map[string]storage.Window) bool {
	for _, waiting := range p.windows {
		for id, w := range windows {
			if o, ok := waiting[id]; ok && w.Min <= o.Max && o.Min <= w.Max {
				return true
			}
		}
	}
	return false
}

// commit is s's committer: it commits what Write and Close send it, one at
// a time, and records each commit or its failure.
func (a *Adapter) commit(s *sink) {
	defer a.wg.Done()
	for p := range s.commits {
		props := a.ice.snapshotProps()
		maps.Copy(props, storage.SourceProps(p.sources...))
		rows, err := s.live.replace(p.ctx, p.parts, props)
		for _, part := range p.parts {
			part.Release()
		}
		a.mu.Lock()
		if err != nil {
			a.errs = append(a.errs, fmt.Errorf("%s: %d rows of %d batches not written: %w", s.ref, p.rows, len(p.parts), err))
		} else {
			a.outputs = append(a.outputs, storage.Output{
				Ref:  s.ref,
				Kind: "iceberg",
				Path: s.ref.String(),
				Rows: rows,
			})
		}
		a.mu.Unlock()
	}
}

func (a *Adapter) Read(
	ctx context.Context,
	selection storage.Selection,
	yield func(storage.Batch) error,
) error {
	refs := selection.Tables
	if len(refs) == 0 {
		refs = a.refs
	}
	for _, ref := range refs {
		tableSchema, batches, err := a.ice.Scan(ctx, ref.Database, ref.Def.Name, selection)
		if err != nil {
			if yieldErr := yield(storage.Batch{Ref: ref, Err: err}); yieldErr != nil {
				return yieldErr
			}
			continue
		}
		for record, scanErr := range batches {
			if scanErr != nil {
				if err := yield(storage.Batch{Ref: ref, Err: scanErr}); err != nil {
					return err
				}
				continue
			}
			table := array.NewTableFromRecords(tableSchema, []arrow.RecordBatch{record})
			record.Release()
			if err := yield(storage.Batch{Ref: ref, Table: table}); err != nil {
				return err
			}
		}
	}
	return nil
}

// Close commits what is still waiting, every table at once, and closes the
// connection. It returns the commits made, by table in the order the tables
// were first written and then in the order made, and the commits that
// failed.
func (a *Adapter) Close() ([]storage.Output, error) {
	for _, s := range a.order {
		go func() {
			if s.pending != nil {
				s.commits <- s.pending
			}
			close(s.commits)
		}()
	}
	a.wg.Wait()
	at := map[string]int{}
	for i, s := range a.order {
		at[s.ref.String()] = i
	}
	slices.SortStableFunc(a.outputs, func(x, y storage.Output) int { return at[x.Path] - at[y.Path] })
	return a.outputs, errors.Join(append(a.errs, a.ice.Close())...)
}
