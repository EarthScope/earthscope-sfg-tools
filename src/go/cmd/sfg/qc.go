package main

import (
	"compress/gzip"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/spf13/pflag"
	"gitlab.com/earthscope/gnsstools/compress/crinex"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/rinexqc"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/files"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
)

const qcHelp = "The QC of a RINEX file comes in two forms. report is the full report of one file (header, epoch " +
	"summary, per-satellite multipath and SNR, slip counts, every data gap), written as " +
	"[<file-prefix>_]<RINEX name>.qc.json, or .qc.txt with --report-format text. table is the same checks as " +
	"rows of the rinex_qc table, one per file and satellite, all the files of the run in one table file named as " +
	"sfg export names it; catalog writes those rows into the rinex_qc table of a catalog's Level 1 database, where " +
	"checking a file again replaces its rows. both is report,table. The rows' stream is " +
	"NET.STA.CAMP.RINEXQC.FILE_TYPE.NAME, so table and catalog need the scope and the log source the RINEX was " +
	"written from; neither is ever read from a file name. Each file is checked once, whatever is written."

// qcPlan is what to write of the QC of RINEX files, as checked flags.
type qcPlan struct {
	report, table, catalog bool
	reportFormat           string // json or text
	tableFormat            string // files.Parquet, files.CSV or files.Arrow
	stdout                 bool   // the table as an Arrow stream on standard output, not a file
	outDir                 string // "" puts each report beside its RINEX file
	prefix                 string
	scope                  fileid.Scope     // table and catalog
	logSource              fileid.LogSource // table and catalog: the stream the RINEX was written from
	cfg                    iceberg.Config   // catalog
	database               string           // catalog: the database, as the catalog names it
}

// qcFlags adds the flags of QC output that rinex qc and rinex export share.
func qcFlags(f *pflag.FlagSet) {
	f.String("report-format", "json", "QC report format: json or text")
	f.String("table-format", string(files.Parquet), "format of the rinex_qc table file: parquet, csv or arrow")
}

// newQCPlan checks the QC outputs q asks for, of RINEX written from the
// stream logSource of scope (zero when the caller learns it later), with
// files in dir ("" beside each RINEX file, "-" the table as an Arrow stream
// on standard output) named with prefix. Every error is a usage error.
func newQCPlan(q QCSink, scope fileid.Scope, logSource fileid.LogSource, dir, prefix string) (*qcPlan, error) {
	p := &qcPlan{
		scope: scope, logSource: logSource, prefix: prefix, outDir: dir,
		reportFormat: q.ReportFormat, tableFormat: q.TableFormat,
	}
	if p.stdout = dir == "-"; p.stdout {
		p.outDir = ""
	}
	for _, o := range q.Output {
		switch o {
		case "report":
			p.report = true
		case "table":
			p.table = true
		case "catalog":
			p.catalog = true
		default:
			return nil, usagef("QC output %q: want report, table or catalog", o)
		}
	}
	if len(q.Output) == 0 {
		return nil, usagef("QC needs an output: report, table or catalog")
	}
	if p.reportFormat != "json" && p.reportFormat != "text" {
		return nil, usagef("--report-format %q: want json or text", p.reportFormat)
	}
	if !slices.Contains([]files.Format{files.Parquet, files.CSV, files.Arrow}, files.Format(p.tableFormat)) {
		return nil, usagef("--table-format %q: want %s, %s or %s", p.tableFormat, files.Parquet, files.CSV, files.Arrow)
	}
	if err := checkPrefix(prefix); err != nil {
		return nil, err
	}
	if (p.table || p.catalog) && scope.Campaign == "" {
		return nil, usagef("QC rows (table, catalog) need --scope NET/STA/CAMP: it is in every row's stream")
	}
	if p.stdout && !p.table {
		return nil, usagef("--stdout writes the rinex_qc table as an Arrow stream: ask for the table (--output table)")
	}
	if p.table && !p.stdout && p.outDir == "" {
		return nil, usagef("the rinex_qc table file needs --out-dir")
	}
	if !p.catalog {
		if q.Catalog != nil {
			return nil, usagef("a catalog is where QC output catalog writes: ask for it, or leave the catalog out")
		}
		return p, nil
	}
	cfg, db, err := q.Catalog.config()
	if err != nil {
		return nil, err
	}
	if db.Name != earthscope.L1RinexQC.Database {
		return nil, usagef("database %s holds %s tables, which have no rinex_qc: give a %s database", q.Catalog.Database, db.Name, earthscope.L1RinexQC.Database)
	}
	p.cfg, p.database = cfg, q.Catalog.Database
	return p, nil
}

// qcRows is a Reader of rinex_qc batches already made, one per RINEX file.
type qcRows []storage.Batch

func (qcRows) Tables() []schema.TableRef { return []schema.TableRef{earthscope.L1RinexQC} }

func (r qcRows) Read(_ context.Context, _ storage.Selection, yield func(storage.Batch) error) error {
	for _, b := range r {
		b.Table.Retain() // the taker releases it
		if err := yield(b); err != nil {
			return err
		}
	}
	return nil
}

