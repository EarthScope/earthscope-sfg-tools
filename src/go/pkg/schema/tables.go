package schema

import (
	"time"

	"github.com/apache/iceberg-go"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
)

// ---------------------------------------------------------------------------
// Level 0: parsed records
// ---------------------------------------------------------------------------

// Tables of parsed records: raw parser output from full-rate log files, at
// the native sampling rate of the source log (database gnssa_l0). Times are UTC timestamptz; other time
// scales are derived by the access API. GNSSObs is the exception: it is the
// gnsstools observations table, which also stores GPS time.
//
// Each table is a row struct (the table's columns, in order) and its
// definition, XTable = Define[X](...). The parsers fill the structs;
// XTable.Build turns them into Arrow.

// TWTT is one travel_times row: a transponder reply paired with its ping.
// It mirrors level0.TRAVEL_TIMES.
type TWTT struct {
	Row
	MTID       string    `col:"MT_ID" doc:"ID of mirror / seafloor transponder"`
	TTransmit  time.Time `col:"T_transmit" doc:"Transmission (ping) time, UTC"`
	TReceive   time.Time `col:"T_receive" doc:"Reception (return) time, UTC"`
	TravelTime float64   `col:"TravelTime" doc:"Raw two-way range as logged [s]; authoritative, do not recompute from T_receive - T_transmit" check:"0..600"`
	DBV        float32   `col:"dbV" doc:"Decibel-voltage signal strength"`
	Acc        int32     `col:"acc" doc:"Cross-correlation accuracy [%]" check:"0..100"`
	ASNR       *float64  `col:"aSNR" doc:"Signal-to-noise ratio [dB]" check:"-100..100"`
	TAT        *float64  `col:"tat" doc:"Beacon turn-around time [s]" check:"0..10"`
}

// TWTTTable is the travel_times table.
var TWTTTable = Define[TWTT]("travel_times",
	"Two-way travel times per transponder from SV3 range and interrogation "+
		"events (DFOP00, QCPIN). Stores the raw range and tat; the "+
		"tat/trigger-delay correction is applied when building Level 1.",
	Time("T_transmit"),
	Sources(fileid.DFOP00INTGRPLY, fileid.QCPININTGRPLY),
)

// INSPVA is one inspva row: a NovAtel INSPVAA log, or the NOV_INS block of
// an SV3 event. It mirrors level0.INSPVA.
type INSPVA struct {
	Row
	Time       time.Time `col:"time" doc:"Epoch, UTC (converted from GPS time)"`
	Lat        float64   `col:"lat" doc:"Geodetic latitude [deg]" check:"-90..90"`
	Lon        float64   `col:"lon" doc:"Geodetic longitude [deg]" check:"-180..180"`
	Alt        float64   `col:"alt" doc:"Geodetic altitude [m]"`
	North      float64   `col:"north" doc:"Velocity, local-tangent North [m/s]"`
	East       float64   `col:"east" doc:"Velocity, local-tangent East [m/s]"`
	Up         float64   `col:"up" doc:"Velocity, local-tangent Up [m/s]"`
	Roll       float64   `col:"roll" doc:"Roll angle [deg]" check:"-180..180"`
	Pitch      float64   `col:"pitch" doc:"Pitch angle [deg]" check:"-90..90"`
	Heading    float64   `col:"heading" doc:"Heading angle [deg]" check:">=0,<360"`
	INSStatus  *string   `col:"ins_status" doc:"INS solution status as logged, e.g. INS_SOLUTION_GOOD, INS_ALIGNING"`
	TimeStatus *string   `col:"time_status" doc:"Log header GPS time status, e.g. FINESTEERING, COARSESTEERING"`
}

// INSPVATable is the inspva table.
var INSPVATable = Define[INSPVA]("inspva",
	"NovAtel INSPVAA position, velocity and attitude (NOV000.bin), and the "+
		"NOV_INS block of SV3 events (DFOP00) at each event.",
	Time("time"),
	Sources(fileid.NOV000INSPVAA, fileid.DFOP00INSPVAA),
)

