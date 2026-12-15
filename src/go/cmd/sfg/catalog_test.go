package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/storage/iceberg"
	"github.com/uptrace/bun/driver/sqliteshim"
)

func TestCatalogFileValidation(t *testing.T) {
	tests := []struct {
		name, yaml, want string
	}{
		{"unknown field", "catalogs:\n  x:\n    type: local\n    warehouse: w\n    typo: true\n", "field typo"},
		{"duplicate key", "default: x\ndefault: y\n", "already defined"},
		{"missing default", "default: missing\ncatalogs: {}\n", "does not exist"},
		{"unknown schema", "catalogs:\n  x:\n    type: local\n    warehouse: w\n    databases:\n      db: {schema: bogus}\n", "unknown SFG schema"},
		{"duplicate schema", "catalogs:\n  x:\n    type: local\n    warehouse: w\n    databases:\n      a: {schema: gnssa_l0}\n      b: {schema: gnssa_l0}\n", "both use schema"},
		{"secret", "catalogs:\n  x:\n    type: glue\n    properties: {glue.secret-access-key: secret}\n", "credentials"},
		{"URI secret", "catalogs:\n  x:\n    type: rest\n    uri: 'https://example.com/?token=secret'\n", "credentials"},
		{"multiple documents", "catalogs: {}\n---\ncatalogs: {}\n", "multiple YAML documents"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tt.yaml), 0o600); err != nil {
				t.Fatal(err)
			}
			_, err := loadCatalogFile(path, false)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("got %v, want %q", err, tt.want)
			}
		})
	}
}