// run checks each RINEX file of paths once and writes what q asks for,
// adding the reports, outputs and errors to res; with inputs it also lists
// each file as an input of res. A file that fails is reported and the rest
// are still checked. It returns an error only when nothing was checked.
func (q *qcPlan) run(ctx context.Context, paths []string, res *convert.Result, inputs bool) error {
	var rows qcRows
	defer func() {
		for _, b := range rows {
			b.Table.Release()
		}
	}()
	var first error
	checked := 0
	for _, path := range paths {
		batch, err := q.check(path, res)
		if err != nil {
			res.AddError("qc", path, err)
			if first == nil {
				first = err
			}
			if inputs {
				res.Inputs = append(res.Inputs, convert.Input{Path: path, Type: "RINEX", Status: "failed", Error: err.Error()})
			}
			continue
		}
		checked++
		if inputs {
			res.Inputs = append(res.Inputs, convert.Input{Path: path, Type: "RINEX", Status: "ok"})
		}
		if batch != nil {
			rows = append(rows, *batch)
		}
	}
	if checked == 0 {
		return first
	}
	sel := storage.Selection{Scope: q.scope, Tables: rows.Tables()}
	write := func(what string, w storage.Writer) {
		sub, err := convert.Run(ctx, rows, w, sel)
		if sub == nil {
			res.AddError("sink", what, err)
			return
		}
		res.Outputs = append(res.Outputs, sub.Outputs...)
		res.Errors = append(res.Errors, sub.Errors...)
		if len(res.Streams) == 0 || !q.table || what != "catalog" { // one listing of the rows, not one per sink
			res.Streams = append(res.Streams, sub.Streams...)
		}
	}
	if q.table {
		var w storage.Writer
		if q.stdout {
			empty, err := emptySchema(earthscope.L1RinexQC, nil)
			if err != nil {
				return err
			}
			w = files.NewStreamWriter(os.Stdout, empty)
		} else {
			fw, err := files.NewWriter(q.outDir, files.Format(q.tableFormat), files.Named(q.scope, q.prefix))
			if err != nil {
				return err
			}
			w = fw
		}
		write("table", w)
	}
	if q.catalog {
		def := earthscope.SFG.Only(earthscope.L1RinexQC)
		ice, err := iceberg.New(ctx, q.cfg, def, iceberg.Create())
		if err != nil {
			res.AddError("sink", q.cfg.Name+":"+q.database, err)
			return nil
		}
		write("catalog", iceberg.NewAdapter(ice, def))
	}
	return nil
}

// check analyses the RINEX file at path, adds its report to res.QC, writes
// the report file if asked, and returns its rinex_qc rows if rows are asked
// for.
func (q *qcPlan) check(path string, res *convert.Result) (*storage.Batch, error) {
	rep, err := rinexqc.Analyze(path, rinexqc.Options{})
	if err != nil {
		return nil, err
	}
	res.QC = append(res.QC, rep)
	if q.report {
		ext, body := ".qc.txt", []byte(rep.String())
		if q.reportFormat == "json" {
			if body, err = json.MarshalIndent(rep, "", "  "); err != nil {
				return nil, fmt.Errorf("writing the report: %w", err)
			}
			ext, body = ".qc.json", append(body, '\n')
		}
		out := rinexPath(path, ext, q.prefix, q.outDir)
		if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
			return nil, err
		}
		if err := os.WriteFile(out, body, 0o644); err != nil {
			return nil, err
		}
		res.Outputs = append(res.Outputs, convert.Output{Kind: "file", Path: out, Bytes: int64(len(body))})
	}
	if !q.table && !q.catalog {
		return nil, nil
	}
	// The product's stream names the stream the RINEX was written from:
	// NET.STA.CAMP.RINEXQC.<file type>.<log type>.
	stream := fileid.LogSource{FileType: fileid.ProductRINEXQC, LogType: fileid.LogType(q.logSource.String())}
	qc := rinexqc.Rows(rep)
	anys := make([]any, len(qc))
	for i := range qc {
		qc[i].LogSource = stream
		anys[i] = qc[i]
	}
	tbl, err := earthscope.L1RinexQC.Def.BuildAny(anys, q.scope)
	if err != nil {
		return nil, err
	}
	src, err := storage.HashFile(path)
	if err != nil {
		tbl.Release()
		return nil, err
	}
	src.FileType = string(fileid.ProductRINEXQC)
	return &storage.Batch{Ref: earthscope.L1RinexQC, Table: tbl, Source: &src}, nil
}

// rinexPath is where a file made from the RINEX file at in goes: its name
// without .gz and without .rnx or .crx (or, failing those, its last
// extension), with ext added and prefix put in front, in dir (in's directory
// when empty).
func rinexPath(in, ext, prefix, dir string) string {
	name := strings.TrimSuffix(filepath.Base(in), ".gz")
	if stem, ok := strings.CutSuffix(name, ".rnx"); ok {
		name = stem
	} else if stem, ok := strings.CutSuffix(name, ".crx"); ok {
		name = stem
	} else {
		name = strings.TrimSuffix(name, filepath.Ext(name))
	}
	name += ext
	if prefix != "" {
		name = prefix + "_" + name
	}
	if dir == "" {
		dir = filepath.Dir(in)
	}
	return filepath.Join(dir, name)
}

// compressRINEX replaces the RINEX file of out with its Hatanaka-compressed
// (.crx), gzipped (.rnx.gz) or both (.crx.gz) form, and points out at it.
func compressRINEX(out *convert.Output, hatanaka, gz bool) error {
	src := out.Path
	dst := src + ".gz"
	var err error
	if hatanaka {
		dst = strings.TrimSuffix(src, ".rnx") + ".crx"
		if gz {
			dst += ".gz"
		}
		err = crinex.CrinexCompress(src, dst, gz)
	} else {
		err = gzipFile(src, dst)
	}
	if err != nil {
		os.Remove(dst)
		return err
	}
	if err := os.Remove(src); err != nil {
		return err
	}
	out.Path = dst
	if info, err := os.Stat(dst); err == nil {
		out.Bytes = info.Size()
	}
	return nil
}

func gzipFile(src, dst string) (err error) {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	zw := gzip.NewWriter(f)
	_, err = io.Copy(zw, in)
	return errors.Join(err, zw.Close(), f.Close())
}
