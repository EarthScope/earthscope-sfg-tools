// Package pride parses PRIDE PPP-AR (pdp3) kinematic solutions, kin files,
// into the Level 1 gnss_antenna_positions_ppp table, one row per epoch, with
// each epoch's phase-residual WRMS from the residual file PRIDE writes beside
// it (res_<yyyyddd>_<site>, or the same with .res). It follows es_sfgtools'
// kin_to_kin_position_df: times are Mjd + Sod as written, which PRIDE gives
// in GPS time, stored without converting to UTC (the column is GPS time), and
// WRMS is sqrt(Σ w·r² / Σ w) of the epoch's phase residuals, in millimetres.
package pride

import (
	"bufio"
	"fmt"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// mjdEpoch is Modified Julian Date 0.
var mjdEpoch = time.Date(1858, 11, 17, 0, 0, 0, 0, time.UTC)

// wrmsTolerance is how far a residual epoch may be from a kin epoch and still
// be its WRMS.
const wrmsTolerance = 10 * time.Millisecond

// Parse parses the kin file at path, and its res file if there is one, into
// gnss_antenna_positions_ppp rows of the PRIDE product. A kin file with no
// END OF HEADER is an error; one with no epochs has no rows. Without a res
// file every row's WRMS is null.
func Parse(path string) (fileparse.ParseResults, error) {
	res := fileparse.NewParseResults(path, fileid.ProductPRIDE)
	rows, err := readKin(path)
	if err != nil {
		return res, err
	}
	if resPath := residualPath(path); resPath != "" {
		wrms, err := readWRMS(resPath)
		if err != nil {
			return res, fmt.Errorf("%s: %w", filepath.Base(resPath), err)
		}
		matchWRMS(rows, wrms)
	} else {
		slog.Warn("PRIDE kin file has no res file: wrms is null", "path", path)
	}
	fileparse.AddAll(&res, rows)
	return res, nil
}

// residualPath is the res file of the kin file at path, in its directory:
// kin_ replaced by res_ and any extension dropped, with or without .res. It
// is "" if neither exists.
func residualPath(path string) string {
	base := filepath.Base(path)
	stem := strings.TrimSuffix(base, filepath.Ext(base))
	if !strings.HasPrefix(stem, "kin_") {
		return ""
	}
	stem = "res_" + strings.TrimPrefix(stem, "kin_")
	for _, name := range []string{stem + ".res", stem} {
		p := filepath.Join(filepath.Dir(path), name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p
		}
	}
	return ""
}

// readKin reads the epochs after END OF HEADER: Mjd Sod X Y Z Lat Lon Height
// Nsat <per-system counts> PDOP. Comment lines (starting *) are skipped, a
// lone * mark within a line is dropped, and a data line that does not parse
// is an error naming its line number.
func readKin(path string) ([]schema.GNSSAntennaPositionsPPP, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	src := fileid.Product(fileid.ProductPRIDE)
	var (
		rows   []schema.GNSSAntennaPositionsPPP
		header = true
		line   int
	)
	for sc.Scan() {
		line++
		text := strings.TrimSpace(sc.Text())
		if header {
			header = text != "END OF HEADER"
			continue
		}
		if text == "" || strings.HasPrefix(text, "*") {
			continue
		}
		// PRIDE marks some epochs (e.g. too few satellites) with a lone *
		// after Sod; es_sfgtools drops the mark and keeps the epoch.
		fields := slices.DeleteFunc(strings.Fields(text), func(f string) bool { return f == "*" })
		row, err := kinRow(fields)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", line, err)
		}
		row.Row = schema.Row{LogSource: src}
		rows = append(rows, row)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if header {
		return nil, fmt.Errorf("no END OF HEADER: not a PRIDE kin file")
	}
	return rows, nil
}

// kinRow parses one kin epoch's fields.
func kinRow(fields []string) (schema.GNSSAntennaPositionsPPP, error) {
	var row schema.GNSSAntennaPositionsPPP
	if len(fields) < 10 {
		return row, fmt.Errorf("%d fields, want Mjd Sod X Y Z Lat Lon Height Nsat ... PDOP", len(fields))
	}
	num := make([]float64, 0, 9)
	for _, s := range append(fields[:8:8], fields[len(fields)-1]) {
		v, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return row, fmt.Errorf("field %q: %w", s, err)
		}
		num = append(num, v)
	}
	nsat, err := strconv.ParseInt(fields[8], 10, 32)
	if err != nil {
		return row, fmt.Errorf("Nsat %q: %w", fields[8], err)
	}
	row.Time = mjdTime(num[0], num[1])
	row.X, row.Y, row.Z = num[2], num[3], num[4]
	row.NumberOfSatellites = int32(nsat)
	row.PDOP = num[8]
	return row, nil
}

