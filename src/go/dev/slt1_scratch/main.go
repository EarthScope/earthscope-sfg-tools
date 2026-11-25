// Command slt1_scratch is a scratch dev run for cascadia-gorda/SLT1/2026_A_1126,
// built on the library packages (no sfg binary):
//
//  1. parse the campaign's raw files into a local Iceberg catalog
//  2. parse the same raw files into the AWS Glue catalog (dev_ databases only)
//  3. for each unique gnss_observations stream EDID in each catalog, write
//     its daily RINEX files
//
// Ingest calls the format packages' parse functions and the table
// definitions' builders directly, one file at a time, with no parser
// registry, so each step is visible. RINEX is a storage.Reader wired to
// a storage.Writer with convert.Run, as sfg rinex --source iceberg does.
//
// From src/go:
//
//	go run ./dev/slt1_scratch                 # ingest, then RINEX
//	go run ./dev/slt1_scratch -ingest=false   # RINEX from what the catalogs hold
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/apache/arrow-go/v18/arrow/array"
	gnssrinex "gitlab.com/earthscope/gnsstools/codecs/rinex"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/edid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/ahrs00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/ctd"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/dfop00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/gnss00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/nov000"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/nov770"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/parsed"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/qcpin"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/tcvr00"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/rinex"
)

const (
	rawDir      = "/Volumes/DunbarSSD/Project/SeafloorGeodesy/SFGMain/cascadia-gorda/GCC1/2022_A_1065/raw"
	icebergRoot = "/Volumes/DunbarSSD/Project/SeafloorGeodesy/SFGMain/iceberg"
)

var scope = edid.Scope{Network: "cascadia-gorda", Station: "GCC1", Campaign: "2022_A_1065"}

// target is one catalog the run writes to and reads from.
type target struct {
	name   string
	cfg    iceberg.Config
	prefix string
}

var targets = []target{
	{name: "local", cfg: iceberg.LocalConfig(icebergRoot)},
	{name: "glue", cfg: iceberg.GlueConfig("s3://test-sfg-api/sfg-dev"), prefix: "dev2_"},
}

func main() {
	doIngest := flag.Bool("ingest", true, "parse the raw files into the catalogs before writing RINEX")
	flag.Parse()
	ctx := context.Background()
	for _, t := range targets {
		if !*doIngest {
			break
		}
		if err := ingest(ctx, t); err != nil {
			log.Fatalf("%s ingest: %v", t.name, err)
		}
	}
	for _, t := range targets {
		if err := writeRINEX(ctx, t); err != nil {
			log.Fatalf("%s rinex: %v", t.name, err)
		}
	}
}

