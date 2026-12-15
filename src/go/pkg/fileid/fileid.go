// Package fileid names the streams of rows in the SFG tables: the raw file
// types, the log types within them, the log sources (file type, log type)
// the Level 0 parsers stamp, and the stream EDIDs built from them (the
// stream_edid column):
//
//	network.station.campaign.file_type.log_type   (Stream: parsed rows)
//	network.station.campaign.product[.file_type.log_type]   (built products,
//	                                                        with their source stream if given)
//
// A Scope is the network, station and campaign a file belongs to. It is a
// leaf: it imports nothing of this module, so schema, earthscope, fileparse
// and storage can all use it, and every name is declared once, here.
package fileid

import (
	"fmt"
	"strings"
)

// InputFileType is a raw file type, e.g. NOV770; the fourth field of a
// stream EDID.
type InputFileType string

// LogType is a log type (log source name) within a file type, e.g.
// RANGECMP5B_1; the fifth field of a stream EDID.
type LogType string

// Scope is the Network/Station/Campaign a file's rows belong to. File
// parsers take it and decide how it maps onto their table's columns.
type Scope struct {
	Network, Station, Campaign string
}

// Sep separates the fields of a stream EDID. It is a character
// url.QueryEscape keeps, so stream_edid partition paths read as the EDID.
// No network, station, campaign, file type, product or log type contains it
// (CheckScope).
const Sep = "."

// LogSource names a stream within a scope: the file type and the log type
// (INSPVAA, RANGECMP5B_1) of the rows. Neither contains Sep.
type LogSource struct {
	FileType InputFileType
	LogType  LogType
}

// AllLogSources is the zero LogSource, which names no stream: a selection
// uses it to mean every log source.
var AllLogSources = LogSource{}

// IsAll reports whether s is AllLogSources.
func (s LogSource) IsAll() bool { return s == AllLogSources }

// String is "<FileType>.<LogType>", or the product alone for a product.
func (s LogSource) String() string {
	if s.LogType == "" {
		return string(s.FileType) // a product
	}
	return string(s.FileType) + Sep + string(s.LogType)
}

// ParseLogSource is the inverse of String; it requires exactly one Sep.
func ParseLogSource(s string) (LogSource, error) {
	parts := strings.Split(s, Sep)
	if len(parts) != 2 {
		return LogSource{}, fmt.Errorf("log source %q: want <file_type>%s<log_type>", s, Sep)
	}
	return LogSource{FileType: InputFileType(parts[0]), LogType: LogType(parts[1])}, nil
}

// Stream is one stream of rows: a log source within a scope. Its String is
// the stream EDID, e.g. cascadia-gorda.SLT1.2026_A_1126.NOV770.RANGECMP5B_1.
type Stream struct {
	Scope     Scope
	LogSource LogSource
}

// NewStream is the stream of src within scope.
func NewStream(scope Scope, src LogSource) Stream {
	return Stream{
		Scope:     scope,
		LogSource: src,
	}
}

// String is the stream EDID: network.station.campaign.fileType.logType.
func (s Stream) String() string {
	return streamEDID(s.Scope, string(s.LogSource.FileType), string(s.LogSource.LogType))
}

// A product's stream has no log type, so its EDID has four fields:
// network.station.campaign.product.
func streamEDID(scope Scope, fileType, logType string) string {
	fields := []string{scope.Network, scope.Station, scope.Campaign, fileType}
	if logType != "" {
		fields = append(fields, logType)
	}
	return strings.Join(fields, Sep)
}

// Split splits a Level 0 stream EDID into its five fields: network,
// station, campaign, file type and log type. ok is false if it has fewer (a
// product's stream has four).
func Split(edid string) (fields []string, ok bool) {
	fields = strings.SplitN(edid, Sep, 5)
	return fields, len(fields) == 5
}

// CheckScope reports an error if a field of scope contains Sep, which
// would shift the fields of its stream EDIDs.
func CheckScope(scope Scope) error {
	for _, f := range []string{scope.Network, scope.Station, scope.Campaign} {
		if strings.Contains(f, Sep) {
			return fmt.Errorf("scope %q contains %q, the stream EDID separator", f, Sep)
		}
	}
	return nil
}

// AntennaLogName is the log type of rows from logType on one antenna
// (measurement source): logType itself, with NovAtel's _<antenna> suffix for
// antennas after the primary, e.g. RANGECMP5B, RANGECMP5B_1.
func AntennaLogName(logType LogType, antenna uint8) LogType {
	if antenna == 0 {
		return logType
	}
	return LogType(fmt.Sprintf("%s_%d", logType, antenna))
}

