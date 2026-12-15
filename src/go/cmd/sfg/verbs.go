package main

import (
	"fmt"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/files"
)

// Each verb fills a Job from its flags and the catalog configuration
// (its resolver), and reported runs it.

const exitCodes = "Exit codes: 0 ok, 1 fatal, 2 usage, 3 partial (some inputs failed)."

const catalogHelp = "--catalog names a catalog of the SFG catalog configuration (--config or $SFG_CONFIG; " +
	"default: its default catalog) and --database one of its databases, by the name it has there. " +
	"--catalog CAT:DB[:TABLE] is shorthand for the separate flags."

var ingestCmd = &cobra.Command{
	Use:   "ingest --catalog CAT --database DB --scope NET/STA/CAMP FILE|GLOB|DIR... | --stdin",
	Short: "Write raw files, Level 1/2 files, or an Arrow stream into a catalog's database",
	Long: "Write rows into the tables of a catalog's database, creating missing tables, every row of " +
		"--scope NET/STA/CAMP. " + catalogHelp + "\n\n" +
		"A Level 0 database (schema gnssa_l0) takes raw instrument files, parsed and stamped with --scope. " +
		"Each file's type is told by its name (e.g. *NOV000.bin, *DFOP00.raw, *.pin); a named file that " +
		"matches no type is listed as skipped, and a directory is searched recursively for matching files. " +
		"--file-type limits the types read, --table the tables written, and --log-source FILE_TYPE.NAME " +
		"(e.g. NOV770.RANGECMP5B_1) the streams kept.\n\n" +
		"A database above Level 0 (schema gnssa_l1 or gnssa_l2) takes exactly one --table. For a table a " +
		"parser writes, every named file is parsed by it, and a directory gives the files matching its " +
		"pattern: gnss_antenna_positions_ppp reads PRIDE kin files (kin_*, WRMS from the res_* file beside " +
		"each) and rinex_qc quality-checks RINEX 3 observation files (*O.rnx); their rows are stamped with " +
		"--scope as the PRIDE or RINEXQC product. For any other table, every named file and a directory's " +
		"*.parquet and *.csv files are read as rows of it, and a file with a row whose stream_edid is not " +
		"of --scope fails. --log-source FILE_TYPE.NAME (optional, one) records the Level 0 stream the " +
		"product came from, making each stream_edid NET.STA.CAMP.PRODUCT.FILE_TYPE.NAME, so products of " +
		"different streams (e.g. two antennas) don't replace each other.\n\n" +
		"--stdin (above Level 0, in place of files) reads the one --table's rows as an Arrow IPC stream on " +
		"standard input, e.g. a product computed in Python. The stream must have exactly the table's " +
		"columns, each of its type, in any order (anything else is a usage error, before anything is " +
		"written); no parser runs, whatever the table.\n\n" +
		"Nothing outside the given paths is read. Files are parsed --workers at a time, and each file is " +
		"written as one snapshot that replaces its own streams' rows over its own time span, so re-running " +
		"doesn't add duplicates.\n\n" + exitCodes,
	Args:         cobra.ArbitraryArgs,
	RunE:         reported(resolveIngest),
	SilenceUsage: true,
}

var parseCmd = &cobra.Command{
	Use:   "parse --scope NET/STA/CAMP (--out-dir DIR | --stdout) FILE|GLOB|DIR...",
	Short: "Parse raw files into table files, or one table as an Arrow stream",
	Long: "Parse raw files through the parsers and write their rows, stamped with --scope NET/STA/CAMP, " +
		"as table files in --out-dir, or (--stdout) one table as an Arrow IPC stream on standard output. " +
		"Nothing touches a catalog.\n\n" +
		"Each file's type is told by its name; a named file that matches no type is listed as skipped, and " +
		"a directory is searched recursively for matching files. Several --file-type limit the types read; " +
		"exactly one reads every named file as that type, whatever its name. Besides the raw instrument " +
		"types, PRIDE reads PRIDE kin files and RINEXQC quality-checks RINEX 3 observation files. " +
		"--table picks tables (default: every table the types feed) and --log-source FILE_TYPE.NAME the " +
		"streams kept. A file that fails to parse is reported and skipped.\n\n" +
		filesHelp + "\n\n" + exitCodes,
	Args:         cobra.ArbitraryArgs,
	RunE:         reported(resolveParse),
	SilenceUsage: true,
}

