package main

import (
	"errors"
	"fmt"
	"log/slog"
	"os"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
)

var rootCmd = &cobra.Command{
	Use:   "sfg",
	Short: "EarthScope seafloor geodesy tools",
	Long: "Tools for seafloor geodesy data: parse raw instrument files, ingest them and their Level 1/2 products into an Iceberg catalog, export tables, and write, check and convert RINEX. " +
		"Every verb fills a Job, the document sfg run -f takes and sfg plan shows, and takes --result PATH, a JSON record of the run. " + exitCodes,
	// main prints errors, once.
	SilenceErrors: true,
}

// exitError ends the program with code; the command has already reported
// why.
type exitError struct{ code int }

func (e exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

// aliases are shorthands for flags, accepted on input; help and the recorded
// command line use the long names.
var aliases = map[string]string{
	"nprocs": "workers",
	"dir":    "out-dir",
	"prefix": "file-prefix",
	"id":     "log-source",
}

func init() {
	pf := rootCmd.PersistentFlags()
	pf.String("config", "", "SFG catalog YAML file (default: $SFG_CONFIG)")
	pf.String("result", "", "write a JSON record of the run here, or - for standard output")
	pf.Bool("strict", false, "refuse every value a verb would infer (also SFG_STRICT=1): the default catalog, a RINEX stream, a conversion's direction; the configuration must come from --config")
	pf.Bool("plan", false, "print the verb's Job as YAML and run nothing (see sfg plan)")
	pf.BoolP("verbose", "v", false, "log debug detail")
	rootCmd.PersistentPreRun = func(cmd *cobra.Command, _ []string) {
		if v, _ := cmd.Flags().GetBool("verbose"); v {
			slog.SetLogLoggerLevel(slog.LevelDebug)
		}
	}
	rootCmd.SetGlobalNormalizationFunc(func(_ *pflag.FlagSet, name string) pflag.NormalizedName {
		if long, ok := aliases[name]; ok {
			name = long
		}
		return pflag.NormalizedName(name)
	})
	rootCmd.AddCommand(icebergCmd)
	rootCmd.SetFlagErrorFunc(func(_ *cobra.Command, err error) error {
		return &convert.UsageError{Err: err}
	})
}

func main() {
	err := rootCmd.Execute()
	var exit exitError
	switch {
	case err == nil:
	case errors.As(err, &exit):
		os.Exit(exit.code)
	case errors.Is(err, convert.ErrUsage):
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(convert.ExitUsage)
	default:
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		os.Exit(convert.ExitFatal)
	}
}