// The raw file types, as they appear in stream EDIDs.
const (
	FileTypeAHRS00  InputFileType = "AHRS00"
	FileTypeNOV770  InputFileType = "NOV770"
	FileTypeNOV000  InputFileType = "NOV000"
	FileTypeDFOP00  InputFileType = "DFOP00"
	FileTypeGNSS00  InputFileType = "GNSS00"
	FileTypeTCVR00  InputFileType = "TCVR00"
	FileTypeQCPIN   InputFileType = "QCPIN"
	FileTypeCTD     InputFileType = "CTD"
	FileTypeSEABIRD InputFileType = "SEABIRD"
)

// Log types: the names the Level 0 parsers stamp into stream_edid
// (pkg/fileparse/log_sources.md has the full matrix). A log type carrying
// NovAtel's _<antenna> suffix (AntennaLogName) is declared for the primary
// and the second antenna.
const (
	LogINTGRPLY   LogType = "INTG-RPLY"  // interrogations paired with their replies: travel_times, community_standard
	LogAHRS       LogType = "AHRS"       // attitude_ahrs
	LogGNSSINS    LogType = "GNSSINS"    // antenna positions from an INS solution: gnss_antenna_positions
	LogGNSSPSEUDO LogType = "GNSSPSEUDO" // single-antenna pseudorange fixes, no INS: gnss_antenna_positions
	LogINSPVAA    LogType = "INSPVAA"    // NovAtel INS position, velocity and attitude: inspva
	LogINSSTDEVA  LogType = "INSSTDEVA"  // NovAtel INS standard deviations: insstdeva
	// GNSS logs
	LogRANGECMPB    LogType = "RANGECMPB"    // NovAtel pseudorange fixes: rangecmpb
	LogRANGECMPB_1  LogType = "RANGECMPB_1"  // NovAtel pseudorange fixes for the second antenna: rangecmpb_1
	LogRANGECMP5B   LogType = "RANGECMP5B"   // NovAtel pseudorange fixes: rangecmp5b
	LogRANGECMP5B_1 LogType = "RANGECMP5B_1" // NovAtel pseudorange fixes for the second antenna: rangecmp5b_1
	LogRANGEA       LogType = "RANGEA"       // NovAtel pseudorange fixes: rangea
	// Novatel GNSS metadata logs
	LogGSA LogType = "GSA" // GNSS metadata: GSA
	LogGSV LogType = "GSV" // GNSS metadata: GSV
	LogVTG LogType = "VTG" // GNSS metadata: VTG

	// Acoustic payload metadata logs
	LogTCVRINTG   LogType = "TCVRINTG"   // Acoustic payload metadata: TCVRINTG
	LogTCVRRANGE  LogType = "TCVRRANGE"  // Acoustic payload metadata: TCVRRANGE
	LogTCVRCONFIG LogType = "TCVRCONFIG" // Acoustic payload metadata: TCVRCONFIG
	LogTCVRInfo   LogType = "TCVRInfo"   // Acoustic payload metadata: TCVRInfo

	// CTD related logs
	LogCTD     LogType = "CTD"     // CTD sensor data
	LogSEABIRD LogType = "SEABIRD" // Seabird sensor data
)

// Derived products, the last field of a product's stream EDID,
// network.station.campaign.product: a product's stream is its LogSource with
// the product as FileType and no LogType (Product). Ingest may append the
// Level 0 stream it was built from (storage/raw.SourceStream).
const (
	ProductPRIDE    InputFileType = "PRIDE"    // PRIDE PPP-AR kinematic positions
	ProductSmoothed InputFileType = "SMOOTHED" // Kalman-smoothed antenna track
	ProductGNSSA    InputFileType = "GNSSA"    // GNSS-A shots
	ProductRINEXQC  InputFileType = "RINEXQC"  // quality check of a RINEX observation file
)

// Product is the log source of a product's rows: the product, no log type.
func Product(product InputFileType) LogSource { return LogSource{FileType: product} }

