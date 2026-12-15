package convert

import (
	"errors"
	"slices"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// ErrUsage marks an error as a usage error: ExitCode maps it to ExitUsage.
var ErrUsage = errors.New("usage")

// A UsageError is a run stated wrongly: a missing, inapplicable or invalid
// flag or selection, found before any output is written. It is an ErrUsage;
// its text is Err's.
type UsageError struct{ Err error }

func (e *UsageError) Error() string   { return e.Err.Error() }
func (e *UsageError) Unwrap() []error { return []error{e.Err, ErrUsage} }

// ResultSchema is the version of the Result JSON. 2: command is the whole
// command line, status and exit_code replace ok, elapsed_ms is new. 3: job
// (the resolved Job) replaces source, sink, scope and selection; inferred is
// new.
const ResultSchema = 3

// The values of Result.Status, one per exit code.
const (
	StatusOK      = "ok"
	StatusFailed  = "failed"
	StatusUsage   = "usage"
	StatusPartial = "partial"
)

const (
	ExitOK      = 0
	ExitFatal   = 1
	ExitUsage   = 2
	ExitPartial = 3
)

// Result is the record of one run, the --result JSON.
type Result struct {
	Schema int `json:"schema"`
	// Command is the run as a long-form shell command line.
	Command string `json:"command"`
	// Status, ExitCode and ElapsedMS are set by Finish.
	Status    string `json:"status"`
	ExitCode  int    `json:"exit_code"`
	ElapsedMS int64  `json:"elapsed_ms"`
	// Job is the resolved Job that ran, the document sfg run -f takes; nil
	// when the run was refused before a Job was made.
	Job any `json:"job,omitempty"`
	// Inferred lists the values the verb filled in that were not given.
	Inferred []Inferred `json:"inferred"`
	Inputs   []Input    `json:"inputs"`
	Streams  []Stream   `json:"streams"`
	Outputs  []Output   `json:"outputs"`
	Errors   []Error    `json:"errors"`
	// QC holds the full QC report of each RINEX file checked, in order.
	QC []any `json:"qc,omitempty"`

	succeeded, failed int
}

// Inferred is one value a verb filled in for a flag not given, and where it
// took it from. --strict refuses them.
type Inferred struct {
	Flag  string `json:"flag"`
	Value string `json:"value"`
	From  string `json:"from"`
}

type Input struct {
	Path   string `json:"path"`
	Type   string `json:"type"`
	Status string `json:"status"`
	Error  string `json:"error,omitempty"`
}

type Stream struct {
	EDID  string    `json:"edid"`
	Table string    `json:"table"`
	Rows  int64     `json:"rows"`
	Start time.Time `json:"start"`
	End   time.Time `json:"end"`
}

type Output struct {
	Kind  string `json:"kind"`
	Path  string `json:"path,omitempty"`
	Table string `json:"table,omitempty"`
	Rows  int64  `json:"rows"`
	Bytes int64  `json:"bytes,omitempty"`
}

type Error struct {
	Stage   string `json:"stage"`
	Subject string `json:"subject,omitempty"`
	Message string `json:"message"`
}

// NewResult is an empty Result: its lists are empty, not null, in JSON.
func NewResult() *Result {
	return &Result{
		Schema:   ResultSchema,
		Inferred: []Inferred{},
		Inputs:   []Input{},
		Streams:  []Stream{},
		Outputs:  []Output{},
		Errors:   []Error{},
	}
}

// Finish records how the run ended: the exit code of ExitCode(r, err), the
// status of that code and the time the run took. It returns the exit code.
func (r *Result) Finish(err error, elapsed time.Duration) int {
	r.ExitCode = ExitCode(r, err)
	r.Status = map[int]string{ExitOK: StatusOK, ExitFatal: StatusFailed, ExitUsage: StatusUsage, ExitPartial: StatusPartial}[r.ExitCode]
	r.ElapsedMS = elapsed.Milliseconds()
	return r.ExitCode
}

func (r *Result) AddError(stage, subject string, err error) {
	r.Errors = append(r.Errors, Error{Stage: stage, Subject: subject, Message: err.Error()})
}

func ExitCode(res *Result, err error) int {
	switch {
	case errors.Is(err, ErrUsage):
		return ExitUsage
	case res != nil && len(res.Errors) > 0 && res.Errors[0].Stage == "usage":
		return ExitUsage
	case err != nil:
		return ExitFatal
	case res == nil || len(res.Errors) == 0:
		return ExitOK
	case len(res.Outputs) == 0 && slices.ContainsFunc(res.Errors, func(e Error) bool { return e.Stage == "sink" }):
		return ExitFatal
	case res.succeeded > 0 || slices.ContainsFunc(res.Inputs, func(in Input) bool { return in.Status == "ok" }):
		return ExitPartial
	default:
		return ExitFatal
	}
}

type streamTally struct {
	table      string
	edid, time int
	byEDID     map[string]*Stream
}

func newStreamTally(ref schema.TableRef, sc *arrow.Schema) *streamTally {
	t := &streamTally{table: ref.String(), edid: -1, time: -1, byEDID: map[string]*Stream{}}
	if sc == nil {
		return t
	}
	if idx := sc.FieldIndices(schema.StreamEDID); len(idx) == 1 {
		t.edid = idx[0]
	}
	if idx := sc.FieldIndices(ref.Def.TimeColumn); len(idx) == 1 {
		if _, ok := sc.Field(idx[0]).Type.(*arrow.TimestampType); ok {
			t.time = idx[0]
		}
	}
	return t
}

func (t *streamTally) addTable(tbl arrow.Table) {
	if t.edid < 0 || t.time < 0 {
		return
	}
	rdr := array.NewTableReader(tbl, -1)
	defer rdr.Release()
	for rdr.Next() {
		t.add(rdr.RecordBatch())
	}
}

func (t *streamTally) add(rec arrow.RecordBatch) {
	edids, ok := rec.Column(t.edid).(*array.String)
	if !ok {
		return
	}
	times, ok := rec.Column(t.time).(*array.Timestamp)
	if !ok {
		return
	}
	toTime, err := rec.Schema().Field(t.time).Type.(*arrow.TimestampType).GetToTimeFunc()
	if err != nil {
		return
	}
	for i := range int(rec.NumRows()) {
		if !edids.IsValid(i) || !times.IsValid(i) {
			continue
		}
		edid, ts := edids.Value(i), toTime(times.Value(i)).UTC()
		s, ok := t.byEDID[edid]
		if !ok {
			s = &Stream{EDID: edid, Table: t.table, Start: ts, End: ts}
			t.byEDID[edid] = s
		}
		s.Rows++
		if ts.Before(s.Start) {
			s.Start = ts
		}
		if ts.After(s.End) {
			s.End = ts
		}
	}
}

func (t *streamTally) streams() []Stream {
	out := make([]Stream, 0, len(t.byEDID))
	for _, s := range t.byEDID {
		out = append(out, *s)
	}
	slices.SortFunc(out, func(a, b Stream) int {
		switch {
		case a.EDID < b.EDID:
			return -1
		case a.EDID > b.EDID:
			return 1
		default:
			return 0
		}
	})
	return out
}
