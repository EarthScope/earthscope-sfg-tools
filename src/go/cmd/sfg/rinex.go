package main

import (
	"os"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
)

var rinexCmd = &cobra.Command{
	Use:   "rinex",
	Short: "Write and quality-check RINEX observation files",
}

var rinexExportCmd = &cobra.Command{
	Use:   "export (--catalog CAT --database DB --scope NET/STA/CAMP | FILE...) --out-dir DIR",
	Short: "Write daily RINEX observation files from a catalog or from raw NovAtel files",
	Long: "Read the gnss_observations of one stream and write one RINEX observation file per day in --out-dir, " +
		"named [<file-prefix>_]<RINEX 3 name>; --hatanaka and --gzip compress each (.crx, .rnx.gz, .crx.gz).\n\n" +
		"From raw files: the files given as arguments, all of one file type (NOV000, NOV770 or QCPIN), told by " +
		"their names or by --log-source; --settings is required, and --scope (optional) only names the rows. " +
		"From a catalog: the Level 0 gnss_observations table of --catalog and --database for the full --scope, " +
		"optionally within --start/--end or one --day (GPS time); without --settings the marker name is the " +
		"station. " + catalogHelp + "\n\n" +
		"Epochs are merged, ordered and de-duplicated by time, cycle slips are flagged from the receiver lock " +
		"times, then epochs are optionally decimated with --modulo-ms (slips on dropped epochs carry to the " +
		"next kept one). Logs with no time fix (status UNKNOWN or GPS week 0) are dropped. A RINEX file is one " +
		"antenna's stream: when the files or the scope hold several (NOV770: RANGECMPB, RANGECMP5B, and _1 for " +
		"the second antenna) pick one with --log-source FILE_TYPE.NAME, or the command exits 2 naming the " +
		"streams found and writes nothing.\n\n" +
		"--qc quality-checks each RINEX file written, before it is compressed, and writes its outputs in --out-dir " +
		"too. " + qcHelp + " --qc catalog writes into --qc-database of --qc-catalog (default: the source catalog).\n\n" + exitCodes,
	Args:         cobra.ArbitraryArgs,
	RunE:         reported(resolveRINEXExport),
	SilenceUsage: true,
}

var rinexQCCmd = &cobra.Command{
	Use:   "qc [--output report|table|catalog,...] FILE...",
	Short: "Quality-check RINEX observation files: full reports, rinex_qc rows, or both",
	Long: "Quality-check each RINEX observation file and write what --output asks for (default: report). " + qcHelp + "\n\n" +
		"Reports go beside their RINEX files, or in --out-dir; the table file goes in --out-dir, or with --stdout " +
		"to standard output as one Arrow IPC stream (--result must then name a file). table and catalog need " +
		"--scope and --log-source, and catalog --catalog and --database. " + catalogHelp + " A file that fails is " +
		"reported and the rest are still checked. Nothing is printed on standard output but the stream; the " +
		"Result (--result) holds every full report under qc.\n\n" + exitCodes,
	Args:         cobra.MinimumNArgs(1),
	RunE:         reported(resolveRINEXQC),
	SilenceUsage: true,
}

func init() {
	f := rinexExportCmd.Flags()
	catalogFlags(f)
	f.String("scope", "", "NET/STA/CAMP of the stream (a catalog: required; raw files: names the rows)")
	f.String("log-source", "", "the stream to write, FILE_TYPE.NAME, e.g. NOV770.RANGECMP5B_1 (default: the only one found)")
	f.String("settings", "", "rinex.Settings JSON file for the header: required for raw files; from a catalog the marker defaults to the station")
	f.Int64("modulo-ms", 0, "decimation interval in milliseconds, e.g. 1000 for 1 Hz, 15000 for 15 s; 0 keeps every epoch")
	f.String("out-dir", "", "directory the RINEX files go in, created if needed")
	f.String("file-prefix", "", "put before every output file's name, joined with '_' (letters, digits, '.' and '-')")
	f.Bool("hatanaka", false, "Hatanaka-compress each RINEX file (.crx)")
	f.BoolP("gzip", "z", false, "gzip each RINEX file (.rnx.gz, or .crx.gz with --hatanaka)")
	f.StringSlice("qc", nil, "quality-check each RINEX file written: --qc=report (also a bare --qc), table, catalog or both, comma-separated")
	f.Lookup("qc").NoOptDefVal = "report"
	f.String("qc-catalog", "", "with --qc catalog: the catalog whose rinex_qc table gets the rows (default: the source --catalog, else the default catalog)")
	f.String("qc-database", "", "with --qc catalog: its Level 1 database, by the name it has there")
	qcFlags(f)
	windowFlags(f)

	f = rinexQCCmd.Flags()
	f.StringSlice("output", nil, "what to write: report (the default), table, catalog or both, comma-separated")
	catalogFlags(f)
	f.String("scope", "", "NET/STA/CAMP of the stream the RINEX was written from (table, catalog)")
	f.String("log-source", "", "the stream the RINEX was written from, FILE_TYPE.NAME, e.g. NOV770.RANGECMP5B (table, catalog)")
	f.String("out-dir", "", "directory for the reports (default: beside each RINEX file) and the table file, created if needed")
	f.Bool("stdout", false, "write the rinex_qc table as an Arrow IPC stream on standard output instead of a file")
	f.String("file-prefix", "", "put before every output file's name, joined with '_' (letters, digits, '.' and '-')")
	qcFlags(f)
	rinexCmd.AddCommand(rinexExportCmd, rinexQCCmd)
	rootCmd.AddCommand(rinexCmd)
}

