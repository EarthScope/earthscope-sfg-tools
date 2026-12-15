package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"github.com/spf13/pflag"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
)

// planMode is how a verb shows its Job instead of running it: "yaml" (the
// Job document) or "command" (its long-form command); "" runs it. sfg plan
// and --plan set it.
var planMode string

// strictMode reports whether inferred values are refused: --strict or
// SFG_STRICT=1.
func strictMode() bool {
	if v, _ := rootCmd.PersistentFlags().GetBool("strict"); v {
		return true
	}
	v := os.Getenv("SFG_STRICT")
	return v != "" && v != "0" && !strings.EqualFold(v, "false")
}

// reported makes a verb's RunE of its resolver: the verb's flags become a
// Job, which is run. Under --strict a value the resolver inferred is a usage
// error.
func reported(resolve resolver) func(*cobra.Command, []string) error {
	return func(cmd *cobra.Command, args []string) error {
		j, inferred, err := resolve(cmd, args)
		if err == nil && strictMode() {
			if len(inferred) > 0 {
				in := inferred[0]
				err = usagef("--strict: %s was not given (it would be %s, from %s)", in.Flag, in.Value, in.From)
			} else {
				err = j.strict()
			}
		}
		config, _ := configPath()
		return execute(cmd, j, inferred, err, commandLine(cmd, args), config)
	}
}

// execute checks and runs j, or under sfg plan prints it. err is an error
// already found making j, and typed the command line as given, which names
// the run when j has no command of its own. It logs the Result's errors and
// outputs, records the command, the Job, status, exit code and elapsed time
// in it, writes it to --result, and returns the exit code as an exitError.
func execute(cmd *cobra.Command, j Job, inferred []convert.Inferred, err error, typed, config string) error {
	start := time.Now()
	var run runFunc
	if err == nil {
		run, err = j.prepare()
	}
	if err == nil && j.stdout() {
		err = resultOnStdout(cmd)
	}
	mode := planMode
	if plan, _ := cmd.Flags().GetBool("plan"); plan && mode == "" {
		mode = "yaml"
	}
	if mode != "" {
		if err != nil {
			return err
		}
		text := render(j, config) + "\n"
		if mode == "yaml" {
			if text, err = j.yamlText(inferred); err != nil {
				return err
			}
		}
		_, err = os.Stdout.WriteString(text)
		return err
	}

	res := (*convert.Result)(nil)
	command := typed
	if err == nil {
		command = render(j, config)
		slog.Info("running", "command", command)
		for _, in := range inferred {
			slog.Info("inferred", "flag", in.Flag, "value", in.Value, "from", in.From)
		}
		res, err = run(cmd.Context())
		if res != nil {
			res.Job = j
			res.Inferred = append(res.Inferred, inferred...)
		}
	}
	if res == nil {
		res = convert.NewResult()
		stage := "run"
		if errors.Is(err, convert.ErrUsage) {
			stage = "usage"
		}
		res.AddError(stage, "", err)
	}
	res.Command = command
	for _, e := range res.Errors {
		slog.Error(e.Message, "stage", e.Stage, "subject", e.Subject)
	}
	for _, o := range res.Outputs {
		if o.Path == "" && o.Rows == 0 {
			slog.Info("no rows", "table", o.Table)
			continue
		}
		slog.Info("wrote", "kind", o.Kind, "path", o.Path, "table", o.Table, "rows", o.Rows)
	}
	code := res.Finish(err, time.Since(start))
	slog.Info("done", "status", res.Status, "exit_code", code, "outputs", len(res.Outputs), "errors", len(res.Errors), "elapsed_ms", res.ElapsedMS)
	if path, _ := cmd.Flags().GetString("result"); path != "" {
		if werr := writeResult(path, res); werr != nil {
			slog.Error("writing result", "path", path, "error", werr)
			if code == convert.ExitOK {
				code = convert.ExitFatal
			}
		}
	}
	if code != convert.ExitOK {
		return exitError{code}
	}
	return nil
}

// resultOnStdout is a usage error when --result - would share standard
// output with the run's own output there.
func resultOnStdout(cmd *cobra.Command) error {
	if path, _ := cmd.Flags().GetString("result"); path == "-" {
		_ = cmd.Flags().Set("result", "") // nor does the Result of this error go there
		return usagef("--result -: standard output carries the run's output; give --result a path")
	}
	return nil
}

func writeResult(path string, res *convert.Result) error {
	b, err := json.MarshalIndent(res, "", "  ")
	if err != nil {
		return err
	}
	b = append(b, '\n')
	if path == "-" {
		_, err = os.Stdout.Write(b)
		return err
	}
	return os.WriteFile(path, b, 0o644)
}

// commandLine is the command as typed, in long form: each flag given as
// --name value in name order (--result left out: it says where the record
// goes, not what was run), then the arguments. It names a run that was
// refused before it had a Job to render.
func commandLine(cmd *cobra.Command, args []string) string {
	words := strings.Fields(cmd.CommandPath())
	cmd.Flags().Visit(func(f *pflag.Flag) {
		name := "--" + f.Name
		switch {
		case f.Name == "result":
		case f.Value.Type() == "bool":
			if f.Value.String() != "true" {
				name += "=false"
			}
			words = append(words, name)
		case f.NoOptDefVal != "": // its value is only read when joined with "="
			words = append(words, name+"="+shellQuote(flagValue(f)))
		default:
			words = append(words, name, shellQuote(flagValue(f)))
		}
	})
	for _, a := range args {
		words = append(words, shellQuote(a))
	}
	return strings.Join(words, " ")
}

// flagValue is f's value as it is typed: a list's values joined with commas.
func flagValue(f *pflag.Flag) string {
	if sv, ok := f.Value.(pflag.SliceValue); ok {
		return strings.Join(sv.GetSlice(), ",")
	}
	return fmt.Sprint(f.Value)
}