// INSSTDEV is one insstdev row: an INSSTDEVA log. It mirrors
// level0.INSSTDEV. Time is UTC (converted from the log's GPS time). The cov_*
// columns hold the logged attitude std devs.
type INSSTDEV struct {
	Row
	Time            time.Time `col:"time" doc:"Epoch, UTC (converted from GPS time)"`
	LatSig          float64   `col:"lat_sig" doc:"Latitude std dev [deg]" check:">=0"`
	LonSig          float64   `col:"lon_sig" doc:"Longitude std dev [deg]" check:">=0"`
	AltSig          float64   `col:"alt_sig" doc:"Altitude std dev [m]" check:">=0"`
	NorthSig        float64   `col:"north_sig" doc:"North velocity std dev [m/s]" check:">=0"`
	EastSig         float64   `col:"east_sig" doc:"East velocity std dev [m/s]" check:">=0"`
	UpSig           float64   `col:"up_sig" doc:"Up velocity std dev [m/s]" check:">=0"`
	RollSig         float64   `col:"cov_rr" doc:"Roll std dev [deg], as logged" check:">=0"`
	PitchSig        float64   `col:"cov_pp" doc:"Pitch std dev [deg], as logged" check:">=0"`
	AzimuthSig      float64   `col:"cov_hh" doc:"Heading (azimuth) std dev [deg], as logged" check:">=0"`
	ExtSolStat      *string   `col:"ext_sol_stat" doc:"Extended solution status"`
	TimeSinceUpdate *string   `col:"time_since_update" doc:"Time since last update"`
	TimeStatus      *string   `col:"time_status" doc:"Log header GPS time status, e.g. FINESTEERING, COARSESTEERING"`
}

// INSSTDEVTable is the insstdev table.
var INSSTDEVTable = Define[INSSTDEV]("insstdev",
	"NovAtel INSSTDEVA solution standard deviations (NOV000.bin). The "+
		"cov_* columns keep GNATSS's names but hold the logged attitude std "+
		"devs, not variances.",
	Time("time"),
	Sources(fileid.NOV000INSSTDEVA),
)

// GNSSObsTable is the gnsstools observations table, defined by gnsstools
// (gitlab.com/earthscope/gnsstools/geodata gnssiceberg): schema, sort order
// and table properties. Like every table, its only identity column is
// stream_edid, network.station.campaign.filetype.logsource. Its rows are
// GNSSObs epochs, flattened by the builder into one row per (satellite,
// signal).
//
// Partitioning overrides gnsstools' day(time_gpst), bucket[64](stream_edid)
// with day(time_gpst), identity(stream_edid): one partition per stream per
// GPS day, which suits the few streams of a GNSS-A campaign better than
// hash buckets sized for a large network. The override applies when the
// table is created; an existing table keeps the spec it was created with.
var GNSSObsTable = DefineExternal[GNSSObs]("gnss_observations",
	"GNSS observations, one row per (epoch, satellite, signal), from RANGEA "+
		"(NOV000.bin, QCPIN) and RANGECMP/RANGECMP5 (NOV770), in the "+
		"gnsstools observations schema. stream_edid is "+
		"network.station.campaign.filetype.logsource.",
	gnsstoolsObservations, buildGNSSObs,
	Time("time_gpst"),
	Sources(fileid.NOV000RANGEA, fileid.NOV770RANGECMPB, fileid.NOV770RANGECMPB_1, fileid.NOV770RANGECMP5B, fileid.NOV770RANGECMP5B_1, fileid.QCPINRANGEA),
	PartitionBy(
		PartitionKey{Source: "time_gpst", Transform: iceberg.DayTransform{}, Name: "time_gpst_day"},
		PartitionKey{Source: "stream_edid", Transform: iceberg.IdentityTransform{}},
	),
)

