// Command gen_readme rewrites the mermaid diagram in pkg/README.md from the
// log sources declared in package earthscope. It first runs
// earthscope.CheckDefinitions and registry.CheckRegistry. With -check it changes nothing and exits 1 if
// the diagram is out of date. Run it from src/go.
package main

import (
	"flag"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/registry"
)

const (
	readme = "pkg/README.md"
	open   = "```mermaid\n"
	closer = "```"
)

func main() {
	check := flag.Bool("check", false, "exit 1 if the README diagram is out of date, without writing")
	flag.Parse()
	if err := run(*check); err != nil {
		fmt.Fprintln(os.Stderr, "gen_readme:", err)
		os.Exit(1)
	}
}

func run(check bool) error {
	if err := earthscope.CheckDefinitions(); err != nil {
		return err
	}
	if err := registry.CheckRegistry(); err != nil {
		return err
	}
	data, err := os.ReadFile(readme)
	if err != nil {
		return err
	}
	text := string(data)
	start := strings.Index(text, open)
	if start < 0 {
		return fmt.Errorf("%s: no mermaid block", readme)
	}
	start += len(open)
	end := strings.Index(text[start:], closer)
	if end < 0 {
		return fmt.Errorf("%s: unterminated mermaid block", readme)
	}
	end += start
	updated := text[:start] + sourcesMermaid() + text[end:]
	if updated == text {
		return nil
	}
	if check {
		return fmt.Errorf("%s: diagram out of date; run go run ./dev/gen_readme", readme)
	}
	return os.WriteFile(readme, []byte(updated), 0o644)
}

// sourcesMermaid renders the Level 0 flow as a mermaid flowchart: each file
// type, the tables its log sources feed, and the log sources of each table.
// It is generated from the Sources of earthscope.GNSSA_L0's tables, in their order, so
// the README diagram cannot drift from what the parsers stamp.
func sourcesMermaid() string {
	var fileTypes []fileid.InputFileType
	tableOf := map[fileid.InputFileType][]string{} // file type -> tables, in order
	for _, t := range earthscope.GNSSA_L0.Tables {
		for _, s := range t.Sources {
			if !slices.Contains(fileTypes, s.FileType) {
				fileTypes = append(fileTypes, s.FileType)
			}
			if !slices.Contains(tableOf[s.FileType], t.Name) {
				tableOf[s.FileType] = append(tableOf[s.FileType], t.Name)
			}
		}
	}
	var b strings.Builder
	line := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	line("flowchart LR")
	line("    %%%% File types")
	for _, ft := range fileTypes {
		line("    %s[%s]", ft, ft)
	}
	line("")
	line("    %%%% Level 0 tables")
	for _, t := range earthscope.GNSSA_L0.Tables {
		line("    %s[(%s)]", t.Name, t.Name)
	}
	line("")
	line("    %%%% File type -> table")
	for _, ft := range fileTypes {
		for _, t := range tableOf[ft] {
			line("    %s --> %s", ft, t)
		}
	}
	line("")
	line("    %%%% Table -> log source (labelled file type · log source)")
	for _, t := range earthscope.GNSSA_L0.Tables {
		for _, s := range t.Sources {
			line("    %s --> %s([%s · %s])", t.Name, nodeID(s), s.FileType, s.LogType)
		}
	}
	return b.String()
}

var nonWord = regexp.MustCompile(`[^A-Za-z0-9_]`)

// nodeID is a log source's mermaid node ID, unique per (file type, name).
func nodeID(s fileid.LogSource) string {
	return nonWord.ReplaceAllString(string(s.FileType)+"_"+string(s.LogType), "_")
}