func TestCatalogCLIAndMappedIngest(t *testing.T) {
	dir := t.TempDir()
	bin := filepath.Join(dir, "sfg")
	if out, err := exec.Command("go", "build", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("building: %v\n%s", err, out)
	}
	config := filepath.Join(dir, "sfg.yaml")
	t.Setenv("SFG_CONFIG", config)
	// A conflicting iceberg-go configuration must not affect SFG's catalog.
	if err := os.WriteFile(filepath.Join(dir, ".iceberg-go.yaml"), []byte("default-catalog: default\ncatalog:\n  default:\n    type: rest\n    uri: http://127.0.0.1:1\n    credential: bad\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOICEBERG_HOME", dir)
	run := func(args ...string) string {
		t.Helper()
		out, err := exec.Command(bin, args...).CombinedOutput()
		if err != nil {
			t.Fatalf("sfg %v: %v\n%s", args, err, out)
		}
		return string(out)
	}
	run("catalog", "add", "local-dev", "--type", "local", "--warehouse", "warehouse")
	run("catalog", "add-database", "local-dev", "dev_gnssa_l0", "--schema", "gnssa_l0", "--location", "other-location")
	run("catalog", "default", "local-dev")
	if got := run("catalog", "list"); !strings.Contains(got, "* local-dev (local)") {
		t.Fatalf("catalog list: %s", got)
	}
	var shown struct {
		Database  string `json:"database"`
		Schema    string `json:"schema"`
		Warehouse string `json:"warehouse"`
		Location  string `json:"location"`
	}
	if err := json.Unmarshal([]byte(run("catalog", "show", "local-dev:dev_gnssa_l0", "--json")), &shown); err != nil {
		t.Fatal(err)
	}
	if shown.Database != "dev_gnssa_l0" || shown.Schema != "gnssa_l0" ||
		shown.Warehouse != filepath.Join(dir, "warehouse") || !strings.HasSuffix(shown.Location, "/other-location") {
		t.Fatalf("unexpected resolved database: %+v", shown)
	}
	run("iceberg", "build", "--catalog", "local-dev", "--database", "dev_gnssa_l0")
	dfop, err := filepath.Abs("../../../../tests/data/test_gcc1_20250822_DFOP00.raw")
	if err != nil {
		t.Fatal(err)
	}
	scope := "net/STA/2026_A_1126"
	in := runResult(t, bin, []string{"ingest", "--database", "dev_gnssa_l0", "--scope", scope, "--table", "inspva", dfop}, convert.ExitOK)
	if len(in.Outputs) == 0 || in.Outputs[0].Rows == 0 {
		t.Fatalf("no rows ingested: %+v", in)
	}
	outDir := filepath.Join(dir, "out")
	out := runResult(t, bin, []string{"export", "--catalog", "local-dev:dev_gnssa_l0:inspva", "--scope", scope, "--dir", outDir, "--format", "csv"}, convert.ExitOK)
	if len(out.Outputs) == 0 || out.Outputs[0].Rows != in.Outputs[0].Rows {
		t.Fatalf("ingest/export mismatch: %+v %+v", in.Outputs, out.Outputs)
	}
	if cmd := out.Command; !strings.Contains(cmd, "--catalog local-dev --database dev_gnssa_l0") || !strings.Contains(cmd, "--out-dir") {
		t.Fatalf("the recorded command is not the long form: %s", cmd)
	}
	// The database is named as the catalog names it, not by its schema.
	runResult(t, bin, []string{"export", "--database", "gnssa_l0", "--table", "inspva", "--scope", scope, "--out-dir", outDir}, convert.ExitUsage)
	if _, err := os.Stat(filepath.Join(dir, "other-location", "inspva")); err != nil {
		t.Fatalf("table not written at database location: %v", err)
	}
	cfg, err := resolveCatalog(config, "local-dev")
	if err != nil {
		t.Fatal(err)
	}
	cfg.Databases["gnssa_l0"] = iceberg.Database{Namespace: "dev_gnssa_l0", Location: filepath.Join(dir, "wrong-location")}
	if _, err := iceberg.New(context.Background(), cfg, earthscope.SFG.Only(earthscope.L0INSPVA), iceberg.Create()); err == nil || !strings.Contains(err.Error(), "outside the warehouse") {
		t.Fatalf("want location mismatch error, got %v", err)
	}
	db, err := sql.Open(sqliteshim.ShimName, filepath.Join(dir, "warehouse", "catalog.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow("SELECT count(*) FROM iceberg_tables WHERE table_namespace = ? AND table_name = ?", "dev_gnssa_l0", "inspva").Scan(&count); err != nil || count != 1 {
		t.Fatalf("mapped namespace: count=%d err=%v", count, err)
	}
	// An explicit flag takes precedence over SFG_CONFIG.
	other := filepath.Join(dir, "other.yaml")
	run("--config", other, "catalog", "add", "second", "--type", "local", "--warehouse", "second")
	if got := run("--config", other, "catalog", "list"); !strings.Contains(got, "second") || strings.Contains(got, "local-dev") {
		t.Fatalf("config precedence: %s", got)
	}
	run("catalog", "set", "local-dev", "properties.test-key", "value")
	run("catalog", "remove", "local-dev")
	file, err := loadCatalogFile(config, false)
	if err != nil || file.Default != "" || len(file.Catalogs) != 0 {
		t.Fatalf("remove: %+v, %v", file, err)
	}
}

func TestMappedCatalogRejectsUnmappedDatabase(t *testing.T) {
	cfg := iceberg.LocalConfig(t.TempDir())
	cfg.Databases = map[string]iceberg.Database{"gnssa_l0": {Namespace: "dev_gnssa_l0"}}
	_, err := iceberg.New(context.Background(), cfg, earthscope.SFG.Only(earthscope.L0AttitudeAHRS, earthscope.SFG.Databases[1].Refs()[0]), iceberg.Create())
	if err == nil || !strings.Contains(err.Error(), "no database mapped") {
		t.Fatalf("want an unmapped database error, got %v", err)
	}
}

func TestConfiguredRemoteCatalogs(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/config" || r.URL.Query().Get("warehouse") != "logical-name" {
			t.Errorf("unexpected REST request: %s", r.URL)
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"defaults":{},"overrides":{}}`))
	}))
	defer server.Close()
	file := catalogFile{Catalogs: map[string]catalogEntry{
		"rest": {Type: iceberg.REST, URI: server.URL, Warehouse: "logical-name"},
		"sql": {
			Type: iceberg.SQL, URI: "sql://" + filepath.Join(dir, "external.db"), Warehouse: "file://" + filepath.Join(dir, "data"),
			Properties: map[string]string{"sql.driver": sqliteshim.ShimName, "sql.dialect": "sqlite"},
		},
	}}
	if err := saveCatalogFile(path, file); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"rest", "sql"} {
		t.Run(name, func(t *testing.T) {
			cfg, err := resolveCatalog(path, name)
			if err != nil {
				t.Fatal(err)
			}
			def := schema.CatalogDef{Name: "sfg"}
			if name == "sql" {
				def = earthscope.SFG.Only(earthscope.L0INSPVA)
			}
			cat, err := iceberg.New(context.Background(), cfg, def, iceberg.Create())
			if err != nil {
				t.Fatal(err)
			}
			if err := cat.Close(); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func runResult(t *testing.T, bin string, args []string, want int) convert.Result {
	t.Helper()
	path := filepath.Join(t.TempDir(), "result.json")
	cmd := exec.Command(bin, append(args, "--result", path)...)
	out, _ := cmd.CombinedOutput()
	if code := cmd.ProcessState.ExitCode(); code != want {
		t.Fatalf("sfg %s: exit code %d, want %d\n%s", strings.Join(args[:2], " "), code, want, out)
	}
	var res convert.Result
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &res); err != nil {
		t.Fatal(err)
	}
	return res
}