// AttitudeAHRS is one attitude_ahrs row (AHRS00 XSENS messages, QCPIN AHRS
// blocks). It mirrors level0.ATTITUDE_AHRS.
type AttitudeAHRS struct {
	Row
	Time           time.Time `col:"time" doc:"Epoch, UTC"`
	TimeInstrument float64   `col:"time_instrument" doc:"Instrument-relative time [s]; a device clock reading, kept for drift/reset diagnostics" check:">=0"`
	TimeStartCount *int32    `col:"time_start_count" doc:"Start count for the time" check:">=0"`
	TimeStatus     *string   `col:"time_status" doc:"Status of the time data"`
	Acx            *float64  `col:"acx" doc:"Acceleration, X axis [m/s^2]"`
	Acy            *float64  `col:"acy" doc:"Acceleration, Y axis [m/s^2]"`
	Acz            *float64  `col:"acz" doc:"Acceleration, Z axis [m/s^2]"`
	H              *float64  `col:"h" doc:"Heading [deg]" check:"0..360"`
	HMag           *float64  `col:"h_mag" doc:"Magnetic heading [deg]" check:"0..360"`
	P              *float64  `col:"p" doc:"Pitch [deg]" check:"-90..90"`
	R              *float64  `col:"r" doc:"Roll [deg]" check:"-180..180"`
}

// AttitudeAHRSTable is the attitude_ahrs table.
var AttitudeAHRSTable = Define[AttitudeAHRS]("attitude_ahrs",
	"Attitude from the Sonardyne AHRS block of SV3 events (QCPIN) "+
		"and the full-rate XSENS log (AHRS00). Measurement columns are "+
		"nullable: some events report only magnetic heading. time_start_count "+
		"and time_status come from the SV3 time block and are null for AHRS00.",
	Time("time"),
	Sources(fileid.AHRS00AHRS, fileid.QCPINAHRS, fileid.DFOP00AHRS),
)

// SoundSpeed is one sound_speed row: one depth of a profile. It mirrors
// level0.SOUND_SPEED.
type SoundSpeed struct {
	Row
	Time  time.Time `col:"time" doc:"Cast/profile time, UTC"` // shared by every row of the profile
	Depth float64   `col:"depth" doc:"Depth [m]" check:"0..10000"`
	Speed float64   `col:"speed" doc:"Sound speed [m/s]" check:"0..3800"`
}

// SoundSpeedTable is the sound_speed table.
var SoundSpeedTable = Define[SoundSpeed]("sound_speed",
	"Sound speed profiles from CTD casts and Sea-Bird profiles. speed must "+
		"be unique per profile (per time), not table-wide.",
	Time("time"),
	Sources(fileid.CTDCTD, fileid.SEABIRDSEABIRD),
)

// GNSSAntennaPositions is one gnss_antenna_positions row: an antenna fix in
// ECEF. It mirrors level0.GNSS_ANTENNA_POSITIONS.
type GNSSAntennaPositions struct {
	Row
	Time               time.Time `col:"time" doc:"Epoch, UTC"`
	X                  float64   `col:"ant_x" doc:"Antenna ECEF position X [m]"`
	Y                  float64   `col:"ant_y" doc:"Antenna ECEF position Y [m]"`
	Z                  float64   `col:"ant_z" doc:"Antenna ECEF position Z [m]"`
	SigX               *float64  `col:"ant_sigx" doc:"Antenna position std dev X, ECEF [m]" check:">=0"`
	SigY               *float64  `col:"ant_sigy" doc:"Antenna position std dev Y, ECEF [m]" check:">=0"`
	SigZ               *float64  `col:"ant_sigz" doc:"Antenna position std dev Z, ECEF [m]" check:">=0"`
	Q                  int32     `col:"q" doc:"GPS fix quality (SV3GPSQuality)" check:"0..9"`
	NumberOfSatellites *int32    `col:"number_of_satellites" doc:"Number of satellites used in the solution" check:">=0"`
	PDOP               *float64  `col:"pdop" doc:"Position dilution of precision" check:">=0"`
	WRMS               *float64  `col:"wrms" doc:"Weighted RMS of position residuals [m]" check:">=0"`
}

