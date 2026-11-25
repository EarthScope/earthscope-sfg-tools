package rinexqc

import (
	"fmt"
	"strings"
)

// String is the teqc-style text report.
func (r Report) String() string {
	h, es, mp, snr, ionObs, slipCount, gaps := r.Header, r.Epochs, r.Multipath, r.SNR, r.IonObs, r.SlipCount, r.Gaps
	var b strings.Builder
	w := func(s string, a ...any) { fmt.Fprintf(&b, s, a...) }

	w("========================================================================\n")
	w("  GNSS RINEX Observation Quality Check Report (teqc-style, Go)\n")
	w("========================================================================\n\n")

	w("  Filename:          %s\n", h.FileName)
	w("  RINEX version:     %s\n", h.Version)
	w("  Receiver:          %s\n", h.Receiver)
	w("  Antenna:           %s\n", h.Antenna)
	w("  Approx position:   X=%.4f  Y=%.4f  Z=%.4f\n\n", h.ApproxPosition[0], h.ApproxPosition[1], h.ApproxPosition[2])

	w("  Time Summary\n")
	w("  ----------------------------------------\n")
	w("  First epoch:       %s\n", es.FirstEpoch.Format("2006-01-02 15:04:05"))
	w("  Last epoch:        %s\n", es.LastEpoch.Format("2006-01-02 15:04:05"))
	w("  Time span:         %.2f hours\n", es.TimeSpanHours)
	w("  Interval:          %.0f seconds\n", es.IntervalSec)
	w("  Epochs observed:   %d\n", es.NEpochs)
	w("  Epochs expected:   %d\n", es.ExpectedEpochs)
	comp := 0.0
	if es.ExpectedEpochs > 0 {
		comp = float64(es.NEpochs) / float64(es.ExpectedEpochs) * 100.0
	}
	w("  Completeness:      %.1f%%\n\n", comp)

	w("  Satellite Summary\n")
	w("  ----------------------------------------\n")
	w("  Mean SVs/epoch:    %.1f\n", es.SVsMean)
	w("  Min SVs/epoch:     %d\n", es.SVsMin)
	w("  Max SVs/epoch:     %d\n\n", es.SVsMax)

	if len(mp) > 0 {
		w("  Multipath (code-minus-carrier)\n")
		w("  ------------------------------------------------------------\n")
		w("  %-8s %12s %12s %8s\n", "SV", "MP1 RMS (m)", "MP2 RMS (m)", "#obs")
		w("  ------------------------------------------------------------\n")
		keys := sortedKeys(mp)
		all1 := []float64{}
		all2 := []float64{}
		totalObs := 0
		for _, sv := range keys {
			s := mp[sv]
			mp1str := "n/a"
			mp2str := "n/a"
			if s.MP1RMS != nil {
				mp1str = fmt.Sprintf("%.4f", *s.MP1RMS)
				all1 = append(all1, *s.MP1RMS)
			}
			if s.MP2RMS != nil {
				mp2str = fmt.Sprintf("%.4f", *s.MP2RMS)
				all2 = append(all2, *s.MP2RMS)
			}
			totalObs += s.NObs
			w("  %-8s %12s %12s %8d\n", sv, mp1str, mp2str, s.NObs)
		}
		w("  ------------------------------------------------------------\n")
		if len(all1) > 0 && len(all2) > 0 {
			w("  %-8s %12.4f %12.4f %8d\n", "Overall", floatMean(all1), floatMean(all2), totalObs)
		}
		w("\n")
	}

	w("  Ionospheric / Slip Summary\n")
	w("  ----------------------------------------\n")
	w("  ION slips detected: %d\n", slipCount)
	w("  Observations:       %d\n", ionObs)
	if ionObs > 0 {
		ratio := float64(ionObs) / float64(maxInt(slipCount, 1))
		w("  Obs/slip ratio:     %.0f\n", ratio)
	}
	w("\n")

	for _, band := range []string{"S1", "S2", "S5"} {
		svMap, ok := snr[band]
		if !ok {
			continue
		}
		label := map[string]string{"S1": "L1", "S2": "L2", "S5": "L5"}[band]
		w("  Signal-to-Noise Ratio (%s)\n", label)
		w("  -------------------------------------------------------\n")
		w("  %-8s %8s %8s %8s %8s %8s\n", "SV", "Mean", "Std", "Min", "Max", "#obs")
		w("  -------------------------------------------------------\n")
		keys := sortedKeys(svMap)
		means := []float64{}
		for _, sv := range keys {
			s := svMap[sv]
			means = append(means, s.Mean)
			w("  %-8s %8.1f %8.1f %8.1f %8.1f %8d\n", sv, s.Mean, s.Std, s.Min, s.Max, s.N)
		}
		w("  -------------------------------------------------------\n")
		if len(means) > 0 {
			w("  %-8s %8.1f\n", "Overall", floatMean(means))
		}
		w("\n")
	}

	if len(gaps) > 0 {
		total := 0
		for _, g := range gaps {
			total += len(g)
		}
		w("  Data Gaps (>10 min)\n")
		w("  ------------------------------------------------------------\n")
		w("  Total gaps:  %d\n", total)
		keys := sortedKeys(gaps)
		for _, sv := range keys {
			for _, g := range gaps[sv] {
				w("    %s  %s → %s  (%.1f min)\n",
					sv,
					g.Start.Format("2006-01-02 15:04:05"),
					g.End.Format("2006-01-02 15:04:05"),
					g.DurationSec/60.0)
			}
		}
		w("\n")
	}

	w("========================================================================\n")
	return b.String()
}
