// Package qcpin parses Sonardyne QC PIN files (*.pin, from the qc/ tarballs):
// one ping's SV3 interrogation event and its range events, as one JSON
// object. The events are the ones DFOP00 logs (see utils/sv3), so a QCPIN
// file duplicates a ping already in that campaign's DFOP00 files.
//
// Besides travel times, attitude and antenna positions, each event's
// NOV_RANGE block carries a NovAtel RANGEA log, parsed into GNSSObs.
package qcpin

import (
	"errors"
	"log/slog"
	"path/filepath"
	"strings"

	novatelascii "gitlab.com/earthscope/gnsstools/codecs/novatel/novatel_ascii"
	"gitlab.com/earthscope/gnsstools/core/gnss/observation"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/novatel"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/utils/sv3"
)

// QCPIN's NOV_RANGE blocks are log type RANGEA (as in NOV000), the log
// source of their GNSSObs rows. The events' rows use the shared log sources
// fileid.LogINTGRPLY, LogAHRS and LogGNSSINS.

// Parse parses the events of the QCPIN file at path, read once, into:
//
//   - travel_times rows (TWTT, QCPININTGRPLY): each reply paired with the
//     ping, a zero range (no reply detected) yielding no row.
//   - attitude_ahrs rows (AttitudeAHRS, QCPINAHRS): one per distinct AHRS
//     block.
//   - gnss_antenna_positions rows (GNSSAntennaPositions, QCPINGNSSINS): one
//     per distinct GNSS block, in ECEF.
//   - GNSSObs rows (QCPINRANGEA): the RANGEA logs in the NOV_RANGE blocks, one
//     epoch per distinct log. Logs with no time fix (time status UNKNOWN, or
//     week 0), or whose epoch time fails gnssiceberg.ValidateEpoch, are
//     skipped.
//   - community_standard rows (CommunityStandard, QCPININTGRPLY): one GNSS-A
//     shot per ping/reply pair that passes the SV3 pairing rules, built as
//     DFOP00's are (see sv3.Shots).
func Parse(path string) (fileparse.ParseResults, error) {
	res := fileparse.NewParseResults(path, fileid.FileTypeQCPIN)
	events, err := readEvents(path)
	if err != nil {
		return res, err
	}
	fileparse.AddAll(&res, sv3.TravelTimes(events, fileid.QCPININTGRPLY))
	fileparse.AddAll(&res, sv3.Attitudes(events, fileid.QCPINAHRS))
	fileparse.AddAll(&res, sv3.AntennaPositions(events, fileid.QCPINGNSSINS))
	fileparse.AddAll(&res, novatel.ObsRows(fileid.QCPINRANGEA, rangeEpochs(path, events)))
	fileparse.AddAll(&res, sv3.Shots(events, fileid.QCPININTGRPLY))
	return res, nil
}

// rangeEpochs decodes the RANGEA logs of events, from the QC PIN file at
// path, one epoch per distinct log, skipping the logs Parse describes.
func rangeEpochs(path string, events []sv3.Event) []observation.Epoch {
	var (
		epochs                   []observation.Epoch
		seen                     = map[string]bool{}
		failed, skipped, badTime int
	)
	for i := range events {
		raw, err := events[i].RangeLog()
		if err != nil {
			failed++
			continue
		}
		if raw == "" || seen[raw] {
			continue
		}
		seen[raw] = true
		m, err := rangeLog(raw)
		if err != nil {
			failed++
			continue
		}
		if m.TimeStatus == "UNKNOWN" || m.Week == 0 {
			skipped++
			continue
		}
		epoch, err := novatel.RANGEAEpoch(m)
		switch {
		case errors.Is(err, novatel.ErrBadEpochTime):
			badTime++
		case err != nil:
			failed++
		default:
			epochs = append(epochs, epoch)
		}
	}
	slog.Debug("parsed QCPIN RANGEA", "file", filepath.Base(path), "epochs", len(epochs),
		"failed", failed, "unknown_time", skipped, "bad_time", badTime)
	return epochs
}

// rangeLog decodes raw, a NOV_RANGE block's log, as a RANGEA long message.
func rangeLog(raw string) (novatelascii.LongMessage, error) {
	msg, err := novatel.NewASCIIScanner(strings.NewReader(strings.TrimSpace(raw) + "\r\n")).Next()
	if err != nil {
		return novatelascii.LongMessage{}, err
	}
	m, ok := msg.(novatelascii.LongMessage)
	if !ok || m.Msg != novatel.LogRANGEA {
		return novatelascii.LongMessage{}, errors.New("NOV_RANGE block is not a RANGEA long log")
	}
	return m, nil
}

// readEvents reads the QCPIN file at path.
func readEvents(path string) ([]sv3.Event, error) {
	events, bad, err := sv3.ReadQCPIN(path)
	if err != nil {
		return nil, err
	}
	slog.Debug("parsed QCPIN", "file", filepath.Base(path), "events", len(events), "bad_blocks", bad)
	return events, nil
}