// GNSSAntennaPositionsTable is the gnss_antenna_positions table.
var GNSSAntennaPositionsTable = Define[GNSSAntennaPositions]("gnss_antenna_positions",
	"Antenna positions from the GNSS block of SV3 events (QCPIN), "+
		"converted to ECEF at ingest. Sigmas are rotated from logged ENU; null "+
		"when Sonardyne reports the -1.0 'not available' sentinel.",
	Time("time"),
	Sources(fileid.QCPINGNSSINS, fileid.GNSS00GNSSPSEUDO, fileid.DFOP00GNSSINS),
)

// GNSSSatellitesInView is one gnss_satellites_in_view row: one satellite of
// a GSV group. It is Go-only: it has no Python TableDef counterpart.
type GNSSSatellitesInView struct {
	Row
	Time       time.Time `col:"time" doc:"SV3 packet time of the group's first GSV sentence, UTC"`
	Talker     string    `col:"talker" doc:"NMEA talker, e.g. GP (GPS), GL (GLONASS), GN (multi-GNSS)"`
	SatsInView int32     `col:"sats_in_view" doc:"Satellites in view, as the group reports" check:">=0"`
	PRN        int32     `col:"prn" doc:"Satellite ID (PRN or NMEA satellite number)" check:">=1"`
	Elevation  *float64  `col:"elevation" doc:"Elevation [deg]; null when not reported" check:"-90..90"`
	Azimuth    *float64  `col:"azimuth" doc:"Azimuth from true north [deg]; null when not reported" check:"0..360"`
	SNR        *float64  `col:"snr" doc:"Carrier-to-noise density [dB-Hz]; null when not tracked" check:"0..99"`
}

// GNSSSatellitesInViewTable is the gnss_satellites_in_view table.
var GNSSSatellitesInViewTable = Define[GNSSSatellitesInView]("gnss_satellites_in_view",
	"Satellites in view from NMEA GSV sentences of the SV3 GNSS receiver "+
		"(GNSS00): one row per satellite per GSV group. GSV carries no time, so "+
		"time is the SV3's packet time of the group's first sentence.",
	Time("time"),
	Sources(fileid.GNSS00GSV),
)

// GNSSDOP is one gnss_dop row: one GSA sentence. It is Go-only: it has no
// Python TableDef counterpart.
type GNSSDOP struct {
	Row
	Time           time.Time `col:"time" doc:"SV3 packet time of the sentence, UTC"`
	Talker         string    `col:"talker" doc:"NMEA talker, e.g. GP"`
	Mode           *string   `col:"mode" doc:"Selection mode: M manual, A automatic; null when not reported"`
	FixType        int32     `col:"fix_type" doc:"Fix type: 1 none, 2 2D, 3 3D" check:"1..3"`
	SatellitesUsed string    `col:"satellites_used" doc:"IDs of the satellites used, comma-separated; empty when none"`
	NumberUsed     int32     `col:"number_used" doc:"Number of satellites used" check:">=0"`
	PDOP           *float64  `col:"pdop" doc:"Position dilution of precision" check:">=0"`
	HDOP           *float64  `col:"hdop" doc:"Horizontal dilution of precision" check:">=0"`
	VDOP           *float64  `col:"vdop" doc:"Vertical dilution of precision" check:">=0"`
}

// GNSSDOPTable is the gnss_dop table.
var GNSSDOPTable = Define[GNSSDOP]("gnss_dop",
	"Fix type, satellites used and dilutions of precision from NMEA GSA "+
		"sentences of the SV3 GNSS receiver (GNSS00). GSA carries no time, so "+
		"time is the SV3's packet time.",
	Time("time"),
	Sources(fileid.GNSS00GSA),
)

// GNSSCourseSpeed is one gnss_course_speed row: one VTG sentence. It is
// Go-only: it has no Python TableDef counterpart.
type GNSSCourseSpeed struct {
	Row
	Time           time.Time `col:"time" doc:"SV3 packet time of the sentence, UTC"`
	Talker         string    `col:"talker" doc:"NMEA talker, e.g. GP"`
	CourseTrue     *float64  `col:"course_true" doc:"Course over ground, true [deg]" check:"0..360"`
	CourseMagnetic *float64  `col:"course_magnetic" doc:"Course over ground, magnetic [deg]" check:"0..360"`
	SpeedKnots     *float64  `col:"speed_knots" doc:"Speed over ground [knots]" check:">=0"`
	SpeedKmh       *float64  `col:"speed_kmh" doc:"Speed over ground [km/h]" check:">=0"`
	Mode           *string   `col:"mode" doc:"Mode indicator: A autonomous, D differential, E estimated, N not valid; null when not reported"`
}

