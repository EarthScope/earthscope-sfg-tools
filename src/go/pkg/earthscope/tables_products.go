package earthscope

import (
	"time"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// Product tables: antenna tracks and GNSS-A shots built by downstream
// processing (PRIDE, the GNATSS smoother, shot building) and, for
// community_standard, also parsed from DFOP00 at Level 0. A derived row can
// combine several source logs. stream_edid names the derived stream (see
// edid.Derived), so Table.Append replaces a rebuilt product the same way it
// replaces a re-ingested file.
//
// A product's level is the database that lists it (see databases.go),
// following plans/iceberg-gnatss-proposal.md: Level 1 holds the PPP and
// smoothed antenna tracks, and GNSS-A built with the Level 0 (SV3) antenna
// positions; Level 2 holds GNSS-A built with the smoothed track. Each GNSS-A
// table has one definition, listed in every database that holds it.

// GNSSAntennaPositionsPPP is one gnss_antenna_positions_ppp row. It mirrors
// level1.GNSS_ANTENNA_POSITIONS_PPP. No Go code produces it: the workflows do.
type GNSSAntennaPositionsPPP struct {
	schema.Row
	Time               time.Time `col:"time" doc:"Epoch, UTC"`
	X                  float64   `col:"ant_x" doc:"Antenna ECEF position X [m]"`
	Y                  float64   `col:"ant_y" doc:"Antenna ECEF position Y [m]"`
	Z                  float64   `col:"ant_z" doc:"Antenna ECEF position Z [m]"`
	SigX               *float64  `col:"ant_sigx" doc:"Antenna position std dev X, ECEF [m]" check:">=0"`
	SigY               *float64  `col:"ant_sigy" doc:"Antenna position std dev Y, ECEF [m]" check:">=0"`
	SigZ               *float64  `col:"ant_sigz" doc:"Antenna position std dev Z, ECEF [m]" check:">=0"`
	Q                  *int32    `col:"q" doc:"GPS fix quality; null for PPP rows" check:"0..9"`
	NumberOfSatellites int32     `col:"number_of_satellites" doc:"Number of satellites used in the solution" check:">=0"`
	PDOP               float64   `col:"pdop" doc:"Position dilution of precision" check:">=0"`
	WRMS               float64   `col:"wrms" doc:"Weighted RMS of position residuals [m]" check:">=0"`
}

// GNSSAntennaPositionsPPPTable is the gnss_antenna_positions_ppp table.
var GNSSAntennaPositionsPPPTable = schema.Define[GNSSAntennaPositionsPPP]("gnss_antenna_positions_ppp",
	"Antenna positions from PRIDE PPP-AR kinematic solutions of Level 0 "+
		"GNSS observations; lat/lon/height converted to ECEF at build. Input "+
		"is the gnss_observations stream, e.g. NOV000.RANGEA.",
	schema.Time("time"),
	schema.StreamDoc("Derived stream EDID, network.station.campaign.product.input"),
)

// GNSSAntennaPositionsSmoothed is one gnss_antenna_positions_smoothed row.
// It is Go-only: the workflows keep this track in memory between the
// smoother and the shot refinement, so no Go code produces it either.
type GNSSAntennaPositionsSmoothed struct {
	schema.Row
	Time  time.Time `col:"time" doc:"Epoch, UTC"`
	X     float64   `col:"ant_x" doc:"Antenna ECEF position X [m]"`
	Y     float64   `col:"ant_y" doc:"Antenna ECEF position Y [m]"`
	Z     float64   `col:"ant_z" doc:"Antenna ECEF position Z [m]"`
	SigX  *float64  `col:"ant_sigx" doc:"Antenna position std dev X, ECEF [m]" check:">=0"`
	SigY  *float64  `col:"ant_sigy" doc:"Antenna position std dev Y, ECEF [m]" check:">=0"`
	SigZ  *float64  `col:"ant_sigz" doc:"Antenna position std dev Z, ECEF [m]" check:">=0"`
	RhoXY *float64  `col:"rho_xy" doc:"Position correlation X-Y" check:"-1..1"`
	RhoXZ *float64  `col:"rho_xz" doc:"Position correlation X-Z" check:"-1..1"`
	RhoYZ *float64  `col:"rho_yz" doc:"Position correlation Y-Z" check:"-1..1"`
}

// GNSSAntennaPositionsSmoothedTable is the gnss_antenna_positions_smoothed
// table.
var GNSSAntennaPositionsSmoothedTable = schema.Define[GNSSAntennaPositionsSmoothed]("gnss_antenna_positions_smoothed",
	"Antenna track from the GNATSS Kalman filter and smoother over PPP "+
		"positions and INSPVA velocities, at the epochs of its inputs. Input "+
		"is the PPP stream, e.g. PRIDE.NOV000.RANGEA; filter settings are in "+
		"the snapshot summary.",
	schema.Time("time"),
	schema.StreamDoc("Derived stream EDID, network.station.campaign.product.input"),
)

// Garpos is one gnssa_garpos row: a GNSS-A shot in GARPOS format. It mirrors
// derived._GARPOS_COLUMNS. No Go code produces it.
type Garpos struct {
	schema.Row
	Set     string    `col:"SET" doc:"Name of observation subset, e.g. S01"`
	LN      string    `col:"LN" doc:"Name of survey line, e.g. L01"`
	MT      string    `col:"MT" doc:"ID of mirror transponder (must match the site-parameter file)"`
	TT      float64   `col:"TT" doc:"Corrected travel time [s] (raw range - TAT - trigger delay)" check:">=0"`
	ResiTT  float64   `col:"ResiTT" doc:"Travel-time residual [ms] (populated by GARPOS)"`
	TakeOff float64   `col:"TakeOff" doc:"Ray-path takeoff angle [deg] (populated by GARPOS)"`
	Gamma   float64   `col:"gamma" doc:"Sound-speed variation correction term [m/s]"`
	Flag    bool      `col:"flag" doc:"True = shot excluded from processing"`
	ST      time.Time `col:"ST" doc:"Transmission time of acoustic signal, UTC"`
	AntE0   float64   `col:"ant_e0" doc:"Antenna position east of array center at ST [m]"`
	AntN0   float64   `col:"ant_n0" doc:"Antenna position north of array center at ST [m]"`
	AntU0   float64   `col:"ant_u0" doc:"Antenna position up from array center at ST [m]"`
	Head0   float64   `col:"head0" doc:"Heading at ST [deg]" check:"0..360"`
	Pitch0  float64   `col:"pitch0" doc:"Pitch at ST [deg]" check:"-90..90"`
	Roll0   float64   `col:"roll0" doc:"Roll at ST [deg]" check:"-180..180"`
	RT      time.Time `col:"RT" doc:"Reception time of acoustic signal, UTC"`
	AntE1   float64   `col:"ant_e1" doc:"Antenna position east of array center at RT [m]"`
	AntN1   float64   `col:"ant_n1" doc:"Antenna position north of array center at RT [m]"`
	AntU1   float64   `col:"ant_u1" doc:"Antenna position up from array center at RT [m]"`
	Head1   float64   `col:"head1" doc:"Heading at RT [deg]" check:"0..360"`
	Pitch1  float64   `col:"pitch1" doc:"Pitch at RT [deg]" check:"-90..90"`
	Roll1   float64   `col:"roll1" doc:"Roll at RT [deg]" check:"-180..180"`
}

// GarposTable is the gnssa_garpos table.
var GarposTable = schema.Define[Garpos]("gnssa_garpos",
	"GNSS-A in GARPOS format: one row per shot, antenna positions in local ENU about the array center.",
	schema.Time("ST"),
	schema.StreamDoc("Derived stream EDID, network.station.campaign.product.input"),
)

// GNSS-A tables. Where the antenna positions come from depends on the
// database: the DFOP00 GNSS block (gnssa_l0, community_standard only), Level
// 0 gnss_antenna_positions (gnssa_l1), or the smoothed track (gnssa_l2).

// CommunityStandard is one gnssa_community_standard row: a GNSS-A shot, one
// transponder's reply paired with the ping that triggered it. It mirrors
// derived._COMMUNITY_COLUMNS. X/Y/Z_transmit and _receive are transducer
// positions; the Ant* columns are the antenna's at the ping (suffix 0) and
// the reply (suffix 1). A nullable column is nil when the event did not log
// it. Times are UTC.
type CommunityStandard struct {
	schema.Row
	MTID        string    `col:"MT_ID" doc:"ID of mirror transponder"`
	TravelTime  float64   `col:"TravelTime" doc:"Corrected travel time [s] (raw range - TAT - trigger delay)" check:">=0"`
	TTransmit   time.Time `col:"T_transmit" doc:"Transmission time, UTC"`
	XTransmit   *float64  `col:"X_transmit" doc:"Transducer position X at transmit, ECEF [m]; null without lever arms"`
	YTransmit   *float64  `col:"Y_transmit" doc:"Transducer position Y at transmit, ECEF [m]; null without lever arms"`
	ZTransmit   *float64  `col:"Z_transmit" doc:"Transducer position Z at transmit, ECEF [m]; null without lever arms"`
	TReceive    time.Time `col:"T_receive" doc:"Reception time, UTC"`
	XReceive    *float64  `col:"X_receive" doc:"Transducer position X at receive, ECEF [m]; null without lever arms"`
	YReceive    *float64  `col:"Y_receive" doc:"Transducer position Y at receive, ECEF [m]; null without lever arms"`
	ZReceive    *float64  `col:"Z_receive" doc:"Transducer position Z at receive, ECEF [m]; null without lever arms"`
	TDCID       *string   `col:"TDC_ID" doc:"Transducer ID"`
	ASNR        *float64  `col:"aSNR" doc:"Signal-to-noise ratio [dB]"`
	Acc         *int32    `col:"acc" doc:"Cross-correlation accuracy [%]" check:"0..100"`
	DBV         *float32  `col:"dbV" doc:"Decibel-voltage signal strength"`
	QualityFlag *string   `col:"quality_flag" doc:"Shot quality flag"`

	AntX0    *float64 `col:"ant_X0" doc:"Antenna position X, ECEF, at transmit [m]"`
	AntY0    *float64 `col:"ant_Y0" doc:"Antenna position Y, ECEF, at transmit [m]"`
	AntZ0    *float64 `col:"ant_Z0" doc:"Antenna position Z, ECEF, at transmit [m]"`
	AntSigX0 *float64 `col:"ant_sigX0" doc:"Antenna position std dev X at transmit [m]" check:">=0"`
	AntSigY0 *float64 `col:"ant_sigY0" doc:"Antenna position std dev Y at transmit [m]" check:">=0"`
	AntSigZ0 *float64 `col:"ant_sigZ0" doc:"Antenna position std dev Z at transmit [m]" check:">=0"`
	AntX1    *float64 `col:"ant_X1" doc:"Antenna position X, ECEF, at receive [m]"`
	AntY1    *float64 `col:"ant_Y1" doc:"Antenna position Y, ECEF, at receive [m]"`
	AntZ1    *float64 `col:"ant_Z1" doc:"Antenna position Z, ECEF, at receive [m]"`
	AntSigX1 *float64 `col:"ant_sigX1" doc:"Antenna position std dev X at receive [m]" check:">=0"`
	AntSigY1 *float64 `col:"ant_sigY1" doc:"Antenna position std dev Y at receive [m]" check:">=0"`
	AntSigZ1 *float64 `col:"ant_sigZ1" doc:"Antenna position std dev Z at receive [m]" check:">=0"`
	Heading0 *float64 `col:"heading0" doc:"Heading at transmit [deg]" check:"0..360"`
	Pitch0   *float64 `col:"pitch0" doc:"Pitch at transmit [deg]" check:"-90..90"`
	Roll0    *float64 `col:"roll0" doc:"Roll at transmit [deg]" check:"-180..180"`
	Heading1 *float64 `col:"heading1" doc:"Heading at receive [deg]" check:"0..360"`
	Pitch1   *float64 `col:"pitch1" doc:"Pitch at receive [deg]" check:"-90..90"`
	Roll1    *float64 `col:"roll1" doc:"Roll at receive [deg]" check:"-180..180"`
}

// CommunityStandardTable is the gnssa_community_standard table, shared by
// gnssa_l0 and gnssa_l2; its Sources (DFOP00) apply only to the Level 0 table.
var CommunityStandardTable = schema.Define[CommunityStandard]("gnssa_community_standard",
	"GNSS-A community standard format: one row per shot (ping and reply), antenna positions in ECEF. "+
		"Transducer positions are null until lever arms are applied (always at Level 0).",
	schema.Time("T_transmit"),
	schema.Sources(DFOP00INTGRPLY),
	schema.StreamDoc("Stream EDID: network.station.campaign.file_type.log_source at Level 0, network.station.campaign.product.input when derived"),
)
