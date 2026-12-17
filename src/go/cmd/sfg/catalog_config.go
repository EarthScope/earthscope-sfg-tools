package main

import (
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
)

type catalogFile struct {
	Default  string                  `yaml:"default,omitempty" json:"default,omitempty"`
	Catalogs map[string]catalogEntry `yaml:"catalogs" json:"catalogs"`
}

type catalogEntry struct {
	Type       iceberg.CatalogKind        `yaml:"type" json:"type"`
	URI        string                     `yaml:"uri,omitempty" json:"uri,omitempty"`
	Warehouse  string                     `yaml:"warehouse,omitempty" json:"warehouse,omitempty"`
	Region     string                     `yaml:"region,omitempty" json:"region,omitempty"`
	CatalogID  string                     `yaml:"catalog_id,omitempty" json:"catalog_id,omitempty"`
	Properties map[string]string          `yaml:"properties,omitempty" json:"properties,omitempty"`
	Databases  map[string]catalogDatabase `yaml:"databases,omitempty" json:"databases,omitempty"`
	// Inventory records what the catalog held when last refreshed; it is
	// written by sfg, not configuration.
	Inventory *catalogInventory `yaml:"inventory,omitempty" json:"inventory,omitempty"`
}

type catalogDatabase struct {
	Schema   string `yaml:"schema" json:"schema"`
	Location string `yaml:"location,omitempty" json:"location,omitempty"`
}

func configPath() (string, error) {
	flag := rootCmd.PersistentFlags().Lookup("config")
	if flag.Changed {
		if flag.Value.String() == "" {
			return "", errors.New("--config must not be empty")
		}
		return flag.Value.String(), nil
	}
	return os.Getenv("SFG_CONFIG"), nil
}

func loadCatalogFile(path string, allowMissing bool) (catalogFile, error) {
	f := catalogFile{Catalogs: map[string]catalogEntry{}}
	if path == "" {
		return f, errors.New("set --config or SFG_CONFIG to the SFG catalog YAML file")
	}
	file, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) && allowMissing {
		return f, nil
	}
	if err != nil {
		return f, fmt.Errorf("opening SFG config %s: %w", path, err)
	}
	defer file.Close()
	dec := yaml.NewDecoder(file)
	dec.KnownFields(true)
	if err := dec.Decode(&f); errors.Is(err, io.EOF) {
		// An empty (or comments-only) file has no catalogs yet.
		return catalogFile{Catalogs: map[string]catalogEntry{}}, nil
	} else if err != nil {
		return f, fmt.Errorf("reading SFG config %s: %w", path, err)
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		if err == nil {
			err = errors.New("multiple YAML documents are not supported")
		}
		return f, fmt.Errorf("reading SFG config %s: %w", path, err)
	}
	if f.Catalogs == nil {
		f.Catalogs = map[string]catalogEntry{}
	}
	if err := f.validate(); err != nil {
		return f, fmt.Errorf("invalid SFG config %s: %w", path, err)
	}
	return f, nil
}

func validCatalogName(name string) bool {
	return name != "" && strings.TrimSpace(name) == name && !strings.ContainsAny(name, ":/ \t\r\n")
}

func credentialKey(key string) bool {
	k := strings.ToLower(key)
	for _, s := range []string{"secret", "password", "passwd", "token", "credential", "access-key", "access_key", "api-key", "api_key", "private-key", "private_key", "authorization"} {
		if strings.Contains(k, s) {
			return true
		}
	}
	return false
}

func checkConfigURI(value string) error {
	if value == "" || !strings.Contains(value, "://") {
		return nil
	}
	u, err := url.Parse(value)
	if err != nil {
		return err
	}
	if u.User != nil {
		return errors.New("embedded credentials are not allowed")
	}
	query, err := url.ParseQuery(u.RawQuery)
	if err != nil {
		return err
	}
	for key := range query {
		if credentialKey(key) {
			return fmt.Errorf("URI query key %q may contain credentials", key)
		}
	}
	return nil
}

