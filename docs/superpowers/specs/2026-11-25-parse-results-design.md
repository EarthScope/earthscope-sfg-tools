# ParseResults: one read per file, one output shape

Status: approved 2026-11-25. Short design (small change), prototyped in
`src/go/dev/dev_constructs.go` first; `pkg/fileparse` untouched until the
prototype is accepted.

## Intent

Every parser returns the same thing: everything in the file, partitioned by
struct type and then by log name, with the source file type recorded once.
Today parsers have three output shapes (per-table `ParseX(path, src)`,
`Epochs` as a map or a flat slice, `novatel.Records`), and a file is read
once per table it feeds (NOV000 ×3, DFOP00 ×3, QCPIN ×4).

## Goals / non-goals

- Goal: one read per file; one signature, `Parse(path) (ParseResults, error)`.
- Goal: typed access for consumers without type assertions.
- Goal: file type tracked on the result.
- Non-goal: tables, Arrow, stream EDIDs. Mapping results to tables is the
  next step and lives outside the parser.
- Anti-goal: string-keyed struct types that can drift from the real type.

## Approaches considered

| | Shape | Trade-off |
|---|---|---|
| A | `Logs map[string]any` by log name | uniform, but untyped; consumers type-assert |
| B | one field per measurement kind, each `map[log][]T` | typed, but a field per kind |
| C | `[]Log[T]` list + `Get[T]` | open-ended, most machinery |
| **Chosen** | user's `Data[structType][logName]`, typed at the edges | A's uniform storage, typed via generic `Add`/`Get` |

The user picked partitioning by struct type then log name. Go can't give
one map heterogeneous slice types, so storage is `any` and two generic
functions are the only way in and out.

## Design

```go
type ParseResults struct {
    Path     string
    FileType string                            // "NOV000"
    Data     map[reflect.Type]map[edid.LogSource]any   // struct type → log source → []R
}

// Add appends rows under R's type and log source. Parsers call it.
func Add[R any](res *ParseResults, logSource edid.LogSource, rows ...R)

// Get is every log of struct type R: log source → rows. Consumers call it.
func Get[R any](res ParseResults) map[edid.LogSource][]R

// Parser: one per file type.
type Parser struct {
    FileType string
    Pattern  string
    Parse    func(path string) (ParseResults, error)
}
```

Decisions (Claude's calls, accepted with the design):
- The outer key is `reflect.TypeFor[R]()`, never a string.
- No `src` (log source) filter on parsers; callers select from `Get[R]`.
- The inner key is `edid.LogSource{FileType, Name}` (user, 2026-11-25), so
  each log carries its file type and a stream EDID is just
  `edid.Stream(scope, src)`.

## Left to the builder

- Whether `Parser` replaces the generic `Parser[R]` in `dev_constructs.go`
  (it should: one parser now yields many struct types).
- Log names: the decoder's native names (`RANGECMPB`, `RANGECMP5B_1`,
  `INSPVAA`, `RangeResult`).
- Prototype on NOV770 in `dev/`, reusing `nov770.Epochs`.
