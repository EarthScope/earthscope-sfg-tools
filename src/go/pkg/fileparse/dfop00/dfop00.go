// Package dfop00 parses Sonardyne SV3 DFOP00 logs: one JSON event per line,
// "interrogation" (a ping) or "range" (a transponder reply). Event decoding
// and the rows built from events are shared with QCPIN (see internal/sv3).
package dfop00

import (
	"log/slog"
	"path/filepath"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/internal/sv3"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/parsed"
)

// Parse parses the events of the DFOP00 file at path, read once, into:
//
//   - travel_times rows (TWTT, DFOP00INTGRPLY): each range event paired with
//     the most recent preceding interrogation; a zero range (no reply
//     detected) yields no row.
//   - inspva rows (INSPVA, DFOP00INSPVAA): one per distinct NOV_INS block, the
//     NovAtel INS solution at the event. The events' AHRS and GNSS blocks are
//     not parsed: the GNSS block is this INS position, rounded, with the
//     receiver's single-point std devs, and the AHRS00 files log the AHRS at
//     full rate.
//   - community_standard rows (CommunityStandard, DFOP00INTGRPLY): one GNSS-A
//     shot per ping/reply pair that passes the SV3 pairing rules (see
//     sv3.Shots), with the travel time corrected for TAT and trigger delay,
//     the antenna position from each event's GNSS block and the attitude from
//     its NOV_INS block. Transducer positions are null.
func Parse(path string) (parsed.ParseResults, error) {
	res := parsed.New(path, earthscope.FileTypeDFOP00)
	events, err := parseEvents(path)
	if err != nil {
		return res, err
	}
	twtt := sv3.TravelTimes(events)
	for i := range twtt {
		twtt[i].LogSource = earthscope.DFOP00INTGRPLY
	}
	inspva := sv3.INSPVA(events)
	for i := range inspva {
		inspva[i].LogSource = earthscope.DFOP00INSPVAA
	}
	shots := sv3.Shots(events)
	for i := range shots {
		shots[i].LogSource = earthscope.DFOP00INTGRPLY
	}
	parsed.Add(&res, twtt...)
	parsed.Add(&res, inspva...)
	parsed.Add(&res, shots...)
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
