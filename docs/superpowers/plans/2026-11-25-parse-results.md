# ParseResults Prototype Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Every parser reads its file once and returns one `ParseResults`, partitioned by struct type then log name; prototyped on NOV770.

**Architecture:** `ParseResults.Data` stores `[]R` slices as `any` under `reflect.TypeFor[R]()` and log name; generic `Add`/`Get` are the only typed way in and out. A non-generic `Parser` replaces `Parser[R]`. Everything lives in `src/go/dev/dev_constructs.go`; `pkg/fileparse` is untouched.

**Tech Stack:** Go 1.2x generics, `reflect.TypeFor`, gnsstools `observation.Epoch`, existing `pkg/fileparse/nov770.Epochs`.

**Spec:** `docs/superpowers/specs/2026-11-25-parse-results-design.md`

## Global Constraints

- Only `src/go/dev/dev_constructs.go` changes (package `main`, no CLI args).
- No git commits; the user commits.
- No Go unit tests; verify with `go vet ./dev` and `go run ./dev` against the SSD data.
- Outer key is `reflect.TypeFor[R]()`, never a string.
- Parsers take no log-source filter: `Parse(path string) (ParseResults, error)`.
- Work one task at a time and show the user the output before the next.

## Review Focus

- `Get[R]` on a result with no `R` logs: returns an empty (nil) map, no panic.
- `Add[R]` called twice for the same log name: rows append, not replace.
- `Add` on a zero-value `ParseResults` (nil `Data`): initializes the map, no panic.
- Asking for the wrong type (`Get[INSPVA]` on a NOV770 result): empty, not a panic from a bad type assertion.
- Log names stay the decoder's native names (`RANGECMPB`, `RANGECMP5B_1`); no file type prefix.

Each is exercised by the Task 2 run output (a check printed from `main`), since there are no unit tests.

---

### Task 1: ParseResults, Add, Get, Parser

**Files:**
- Modify: `src/go/dev/dev_constructs.go` (replace the user's `ParseResults` sketch near the `scope` var; replace `type Parser[R any]` in the Lifecycle section)

**Interfaces:**
- Produces:
  - `type ParseResults struct { Path, FileType string; Data map[reflect.Type]map[string]any }`
  - `func Add[R any](res *ParseResults, logName string, rows ...R)` — lazily makes `Data` and the inner map; appends to an existing `[]R`.
  - `func Get[R any](res ParseResults) map[string][]R` — nil when `R` absent; a fresh map of the stored slices otherwise.
  - `type Parser struct { FileType, Pattern string; Parse func(path string) (ParseResults, error) }`

- [ ] **Step 1: Implement the four declarations above** with doc comments; `ParseResults` replaces the sketch (which does not compile: `R` undefined). Remove `Parser[R]`.
- [ ] **Step 2: Verify it compiles** — `NOV770` will fail to compile until Task 2; that is expected. Run `cd src/go && go vet ./dev`; Expected: only errors pointing at `NOV770`/`main`.

### Task 2: NOV770 on ParseResults; main step 1 on Get

**Files:**
- Modify: `src/go/dev/dev_constructs.go` (`ObsEpoch`, `var NOV770`, `main`)

**Interfaces:**
- Consumes: Task 1's `ParseResults`, `Add`, `Get`, `Parser`.
- Produces: `var NOV770 = Parser{FileType: "NOV770", Pattern: "*NOV770.raw", Parse: …}` filling `Add[observation.Epoch](&res, logName, epochs...)` per entry of `nov770.Epochs(path)`.

- [ ] **Step 1: Rebuild `NOV770`** on `Parser`, setting `res.Path` and `res.FileType`. Delete `ObsEpoch` (its job — carrying the log name — is now the inner map key; `Stream` is built from `res.FileType` + log name).
- [ ] **Step 2: Update `main`** to `res, err := NOV770.Parse(path)` and summarise `Get[observation.Epoch](res)` per log name (same per-source lines as today: stream EDID, epochs, obs, GPST span). Add one line printing `wrong-type Get: %d logs` with `len(Get[string](res))`, expecting `0`, covering the wrong-type Review Focus item.
- [ ] **Step 3: Run** `cd src/go && go vet ./dev && go run ./dev` (SSD mounted). Expected, matching the step-1 baseline:
  ```
  49 NOV770 files in .../2022_A_1065/raw
  329653_002_20220511_145423_00092_NOV770.raw: 159790 epochs in ~4s
  cascadia-gorda.GCC1.2022_A_1065.NOV770.RANGECMPB
    159790 epochs, 4657738 obs, 2022-05-11 14:55:07 to 2022-05-11 19:21:27 GPST
  wrong-type Get: 0 logs
  ```
- [ ] **Step 4: Show the user the output** and stop for their review.
