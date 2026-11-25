package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/rinexqc"
)

func runRnxqc(cmd *cobra.Command, args []string) error {
	obsPath := args[0]
	if _, err := os.Stat(obsPath); err != nil {
		return fmt.Errorf("observation file not found: %s", obsPath)
	}

	fmt.Printf("Reading %s...\n", obsPath)
	rep, err := rinexqc.Analyze(obsPath, rinexqc.Options{})
	if err != nil {
		return fmt.Errorf("parsing RINEX OBS: %w", err)
	}

	if len(args) >= 2 {
		navPath := args[1]
		if _, err := os.Stat(navPath); err == nil {
			fmt.Printf("Navigation file provided: %s (currently not required for this QC output)\n", navPath)
		}
	}

	report := rep.String()
	fmt.Print(report)

	reportPath := obsPath + ".S"
	if err := os.WriteFile(reportPath, []byte(report), 0o644); err != nil {
		return fmt.Errorf("writing report: %w", err)
	}
	fmt.Printf("\nReport saved to: %s\n", reportPath)
	return nil
}

var rnxqcCmd = &cobra.Command{
	Use:   "rnxqc <obs_file> [nav_file]",
	Short: "GNSS RINEX observation quality check",
	Args:  cobra.RangeArgs(1, 2),
	RunE:  runRnxqc,
}
