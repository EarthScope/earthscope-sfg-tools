package main

import (
	"regexp"
	"strconv"
	"strings"
)

// render is j as the verb command that makes it, in long form: the inverse
// of the verbs' resolvers. config is the catalog configuration the catalogs
// are named in ("" leaves --config out).
func render(j Job, config string) string {
	verb := pairs[[2]string{j.Source.Kind, j.Sink.Kind}]
	words := append([]string{"sfg"}, strings.Fields(verb)...)
	add := func(flag, v string) {
		if v != "" {
			words = append(words, flag, shellQuote(v))
		}
	}
	on := func(flag string, yes bool) {
		if yes {
			words = append(words, flag)
		}
	}
	list := func(flag string, vs []string) { add(flag, strings.Join(vs, ",")) }
	catalog := func(c *Catalog, name, database string) {
		if c != nil {
			add(name, c.Name)
			add(database, c.Database)
		}
	}
	uses := j.Source.Catalog != nil || j.Sink.Catalog != nil ||
		(j.Sink.QC != nil && j.Sink.QC.Catalog != nil) ||
		(j.Sink.Rinex != nil && j.Sink.Rinex.QC != nil && j.Sink.Rinex.QC.Catalog != nil)
	if uses {
		add("--config", config)
	}
	window := func() {
		if w := j.Select.Window; w != nil {
			add("--start", w.Start)
			add("--end", w.End)
		}
	}
	tableSink := func() {
		if j.Sink.Kind == KindArrow {
			on("--stdout", true)
			return
		}
		add("--format", j.Sink.Format)
		add("--file-prefix", j.Sink.Prefix)
		add("--out-dir", j.Sink.Dir)
	}
	// dir is --out-dir, or --stdout for "-".
	dir := func() {
		if j.Sink.Dir == "-" {
			on("--stdout", true)
			return
		}
		add("--out-dir", j.Sink.Dir)
	}
	workers := func() {
		if j.Exec != nil && j.Exec.Workers != 0 {
			add("--workers", strconv.Itoa(j.Exec.Workers))
		}
	}
	qcFormats := func(q *QCSink) {
		add("--report-format", q.ReportFormat)
		add("--table-format", q.TableFormat)
	}

	switch verb {
	case "ingest":
		catalog(j.Sink.Catalog, "--catalog", "--database")
		add("--scope", j.Select.Scope)
		list("--table", j.Select.Tables)
		list("--file-type", j.Source.FileTypes)
		list("--log-source", j.Select.LogSources)
		workers()
		on("--stdin", j.Source.Kind == KindArrow)
	case "parse":
		add("--scope", j.Select.Scope)
		list("--table", j.Select.Tables)
		if len(j.Source.FileTypes) == 0 {
			add("--file-type", j.Source.ReadAs)
		}
		list("--file-type", j.Source.FileTypes)
		list("--log-source", j.Select.LogSources)
		workers()
		tableSink()
	case "export":
		catalog(j.Source.Catalog, "--catalog", "--database")
		list("--table", j.Select.Tables)
		add("--scope", j.Select.Scope)
		list("--log-source", j.Select.LogSources)
		window()
		list("--columns", j.Select.Columns)
		tableSink()
	case "rinex export":
		rs := j.Sink.Rinex
		if rs == nil {
			rs = &RinexSink{}
		}
		catalog(j.Source.Catalog, "--catalog", "--database")
		add("--scope", j.Select.Scope)
		list("--log-source", j.Select.LogSources)
		window()
		add("--settings", rs.Settings)
		if rs.ModuloMS != 0 {
			add("--modulo-ms", strconv.FormatInt(rs.ModuloMS, 10))
		}
		on("--hatanaka", strings.HasPrefix(rs.Compression, "crx"))
		on("--gzip", strings.HasSuffix(rs.Compression, "gz"))
		if q := rs.QC; q != nil {
			words = append(words, "--qc="+shellQuote(strings.Join(q.Output, ",")))
			catalog(q.Catalog, "--qc-catalog", "--qc-database")
			qcFormats(q)
		}
		add("--file-prefix", j.Sink.Prefix)
		add("--out-dir", j.Sink.Dir)
	case "rinex qc":
		q := j.Sink.QC
		if q == nil {
			q = &QCSink{}
		}
		list("--output", q.Output)
		catalog(q.Catalog, "--catalog", "--database")
		qcFormats(q)
		add("--scope", j.Select.Scope)
		add("--log-source", q.LogSource)
		add("--file-prefix", j.Sink.Prefix)
		dir()
	case "convert":
		c := ""
		if j.Sink.Rinex != nil {
			c = j.Sink.Rinex.Compression
		}
		on("--to-rinex", c == "none")
		on("--to-crinex", strings.HasPrefix(c, "crx"))
		on("--gzip", c == "crx.gz")
		add("--file-prefix", j.Sink.Prefix)
		dir()
	}
	for _, p := range j.Source.Paths {
		words = append(words, shellQuote(p))
	}
	return strings.Join(words, " ")
}

var shellSafe = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./-]+$`)

// shellQuote is s as one POSIX shell word.
func shellQuote(s string) string {
	if shellSafe.MatchString(s) {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}
