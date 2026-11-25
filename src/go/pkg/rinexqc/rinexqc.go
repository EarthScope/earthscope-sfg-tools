// Package rinexqc is a teqc-style quality check of a RINEX observation file:
// epoch and satellite counts, code multipath, ionospheric slips, signal-to-
// noise statistics and data gaps. It reads the file with gnsstools'
// rinex.Scanner and imports no other package of this repository.
package rinexqc

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"gitlab.com/earthscope/gnsstools/codecs/rinex"
	"gitlab.com/earthscope/gnsstools/core/gnss/observation"
)

// Options tunes Analyze. The zero value is the default.
type Options struct {
	// GapMinSec is the shortest per-satellite gap reported, in seconds
	// (default 600).
	GapMinSec float64
}

// Report is the result of Analyze; String formats it.
type Report struct {
	Header    Header
	Epochs    EpochSummary
	Multipath map[string]MPStats
	SNR       map[string]map[string]SVStats // band (S1, S2, S5) then satellite
	IonObs    int                           // observations used for the slip count
	SlipCount int
	Gaps      map[string][]GapEntry
}

// Analyze reads the RINEX observation file at path and checks it.
func Analyze(path string, opts Options) (Report, error) {
	obs, err := readObs(path)
	if err != nil {
		return Report{}, err
	}
	gapMin := opts.GapMinSec
	if gapMin == 0 {
		gapMin = GapMinSec
	}
	es, _ := epochSummaryCalc(obs.Records, obs.Header.IntervalSec)
	slipCount, ionObs := detectIONSlips(obs.Records)
	return Report{
		Header:    obs.Header,
		Epochs:    es,
		Multipath: computeMultipath(obs.Records, obs.Header.IntervalSec),
		SNR:       computeSNRStats(obs.Records),
		IonObs:    ionObs,
		SlipCount: slipCount,
		Gaps:      detectGaps(obs.Records, gapMin),
	}, nil
}

// Header is the part of the RINEX header the report shows.
type Header struct {
	FileName       string
	Version        string
	Receiver       string
	Antenna        string
	ApproxPosition [3]float64
	IntervalSec    float64
	ObsTypes       []string
}

type obsRecord struct {
	Epoch  time.Time
	SV     string
	Values map[string]float64
}

type rinexObs struct {
	Header  Header
	Records []obsRecord
}

func readObs(path string) (*rinexObs, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	scanner, err := rinex.NewScanner(f)
	if err != nil {
		return nil, fmt.Errorf("failed to create RINEX scanner: %w", err)
	}

	h := Header{FileName: filepath.Base(path), IntervalSec: 30.0}

	if ver, err := scanner.Header.GetRinexVersion(); err == nil {
		h.Version = ver.String()
	}
	if rec, found := scanner.Header.FindRecord("REC # / TYPE / VERS"); found {
		h.Receiver = strings.TrimSpace(rec.Content)
	}
	if ant, found := scanner.Header.FindRecord("ANT # / TYPE"); found {
		h.Antenna = strings.TrimSpace(ant.Content)
	}
	if pos, err := scanner.Header.GetApproxPosition(); err == nil {
		h.ApproxPosition = [3]float64{pos[0], pos[1], pos[2]}
	}

	var records []obsRecord
	for {
		epoch, err := scanner.NextEpoch()
		if err != nil {
			if err == io.EOF {
				break
			}
			return nil, fmt.Errorf("error reading epoch: %w", err)
		}
		if epoch.EpochFlag != observation.Ok && epoch.EpochFlag != observation.PowerFailure {
			continue
		}
		for _, sat := range epoch.Satellites {
			sv := sat.SatelliteKey.String()
			vals := map[string]float64{}
			for _, obs := range sat.Observations {
				freq := obs.Code.Frequency
				bandSuffix := ""
				switch freq {
				case observation.GPS_L1, observation.Galileo_E1, observation.SBAS_L1, observation.QZSS_L1:
					bandSuffix = "1"
				case observation.GPS_L2, observation.QZSS_L2:
					bandSuffix = "2"
				case observation.GPS_L5, observation.Galileo_E5a, observation.SBAS_L5, observation.QZSS_L5:
					bandSuffix = "5"
				case observation.GLONASS_G1:
					bandSuffix = "1"
				case observation.GLONASS_G2:
					bandSuffix = "2"
				default:
					continue
				}
				if obs.Phase != 0 {
					vals["L"+bandSuffix] = obs.Phase
				}
				if obs.Pseudorange != 0 {
					if bandSuffix == "1" {
						vals["C1"] = obs.Pseudorange
					} else if bandSuffix == "2" {
						vals["P2"] = obs.Pseudorange
					}
				}
				if obs.SNR != 0 {
					vals["S"+bandSuffix] = obs.SNR
				}
				if obs.Doppler != 0 {
					vals["D"+bandSuffix] = obs.Doppler
				}
			}
			records = append(records, obsRecord{Epoch: epoch.Time, SV: sv, Values: vals})
		}
	}

	if len(records) > 1 {
		epochTimes := map[time.Time]bool{}
		for _, r := range records {
			epochTimes[r.Epoch] = true
		}
		times := make([]time.Time, 0, len(epochTimes))
		for t := range epochTimes {
			times = append(times, t)
		}
		sort.Slice(times, func(i, j int) bool { return times[i].Before(times[j]) })
		if len(times) > 1 {
			h.IntervalSec = times[1].Sub(times[0]).Seconds()
		}
	}

	return &rinexObs{Header: h, Records: records}, nil
}
