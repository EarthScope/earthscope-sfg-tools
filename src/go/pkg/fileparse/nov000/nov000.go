// Package nov000 parses Sonardyne NOV000.bin logs: NovAtel ASCII logs
// (RANGEA, INSPVAA, INSSTDEVA) carried in GPSA binary packets.
package nov000

import (
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/novatel"
)

// fileType is the file type of NOV000's log sources; novatel.Scan stamps the
// INSPVA and INSSTDEV rows' log sources with it, and names it in logs.
var fileType = fileid.NOV000RANGEA.FileType

// Parse parses the RANGEA, INSPVAA and INSSTDEVA logs of the NOV000.bin file
// at path, in one pass, into GNSSObs (NOV000RANGEA), INSPVA (NOV000INSPVAA)
// and INSSTDEV (NOV000INSSTDEVA) rows. Logs with no time fix are skipped (see
// novatel.Scan).
func Parse(path string) (fileparse.ParseResults, error) {
	res := fileparse.NewParseResults(path, fileid.FileTypeNOV000)
	r, err := novatel.Scan(path, fileType, novatel.NewGPSAASCIIScanner,
		novatel.LogRANGEA, novatel.LogINSPVAA, novatel.LogINSSTDEVA)
	if err != nil {
		return res, err
	}
	fileparse.AddAll(&res, novatel.ObsRows(fileid.NOV000RANGEA, r.Epochs))
	fileparse.AddAll(&res, r.INSPVA)
	fileparse.AddAll(&res, r.INSSTDEV)
	return res, nil
}