func resolveRINEXExport(cmd *cobra.Command, paths []string) (Job, []convert.Inferred, error) {
	f := cmd.Flags()
	get := text(f)
	j := Job{APIVersion: apiVersion}
	var inferred []convert.Inferred
	if err := required(f, "out-dir"); err != nil {
		return j, nil, err
	}
	if err := splitCatalog(f); err != nil {
		return j, nil, err
	}
	fromCatalog := f.Changed("catalog") || f.Changed("database")
	if fromCatalog == (len(paths) > 0) {
		return j, nil, usagef("give raw files to read, or --catalog and --database to read a catalog (one of the two)")
	}
	j.Select.Scope = get("scope")
	if fromCatalog {
		if !f.Changed("scope") {
			return j, nil, usagef("reading a catalog needs --scope NET/STA/CAMP")
		}
		cat, err := catalogBlock(get, "catalog", "database", &inferred)
		if err != nil {
			return j, nil, err
		}
		j.Source = Source{Kind: KindIceberg, Catalog: cat}
	} else {
		j.Source = Source{Kind: KindRaw, Paths: paths}
		if !f.Changed("scope") {
			j.Select.Scope = noScope.Network + "/" + noScope.Station + "/" + noScope.Campaign
			inferred = append(inferred, convert.Inferred{Flag: "--scope", Value: j.Select.Scope, From: "a placeholder: RINEX from raw files never shows the scope"})
		}
	}
	if v := get("log-source"); v != "" {
		j.Select.LogSources = []string{v}
	}
	var err error
	if j.Select.Window, err = readWindow(f); err != nil {
		return j, nil, err
	}
	rs := &RinexSink{Settings: get("settings"), Compression: "none"}
	rs.ModuloMS, _ = f.GetInt64("modulo-ms")
	hatanaka, _ := f.GetBool("hatanaka")
	gz, _ := f.GetBool("gzip")
	switch {
	case hatanaka && gz:
		rs.Compression = "crx.gz"
	case hatanaka:
		rs.Compression = "crx"
	case gz:
		rs.Compression = "gz"
	}
	j.Sink = Sink{Kind: KindRINEX, Dir: get("out-dir"), Prefix: get("file-prefix"), Rinex: rs}

	given, _ := f.GetStringSlice("qc")
	if len(given) == 0 {
		if f.Changed("qc-catalog") || f.Changed("qc-database") {
			return j, nil, usagef("--qc-catalog and --qc-database name where --qc=catalog writes: ask for it, or leave them out")
		}
		return j, inferred, nil
	}
	// A bare --qc is report, so "--qc table" leaves "table" among the files.
	for _, p := range paths {
		if _, statErr := os.Stat(p); statErr != nil && slices.Contains([]string{"report", "table", "catalog", "both"}, strings.Split(p, ",")[0]) {
			return j, nil, usagef("--qc %s: join the value with '=', --qc=%s (a bare --qc is --qc=report)", p, p)
		}
	}
	outputs, err := qcOutputs(given)
	if err != nil {
		return j, nil, err
	}
	rs.QC = &QCSink{Output: outputs, ReportFormat: get("report-format"), TableFormat: get("table-format")}
	switch {
	case slices.Contains(outputs, "catalog"):
		// The source catalog is where the rows go unless --qc-catalog names another.
		if !f.Changed("qc-catalog") && fromCatalog {
			_ = f.Set("qc-catalog", j.Source.Catalog.Name)
			inferred = append(inferred, convert.Inferred{Flag: "--qc-catalog", Value: j.Source.Catalog.Name, From: "--catalog"})
		}
		if rs.QC.Catalog, err = catalogBlock(get, "qc-catalog", "qc-database", &inferred); err != nil {
			return j, nil, err
		}
	case f.Changed("qc-catalog") || f.Changed("qc-database"):
		return j, nil, usagef("--qc-catalog and --qc-database name where --qc=catalog writes: ask for it, or leave them out")
	}
	return j, inferred, nil
}

func resolveRINEXQC(cmd *cobra.Command, paths []string) (Job, []convert.Inferred, error) {
	f := cmd.Flags()
	get := text(f)
	j := Job{APIVersion: apiVersion, Source: Source{Kind: KindRINEX, Paths: paths}}
	var inferred []convert.Inferred
	given, _ := f.GetStringSlice("output")
	if len(given) == 0 {
		given = []string{"report"}
	}
	outputs, err := qcOutputs(given)
	if err != nil {
		return j, nil, err
	}
	if err := splitCatalog(f); err != nil {
		return j, nil, err
	}
	qc := &QCSink{Output: outputs, ReportFormat: get("report-format"), TableFormat: get("table-format"), LogSource: get("log-source")}
	switch {
	case slices.Contains(outputs, "catalog"):
		if qc.Catalog, err = catalogBlock(get, "catalog", "database", &inferred); err != nil {
			return j, nil, err
		}
	case f.Changed("catalog") || f.Changed("database"):
		return j, nil, usagef("--catalog and --database name where --output catalog writes: ask for it, or leave them out")
	}
	j.Select.Scope = get("scope")
	j.Sink = Sink{Kind: KindQC, Dir: get("out-dir"), Prefix: get("file-prefix"), QC: qc}
	if stdout, _ := f.GetBool("stdout"); stdout {
		if j.Sink.Dir != "" && !slices.Contains(outputs, "report") {
			return j, nil, usagef("--stdout writes the rinex_qc table to standard output: --out-dir is for the reports")
		}
		// Reports still go beside their files.
		if j.Sink.Dir != "" {
			return j, nil, usagef("--stdout and --out-dir: give one (with --stdout the reports go beside their RINEX files)")
		}
		j.Sink.Dir = "-"
	}
	return j, inferred, nil
}