// GNSSCourseSpeedTable is the gnss_course_speed table.
var GNSSCourseSpeedTable = Define[GNSSCourseSpeed]("gnss_course_speed",
	"Course and speed over ground from NMEA VTG sentences of the SV3 GNSS "+
		"receiver (GNSS00), in the units logged. VTG carries no time, so time "+
		"is the SV3's packet time.",
	Time("time"),
	Sources(fileid.GNSS00VTG),
)

// TransceiverInterrogations is one transceiver_interrogations row: one ping.
// It is Go-only: it has no Python TableDef counterpart.
type TransceiverInterrogations struct {
	Row
	Time           time.Time `col:"time" doc:"SV3 packet time of the trigger (TRG) request, UTC"`
	Unit           *string   `col:"unit" doc:"Transceiver unit ID from its replies, e.g. 2010"`
	Event          *int32    `col:"event" doc:"Event number (EVT)" check:">=0"`
	Targets        string    `col:"targets" doc:"Interrogated transponder addresses, comma-separated, e.g. IR5209,IR5210"`
	TargetSettings *string   `col:"target_settings" doc:"Per-target settings as acknowledged, comma-separated, e.g. IR5209;RG0;W3600;LG26"`
	RxWindow       *int32    `col:"rx_window" doc:"Receive window as logged (RXW)" check:">=0"`
	TxChannel      *string   `col:"tx_channel" doc:"Transmit channel (CI), e.g. CI4805"`
	Delay          *float64  `col:"delay" doc:"Transmit delay (D) [ms]: the SV3 trigger delay" check:">=0"`
	NPL            *int32    `col:"npl" doc:"NPL as logged"`
}

// TransceiverInterrogationsTable is the transceiver_interrogations table.
var TransceiverInterrogationsTable = Define[TransceiverInterrogations]("transceiver_interrogations",
	"Acoustic interrogations (pings) from the SV3's dialogue with its "+
		"transceiver (TCVR00): one row per trigger, with the targets and "+
		"settings the transceiver acknowledged. time is when the SV3 sent the "+
		"trigger; the transmit time itself is in DFOP00's interrogation events.",
	Time("time"),
	Sources(fileid.TCVR00Interrogate),
)

// TransceiverRanges is one transceiver_ranges row: one transponder's result
// for one ping. It is Go-only: it has no Python TableDef counterpart.
type TransceiverRanges struct {
	Row
	Time       time.Time `col:"time" doc:"SV3 packet time of the trigger (TRG) the result answers, UTC"`
	ReplyTime  time.Time `col:"reply_time" doc:"SV3 packet time of the result (BR), UTC"`
	Unit       *string   `col:"unit" doc:"Transceiver unit ID, e.g. 2010"`
	Event      *int32    `col:"event" doc:"Event number (EVT)" check:">=0"`
	Sequence   *int32    `col:"sequence" doc:"Sequence number (SQ)" check:">=0"`
	MTID       string    `col:"MT_ID" doc:"Transponder address, e.g. IR5209"`
	Detected   bool      `col:"detected" doc:"Whether a reply was detected (non-zero range)"`
	TravelTime *float64  `col:"TravelTime" doc:"Two-way range as logged (R, in microseconds) [s]; null when no reply was detected" check:"0..600"`
	Acc        *int32    `col:"acc" doc:"Cross-correlation (XC) [%]" check:"0..100"`
	ASNR       *float64  `col:"aSNR" doc:"Signal-to-noise ratio (SNR) [dB]" check:"-100..100"`
	DBV        *float32  `col:"dbV" doc:"Signal level (DBV) [dBV]"`
	Telemetry  *string   `col:"telemetry" doc:"Telemetry (TEL), e.g. NONE"`
	Doppler    *float64  `col:"doppler" doc:"Doppler (DOP) as logged"`
}