// Log sources: the (file type, log type) pairs the Level 0 parsers stamp,
// listed on the table each feeds (schema.TableDef.Sources). A var is named
// <FileType><LogType>, dropping "-" and keeping "_"; TCVR00's use readable
// names instead.
var (
	// NOV000: NovAtel ASCII logs in GPSA packets.
	NOV000INSPVAA   = LogSource{FileType: FileTypeNOV000, LogType: LogINSPVAA}
	NOV000INSSTDEVA = LogSource{FileType: FileTypeNOV000, LogType: LogINSSTDEVA}
	NOV000RANGEA    = LogSource{FileType: FileTypeNOV000, LogType: LogRANGEA}

	// NOV770: NovAtel binary logs; _1 is the second antenna.
	NOV770RANGECMPB    = LogSource{FileType: FileTypeNOV770, LogType: LogRANGECMPB}
	NOV770RANGECMPB_1  = LogSource{FileType: FileTypeNOV770, LogType: LogRANGECMPB_1}
	NOV770RANGECMP5B   = LogSource{FileType: FileTypeNOV770, LogType: LogRANGECMP5B}
	NOV770RANGECMP5B_1 = LogSource{FileType: FileTypeNOV770, LogType: LogRANGECMP5B_1}

	// DFOP00: Sonardyne SV3 events.
	DFOP00INTGRPLY = LogSource{FileType: FileTypeDFOP00, LogType: LogINTGRPLY}
	DFOP00INSPVAA  = LogSource{FileType: FileTypeDFOP00, LogType: LogINSPVAA}
	DFOP00AHRS     = LogSource{FileType: FileTypeDFOP00, LogType: LogAHRS}
	DFOP00GNSSINS  = LogSource{FileType: FileTypeDFOP00, LogType: LogGNSSINS}

	// QCPIN: SV3 QC file.
	QCPININTGRPLY = LogSource{FileType: FileTypeQCPIN, LogType: LogINTGRPLY}
	QCPINAHRS     = LogSource{FileType: FileTypeQCPIN, LogType: LogAHRS}
	QCPINGNSSINS  = LogSource{FileType: FileTypeQCPIN, LogType: LogGNSSINS}
	QCPINRANGEA   = LogSource{FileType: FileTypeQCPIN, LogType: LogRANGEA}

	// AHRS00: Xsens attitude in GPSA packets.
	AHRS00AHRS = LogSource{FileType: FileTypeAHRS00, LogType: LogAHRS}

	// GNSS00: SV3 GNSS receiver NMEA in GPSA packets.
	GNSS00GNSSPSEUDO = LogSource{FileType: FileTypeGNSS00, LogType: LogGNSSPSEUDO}
	GNSS00GSA        = LogSource{FileType: FileTypeGNSS00, LogType: LogGSA}
	GNSS00GSV        = LogSource{FileType: FileTypeGNSS00, LogType: LogGSV}
	GNSS00VTG        = LogSource{FileType: FileTypeGNSS00, LogType: LogVTG}

	// CTD and SEABIRD: sound speed casts.
	CTDCTD         = LogSource{FileType: FileTypeCTD, LogType: LogCTD}
	SEABIRDSEABIRD = LogSource{FileType: FileTypeSEABIRD, LogType: LogSEABIRD}

	// TCVR00: the vars use readable names (TCVR00RangeResult, ...), an
	// exception to the <FileType><Name> rule.
	// TCVR00: acoustic transceiver dialogue in GPSA packets.
	TCVR00Interrogate = LogSource{FileType: FileTypeTCVR00, LogType: LogTCVRINTG}
	TCVR00RangeResult = LogSource{FileType: FileTypeTCVR00, LogType: LogTCVRRANGE}
	TCVR00Config      = LogSource{FileType: FileTypeTCVR00, LogType: LogTCVRCONFIG}
	TCVR00Info        = LogSource{FileType: FileTypeTCVR00, LogType: LogTCVRInfo}
)

// InputFileToLogSourceMap is each file type's log sources.
var InputFileToLogSourceMap = map[InputFileType][]LogSource{
	FileTypeNOV000: {
		NOV000INSPVAA,
		NOV000INSSTDEVA,
		NOV000RANGEA,
	},
	FileTypeNOV770: {
		NOV770RANGECMPB,
		NOV770RANGECMPB_1,
		NOV770RANGECMP5B,
		NOV770RANGECMP5B_1,
	},
	FileTypeDFOP00: {
		DFOP00INTGRPLY,
		DFOP00INSPVAA,
		DFOP00AHRS,
		DFOP00GNSSINS,
	},
	FileTypeQCPIN: {
		QCPININTGRPLY,
		QCPINAHRS,
		QCPINGNSSINS,
		QCPINRANGEA,
	},
	FileTypeAHRS00: {
		AHRS00AHRS,
	},
	FileTypeGNSS00: {
		GNSS00GNSSPSEUDO,
		GNSS00GSA,
		GNSS00GSV,
		GNSS00VTG,
	},
	FileTypeCTD: {
		CTDCTD,
	},
	FileTypeSEABIRD: {
		SEABIRDSEABIRD,
	},
	FileTypeTCVR00: {
		TCVR00Interrogate,
		TCVR00RangeResult,
		TCVR00Config,
		TCVR00Info,
	},
}
