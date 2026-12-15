package rinex

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"gitlab.com/earthscope/gnsstools/codecs/rinex"
	"gitlab.com/earthscope/gnsstools/core/gnss/observation"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
)

type Writer struct {
	dir      string
	settings *rinex.Settings
	modulo   int64
	prefix   string

	mu       sync.Mutex
	stream   string
	epochs   []observation.Epoch
	conflict error
	closed   bool
	outputs  []storage.Output
}

// NewWriter makes a Writer of daily RINEX observation files in dir, named
// [<prefix>_]<RINEX 3 name> (FileName): prefix "" gives plain RINEX 3 names.
func NewWriter(dir string, settings *rinex.Settings, moduloMillis int64, prefix string) *Writer {
	copySettings := *settings
	if moduloMillis > 0 {
		copySettings.Interval = float64(moduloMillis) / 1000
	}
	return &Writer{dir: dir, settings: &copySettings, modulo: moduloMillis, prefix: prefix}
}

func (w *Writer) Accepts(ref schema.TableRef) bool {
	return ref.Database == earthscope.L0GNSSObs.Database &&
		ref.Def.Name == earthscope.L0GNSSObs.Def.Name
}

// Write takes b's epochs. Rows of a second stream are an error wrapping
// ErrMultipleStreams (and so storage.ErrSelection), as is every later Write,
// and nothing is written at Close.
func (w *Writer) Write(_ context.Context, b storage.Batch) error {
	if b.Table == nil {
		return fmt.Errorf("%s: batch has no table", b.Ref)
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	switch {
	case w.closed:
		return fmt.Errorf("%s: write after close", b.Ref)
	case w.conflict != nil:
		return w.conflict
	}
	stream, epochs, err := ToEpochs(b.Table)
	if err != nil {
		if errors.Is(err, ErrMultipleStreams) {
			w.conflict = err
			w.epochs = nil
		}
		return err
	}
	switch {
	case len(epochs) == 0:
		return nil
	case w.stream == "":
		w.stream = stream
	case stream != w.stream:
		w.conflict = fmt.Errorf("%w: %s and %s", ErrMultipleStreams, w.stream, stream)
		w.epochs = nil
		return w.conflict
	}
	w.epochs = append(w.epochs, epochs...)
	return nil
}

// Close writes one RINEX file per day of the epochs taken and returns them;
// nothing after a stream conflict. A second Close returns the same files.
func (w *Writer) Close() ([]storage.Output, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed || w.conflict != nil {
		w.closed = true
		return slices.Clone(w.outputs), nil
	}
	w.closed = true
	epochs := prepare(w.epochs, w.modulo)
	w.epochs = nil
	if len(epochs) == 0 {
		return nil, errors.New("no GNSS observation epochs to write")
	}
	if err := os.MkdirAll(w.dir, 0o755); err != nil {
		return nil, err
	}
	var errs []error
	for _, day := range ByDay(epochs) {
		name := FileName(w.settings, day)
		if w.prefix != "" {
			name = w.prefix + "_" + name
		}
		path := filepath.Join(w.dir, name)
		err := WriteRinex(path, w.settings, day)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		out := storage.Output{Ref: earthscope.L0GNSSObs, Path: path, Rows: int64(len(day))}
		if info, err := os.Stat(path); err == nil {
			out.Bytes = info.Size()
		}
		w.outputs = append(w.outputs, out)
	}
	return slices.Clone(w.outputs), errors.Join(errs...)
}
