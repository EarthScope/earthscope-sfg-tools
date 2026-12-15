package main

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/spf13/cobra"
	"gopkg.in/yaml.v3"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
)

var catalogCmd = &cobra.Command{
	Use: "catalog", Short: "Manage SFG catalog configuration",
}

func readCatalogConfig(allowMissing bool) (string, catalogFile, error) {
	path, err := configPath()
	if err != nil {
		return "", catalogFile{}, err
	}
	file, err := loadCatalogFile(path, allowMissing)
	return path, file, err
}

func init() {
	rootCmd.AddCommand(catalogCmd)

	list := &cobra.Command{Use: "list", Short: "List configured catalogs", Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			_, file, err := readCatalogConfig(false)
			if err != nil {
				return err
			}
			names := make([]string, 0, len(file.Catalogs))
			for name := range file.Catalogs {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				mark := " "
				if name == file.Default {
					mark = "*"
				}
				fmt.Fprintf(cmd.OutOrStdout(), "%s %s (%s)\n", mark, name, file.Catalogs[name].Type)
			}
			return nil
		}}
	show := &cobra.Command{Use: "show CAT[:DB]", Short: "Show a catalog or database", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, file, err := readCatalogConfig(false)
			if err != nil {
				return err
			}
			parts := strings.Split(args[0], ":")
			if len(parts) > 2 || parts[0] == "" {
				return fmt.Errorf("want CAT or CAT:DB")
			}
			cat, ok := file.Catalogs[parts[0]]
			if !ok {
				return fmt.Errorf("catalog %q not found", parts[0])
			}
			var value any = cat
			if len(parts) == 2 {
				db, ok := cat.Databases[parts[1]]
				if !ok {
					return fmt.Errorf("database %q not found in catalog %q", parts[1], parts[0])
				}
				cfg, err := cat.config(parts[0], filepath.Dir(path))
				if err != nil {
					return err
				}
				value = struct {
					catalogEntry `yaml:",inline"`
					Database     string `yaml:"database" json:"database"`
					Schema       string `yaml:"schema" json:"schema"`
					Location     string `yaml:"location,omitempty" json:"location,omitempty"`
				}{catalogEntry: catalogEntry{Type: cat.Type, URI: cat.URI, Warehouse: cfg.Warehouse, Region: cat.Region, CatalogID: cat.CatalogID, Properties: cat.Properties},
					Database: parts[1], Schema: db.Schema, Location: cfg.Databases[db.Schema].Location}
			}
			asJSON, _ := cmd.Flags().GetBool("json")
			var data []byte
			if asJSON {
				data, err = json.MarshalIndent(value, "", "  ")
			} else {
				data, err = yaml.Marshal(value)
			}
			if err != nil {
				return err
			}
			_, err = fmt.Fprintln(cmd.OutOrStdout(), strings.TrimRight(string(data), "\n"))
			return err
		}}
	show.Flags().Bool("json", false, "output JSON")

	add := &cobra.Command{Use: "add CAT --type TYPE", Short: "Add a catalog", Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, file, err := readCatalogConfig(true)
			if err != nil {
				return err
			}
			if _, ok := file.Catalogs[args[0]]; ok {
				return fmt.Errorf("catalog %q already exists", args[0])
			}
			f := cmd.Flags()
			kind, _ := f.GetString("type")
			cat := catalogEntry{Type: iceberg.CatalogKind(kind)}
			cat.URI, _ = f.GetString("uri")
			cat.Warehouse, _ = f.GetString("warehouse")
			cat.Region, _ = f.GetString("region")
			cat.CatalogID, _ = f.GetString("catalog-id")
			cat.Properties, _ = f.GetStringToString("property")
			file.Catalogs[args[0]] = cat
			return saveCatalogFile(path, file)
		}}
	add.Flags().String("type", "", "catalog type: local, glue, rest or sql")
	add.Flags().String("uri", "", "REST endpoint or SQL connection URI")
	add.Flags().String("warehouse", "", "warehouse directory or URI")
	add.Flags().String("region", "", "AWS region (Glue)")
	add.Flags().String("catalog-id", "", "AWS Glue catalog ID")
	add.Flags().StringToString("property", nil, "catalog property key=value (repeatable)")
	_ = add.MarkFlagRequired("type")

	addDB := &cobra.Command{Use: "add-database CAT DB --schema SCHEMA", Short: "Map a database to an SFG schema", Args: cobra.ExactArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			path, file, err := readCatalogConfig(false)
			if err != nil {
				return err
			}
			cat, ok := file.Catalogs[args[0]]
			if !ok {
				return fmt.Errorf("catalog %q not found", args[0])
			}
			if cat.Databases == nil {
				cat.Databases = map[string]catalogDatabase{}
			}
			if _, ok := cat.Databases[args[1]]; ok {
				return fmt.Errorf("database %q already exists in catalog %q", args[1], args[0])
			}
			schema, _ := cmd.Flags().GetString("schema")
			location, _ := cmd.Flags().GetString("location")
			cat.Databases[args[1]] = catalogDatabase{Schema: schema, Location: location}
			file.Catalogs[args[0]] = cat
			return saveCatalogFile(path, file)
		}}
	addDB.Flags().String("schema", "", "declared SFG database schema")
	addDB.Flags().String("location", "", "override data location for this database")
	_ = addDB.MarkFlagRequired("schema")

	setDefault := &cobra.Command{Use: "default CAT", Short: "Choose the default catalog", Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			path, file, err := readCatalogConfig(false)
			if err != nil {
				return err
			}
			if _, ok := file.Catalogs[args[0]]; !ok {
				return fmt.Errorf("catalog %q not found", args[0])
			}
			file.Default = args[0]
			return saveCatalogFile(path, file)
		}}
	remove := &cobra.Command{Use: "remove CAT", Short: "Remove a catalog from configuration", Args: cobra.ExactArgs(1),
		RunE: func(_ *cobra.Command, args []string) error {
			path, file, err := readCatalogConfig(false)
			if err != nil {
				return err
			}
			if _, ok := file.Catalogs[args[0]]; !ok {
				return fmt.Errorf("catalog %q not found", args[0])
			}
			delete(file.Catalogs, args[0])
			if file.Default == args[0] {
				file.Default = ""
			}
			return saveCatalogFile(path, file)
		}}
	set := &cobra.Command{Use: "set CAT KEY VALUE", Short: "Change a catalog field or property", Args: cobra.ExactArgs(3),
		RunE: func(_ *cobra.Command, args []string) error {
			path, file, err := readCatalogConfig(false)
			if err != nil {
				return err
			}
			cat, ok := file.Catalogs[args[0]]
			if !ok {
				return fmt.Errorf("catalog %q not found", args[0])
			}
			// A new connection makes the recorded inventory another catalog's.
			cat.Inventory = nil
			switch args[1] {
			case "type":
				cat.Type = iceberg.CatalogKind(args[2])
			case "uri":
				cat.URI = args[2]
			case "warehouse":
				cat.Warehouse = args[2]
			case "region":
				cat.Region = args[2]
			case "catalog_id":
				cat.CatalogID = args[2]
			default:
				key, ok := strings.CutPrefix(args[1], "properties.")
				if !ok || key == "" {
					return fmt.Errorf("unknown catalog field %q", args[1])
				}
				if cat.Properties == nil {
					cat.Properties = map[string]string{}
				}
				cat.Properties[key] = args[2]
			}
			file.Catalogs[args[0]] = cat
			return saveCatalogFile(path, file)
		}}
	catalogCmd.AddCommand(list, show, add, addDB, setDefault, remove, set)
	// A failed edit prints its error, not the usage text.
	for _, c := range catalogCmd.Commands() {
		c.SilenceUsage = true
	}
}
