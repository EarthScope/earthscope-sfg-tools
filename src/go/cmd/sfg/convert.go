package main

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
)

var convertCmd = &cobra.Command{
	Use:   "convert (--to-crinex [--gzip] | --to-rinex) [--out-dir DIR | --stdout] FILE...",
	Short: "Convert RINEX observation files to Hatanaka-compressed CRINEX, or back",
	Long: "Convert each file: --to-crinex Hatanaka-compresses RINEX observation text (--gzip also gzips " +
		"it), and --to-rinex (-d) decompresses CRINEX. A .gz input is read as gzip. With neither, the " +
		"direction is told by the files' names (.crx to RINEX, .rnx to CRINEX), unless --strict.\n\n" +
		"Each output keeps its input's name with the extension swapped (.rnx to .crx or back; any other " +
		"name keeps its stem and gets the new extension), .gz added or removed, and --file-prefix put in " +
		"front, joined with '_'. It is written beside its input, or in --out-dir. --stdout writes the one " +
		"file given to standard output instead; --result must then name a file. A file that fails is " +
		"reported and the rest are still converted.\n\n" + exitCodes,
	Args:         cobra.MinimumNArgs(1),
	RunE:         reported(resolveConvert),
	SilenceUsage: true,
}

func init() {
	f := convertCmd.Flags()
	f.Bool("to-crinex", false, "Hatanaka-compress RINEX to CRINEX")
	f.BoolP("to-rinex", "d", false, "decompress CRINEX to RINEX")
	f.BoolP("gzip", "z", false, "with --to-crinex: gzip the output (.crx.gz)")
	f.String("out-dir", "", "directory the converted files go in, created if needed (default: beside each input)")
	f.Bool("stdout", false, "write the one converted file to standard output")
	f.String("file-prefix", "", "put before every output file's name, joined with '_' (letters, digits, '.' and '-')")
	rootCmd.AddCommand(convertCmd)
}

func resolveConvert(cmd *cobra.Command, paths []string) (Job, []convert.Inferred, error) {
	f := cmd.Flags()
	j := Job{APIVersion: apiVersion, Source: Source{Kind: KindRINEX, Paths: paths}}
	var inferred []convert.Inferred
	toCrinex, _ := f.GetBool("to-crinex")
	toRinex, _ := f.GetBool("to-rinex")
	gz, _ := f.GetBool("gzip")
	stdout, _ := f.GetBool("stdout")
	if toCrinex && toRinex {
		return j, nil, usagef("give --to-crinex or --to-rinex (one of the two)")
	}
	if !toCrinex && !toRinex { // by the files' names
		crx := func(p string) bool { return strings.HasSuffix(strings.TrimSuffix(p, ".gz"), ".crx") }
		rnx := func(p string) bool { return strings.HasSuffix(strings.TrimSuffix(p, ".gz"), ".rnx") }
		switch {
		case !slices.ContainsFunc(paths, func(p string) bool { return !crx(p) }):
			toRinex = true
			inferred = append(inferred, convert.Inferred{Flag: "--to-rinex", Value: "true", From: "the files' .crx names"})
		case !slices.ContainsFunc(paths, func(p string) bool { return !rnx(p) }):
			toCrinex = true
			inferred = append(inferred, convert.Inferred{Flag: "--to-crinex", Value: "true", From: "the files' .rnx names"})
		default:
			return j, nil, usagef("give --to-crinex or --to-rinex: the files' names (.rnx, .crx) don't all say which")
		}
	}
	rs := &RinexSink{Compression: "none"}
	switch {
	case gz && toRinex:
		return j, nil, usagef("--gzip applies to --to-crinex")
	case toCrinex && gz:
		rs.Compression = "crx.gz"
	case toCrinex:
		rs.Compression = "crx"
	}
	j.Sink = Sink{Kind: KindRINEX, Dir: text(f)("out-dir"), Prefix: text(f)("file-prefix"), Rinex: rs}
	if stdout {
		if j.Sink.Dir != "" {
			return j, nil, usagef("--stdout writes one file to standard output: give one file, and no --out-dir or --file-prefix")
		}
		j.Sink.Dir = "-"
	}
	return j, inferred, nil
}
