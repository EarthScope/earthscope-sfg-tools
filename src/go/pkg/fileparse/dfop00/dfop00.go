// Package dfop00 parses Sonardyne SV3 DFOP00 logs: one JSON event per line,
// "interrogation" (a ping) or "range" (a transponder reply). Event decoding
// and the rows built from events are shared with QCPIN (see utils/sv3).
package dfop00

import (
	"log/slog"
	"path/filepath"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/utils/sv3"
)

// Parse parses the events of the DFOP00 file at path, read once, into:
//
//   - travel_times rows (TWTT, DFOP00INTGRPLY): each range event paired with
//     the most recent preceding interrogation; a zero range (no reply
//     detected) yields no row.
//   - inspva rows (INSPVA, DFOP00INSPVAA): one per distinct NOV_INS block, the
//     NovAtel INS solution at the event. Files from before 2025 have no
//     NOV_INS block and give none.
//   - attitude_ahrs rows (AttitudeAHRS, DFOP00AHRS): one per distinct AHRS
//     block, the attitude the SV3 used at the event (the AHRS00 files log
//     the AHRS at full rate, on their own stream).
//   - gnss_antenna_positions rows (GNSSAntennaPositions, DFOP00GNSSINS): one
//     per distinct GNSS block, in ECEF. Where there is a NOV_INS block this
//     is its position, rounded, with the receiver's single-point std devs;
//     in older files it is the only position. A block that is not a fix
//     (the SV3 logs a string such as "ERR3") gives no row.
//   - community_standard rows (CommunityStandard, DFOP00INTGRPLY): one GNSS-A
//     shot per ping/reply pair that passes the SV3 pairing rules (see
//     sv3.Shots), with the travel time corrected for TAT and trigger delay,
//     the antenna position from each event's GNSS block and the attitude from
//     its NOV_INS block. Transducer positions are null.
func Parse(path string) (fileparse.ParseResults, error) {
	res := fileparse.NewParseResults(path, fileid.FileTypeDFOP00)
	events, err := parseEvents(path)
	if err != nil {
		return res, err
	}
	fileparse.AddAll(&res, sv3.TravelTimes(events, fileid.DFOP00INTGRPLY))
	fileparse.AddAll(&res, sv3.INSPVA(events, fileid.DFOP00INSPVAA))
	fileparse.AddAll(&res, sv3.Attitudes(events, fileid.DFOP00AHRS))
	fileparse.AddAll(&res, sv3.AntennaPositions(events, fileid.DFOP00GNSSINS))
	fileparse.AddAll(&res, sv3.Shots(events, fileid.DFOP00INTGRPLY))
	return res, nil
}

// parseEvents reads the events of the DFOP00 file at path, logging how many
// lines were not valid JSON.
func parseEvents(path string) ([]sv3.Event, error) {
	events, bad, err := sv3.ReadJSONL(path)
	if err != nil {
		return nil, err
	}
	slog.Debug("parsed DFOP00", "file", filepath.Base(path), "events", len(events), "bad_lines", bad)
	return events, nil
}