// TransceiverRangesTable is the transceiver_ranges table.
var TransceiverRangesTable = Define[TransceiverRanges]("transceiver_ranges",
	"Per-ping range results from the SV3's transceiver (TCVR00 BR): one "+
		"row per interrogated transponder, including pings with no reply "+
		"(detected false). TravelTime is the range DFOP00 logs for the same "+
		"reply; time is the trigger time of the ping it answers.",
	Time("time"),
	Sources(fileid.TCVR00RangeResult),
)

// TransceiverSettings is one transceiver_settings row: one key of a
// transceiver reply. It is Go-only: it has no Python TableDef counterpart.
type TransceiverSettings struct {
	Row
	Time    time.Time `col:"time" doc:"SV3 packet time of the reply, UTC"`
	Unit    *string   `col:"unit" doc:"Transceiver unit ID, e.g. 2010"`
	Command string    `col:"command" doc:"Reply type: CS, PORT, US, FS or DIAG"`
	Key     string    `col:"key" doc:"Setting name, e.g. TAT"`
	Value   string    `col:"value" doc:"Setting value as logged, e.g. 640; empty for a bare flag"`
}

// TransceiverSettingsTable is the transceiver_settings table. One file's
// settings replies span two log sources, each row of its own stream.
var TransceiverSettingsTable = Define[TransceiverSettings]("transceiver_settings",
	"Transceiver configuration and identity as it reported them (TCVR00): "+
		"one row per key of each reply. Log source TCVRCONFIG holds the CS "+
		"(settings, including TAT) and PORT replies; TCVRInfo holds US (unit), "+
		"FS (firmware) and DIAG (diagnostics).",
	Time("time"),
	Sources(fileid.TCVR00Config, fileid.TCVR00Info),
)

// ---------------------------------------------------------------------------
// Products: Level 1 and Level 2
// ---------------------------------------------------------------------------

// Product tables: antenna tracks and GNSS-A shots built by downstream
// processing (PRIDE, the GNATSS smoother, shot building) and, for
// community_standard, also parsed from DFOP00 at Level 0. A derived row can
// combine several source logs. stream_edid names the product's stream,
// network.station.campaign.product (see fileid.Product), extended by
// .file_type.log_source when ingest is given the Level 0 stream it was built
// from (--source-stream), so Table.Append replaces a rebuilt product of one
// source stream the same way it replaces a re-ingested file.
//
// A product's level is the database that lists it (see databases.go),
// following plans/iceberg-gnatss-proposal.md: Level 1 holds the PPP and
// smoothed antenna tracks, and GNSS-A built with the Level 0 (SV3) antenna
// positions; Level 2 holds GNSS-A built with the smoothed track. Each GNSS-A
// table has one definition, listed in every database that holds it.

// GNSSAntennaPositionsPPP is one gnss_antenna_positions_ppp row: one epoch
// of a PRIDE PPP-AR kin file (package pride), with the WRMS of its res file.
// Unlike the Level 0 tables, Time is GPS time as PRIDE writes it, not UTC:
// earthscope-sfg-workflows reads it as GPS time.
type GNSSAntennaPositionsPPP struct {
	Row
	Time               time.Time `col:"time" doc:"Epoch, GPS time (the kin file's Mjd + Sod, not converted to UTC)"`
	X                  float64   `col:"ant_x" doc:"Antenna ECEF position X [m]"`
	Y                  float64   `col:"ant_y" doc:"Antenna ECEF position Y [m]"`
	Z                  float64   `col:"ant_z" doc:"Antenna ECEF position Z [m]"`
	SigX               *float64  `col:"ant_sigx" doc:"Antenna position std dev X, ECEF [m]" check:">=0"`
	SigY               *float64  `col:"ant_sigy" doc:"Antenna position std dev Y, ECEF [m]" check:">=0"`
	SigZ               *float64  `col:"ant_sigz" doc:"Antenna position std dev Z, ECEF [m]" check:">=0"`
	Q                  *int32    `col:"q" doc:"GPS fix quality; null for PPP rows" check:"0..9"`
	NumberOfSatellites int32     `col:"number_of_satellites" doc:"Number of satellites used in the solution" check:">=0"`
	PDOP               float64   `col:"pdop" doc:"Position dilution of precision" check:">=0"`
	WRMS               *float64  `col:"wrms" doc:"Weighted RMS of the epoch's phase residuals from the PRIDE res file [mm]; null without a res file" check:">=0"`
}

