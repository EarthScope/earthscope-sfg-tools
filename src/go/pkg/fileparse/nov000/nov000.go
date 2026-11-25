// Package nov000 parses Sonardyne NOV000.bin logs: NovAtel ASCII logs
// (RANGEA, INSPVAA, INSSTDEVA) carried in GPSA binary packets.
package nov000

import (
	"gitlab.com/earthscope/gnsstools/core/gnss/observation"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/novatel"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/parsed"
)

// fileType names the file type in logs; it is the file type of the log
// sources in earthscope.
var fileType = earthscope.NOV000RANGEA.FileType

// Pattern is the base-name glob of NOV000 raw files.
var Pattern = "*NOV000.bin"

// Parse parses the RANGEA, INSPVAA and INSSTDEVA logs of the NOV000.bin file
// at path, in one pass, into GNSSObs (NOV000RANGEA), INSPVA (NOV000INSPVAA)
// and INSSTDEV (NOV000INSSTDEVA) rows. Logs with no time fix are skipped (see
// novatel.Scan).
func Parse(path string) (parsed.ParseResults, error) {
	res := parsed.New(path, earthscope.FileTypeNOV000)
	r, err := novatel.Scan(path, fileType, novatel.NewGPSAASCIIScanner,
		novatel.LogRANGEA, novatel.LogINSPVAA, novatel.LogINSSTDEVA)
	if err != nil {
		return res, err
	}
	for i := range r.INSPVA {
		r.INSPVA[i].LogSource = earthscope.NOV000INSPVAA
	}
	for i := range r.INSSTDEV {
		r.INSSTDEV[i].LogSource = earthscope.NOV000INSSTDEVA
	}
	parsed.Add(&res, novatel.ObsRows(earthscope.NOV000RANGEA, r.Epochs)...)
	parsed.Add(&res, r.INSPVA...)
	parsed.Add(&res, r.INSSTDEV...)
	return res, nil
}

// Epochs decodes the RANGEA epochs of the NOV000.bin file at path, for
// writing RINEX.
func Epochs(path string) ([]observation.Epoch, error) {
	r, err := novatel.Scan(path, fileType, novatel.NewGPSAASCIIScanner, novatel.LogRANGEA)
	return r.Epochs, err
}