var exportCmd = &cobra.Command{
	Use:   "export --catalog CAT --database DB --table TABLE --scope NET[/STA[/CAMP]] (--out-dir DIR | --stdout)",
	Short: "Export rows of a catalog's tables to table files, or one table as an Arrow stream",
	Long: "Write the rows --scope selects from each --table of a catalog's database as table files in " +
		"--out-dir, or (--stdout) one table as an Arrow IPC stream on standard output. " + catalogHelp + "\n\n" +
		"--log-source picks streams and needs the full scope: FILE_TYPE.NAME (e.g. NOV770.RANGECMP5B_1) is " +
		"one stream, and a file type alone (NOV770) or, above Level 0, a product (PRIDE) is all of its " +
		"streams. --start/--end bound the table's time column, [start, end), each a date (UTC midnight) or " +
		"an RFC 3339 time; --day D is --start D --end D+1. For gnss_observations that column is GPS time. " +
		"--columns picks columns, in the order given.\n\n" +
		filesHelp + "\n\n" + exitCodes,
	Args:         cobra.NoArgs,
	RunE:         reported(resolveExport),
	SilenceUsage: true,
}

const filesHelp = "Each table is one file, written directly in --out-dir (created if needed) and named " +
	"[<file-prefix>_]<NET>[.<STA>[.<CAMP>]].<table>.<first>-<last>.<format>: the scope as given, and the " +
	"span of the rows written, in UTC to the minute (20250601T0000Z). A Parquet file from parse records " +
	"the raw files its rows came from (path and SHA-256). A file of the same name is replaced; a table " +
	"with no rows writes no file. --stdout writes exactly one --table as an Arrow IPC stream instead, " +
	"which carries the table's schema even with no rows; --result must then name a file."

// A resolver fills a Job from a verb's flags and arguments, and lists the
// values it took from elsewhere than the flags.
type resolver func(cmd *cobra.Command, args []string) (Job, []convert.Inferred, error)

func resolveIngest(cmd *cobra.Command, args []string) (Job, []convert.Inferred, error) {
	f := cmd.Flags()
	j := Job{APIVersion: apiVersion, Exec: execOf(f)}
	var inferred []convert.Inferred
	if err := splitCatalog(f); err != nil {
		return j, nil, err
	}
	if err := required(f, "database", "scope"); err != nil {
		return j, nil, err
	}
	cat, err := catalogBlock(text(f), "catalog", "database", &inferred)
	if err != nil {
		return j, nil, err
	}
	j.Source = Source{Kind: KindRaw, Paths: args, FileTypes: list(f, "file-type")}
	if stdin, _ := f.GetBool("stdin"); stdin {
		j.Source.Kind = KindArrow
	}
	j.Select = Select{Scope: text(f)("scope"), Tables: list(f, "table"), LogSources: list(f, "log-source")}
	j.Sink = Sink{Kind: KindIceberg, Catalog: cat}
	return j, inferred, nil
}

func resolveParse(cmd *cobra.Command, args []string) (Job, []convert.Inferred, error) {
	f := cmd.Flags()
	j := Job{APIVersion: apiVersion, Exec: execOf(f)}
	if err := required(f, "scope"); err != nil {
		return j, nil, err
	}
	j.Source = Source{Kind: KindRaw, Paths: args, FileTypes: list(f, "file-type")}
	if len(j.Source.FileTypes) == 1 { // every named file is of the one type
		j.Source.ReadAs = j.Source.FileTypes[0]
	}
	j.Select = Select{Scope: text(f)("scope"), Tables: list(f, "table"), LogSources: list(f, "log-source")}
	var err error
	j.Sink, err = tableSink(f)
	return j, nil, err
}

