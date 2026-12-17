package rinexqc

import (
	"math"
	"sort"
	"time"
)

const (
	CLIGHT = 299792458.0
	F_L1   = 1575.42e6
	F_L2   = 1227.60e6

	LAM_L1 = CLIGHT / F_L1
	LAM_L2 = CLIGHT / F_L2

	GAMMA12      = (F_L1 / F_L2) * (F_L1 / F_L2)
	MP1Coeff     = 2.0 / (GAMMA12 - 1.0)
	MP2Coeff     = MP1Coeff * GAMMA12
	IONCoeff21   = (F_L1 * F_L1) / ((F_L1 * F_L1) - (F_L2 * F_L2))
	IONJumpThres = 400.0
	GapMinSec    = 10.0 * 60.0
)

type SVStats struct {
	Mean float64 `json:"mean"`
	Std  float64 `json:"std"`
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	N    int     `json:"n"`
}

type MPStats struct {
	MP1RMS *float64 `json:"mp1_rms"`
	MP2RMS *float64 `json:"mp2_rms"`
	NObs   int      `json:"obs"`
}

type GapEntry struct {
	Start       time.Time `json:"start"`
	End         time.Time `json:"end"`
	DurationSec float64   `json:"duration_sec"`
}

type EpochSummary struct {
	NEpochs        int       `json:"epochs"`
	FirstEpoch     time.Time `json:"first_epoch"`
	LastEpoch      time.Time `json:"last_epoch"`
	TimeSpanHours  float64   `json:"time_span_hours"`
	IntervalSec    float64   `json:"interval_sec"`
	ExpectedEpochs int       `json:"expected_epochs"`
	SVsMean        float64   `json:"svs_mean"`
	SVsMin         int       `json:"svs_min"`
	SVsMax         int       `json:"svs_max"`
}

type timeVal struct {
	T time.Time
	V float64
}

func groupBySV(records []obsRecord) map[string][]obsRecord {
	out := map[string][]obsRecord{}
	for _, r := range records {
		out[r.SV] = append(out[r.SV], r)
	}
	for sv := range out {
		sort.Slice(out[sv], func(i, j int) bool {
			return out[sv][i].Epoch.Before(out[sv][j].Epoch)
		})
	}
	return out
}

func epochSummaryCalc(records []obsRecord, intervalSec float64) (EpochSummary, map[time.Time]int) {
	epochCounts := map[time.Time]int{}
	for _, r := range records {
		epochCounts[r.Epoch]++
	}
	epochs := make([]time.Time, 0, len(epochCounts))
	for t := range epochCounts {
		epochs = append(epochs, t)
	}
	sort.Slice(epochs, func(i, j int) bool { return epochs[i].Before(epochs[j]) })

	if len(epochs) == 0 {
		return EpochSummary{}, epochCounts
	}

	first := epochs[0]
	last := epochs[len(epochs)-1]
	spanHours := last.Sub(first).Seconds() / 3600.0
	expected := int(last.Sub(first).Seconds()/intervalSec) + 1

	minSV := math.MaxInt32
	maxSV := 0
	sum := 0.0
	for _, t := range epochs {
		n := epochCounts[t]
		if n < minSV {
			minSV = n
		}
		if n > maxSV {
			maxSV = n
		}
		sum += float64(n)
	}

	return EpochSummary{
		NEpochs:        len(epochs),
		FirstEpoch:     first,
		LastEpoch:      last,
		TimeSpanHours:  spanHours,
		IntervalSec:    intervalSec,
		ExpectedEpochs: expected,
		SVsMean:        sum / float64(len(epochs)),
		SVsMin:         minSV,
		SVsMax:         maxSV,
	}, epochCounts
}

