package main

import (
	"fmt"
	"log/slog"

	"github.com/spf13/cobra"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
)

var icebergCmd = &cobra.Command{
	Use:   "iceberg",
	Short: "Create the SFG databases and tables in a catalog",
}

var icebergBuildCmd = &cobra.Command{
	Use:   "build [--catalog CAT] [--database DB...]",
	Short: "Create the SFG databases and tables in a catalog",
	Long: "Create every database and table the SFG catalog definition declares (earthscope.SFG: " +
		"gnssa_l0, gnssa_l1, gnssa_l2), or only those of --database, in a catalog of the SFG catalog " +
		"configuration (--config or $SFG_CONFIG; default: its default catalog). A catalog that names its " +
		"databases builds those. Missing databases and tables are created and existing tables gain columns " +
		"their definitions added; nothing is dropped, so running it again changes nothing. The databases " +
		"and tables the catalog then holds are recorded under its inventory in the configuration, as sfg " +
		"catalog refresh does. (sfg ingest also creates the tables it writes.)",
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE:         runIcebergBuild,
}

func runIcebergBuild(cmd *cobra.Command, _ []string) error {
	f := cmd.Flags()
	name, _ := f.GetString("catalog")
	names, _ := f.GetStringSlice("database")
	path, err := configPath()
	if err != nil {
		return err
	}
	if path == "" {
		return usagef("give --config or set SFG_CONFIG: the SFG catalog configuration that names the catalog")
	}
	cfg, err := resolveCatalog(path, name)
	if err != nil {
		return &convert.UsageError{Err: fmt.Errorf("--catalog: %w", err)}
	}
	def := earthscope.SFG
	if len(names) > 0 {
		def.Databases = nil
		for _, n := range names {
			for schema, db := range cfg.Databases {
				if db.Namespace == n {
					n = schema
					break
				}
			}
			db, ok := earthscope.SFG.Database(n)
			if !ok {
				return &convert.UsageError{Err: fmt.Errorf("--database %q: not an SFG database or configured namespace", n)}
			}
			def.Databases = append(def.Databases, db)
		}
	}
	if len(names) == 0 && len(cfg.Databases) > 0 {
		def.Databases = nil
		for _, db := range earthscope.SFG.Databases {
			if _, ok := cfg.Databases[db.Name]; ok {
				def.Databases = append(def.Databases, db)
			}
		}
	}
	ice, err := iceberg.New(cmd.Context(), cfg, def, iceberg.Create())
	if err != nil {
		return err
	}
	defer ice.Close()
	for _, db := range def.Databases {
		slog.Info("built database", "catalog", cfg.String(), "database", cfg.Namespace(db.Name), "tables", len(db.Tables))
	}
	ice.Close()
	recordBuild(cmd.Context(), path, cfg)
	return nil
}

func init() {
	f := icebergBuildCmd.Flags()
	f.String("catalog", "", "a catalog of the SFG catalog configuration (default: its default catalog)")
	f.StringSlice("database", nil, "SFG schemas or configured database names to build, comma-separated (default: all configured databases)")
	icebergCmd.AddCommand(icebergBuildCmd)
}