// mjdTime is the time at second sod of Modified Julian Date mjd, to the
// microsecond, on the same scale as mjd and sod (GPS time for kin files): no
// leap seconds are applied.
func mjdTime(mjd, sod float64) time.Time {
	day := mjdEpoch.AddDate(0, 0, int(mjd))
	return day.Add(time.Duration(math.Round(sod*1e6)) * time.Microsecond)
}

// epochWRMS is one residual epoch's WRMS.
type epochWRMS struct {
	t    time.Time
	wrms float64 // mm
}

// readWRMS reads the res file's epochs: each TIM line (TIM yyyy mm dd hh mm
// ss.s ...) is followed by one line per satellite whose second field is the
// phase residual [cycles] and fourth its weight (Fortran D exponent). Epochs
// come out in file order.
func readWRMS(path string) ([]epochWRMS, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	var (
		out         []epochWRMS
		cur         *epochWRMS
		sumSq, sumW float64
		line        int
	)
	flush := func() {
		if cur != nil && sumW > 0 {
			cur.wrms = math.Sqrt(sumSq/sumW) * 1000
			out = append(out, *cur)
		}
		cur, sumSq, sumW = nil, 0, 0
	}
	for sc.Scan() {
		line++
		fields := strings.Fields(sc.Text())
		if len(fields) == 0 {
			continue
		}
		if fields[0] == "TIM" {
			flush()
			t, err := timLine(fields)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", line, err)
			}
			cur = &epochWRMS{t: t}
			continue
		}
		if cur == nil || len(fields) < 4 {
			continue // header, or a line outside an epoch
		}
		r, err1 := strconv.ParseFloat(fields[1], 64)
		w, err2 := strconv.ParseFloat(strings.ReplaceAll(fields[3], "D", "E"), 64)
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("line %d: residual %q or weight %q is not a number", line, fields[1], fields[3])
		}
		sumSq += r * r * w
		sumW += w
	}
	flush()
	return out, sc.Err()
}

// timLine is the time of a TIM line, to the microsecond.
func timLine(fields []string) (time.Time, error) {
	if len(fields) < 7 {
		return time.Time{}, fmt.Errorf("TIM line has %d fields, want TIM yyyy mm dd hh mm ss", len(fields))
	}
	var ymdhm [5]int
	for i := range ymdhm {
		v, err := strconv.Atoi(fields[i+1])
		if err != nil {
			return time.Time{}, fmt.Errorf("TIM field %q: %w", fields[i+1], err)
		}
		ymdhm[i] = v
	}
	sec, err := strconv.ParseFloat(fields[6], 64)
	if err != nil {
		return time.Time{}, fmt.Errorf("TIM seconds %q: %w", fields[6], err)
	}
	t := time.Date(ymdhm[0], time.Month(ymdhm[1]), ymdhm[2], ymdhm[3], ymdhm[4], 0, 0, time.UTC)
	return t.Add(time.Duration(math.Round(sec*1e6)) * time.Microsecond), nil
}

// matchWRMS sets each row's WRMS to that of the residual epoch nearest its
// time, within wrmsTolerance; rows with none keep a null WRMS. Both are in
// time order as PRIDE writes them.
func matchWRMS(rows []schema.GNSSAntennaPositionsPPP, wrms []epochWRMS) {
	j := 0
	for i := range rows {
		t := rows[i].Time
		for j+1 < len(wrms) && wrms[j+1].t.Sub(t).Abs() <= wrms[j].t.Sub(t).Abs() {
			j++
		}
		if j < len(wrms) && wrms[j].t.Sub(t).Abs() <= wrmsTolerance {
			v := wrms[j].wrms
			rows[i].WRMS = &v
		}
	}
}