func computeMultipath(records []obsRecord, intervalSec float64) map[string]MPStats {
	bySV := groupBySV(records)
	res := map[string]MPStats{}
	gapThreshold := math.Max(intervalSec*2.0, 900.0)

	for sv, arr := range bySV {
		var mp1Series []timeVal
		var mp2Series []timeVal
		for _, r := range arr {
			l1, okL1 := r.Values["L1"]
			l2, okL2 := r.Values["L2"]
			if !(okL1 && okL2) {
				continue
			}
			if p1, ok := r.Values["P1"]; ok {
				v := p1 - (1.0+MP1Coeff)*LAM_L1*l1 + MP1Coeff*LAM_L2*l2
				mp1Series = append(mp1Series, timeVal{T: r.Epoch, V: v})
			} else if c1, ok := r.Values["C1"]; ok {
				v := c1 - (1.0+MP1Coeff)*LAM_L1*l1 + MP1Coeff*LAM_L2*l2
				mp1Series = append(mp1Series, timeVal{T: r.Epoch, V: v})
			}
			if p2, ok := r.Values["P2"]; ok {
				v := p2 - MP2Coeff*LAM_L1*l1 + (MP2Coeff-1.0)*LAM_L2*l2
				mp2Series = append(mp2Series, timeVal{T: r.Epoch, V: v})
			} else if c2, ok := r.Values["C2"]; ok {
				v := c2 - MP2Coeff*LAM_L1*l1 + (MP2Coeff-1.0)*LAM_L2*l2
				mp2Series = append(mp2Series, timeVal{T: r.Epoch, V: v})
			}
		}

		arcDetrend := func(series []timeVal) []float64 {
			if len(series) == 0 {
				return nil
			}
			corr := make([]float64, len(series))
			start := 0
			for i := 1; i <= len(series); i++ {
				boundary := i == len(series)
				if !boundary {
					dt := series[i].T.Sub(series[i-1].T).Seconds()
					if dt > gapThreshold {
						boundary = true
					}
				}
				if boundary {
					sum, n := 0.0, 0
					for k := start; k < i; k++ {
						sum += series[k].V
						n++
					}
					mean := 0.0
					if n > 0 {
						mean = sum / float64(n)
					}
					for k := start; k < i; k++ {
						corr[k] = series[k].V - mean
					}
					start = i
				}
			}
			return corr
		}

		calcRMS := func(v []float64) *float64 {
			if len(v) == 0 {
				return nil
			}
			s := 0.0
			for _, x := range v {
				s += x * x
			}
			r := math.Sqrt(s / float64(len(v)))
			return &r
		}

		mp1Corr := arcDetrend(mp1Series)
		mp2Corr := arcDetrend(mp2Series)
		res[sv] = MPStats{
			MP1RMS: calcRMS(mp1Corr),
			MP2RMS: calcRMS(mp2Corr),
			NObs:   maxInt(len(mp1Corr), len(mp2Corr)),
		}
	}
	return res
}

func detectIONSlips(records []obsRecord) (int, int) {
	bySV := groupBySV(records)
	slipCount := 0
	nObs := 0
	for _, arr := range bySV {
		first := true
		lastIon := 0.0
		for _, r := range arr {
			l1, okL1 := r.Values["L1"]
			l2, okL2 := r.Values["L2"]
			if !(okL1 && okL2) {
				continue
			}
			ion := IONCoeff21 * (LAM_L2*l2 - LAM_L1*l1)
			nObs++
			if !first {
				if math.Abs(ion-lastIon) > IONJumpThres {
					slipCount++
				}
			}
			lastIon = ion
			first = false
		}
	}
	return slipCount, nObs
}

func computeSNRStats(records []obsRecord) map[string]map[string]SVStats {
	bands := []string{"S1", "S2", "S5"}
	out := map[string]map[string]SVStats{}
	for _, b := range bands {
		bySVVals := map[string][]float64{}
		for _, r := range records {
			if v, ok := r.Values[b]; ok {
				bySVVals[r.SV] = append(bySVVals[r.SV], v)
			}
		}
		if len(bySVVals) == 0 {
			continue
		}
		out[b] = map[string]SVStats{}
		for sv, vals := range bySVVals {
			if len(vals) == 0 {
				continue
			}
			sum := 0.0
			mn := vals[0]
			mx := vals[0]
			for _, v := range vals {
				sum += v
				if v < mn {
					mn = v
				}
				if v > mx {
					mx = v
				}
			}
			avg := sum / float64(len(vals))
			varsq := 0.0
			for _, v := range vals {
				d := v - avg
				varsq += d * d
			}
			std := math.Sqrt(varsq / float64(len(vals)))
			out[b][sv] = SVStats{Mean: avg, Std: std, Min: mn, Max: mx, N: len(vals)}
		}
	}
	return out
}

func detectGaps(records []obsRecord, gapMinSec float64) map[string][]GapEntry {
	bySV := groupBySV(records)
	out := map[string][]GapEntry{}
	for sv, arr := range bySV {
		for i := 1; i < len(arr); i++ {
			dt := arr[i].Epoch.Sub(arr[i-1].Epoch).Seconds()
			if dt > gapMinSec {
				out[sv] = append(out[sv], GapEntry{
					Start:       arr[i-1].Epoch,
					End:         arr[i].Epoch,
					DurationSec: dt,
				})
			}
		}
	}
	return out
}

func sortedKeys[K ~string, V any](m map[K]V) []K {
	keys := make([]K, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	return keys
}

func floatMean(v []float64) float64 {
	if len(v) == 0 {
		return 0
	}
	s := 0.0
	for _, x := range v {
		s += x
	}
	return s / float64(len(v))
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
