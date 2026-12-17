// Package convert moves rows between storage backends.
package convert

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
)

func Run(ctx context.Context, r storage.Reader, w storage.Writer, sel storage.Selection) (*Result, error) {
	tables := r.Tables()
	refs := sel.Tables
	if len(refs) == 0 {
		refs = tables
	}
	for _, ref := range refs {
		if !w.Accepts(ref) {
			_, _ = w.Close()
			return nil, &UsageError{Err: fmt.Errorf("the sink does not accept table %s", ref)}
		}
	}
	res := NewResult()
	inputAt := map[string]int{}
	errs := map[string][]string{}
	writeErrs := map[string][]string{}
	tallies := map[string]*streamTally{}
	var order []string

	err := r.Read(ctx, sel, func(b storage.Batch) error {
		in := -1
		if b.Source != nil {
			i, ok := inputAt[b.Source.Path]
			if !ok {
				i = len(res.Inputs)
				inputAt[b.Source.Path] = i
				res.Inputs = append(res.Inputs, Input{Path: b.Source.Path, Type: b.Source.FileType, Status: "ok"})
			}
			in = i
		}
		switch {
		case errors.Is(b.Err, storage.ErrSkipped):
			if in >= 0 {
				res.Inputs[in].Status, res.Inputs[in].Error = "skipped", b.Err.Error()
			}
			return nil
		case b.Err != nil:
			res.failed++
			if in >= 0 {
				errs[b.Source.Path] = append(errs[b.Source.Path], b.Err.Error())
			} else {
				res.AddError("read", b.Ref.String(), b.Err)
			}
			return nil
		}
		defer b.Table.Release()

		name := b.Ref.String()
		t, ok := tallies[name]
		if !ok {
			t = newStreamTally(b.Ref, b.Table.Schema())
			tallies[name] = t
			order = append(order, name)
		}
		t.addTable(b.Table)
		if writeErr := w.Write(ctx, b); writeErr != nil {
			res.failed++
			res.AddError(stage(writeErr, "write"), name, writeErr)
			if in >= 0 {
				writeErrs[b.Source.Path] = append(writeErrs[b.Source.Path], name+": write: "+writeErr.Error())
			}
		} else {
			res.succeeded++
		}
		return nil
	})

	batches := res.succeeded + res.failed
	noInputs := err == nil && batches == 0 && len(res.Inputs) == 0
	if err == nil && batches == 0 && len(res.Inputs) > 0 &&
		!slices.ContainsFunc(res.Inputs, func(in Input) bool { return in.Status != "skipped" }) {
		res.AddError("read", "", errors.New("no recognised input files"))
	}
	for path, msgs := range errs {
		i := inputAt[path]
		res.Inputs[i].Status = "failed"
		res.Inputs[i].Error = strings.Join(append(msgs, writeErrs[path]...), "; ")
	}
	for path, msgs := range writeErrs {
		if i := inputAt[path]; len(errs[path]) == 0 {
			res.Inputs[i].Status = "failed"
			res.Inputs[i].Error = strings.Join(msgs, "; ")
		}
	}
	for _, in := range res.Inputs {
		if in.Status == "failed" && len(errs[in.Path]) > 0 {
			res.Errors = append(res.Errors, Error{Stage: "parse", Subject: in.Path, Message: in.Error})
		}
	}

	pos := func(name string) int {
		for i, ref := range tables {
			if ref.String() == name {
				return i
			}
		}
		return len(tables)
	}
	slices.SortStableFunc(order, func(a, b string) int { return pos(a) - pos(b) })
	for _, name := range order {
		res.Streams = append(res.Streams, tallies[name].streams()...)
	}
	if err != nil {
		res.AddError(stage(err, "source"), "", err)
	}
	outs, closeErr := w.Close()
	res.Outputs = append(res.Outputs, outputs(outs)...)
	if closeErr != nil {
		res.AddError("sink", "", closeErr)
	}
	// Reading nothing is an error unless the sink still wrote something: an
	// Arrow stream sends the table's schema without rows.
	if noInputs && len(outs) == 0 {
		res.AddError("read", "", errors.New("selection matched no rows"))
	}
	return res, err
}

// stage is "usage" for an error of a selection a backend cannot serve
// (storage.ErrSelection), and otherwise the given stage.
func stage(err error, otherwise string) string {
	if errors.Is(err, storage.ErrSelection) {
		return "usage"
	}
	return otherwise
}

func outputs(outs []storage.Output) []Output {
	out := make([]Output, 0, len(outs))
	for _, item := range outs {
		kind := item.Kind
		if kind == "" {
			kind = "file"
		}
		out = append(out, Output{
			Kind: kind, Path: item.Path, Table: item.Ref.String(),
			Rows: item.Rows, Bytes: item.Bytes,
		})
	}
	return out
}
