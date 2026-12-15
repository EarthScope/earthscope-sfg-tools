package rinexqc

import (
	"maps"
	"slices"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// Rows is r as rinex_qc rows (schema.RinexQC), one per satellite with
// multipath, SNR or gap statistics, in satellite order. Every row carries
// the file's name, who made it and its first epoch (time). The rows' log
// source is the RINEXQC product, so their stream EDID is
// network.station.campaign.RINEXQC.
func Rows(r Report) []schema.RinexQC {
	src := fileid.Product(fileid.ProductRINEXQC)
	sats := map[string]bool{}
	for sv := range r.Multipath {
		sats[sv] = true
	}
	for _, bySV := range r.SNR {
		for sv := range bySV {
			sats[sv] = true
		}
	}
	for sv := range r.Gaps {
		sats[sv] = true
	}
	h := r.Header
	rows := make([]schema.RinexQC, 0, len(sats))
	for _, sv := range slices.Sorted(maps.Keys(sats)) {
		row := schema.RinexQC{
			Row:       schema.Row{LogSource: src},
			Time:      r.Epochs.FirstEpoch,
			FileName:  h.FileName,
			Program:   optString(h.Program),
			RunBy:     optString(h.RunBy),
			Created:   optString(h.Created),
			Satellite: sv,
		}
		if mp, ok := r.Multipath[sv]; ok {
			row.MP1RMS, row.MP2RMS, row.MPObs = mp.MP1RMS, mp.MP2RMS, int32(mp.NObs)
		}
		row.SNRL1Mean, row.SNRL1Std, row.SNRL1Min, row.SNRL1Max, row.SNRL1Obs = snr(r.SNR["S1"], sv)
		row.SNRL2Mean, row.SNRL2Std, row.SNRL2Min, row.SNRL2Max, row.SNRL2Obs = snr(r.SNR["S2"], sv)
		row.SNRL5Mean, row.SNRL5Std, row.SNRL5Min, row.SNRL5Max, row.SNRL5Obs = snr(r.SNR["S5"], sv)
		for _, g := range r.Gaps[sv] {
			row.Gaps++
			row.GapTotalS += g.DurationSec
			if row.GapMaxS == nil || g.DurationSec > *row.GapMaxS {
				d := g.DurationSec
				row.GapMaxS = &d
			}
		}
		rows = append(rows, row)
	}
	return rows
}

// snr is sv's statistics in one band's map; nulls and 0 when it has none.
func snr(bySV map[string]SVStats, sv string) (mean, std, lo, hi *float64, n int32) {
	s, ok := bySV[sv]
	if !ok || s.N == 0 {
		return nil, nil, nil, nil, 0
	}
	return &s.Mean, &s.Std, &s.Min, &s.Max, int32(s.N)
}

// optString is &v, or nil when v is empty.
func optString(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// Parse checks the RINEX observation file at path (Analyze with default
// Options) into rinex_qc rows, for the parser registry.
func Parse(path string) (fileparse.ParseResults, error) {
	res := fileparse.NewParseResults(path, fileid.ProductRINEXQC)
	rep, err := Analyze(path, Options{})
	if err != nil {
		return res, err
	}
	fileparse.AddAll(&res, Rows(rep))
	return res, nil
}