// ingest parses the campaign's raw files into the Level 0 tables, creating
// missing tables. It uses no registry: each file's type comes from its name,
// and ingestFile calls that type's format-package parse functions and builds
// their rows with the table definitions directly. Each write is one snapshot
// replacing the file's streams' rows over its time span, so re-running does
// not duplicate rows. A (file, table) that fails is logged and the run goes
// on; ingest returns an error at the end if any failed.
func ingest(ctx context.Context, t target) error {
	log.Printf("== %s: ingest %s", t.name, rawDir)

	// 1. The raw files: everything in the raw directory, plus the QC PIN
	// files, which are unpacked beside it under qc/<dir>/.
	paths, err := filepath.Glob(filepath.Join(rawDir, "*"))
	if err != nil {
		return err
	}
	pins, err := filepath.Glob(filepath.Join(rawDir, "..", "qc", "*", "*.pin"))
	if err != nil {
		return err
	}
	paths = append(paths, pins...)

	// 2. Connect to the catalog, creating every Level 0 table that is missing
	// (and adding new optional columns to existing ones).
	w, err := iceberg.New(ctx, t.cfg, earthscope.SFG.Only(earthscope.GNSSA_L0.Refs()...),
		iceberg.Create(), iceberg.DatabasePrefix(t.prefix))
	if err != nil {
		return err
	}
	defer w.Close()

	// 3. Parse and write each file. Directories, the "._" AppleDouble files
	// macOS writes on non-Mac volumes, and names of no known type are skipped.
	var failed int
	for _, path := range paths {
		name := filepath.Base(path)
		if strings.HasPrefix(name, "._") {
			continue
		}
		if fi, err := os.Stat(path); err != nil || fi.IsDir() {
			continue
		}
		ft := fileType(path)
		if ft == "" {
			log.Printf("    skip %s: unknown file type", name)
			continue
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		// The file's path and SHA-256 go into the snapshot summary of every
		// table it is written to.
		src, err := storage.HashFile(path)
		if err != nil {
			log.Printf("    FAILED %s: %v", name, err)
			failed++
			continue
		}
		for _, err := range ingestFile(ctx, w, ft, src) {
			log.Printf("    FAILED %s: %v", name, err)
			failed++
		}
	}
	if err := w.Close(); err != nil {
		return fmt.Errorf("closing catalog: %w", err)
	}
	if failed > 0 {
		return fmt.Errorf("%d (file, table) writes failed", failed)
	}
	return nil
}

// fileType is the file type whose name pattern matches path's base name, or
// "" if none does.
func fileType(path string) string {
	for ft, pattern := range fileparse.Patterns {
		if ok, _ := filepath.Match(pattern, filepath.Base(path)); ok {
			return ft
		}
	}
	return ""
}

// ingestFile writes the raw file src, of file type ft, into each Level 0
// table its type feeds: one load per (format-package parse function, table
// definition). It returns one error per table that failed.
func ingestFile(ctx context.Context, w *iceberg.Iceberg, ft string, src storage.SourceFile) []error {
	var errs []error
	add := func(err error) {
		if err != nil {
			errs = append(errs, err)
		}
	}
	parse := func(f func(string) (parsed.ParseResults, error)) parsed.ParseResults {
		res, err := f(src.Path)
		add(err)
		return res
	}
	switch ft {
	case earthscope.FileTypeNOV000:
		res := parse(nov000.Parse)
		add(load(ctx, w, src, earthscope.GNSSObsTable, res))
		add(load(ctx, w, src, earthscope.INSPVATable, res))
		add(load(ctx, w, src, earthscope.INSSTDEVTable, res))
	case earthscope.FileTypeNOV770:
		add(load(ctx, w, src, earthscope.GNSSObsTable, parse(nov770.Parse)))
	case earthscope.FileTypeDFOP00:
		res := parse(dfop00.Parse)
		add(load(ctx, w, src, earthscope.TWTTTable, res))
		add(load(ctx, w, src, earthscope.INSPVATable, res))
		add(load(ctx, w, src, earthscope.CommunityStandardTable, res))
	case earthscope.FileTypeGNSS00:
		res := parse(gnss00.Parse)
		add(load(ctx, w, src, earthscope.GNSSAntennaPositionsTable, res))
		add(load(ctx, w, src, earthscope.GNSSSatellitesInViewTable, res))
		add(load(ctx, w, src, earthscope.GNSSDOPTable, res))
		add(load(ctx, w, src, earthscope.GNSSCourseSpeedTable, res))
	case earthscope.FileTypeTCVR00:
		res := parse(tcvr00.Parse)
		add(load(ctx, w, src, earthscope.TransceiverInterrogationsTable, res))
		add(load(ctx, w, src, earthscope.TransceiverRangesTable, res))
		add(load(ctx, w, src, earthscope.TransceiverSettingsTable, res))
	case earthscope.FileTypeAHRS00:
		add(load(ctx, w, src, earthscope.AttitudeAHRSTable, parse(ahrs00.Parse)))
	case earthscope.FileTypeQCPIN:
		res := parse(qcpin.Parse)
		add(load(ctx, w, src, earthscope.TWTTTable, res))
		add(load(ctx, w, src, earthscope.AttitudeAHRSTable, res))
		add(load(ctx, w, src, earthscope.GNSSAntennaPositionsTable, res))
		add(load(ctx, w, src, earthscope.GNSSObsTable, res))
	case earthscope.FileTypeCTD:
		add(load(ctx, w, src, earthscope.SoundSpeedTable, parse(ctd.ParseCTD)))
	case earthscope.FileTypeSEABIRD:
		add(load(ctx, w, src, earthscope.SoundSpeedTable, parse(ctd.ParseSeabird)))
	default:
		add(fmt.Errorf("no parse functions for file type %s", ft))
	}
	return errs
}

// load writes the rows of table t's row type in res, the parsed file src, to
// t's Level 0 table:
//
//   - res holds every log source of the file, each row carrying its log
//     source;
//   - t.Build turns the rows into Arrow, stamping stream_edid as
//     edid.Stream(scope, row's log source);
//   - w.Write validates the rows against t, then replaces their streams'
//     rows over their time span in one commit. No rows writes nothing.
func load[R parsed.Row](ctx context.Context, w *iceberg.Iceberg, src storage.SourceFile,
	t schema.Table[R], res parsed.ParseResults) error {
	def := t.Def()
	tbl, err := t.Build(parsed.Rows[R](res, edid.AllLogSources), scope)
	if err != nil {
		return fmt.Errorf("%s: build: %w", def.Name, err)
	}
	defer tbl.Release()
	ref := earthscope.GNSSA_L0.Ref(def)
	outs, err := w.Write(ctx, storage.Batch{Ref: ref, Table: tbl, Source: &src})
	if err != nil {
		return fmt.Errorf("%s: write: %w", def.Name, err)
	}
	for _, o := range outs {
		log.Printf("    %-40s %12d rows  <- %s", o.Path, o.Rows, filepath.Base(src.Path))
	}
	return nil
}

// writeRINEX writes the daily RINEX files of every gnss_observations stream
// in scope to outRoot/<target>/<fileType>_<logSource>.
func writeRINEX(ctx context.Context, t target) error {
	rdr, err := iceberg.New(ctx, t.cfg, earthscope.SFG.Only(earthscope.L0GNSSObs), iceberg.DatabasePrefix(t.prefix))
	if err != nil {
		return err
	}
	defer rdr.Close()

	streams, err := uniqueStreams(ctx, rdr)
	if err != nil {
		return err
	}
	log.Printf("== %s: %d unique streams", t.name, len(streams))

	settings := gnssrinex.NewSettings()
	settings.MarkerName = scope.Station
	for _, ls := range streams {
		out := filepath.Join(outRoot, t.name, ls.FileType+"_"+ls.Name)
		if err := os.MkdirAll(out, 0o755); err != nil {
			return err
		}
		log.Printf("  rinex %s -> %s", edid.Stream(scope, ls), out)
		w := rinex.NewWriter(out, settings, 0)
		sel := storage.Selection{Scope: scope, Tables: []schema.TableRef{earthscope.L0GNSSObs},
			LogSources: []edid.LogSource{ls}}
		res, err := convert.Run(ctx, rdr, w, sel)
		if conflict := w.Conflict(); errors.Is(conflict, rinex.ErrMultipleStreams) {
			return conflict
		}
		report(res)
		if code := convert.ExitCode(res, err); code != convert.ExitOK {
			return fmt.Errorf("%s: exit code %d: %v", ls, code, err)
		}
	}
	return nil
}

// uniqueStreams reads the stream_edid column of gnss_observations in scope
// and returns its distinct log sources, sorted.
func uniqueStreams(ctx context.Context, rdr *iceberg.Iceberg) ([]edid.LogSource, error) {
	seen := map[string]bool{}
	sel := storage.Selection{Scope: scope, Tables: []schema.TableRef{earthscope.L0GNSSObs},
		Columns: []string{schema.StreamEDID}}
	err := rdr.Read(ctx, sel, func(b storage.Batch) error {
		if b.Err != nil {
			return b.Err
		}
		defer b.Table.Release()
		idx := b.Table.Schema().FieldIndices(schema.StreamEDID)
		if len(idx) != 1 {
			return fmt.Errorf("%s: no %s column", b.Ref, schema.StreamEDID)
		}
		for _, chunk := range b.Table.Column(idx[0]).Data().Chunks() {
			col := chunk.(*array.String)
			for i := range col.Len() {
				seen[col.Value(i)] = true
			}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	var streams []edid.LogSource
	for id := range seen {
		f, ok := edid.Split(id)
		if !ok {
			return nil, fmt.Errorf("stream_edid %q: want net.sta.camp.type.log", id)
		}
		streams = append(streams, edid.LogSource{FileType: f[3], Name: f[4]})
	}
	slices.SortFunc(streams, func(a, b edid.LogSource) int { return strings.Compare(a.String(), b.String()) })
	return streams, nil
}

func report(res *convert.Result) {
	if res == nil {
		return
	}
	for _, o := range res.Outputs {
		log.Printf("    %-40s %12d rows  %s", o.Table, o.Rows, o.Path)
	}
	for _, e := range res.Errors {
		log.Printf("    FAILED %s %s: %s", e.Stage, e.Subject, e.Message)
	}
}
