# Go: declarations vs definitions

Status: proposed 2026-11-25, not implemented. Supersedes decision D1 of
`go-layers.md` (and its rules 2 and 5) where they conflict; everything else in
`go-layers.md` stands.

## Intent

`earthscope` declares **what exists in the SFG catalog**: its databases, which
tables each holds, and the catalog itself. Nothing else is EarthScope-specific:

- **Schemas** (a table's row struct, columns, checks, layout) are definitions.
- **Parsing** (turning a raw file's bytes into records) is format knowledge and
  knows nothing of tables.
- **File types, filename patterns and log sources** describe raw files and
  belong with parsing.

Decoding and tables meet in exactly one place, the `fileparse` registry.

## Decisions

| # | Decision | Decided by |
|---|---|---|
| E1 | `earthscope` holds only database and catalog declarations: `GNSSA_L0/L1/L2`, `SFG`, the `L0X`/`L1X`/`L2X` refs. Replaces D1. | user |
| E2 | Table definitions (row structs, `schema.Define`/`DefineExternal` calls, the gnsstools-backed `GNSSObs`) move from `earthscope` into `pkg/schema`. | user |
| E3 | Format decoders return **shared neutral record types** and import nothing from `earthscope`, `schema` or `edid`. | user |
| E4 | The `fileparse` root package is the binding: `Registry[fileType][table]` pairs a decoder with a records→rows mapper. | user |
| E5 | File type names, filename patterns and log sources move into the `fileparse` registry. `TableDef.Sources` is dropped: a table no longer knows what feeds it; callers ask the registry. | user |
| P1 | Neutral records live in `pkg/fileparse/records`, one type per kind of measurement, each with a `Stream` string: the decoder's native name for the record's stream within the file. | proposed |
| P2 | Records carry UTC `time.Time` (decoders keep converting GPS time, as today), so mappers are plain field copies. | proposed |
| P3 | A registry entry declares its log sources as native `Stream` → log-source name. The EarthScope-chosen names (`INTG-RPLY`, `AHRS`, `GNSSINS`, …) live there, not in decoders. | proposed |
| P4 | `storage/rinex`'s lock-time policy (RANGEA exact, RANGECMP* bucketed) asks `fileparse` instead of matching `earthscope` file types. | proposed |

## Layers

Bottom to top; a package imports only packages above it in the table.

| Package | Holds | Imports (in-repo) |
|---|---|---|
| `edid` | `Scope`, stream EDIDs, the `LogSource` type | none |
| `fileparse/records` | Neutral decoded record types | none (gnsstools `observation` only) |
| `fileparse/<format>`, `fileparse/novatel`, `fileparse/internal/*` | Decoders: file → `[]records.X` | records |
| `schema` | Generic definition machinery **and** the table definitions (row structs + `Define`) | edid |
| `earthscope` | `DatabaseDef`s, the `SFG` `CatalogDef`, table refs | schema |
| `fileparse` (root) | Registry, file types, patterns, log sources, mappers, `For`/`Lookup` | records, decoders, schema, earthscope, edid |
| `storage`, `storage/*`, `convert`, `cmd/sfg` | unchanged roles | as today, with `earthscope.FileType*`/`Sources` uses replaced by `fileparse` |

```mermaid
graph BT
  records[fileparse/records]
  decoders[fileparse/format pkgs] --> records
  schema --> edid
  earthscope --> schema
  registry[fileparse registry] --> decoders
  registry --> schema
  registry --> earthscope
  raw[storage/raw] --> registry
  rinex[storage/rinex] --> registry
  cmd[cmd/sfg] --> raw & rinex & earthscope
```

Rules:
1. Decoders import no in-repo package except `records` and each other's
   shared helpers (`novatel`, `internal/*`). No Arrow, `schema`, `edid` or
   `earthscope`.
2. `earthscope` contains no struct types, columns, file types, log sources or
   logic; only `DatabaseDef`/`CatalogDef` values and refs.
3. `schema` knows no database: a table definition doesn't say which databases
   list it or what files feed it.
4. Only the `fileparse` root imports both decoders and tables.

## Abstractions and interfaces

### `fileparse/records`

One type per kind of measurement, named for the measurement, not the table or
file format. Each carries `Stream`.

```go
package records

// Every record names its stream within the file: the NovAtel log name with
// any antenna suffix ("RANGECMP5B_1"), the NMEA sentence ("GSV"), the TCVR00
// message ("RangeResult"), or "" when the file holds one stream of this kind.
type INSSolution struct { // today's earthscope.INSPVA fields
    Stream string
    Time   time.Time // UTC
    Lat, Lon, Alt, North, East, Up, Roll, Pitch, Heading float64
    INSStatus, TimeStatus *string
}
type INSStdDev struct{ ... }        // insstdev
type ObsEpoch struct {              // gnss_observations
    Stream string
    Epoch  observation.Epoch        // GPS time, as gnsstools keeps it
}
type Attitude struct{ ... }         // attitude_ahrs
type TravelTime struct{ ... }       // travel_times
type Shot struct{ ... }             // gnssa_community_standard
type AntennaPosition struct{ ... }  // gnss_antenna_positions
type SatellitesInView, DOP, CourseSpeed struct{ ... }
type Interrogation, Range, TransceiverSetting struct{ ... }
type SoundSpeed struct{ ... }
```

Decoder signatures become:

```go
func DecodeINSPVA(path string) ([]records.INSSolution, error)   // nov000
func DecodeEpochs(path string) ([]records.ObsEpoch, error)      // nov770, nov000, qcpin
func TravelTimes(events []sv3.Event) []records.TravelTime       // internal/sv3
```

Log-source filtering (`src`) moves out of decoders into the registry, so a
decoder decodes the whole file and has no `edid.LogSource` parameter.

### `schema`: table definitions

Today's `earthscope/tables_l0.go`, `tables_products.go` and `observations.go`
move here unchanged apart from the package name and losing `schema.Sources(...)`:

```go
package schema

type INSPVA struct {
    Row
    Time time.Time `col:"time" doc:"Epoch, UTC (converted from GPS time)"`
    // ...
}
var INSPVATable = Define[INSPVA]("inspva", "...", Time("time"))
```

`TableDef.Sources` and the `Sources` option are deleted. `Row` (the embedded
`LogSource` that `Build` stamps into `stream_edid`) stays: the registry fills
it from the record's `Stream`.

### `earthscope`: declarations only

```go
var GNSSA_L0 = schema.DatabaseDef{Name: "gnssa_l0", Doc: "...", Tables: []schema.TableDef{
    schema.TWTTTable.Def(), schema.INSPVATable.Def(), ...}}
var GNSSA_L1, GNSSA_L2 = ...
var SFG = schema.CatalogDef{...}
var L0TWTT = GNSSA_L0.Ref(schema.TWTTTable.Def()) // ... refs as today
```

`filetypes.go`, `logsources.go`, `names.go` (log names), `tables_*.go`,
`observations.go` leave. `CheckDefinitions` keeps only catalog-level checks;
the Sources half moves to `fileparse.CheckRegistry`. The product names
(`ProductPRIDE`, …) belong to whatever builds those products; until then they
move to `schema` beside the product tables.

### `fileparse` root: the binding

```go
// File types and how raw files of each are named.
const (FileTypeNOV000 = "NOV000"; FileTypeNOV770 = "NOV770"; ...)
var Patterns = map[string]string{FileTypeNOV000: "*NOV000.bin", ...}

// An entry decodes one file type into one table and names the log sources
// it produces: native Stream -> log source name.
type ParseFunc struct {
    table   schema.TableDef
    sources map[string]string                 // records' Stream -> log source name
    // decode, keep src's records, map to rows, stamp LogSource, Build
    parse func(path string, src edid.LogSource, scope edid.Scope) (arrow.Table, error)
}

// Rows pairs a decoder with its table and a mapper. The mapper turns one
// record into one row; Rows stamps Row.LogSource from the record's Stream.
func Rows[Rec, R any](t schema.Table[R], decode func(path string) ([]Rec, error),
    stream func(Rec) string, toRow func(Rec) R, sources map[string]string) ParseFunc

var Registry = map[string]map[string]ParseFunc{
    FileTypeNOV000: {
        "inspva": Rows(schema.INSPVATable, nov000.DecodeINSPVA,
            func(r records.INSSolution) string { return r.Stream }, inspvaRow,
            map[string]string{"INSPVAA": "INSPVAA"}),
        // ...
    },
    FileTypeDFOP00: {
        "travel_times": Rows(schema.TWTTTable, dfop00.DecodeTravelTimes, ..., twttRow,
            map[string]string{"": "INTG-RPLY"}),
    },
}

// Unchanged for callers:
func Lookup(fileType, table string) (Parser, bool)
func ForFileType(fileType string) []Parser
func For(path string) ([]Parser, error)
func FileTypes() []string
func (p Parser) Sources() []edid.LogSource  // now from the entry, not the table
func (p Parser) Parse(path string, src edid.LogSource, scope edid.Scope) (arrow.Table, error)

// New: what used to be read from TableDef.Sources.
func SourcesOf(table string) []edid.LogSource // every log source feeding a gnssa_l0 table
```

A record whose `Stream` has no entry in `sources` is a parse error naming it
(today's "undeclared log source" check, moved earlier).

## Consumers that change

| Today | After |
|---|---|
| `earthscope.FileType*` (raw, rinex, cmd, verify) | `fileparse.FileType*` |
| `earthscope.<Row>`, `earthscope.<X>Table` (storage/rinex, verify, scratch) | `schema.<Row>`, `schema.<X>Table` |
| `ref.Def.Sources` (cmd/sfg `--log-source` checks, gen_readme diagram, verify) | `fileparse.SourcesOf(table)` / `Parser.Sources()` |
| `earthscope.CheckDefinitions` Sources checks | `fileparse.CheckRegistry` |
| `storage/rinex` matching NOV770/NOV000 file types for lock times | asks `fileparse` (P4) |
| `schemas.golden` `sources` lines | come from the registry |

## Costs

- **Two parallel type sets.** Records and row structs hold nearly the same
  fields, so there are about 14 mapper functions of field copies. That is the
  price of decoders not knowing tables. Keeping the copies flat (no embedding)
  follows D4: every column name stays visible in the row struct.
- `schema` gains concrete SFG tables beside its generic machinery (E2); rule 2
  of `go-layers.md` ("schema knows no EarthScope names") no longer holds, by
  decision.
- Every format package, the shared decoders (`novatel`, `internal/sv3`), the
  registry, `storage/raw`, `storage/rinex`, `cmd/sfg`, `dev/verify`,
  `dev/gen_readme` and the docs change. Behaviour and output must not:
  `baseline.txt`, `digests.golden` and `schemas.golden` (apart from the
  `sources` lines' origin) are the check.

## Migration order

Each step builds and passes `go test ./dev/verify/` (bar the two `cmd/sfg`
tests already failing).

1. Move table definitions `earthscope` → `schema` (E2); `earthscope` keeps
   databases and refs. Mechanical rename.
2. Move file types and patterns `earthscope` → `fileparse` root.
3. Add `fileparse/records`; convert decoders one format at a time to return
   records, adding each mapper and entry `sources` in the registry (E3, E4, P1–P3).
4. Drop `TableDef.Sources`; add `SourcesOf`; move the Sources checks to
   `CheckRegistry`; repoint cmd/sfg, gen_readme, verify (E5).
5. `storage/rinex` lock-time policy via `fileparse` (P4).
6. Update `ARCHITECTURE.md`, `go-layers.md` status, `log_sources.md`.

## Open questions

1. Record type names (P1): measurement names as above (`INSSolution`,
   `TravelTime`, `Shot`, …) or the NovAtel/Sonardyne names (`INSPVA`, `TWTT`)?
2. P2 vs. native time: should decoders keep converting GPS→UTC, or should
   records hold the time as logged and the mapper convert?
3. Where the product-name constants (`ProductPRIDE`, `ProductSmoothed`,
   `ProductGNSSA`) go until something in Go builds products.
