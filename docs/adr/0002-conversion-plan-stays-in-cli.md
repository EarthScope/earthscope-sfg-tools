# ADR 0002: The conversion plan stays in the CLI

Status: accepted, 2026-12-14

## Context

`cmd/sfg` turns a request into a Reader, a Writer and a Selection: `Spec`, the per-source checks in `spec.go`, and `NewConversion` in `plan.go`. All of this is in `package main`, so nothing else can import it. An architecture review suggested moving it into a library module next to `convert`, either as is or behind a typed request (`RawSource | IcebergSource | FilesSource`, and the same for sinks).

## Decision

Keep the conversion plan, and the Job and Result types of `plans/sfg-cli-task-verbs-and-jobs.md` that replace it, in `cmd/sfg`. Library code composes the deep modules directly: a `storage.Reader`, a `storage.Writer` and `convert.Run`.

## Reasons

- **No caller outside the CLI.** The only Go code that builds conversions is dev tooling (`dev/build_level0`, `dev/slt1_scratch`, `dev/verify`, `dev/dev_constructs.go`). Python calls the `sfg` binary and resolves catalogs with `sfg catalog show`. Composing `raw.NewReader` + `iceberg.New` + `convert.Run` takes about 20 lines and is the intended use of those modules, not duplication.
- **It is shaped by the flags.** `Spec`'s errors name flags (`--source-uri is required`), and the source and sink table lists flag names. A library version would either keep that wording or add a typed request plus a mapping in cmd. The second means two sets of names for one thing, against the project's minimal-abstractions rule.
- **`convert` stays backend-free.** ARCHITECTURE.md rule 4 keeps `convert` importing only the storage interfaces. A plan module would have to sit beside it, and it would be a module only dev tools call.

## Consequences

- Shared checks the CLI needs belong in the library modules they are about. Examples: table and log-source resolution in `fileparse/registry` (`Tables`), and selection validity in `storage`. They don't belong in a plan module.
- Revisit when a non-CLI Go caller needs to build conversions from a description, such as a Go service or the workflows repository. The typed request is then the shape to start from.
- Catalog-config resolution (the `SFG_CONFIG` file, named catalogs, `local`/`glue` shortcuts) stays at the edge, in the CLI. `storage/iceberg` takes only a resolved `iceberg.Config` and never reads a config file or environment variable, so a Job's inline catalog means the same thing on every machine. Go code outside the CLI gets a resolved catalog (a Job's inline block, or the output of `sfg plan` or `sfg catalog show`). If a second Go caller really needs to load the file itself, move the loader into a small config module of its own at the edge, never into `storage/iceberg`.
