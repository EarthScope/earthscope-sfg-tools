package rinex

import (
	"bufio"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"

	gnssrinex "gitlab.com/earthscope/gnsstools/codecs/rinex"
	"gitlab.com/earthscope/gnsstools/core/gnss/observation"
)

// prepare orders epochs by time, keeps the first epoch of each time, flags
// cycle slips (see flagSlips), and when moduloMillis > 0 decimates them (see
// decimate), in that order: decimation carries a dropped epoch's slip to the
// next kept one, so slips must be flagged first. Epochs must come from one
// receiver antenna, e.g. one log source. It reorders epochs in place and
// sets flags on their observations.
func prepare(epochs []observation.Epoch, moduloMillis int64) []observation.Epoch {
	epochs = dedupe(epochs)
	flagSlips(epochs)
	return decimate(epochs, moduloMillis)
}

// dedupe orders epochs by time and keeps the first epoch of each time (a
// stable sort, so "first" is input order). It reorders epochs in place.
func dedupe(epochs []observation.Epoch) []observation.Epoch {
	sort.SliceStable(epochs, func(i, j int) bool { return epochs[i].Time.Before(epochs[j].Time) })
	return slices.CompactFunc(epochs, func(a, b observation.Epoch) bool { return a.Time.Equal(b.Time) })
}

// flagSlips sets the loss-of-lock flag (RINEX LLI bit 0) where a signal's
// reported lock time shows the receiver re-locked since its previous
// observation (observation.LockTimeTracker, NovAtel conventions). The
// NovAtel decoders report lock times but set no slip flags, so without this
// no slip reaches RINEX. Epochs must be time-ordered and from one antenna;
// running over all of a day's files at once keeps arcs across file
// boundaries.
func flagSlips(epochs []observation.Epoch) {
	var tracker observation.LockTimeTracker
	for i := range epochs {
		tracker.Apply(&epochs[i])
	}
}

// decimate keeps the epochs whose time, rounded to the millisecond, falls on
// a multiple of moduloMillis (e.g. 1000 for 1 Hz, 15000 for 15 s); 0 or less
// keeps every epoch. Epochs must be in time order. It is
// observation.DecimateReader: a slip on a dropped epoch is carried to the
// signal's next kept observation, and receiver clock jumps are allowed for.
// It sets flags on the kept epochs' observations.
func decimate(epochs []observation.Epoch, moduloMillis int64) []observation.Epoch {
	if moduloMillis <= 0 || len(epochs) == 0 {
		return epochs
	}
	r := observation.NewDecimateReader(&sliceReader{epochs: epochs}, time.Duration(moduloMillis)*time.Millisecond)
	var kept []observation.Epoch
	for {
		e, err := r.NextEpoch()
		if err != nil { // only io.EOF: sliceReader has no other error
			break
		}
		kept = append(kept, e)
	}
	slog.Debug("decimated epochs", "in", len(epochs), "out", len(kept), "modulo_ms", moduloMillis)
	return kept
}

// sliceReader is an observation.EpochReader over a slice.
type sliceReader struct {
	epochs []observation.Epoch
	next   int
}

func (r *sliceReader) NextEpoch() (observation.Epoch, error) {
	if r.next == len(r.epochs) {
		return observation.Epoch{}, io.EOF
	}
	r.next++
	return r.epochs[r.next-1], nil
}

// ByDay splits time-ordered epochs by the calendar day of their time, in day
// order; each day's epochs keep their order.
func ByDay(epochs []observation.Epoch) [][]observation.Epoch {
	days := map[time.Time][]observation.Epoch{}
	for _, e := range epochs {
		y, m, d := e.Time.Date()
		day := time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
		days[day] = append(days[day], e)
	}
	keys := slices.SortedFunc(maps.Keys(days), time.Time.Compare)
	out := make([][]observation.Epoch, len(keys))
	for i, k := range keys {
		out[i] = days[k]
	}
	return out
}

// FileName is the RINEX 3 long name of a daily observation file of epochs
// (time-ordered, at least one): <marker>00USA_R_<yyyydddhhmm>_01D_<interval>_<system>O.rnx,
// with the interval estimated from the epochs and the system from
// settings.RinexSystem (M when unset). The start is the first epoch's, so
// files for the same day from different subsets of its raw files get
// different names.
func FileName(settings *gnssrinex.Settings, epochs []observation.Epoch) string {
	t := epochs[0].Time
	sys := "M"
	if settings.RinexSystem != "" {
		sys = string(settings.RinexSystem[0])
	}
	return fmt.Sprintf("%s00USA_R_%04d%03d%02d%02d_01D_%s_%sO.rnx",
		settings.MarkerName, t.Year(), t.YearDay(), t.Hour(), t.Minute(), interval(epochs), sys)
}

// interval is the RINEX 3 file-name code of the epochs' median spacing (over
// the first 200 gaps): a frequency below one second (20Z for 20 Hz, 01C for
// 100 Hz), else a period (01S, 15S, 05M, 01H, 01D); 00U when unknown.
func interval(epochs []observation.Epoch) string {
	n := min(len(epochs)-1, 200)
	if n < 1 {
		return "00U"
	}
	gaps := make([]float64, n)
	for i := range n {
		gaps[i] = epochs[i+1].Time.Sub(epochs[i].Time).Seconds()
	}
	sort.Float64s(gaps)
	median := gaps[len(gaps)/2]
	switch {
	case median <= 0:
		return "00U"
	case median < 1:
		hz := int(math.Round(1 / median))
		if hz < 100 {
			return fmt.Sprintf("%02dZ", hz)
		}
		return fmt.Sprintf("%02dC", hz/100)
	case median < 60:
		return fmt.Sprintf("%02dS", int(math.Round(median)))
	case median < 3600:
		return fmt.Sprintf("%02dM", int(math.Round(median/60)))
	case median < 86400:
		return fmt.Sprintf("%02dH", int(math.Round(median/3600)))
	default:
		return fmt.Sprintf("%02dD", int(math.Round(median/86400)))
	}
}

// WriteRinex writes epochs, of one receiver antenna (one stream), to one
// RINEX observation file at path, with settings as its header, and creates
// path's directory if needed. The epochs are first ordered by time with one
// kept per time, flagged for cycle slips from their lock times (the NovAtel
// decoders set no slip flags), and, when settings.Interval > 0, decimated to
// it (seconds, rounded to the millisecond). The file is written under a
// temporary name and renamed into place, so a failed write leaves nothing
// partial. It reorders epochs in place and sets flags on their
// observations. No epochs is an error.
//
// For daily files named by RINEX 3 convention, split time-ordered epochs
// with ByDay and name each day's file with FileName.
func WriteRinex(path string, settings *gnssrinex.Settings, epochs []observation.Epoch) (err error) {
	if settings == nil {
		return fmt.Errorf("writing %s: no RINEX settings", path)
	}
	epochs = prepare(epochs, int64(math.Round(settings.Interval*1000)))
	if len(epochs) == 0 {
		return fmt.Errorf("writing %s: no epochs", path)
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			f.Close()
			os.Remove(f.Name())
			err = fmt.Errorf("writing %s: %w", path, err)
		}
	}()
	w := bufio.NewWriter(f)
	ow := gnssrinex.NewObsWriter(w, settings)
	for _, e := range epochs {
		if _, err := ow.Write(e); err != nil {
			return err
		}
	}
	if err := ow.Flush(); err != nil {
		return err
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if err := f.Chmod(0o644); err != nil { // CreateTemp makes it private
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