func resolveExport(cmd *cobra.Command, _ []string) (Job, []convert.Inferred, error) {
	f := cmd.Flags()
	j := Job{APIVersion: apiVersion}
	var inferred []convert.Inferred
	if err := splitCatalog(f); err != nil {
		return j, nil, err
	}
	if err := required(f, "database", "table", "scope"); err != nil {
		return j, nil, err
	}
	cat, err := catalogBlock(text(f), "catalog", "database", &inferred)
	if err != nil {
		return j, nil, err
	}
	j.Source = Source{Kind: KindIceberg, Catalog: cat}
	j.Select = Select{Scope: text(f)("scope"), Tables: list(f, "table"), LogSources: list(f, "log-source"), Columns: list(f, "columns")}
	if j.Select.Window, err = readWindow(f); err != nil {
		return j, nil, err
	}
	j.Sink, err = tableSink(f)
	return j, inferred, err
}

// text reads f's string flags.
func text(f *pflag.FlagSet) func(string) string {
	return func(name string) string {
		v, _ := f.GetString(name)
		return v
	}
}

// list is f's list flag name; nil when not given.
func list(f *pflag.FlagSet, name string) []string {
	if v, _ := f.GetStringSlice(name); len(v) > 0 {
		return v
	}
	return nil
}

// execOf is the Exec of --workers; nil when it is 0.
func execOf(f *pflag.FlagSet) *Exec {
	if n, _ := f.GetInt("workers"); n != 0 {
		return &Exec{Workers: n}
	}
	return nil
}

// splitCatalog takes the shorthand --catalog CAT:DB[:TABLE] apart into
// --catalog, --database and --table.
func splitCatalog(f *pflag.FlagSet) error {
	cat, _ := f.GetString("catalog")
	parts := strings.Split(cat, ":")
	if len(parts) == 1 {
		return nil
	}
	if len(parts) > 3 || parts[0] == "" || parts[1] == "" {
		return usagef("--catalog %q: want CAT, CAT:DB or CAT:DB:TABLE", cat)
	}
	if f.Changed("database") {
		return usagef("--catalog %s names the database: leave --database out", cat)
	}
	_ = f.Set("catalog", parts[0])
	_ = f.Set("database", parts[1])
	if len(parts) == 3 {
		if f.Lookup("table") == nil || parts[2] == "" {
			return usagef("--catalog %q: this command takes CAT or CAT:DB", cat)
		}
		_ = f.Set("table", parts[2])
	}
	return nil
}

// tableSink is where a parse or export writes: table files in --out-dir, or
// with --stdout one Arrow stream.
func tableSink(f *pflag.FlagSet) (Sink, error) {
	get := text(f)
	s := Sink{Kind: KindFiles, Dir: get("out-dir"), Format: get("format"), Prefix: get("file-prefix")}
	stdout, _ := f.GetBool("stdout")
	switch {
	case !stdout:
		return s, nil
	case f.Changed("out-dir") || f.Changed("file-prefix"):
		return s, usagef("--stdout writes one Arrow stream: it takes no --out-dir or --file-prefix")
	case f.Changed("format") && s.Format != string(files.Arrow):
		return s, usagef("--stdout writes an Arrow stream: --format %s doesn't apply", s.Format)
	}
	return Sink{Kind: KindArrow}, nil
}

// readWindow reads --start, --end and --day as a Window; nil when none is
// given.
func readWindow(f *pflag.FlagSet) (*Window, error) {
	var start, end time.Time
	var err error
	for _, b := range []struct {
		flag string
		t    *time.Time
	}{{"start", &start}, {"end", &end}} {
		if v, _ := f.GetString(b.flag); v != "" {
			if *b.t, err = parseTime(v); err != nil {
				return nil, usagef("--%s: %w", b.flag, err)
			}
		}
	}
	if day, _ := f.GetString("day"); day != "" {
		if !start.IsZero() || !end.IsZero() {
			return nil, usagef("--day is --start and --end for one day: give it alone")
		}
		if start, err = time.Parse(time.DateOnly, day); err != nil {
			return nil, usagef("--day: %w", err)
		}
		end = start.AddDate(0, 0, 1)
	}
	if start.IsZero() && end.IsZero() {
		return nil, nil
	}
	return &Window{Start: timeString(start), End: timeString(end)}, nil
}

