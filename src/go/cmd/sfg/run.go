package main

import (
	"encoding/json"
	"os"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/convert"
)

const jobHelp = "A Job is one run as a document, JSON or YAML: source (what is read), select (what is kept), " +
	"sink (where it is written) and, optionally, exec. It carries its catalogs whole, so sfg run reads no " +
	"configuration, and it states every key: null, or \"\" for text, where the run does not use one. " +
	"sfg schema job is its JSON Schema, and sfg plan VERB ... writes the Job of a verb."

var runCmd = &cobra.Command{
	Use:   "run -f JOB|-",
	Short: "Run a Job document",
	Long: "Run the Job in the file -f names, or on standard input with -f -. " + jobHelp + "\n\n" +
		"Nothing is inferred: a missing or unknown key is a usage error, and so is a RINEX sink without " +
		"its one log source. The Result (--result) records the Job, and as command the verb that makes " +
		"it.\n\n" + exitCodes,
	Args:         cobra.NoArgs,
	SilenceUsage: true,
	RunE: func(cmd *cobra.Command, args []string) error {
		path, _ := cmd.Flags().GetString("file")
		if path == "" {
			return usagef("run needs -f, the Job file, or -f - for standard input")
		}
		j, err := loadJob(path)
		if err == nil {
			err = j.strict()
		}
		if err == nil && path == "-" && j.Source.Kind == KindArrow {
			err = usagef("an arrow source reads standard input: give the Job in a file")
		}
		return execute(cmd, j, nil, err, commandLine(cmd, args), "")
	},
}

var planCmd = &cobra.Command{
	Use:   "plan [--command] VERB ... | plan [--command] -f JOB",
	Short: "Show the Job a verb would run, or its long-form command, and run nothing",
	Long: "Resolve a verb and its flags into its Job and print it as YAML, running nothing: " +
		"sfg plan export --database gnssa_l0 ... > job.yaml, then sfg run -f job.yaml. Each value the verb " +
		"inferred is a comment at the top. --plan on any verb does the same. With --command the long-form " +
		"verb command is printed instead; sfg plan --command -f JOB prints the command of a Job document.\n\n" +
		jobHelp,
	DisableFlagParsing: true,
	SilenceUsage:       true,
	RunE: func(cmd *cobra.Command, args []string) error {
		mode := "yaml"
		if i := slices.Index(args, "--command"); i >= 0 {
			mode, args = "command", slices.Delete(slices.Clone(args), i, i+1)
		}
		switch {
		case len(args) == 0 || args[0] == "-h" || args[0] == "--help":
			return cmd.Help()
		case args[0] == "plan":
			return usagef("plan takes a verb, not itself")
		case args[0] == "-f":
			if len(args) != 2 {
				return usagef("plan -f takes one Job file")
			}
			j, err := loadJob(args[1])
			if err != nil {
				return err
			}
			planMode = mode
			return execute(cmd, j, nil, nil, "", "")
		}
		planMode = mode
		rootCmd.SetArgs(args)
		return rootCmd.Execute()
	},
}

var schemaCmd = &cobra.Command{
	Use:       "schema job|result",
	Short:     "Print the JSON Schema of a Job or of a Result",
	Long:      "Print the JSON Schema of the Job document sfg run takes, or of the Result document --result writes.",
	Args:      cobra.ExactArgs(1),
	ValidArgs: []string{"job", "result"},
	RunE: func(_ *cobra.Command, args []string) error {
		var s map[string]any
		switch args[0] {
		case "job":
			s = jsonSchema(reflect.TypeFor[Job]())
			s["title"] = "sfg Job"
		case "result":
			s = jsonSchema(reflect.TypeFor[convert.Result]())
			s["title"] = "sfg Result"
			s["properties"].(map[string]any)["job"] = jsonSchema(reflect.TypeFor[*Job]())
		default:
			return usagef("schema %q: want job or result", args[0])
		}
		s["$schema"] = "https://json-schema.org/draft/2020-12/schema"
		b, err := json.MarshalIndent(s, "", "  ")
		if err != nil {
			return err
		}
		_, err = os.Stdout.Write(append(b, '\n'))
		return err
	},
}

// jsonSchema is the JSON Schema of the JSON form of t: a struct's fields are
// all required but the omitempty ones, and a pointer, list or map may be
// null.
func jsonSchema(t reflect.Type) map[string]any {
	switch t.Kind() {
	case reflect.Pointer:
		return map[string]any{"anyOf": []any{jsonSchema(t.Elem()), map[string]any{"type": "null"}}}
	case reflect.Struct:
		if t == reflect.TypeFor[time.Time]() {
			return map[string]any{"type": "string", "format": "date-time"}
		}
		props, required := map[string]any{}, []string{}
		for i := range t.NumField() {
			name, opts, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
			if !t.Field(i).IsExported() || name == "" || name == "-" {
				continue
			}
			props[name] = jsonSchema(t.Field(i).Type)
			if opts != "omitempty" {
				required = append(required, name)
			}
		}
		return map[string]any{"type": "object", "properties": props, "required": required, "additionalProperties": false}
	case reflect.Slice:
		return map[string]any{"type": []any{"array", "null"}, "items": jsonSchema(t.Elem())}
	case reflect.Map:
		return map[string]any{"type": []any{"object", "null"}, "additionalProperties": jsonSchema(t.Elem())}
	case reflect.String:
		return map[string]any{"type": "string"}
	case reflect.Bool:
		return map[string]any{"type": "boolean"}
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return map[string]any{"type": "integer"}
	case reflect.Float32, reflect.Float64:
		return map[string]any{"type": "number"}
	}
	return map[string]any{} // anything
}

func init() {
	runCmd.Flags().StringP("file", "f", "", "the Job file, JSON or YAML; - reads standard input")
	rootCmd.AddCommand(runCmd, planCmd, schemaCmd)
}