func (f catalogFile) validate() error {
	if f.Default != "" {
		if _, ok := f.Catalogs[f.Default]; !ok {
			return fmt.Errorf("default catalog %q does not exist", f.Default)
		}
	}
	for name, cat := range f.Catalogs {
		if !validCatalogName(name) {
			return fmt.Errorf("invalid catalog name %q", name)
		}
		cfg, err := cat.config(name, "")
		if err != nil {
			return fmt.Errorf("catalog %s: %w", name, err)
		}
		if err := cfg.Validate(); err != nil {
			return fmt.Errorf("catalog %s: %w", name, err)
		}
		for _, value := range []string{cat.URI, cat.Warehouse} {
			if err := checkConfigURI(value); err != nil {
				return fmt.Errorf("catalog %s: %w", name, err)
			}
		}
		for key, value := range cat.Properties {
			if credentialKey(key) {
				return fmt.Errorf("catalog %s: property %q may contain credentials; use the provider chain", name, key)
			}
			if key == "type" || key == "uri" || key == "warehouse" {
				return fmt.Errorf("catalog %s: set %q as a catalog field, not a property", name, key)
			}
			if err := checkConfigURI(value); err != nil {
				return fmt.Errorf("catalog %s property %s: %w", name, key, err)
			}
		}
		if cat.Type == iceberg.Glue && cat.Warehouse == "" {
			return fmt.Errorf("catalog %s: a glue catalog needs its warehouse, the S3 root its databases lie under (e.g. s3://bucket/sfg-dev/)", name)
		}
		schemas := map[string]string{}
		for namespace, db := range cat.Databases {
			if !validCatalogName(namespace) {
				return fmt.Errorf("catalog %s: invalid database name %q", name, namespace)
			}
			if _, ok := earthscope.SFG.Database(db.Schema); !ok {
				return fmt.Errorf("catalog %s database %s: unknown SFG schema %q", name, namespace, db.Schema)
			}
			if err := checkConfigURI(db.Location); err != nil {
				return fmt.Errorf("catalog %s database %s: %w", name, namespace, err)
			}
			if other, ok := schemas[db.Schema]; ok {
				return fmt.Errorf("catalog %s: databases %s and %s both use schema %s", name, other, namespace, db.Schema)
			}
			schemas[db.Schema] = namespace
		}
		if cat.Inventory != nil {
			for namespace, db := range cat.Inventory.Databases {
				if _, ok := earthscope.SFG.Database(db.Schema); !ok {
					return fmt.Errorf("catalog %s inventory database %s: unknown SFG schema %q", name, namespace, db.Schema)
				}
			}
		}
	}
	return nil
}

func (entry catalogEntry) config(name, configDir string) (iceberg.Config, error) {
	cfg := iceberg.Config{
		Kind: entry.Type, Name: name, URI: entry.URI,
		Warehouse: entry.Warehouse, Region: entry.Region, CatalogID: entry.CatalogID,
		Props: entry.Properties,
	}
	if configDir != "" && cfg.Kind == iceberg.Local && !filepath.IsAbs(cfg.Warehouse) {
		cfg.Warehouse = filepath.Join(configDir, cfg.Warehouse)
	}
	if len(entry.Databases) != 0 {
		cfg.Databases = make(map[string]iceberg.Database, len(entry.Databases))
		for namespace, db := range entry.Databases {
			location := db.Location
			if location != "" && configDir != "" && !strings.Contains(location, "://") && !filepath.IsAbs(location) {
				location = filepath.Join(configDir, location)
			}
			if location != "" && !strings.Contains(location, "://") {
				abs, err := filepath.Abs(location)
				if err != nil {
					return iceberg.Config{}, fmt.Errorf("database %s location: %w", namespace, err)
				}
				location = (&url.URL{Scheme: "file", Path: abs}).String()
			}
			cfg.Databases[db.Schema] = iceberg.Database{Namespace: namespace, Location: location}
		}
	}
	return cfg, nil
}

// resolveCatalog is the connection of the catalog name ("" for the default)
// in the SFG configuration at path.
func resolveCatalog(path, name string) (iceberg.Config, error) {
	file, err := loadCatalogFile(path, false)
	if err != nil {
		return iceberg.Config{}, err
	}
	if name == "" {
		name = file.Default
		if name == "" {
			return iceberg.Config{}, errors.New("the SFG configuration has no default catalog; give --catalog")
		}
	}
	cat, ok := file.Catalogs[name]
	if !ok {
		names := make([]string, 0, len(file.Catalogs))
		for n := range file.Catalogs {
			names = append(names, n)
		}
		sort.Strings(names)
		return iceberg.Config{}, fmt.Errorf("%q is not a catalog of %s (it has %s)", name, path, strings.Join(names, ", "))
	}
	cfg, err := cat.config(name, filepath.Dir(path))
	if err != nil {
		return iceberg.Config{}, err
	}
	return cfg, cfg.Validate()
}

func saveCatalogFile(path string, f catalogFile) error {
	if err := f.validate(); err != nil {
		return err
	}
	if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("refusing to replace symlink %s", path)
	} else if err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	data, err := yaml.Marshal(f)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".sfg-config-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		return fmt.Errorf("saving SFG config %s: %w", path, err)
	}
	return nil
}