// GNSSAntennaPositionsPPPTable is the gnss_antenna_positions_ppp table.
var GNSSAntennaPositionsPPPTable = Define[GNSSAntennaPositionsPPP]("gnss_antenna_positions_ppp",
	"Antenna positions from PRIDE PPP-AR kinematic solutions (kin files) "+
		"of Level 0 GNSS observations, ECEF as PRIDE writes them, with each "+
		"epoch's phase-residual WRMS from the matching res file.",
	Time("time"),
	Sources(fileid.Product(fileid.ProductPRIDE)),
	StreamDoc("Product stream EDID, network.station.campaign.PRIDE[.file_type.log_source of its source stream]"),
)

// GNSSAntennaPositionsSmoothed is one gnss_antenna_positions_smoothed row.
// It is Go-only: the workflows keep this track in memory between the
// smoother and the shot refinement, so no Go code produces it either.
type GNSSAntennaPositionsSmoothed struct {
	Row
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
var GNSSAntennaPositionsSmoothedTable = Define[GNSSAntennaPositionsSmoothed]("gnss_antenna_positions_smoothed",
	"Antenna track from the GNATSS Kalman filter and smoother over PPP "+
		"positions and INSPVA velocities, at the epochs of its inputs. Input "+
		"is the PPP stream, e.g. PRIDE.NOV000.RANGEA; filter settings are in "+
		"the snapshot summary.",
	Time("time"),
	StreamDoc("Product stream EDID, network.station.campaign.product[.file_type.log_source of its source stream]"),
)

// Garpos is one gnssa_garpos row: a GNSS-A shot in GARPOS format. It mirrors
// derived._GARPOS_COLUMNS. No Go code produces it.
type Garpos struct {
	Row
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
var GarposTable = Define[Garpos]("gnssa_garpos",
	"GNSS-A in GARPOS format: one row per shot, antenna positions in local ENU about the array center.",
	Time("ST"),
	StreamDoc("Product stream EDID, network.station.campaign.product[.file_type.log_source of its source stream]"),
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
	Row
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
// gnssa_l0 and gnssa_l2; its Sources (DFOP00, QCPIN) apply only to the Level 0 table.
var CommunityStandardTable = Define[CommunityStandard]("gnssa_community_standard",
	"GNSS-A community standard format: one row per shot (ping and reply), antenna positions in ECEF. "+
		"Transducer positions are null until lever arms are applied (always at Level 0).",
	Time("T_transmit"),
	Sources(fileid.DFOP00INTGRPLY, fileid.QCPININTGRPLY),
	StreamDoc("Stream EDID: network.station.campaign.file_type.log_source at Level 0, network.station.campaign.product[.file_type.log_source] when derived"),
)

// ---------------------------------------------------------------------------
// Quality control
// ---------------------------------------------------------------------------

// RinexQC is one rinex_qc row: one satellite's quality check in one RINEX
// observation file (package rinexqc), with the file's name and who made it.
// A file's rows share its first epoch (time), so re-checking the file
// replaces them. Its stream is the RINEXQC product's,
// network.station.campaign.RINEXQC[.file_type.log_source], so files of one
// scope and source stream with the same first epoch replace each other.
type RinexQC struct {
	Row
	Time      time.Time `col:"time" doc:"First epoch of the RINEX file, GPS time; every row of the file has it"`
	FileName  string    `col:"file_name" doc:"RINEX file name as checked, without directory"`
	Program   *string   `col:"program" doc:"Program that made the file (header PGM / RUN BY / DATE); null when absent"`
	RunBy     *string   `col:"run_by" doc:"Agency or person that made the file (header PGM / RUN BY / DATE); null when absent"`
	Created   *string   `col:"created" doc:"File creation date as written in the header (PGM / RUN BY / DATE); null when absent"`
	Satellite string    `col:"satellite" doc:"Satellite, RINEX 3 style, e.g. G05"`

	MP1RMS *float64 `col:"mp1_rms" doc:"L1 code multipath (code-minus-carrier) RMS [m]; null when not computable" check:">=0"`
	MP2RMS *float64 `col:"mp2_rms" doc:"L2 code multipath (code-minus-carrier) RMS [m]; null when not computable" check:">=0"`
	MPObs  int32    `col:"mp_obs" doc:"Observations in the multipath statistics" check:">=0"`

	SNRL1Mean *float64 `col:"snr_l1_mean" doc:"L1 signal-to-noise ratio mean [dB-Hz]; null when no L1 SNR"`
	SNRL1Std  *float64 `col:"snr_l1_std" doc:"L1 signal-to-noise ratio standard deviation [dB-Hz]" check:">=0"`
	SNRL1Min  *float64 `col:"snr_l1_min" doc:"L1 signal-to-noise ratio minimum [dB-Hz]"`
	SNRL1Max  *float64 `col:"snr_l1_max" doc:"L1 signal-to-noise ratio maximum [dB-Hz]"`
	SNRL1Obs  int32    `col:"snr_l1_obs" doc:"L1 signal-to-noise ratio observations" check:">=0"`
	SNRL2Mean *float64 `col:"snr_l2_mean" doc:"L2 signal-to-noise ratio mean [dB-Hz]; null when no L2 SNR"`
	SNRL2Std  *float64 `col:"snr_l2_std" doc:"L2 signal-to-noise ratio standard deviation [dB-Hz]" check:">=0"`
	SNRL2Min  *float64 `col:"snr_l2_min" doc:"L2 signal-to-noise ratio minimum [dB-Hz]"`
	SNRL2Max  *float64 `col:"snr_l2_max" doc:"L2 signal-to-noise ratio maximum [dB-Hz]"`
	SNRL2Obs  int32    `col:"snr_l2_obs" doc:"L2 signal-to-noise ratio observations" check:">=0"`
	SNRL5Mean *float64 `col:"snr_l5_mean" doc:"L5 signal-to-noise ratio mean [dB-Hz]; null when no L5 SNR"`
	SNRL5Std  *float64 `col:"snr_l5_std" doc:"L5 signal-to-noise ratio standard deviation [dB-Hz]" check:">=0"`
	SNRL5Min  *float64 `col:"snr_l5_min" doc:"L5 signal-to-noise ratio minimum [dB-Hz]"`
	SNRL5Max  *float64 `col:"snr_l5_max" doc:"L5 signal-to-noise ratio maximum [dB-Hz]"`
	SNRL5Obs  int32    `col:"snr_l5_obs" doc:"L5 signal-to-noise ratio observations" check:">=0"`

	Gaps      int32    `col:"gaps" doc:"Data gaps longer than the gap threshold (default 10 min)" check:">=0"`
	GapTotalS float64  `col:"gap_total_s" doc:"Summed duration of those gaps [s]" check:">=0"`
	GapMaxS   *float64 `col:"gap_max_s" doc:"Longest of those gaps [s]; null when none" check:">=0"`
}

// RinexQCTable is the rinex_qc table. It is sorted by file name, so a query
// by file_name (storage.Selection.FileNames) skips data files by their column
// bounds.
var RinexQCTable = Define[RinexQC]("rinex_qc",
	"Per-satellite quality check of RINEX observation files (teqc-style: "+
		"code multipath, signal-to-noise by band, data gaps), one row per file "+
		"and satellite, with the file's name and the program and agency that "+
		"made it.",
	Time("time"),
	SortBy("file_name", "satellite"),
	Sources(fileid.Product(fileid.ProductRINEXQC)),
	StreamDoc("Product stream EDID, network.station.campaign.RINEXQC[.file_type.log_source of its source stream]"),
)