func timeString(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}

// parseTime parses a date (UTC midnight) or an RFC 3339 time.
func parseTime(s string) (time.Time, error) {
	if t, err := time.Parse(time.DateOnly, s); err == nil {
		return t, nil
	}
	return time.Parse(time.RFC3339Nano, s)
}

// required is a usage error naming the flags of names not given.
func required(f *pflag.FlagSet, names ...string) error {
	var missing []string
	for _, n := range names {
		if !f.Changed(n) {
			missing = append(missing, "--"+n)
		}
	}
	if len(missing) > 0 {
		return &convert.UsageError{Err: fmt.Errorf("%s needs %s", f.Name(), strings.Join(missing, ", "))}
	}
	return nil
}

// Flags shared by several verbs, each with one name and meaning everywhere.
func catalogFlags(f *pflag.FlagSet) {
	f.String("catalog", "", "a catalog of the SFG catalog configuration (default: its default catalog); CAT:DB[:TABLE] is shorthand")
	f.String("database", "", "a database of the catalog, by the name it has there, e.g. gnssa_l0 or dev_gnssa_l0")
}

func sinkFlags(f *pflag.FlagSet) {
	f.String("out-dir", "", "directory the table files go in, created if needed")
	f.Bool("stdout", false, "write exactly one --table as an Arrow IPC stream on standard output instead of files")
	f.String("format", string(files.Parquet), "file format: parquet, csv or arrow")
	f.String("file-prefix", "", "put before every output file's name, joined with '_' (letters, digits, '.' and '-')")
}

func windowFlags(f *pflag.FlagSet) {
	f.String("start", "", "earliest time, inclusive: YYYY-MM-DD or RFC 3339")
	f.String("end", "", "latest time, exclusive: YYYY-MM-DD or RFC 3339")
	f.String("day", "", "one day, YYYY-MM-DD: --start that day --end the next")
}

func init() {
	f := ingestCmd.Flags()
	catalogFlags(f)
	f.String("scope", "", "NET/STA/CAMP, stamped on every row")
	f.StringSlice("table", nil, "tables written: Level 0, default every table the files feed; above it, exactly one")
	f.StringSlice("file-type", nil, "Level 0: only these raw file types, e.g. NOV000,DFOP00 (default: every type told by name)")
	f.StringSlice("log-source", nil, "FILE_TYPE.NAME, e.g. DFOP00.INSPVAA: Level 0, only these streams; above it, the one stream the product came from")
	f.Int("workers", 0, "files parsed at once (0 = one per CPU)")
	f.Bool("stdin", false, "above Level 0: read the one --table's rows as an Arrow IPC stream on standard input, in place of files")

	f = parseCmd.Flags()
	f.String("scope", "", "NET/STA/CAMP, stamped on every row")
	f.StringSlice("table", nil, "tables written (default: every table the file types feed)")
	f.StringSlice("file-type", nil, "raw file types or products (PRIDE, RINEXQC) read; exactly one reads every named file as it (default: every type, told by name)")
	f.StringSlice("log-source", nil, "only these streams, FILE_TYPE.NAME, e.g. DFOP00.INSPVAA")
	f.Int("workers", 0, "files parsed at once (0 = one per CPU)")
	sinkFlags(f)

	f = exportCmd.Flags()
	catalogFlags(f)
	f.String("scope", "", "NET[/STA[/CAMP]]")
	f.StringSlice("table", nil, "tables of the database to export")
	f.StringSlice("log-source", nil, "only these streams: FILE_TYPE.NAME, or a file type or product alone (needs the full scope)")
	f.StringSlice("columns", nil, "columns to write, in this order (default: all)")
	windowFlags(f)
	sinkFlags(f)

	rootCmd.AddCommand(ingestCmd, parseCmd, exportCmd)
}
