package earthscope

import (
	"time"

	"github.com/apache/iceberg-go"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// Tables of parsed records: raw parser output from full-rate log files, at
// the native sampling rate of the source log (database gnssa_l0). Times are UTC timestamptz; other time
// scales are derived by the access API. GNSSObs is the exception: it is the
// gnsstools observations table, which also stores GPS time.
//
// Each table is a row struct (the table's columns, in order) and its
// definition, XTable = schema.Define[X](...). The parsers fill the structs;
// XTable.Build turns them into Arrow.

// TWTT is one travel_times row: a transponder reply paired with its ping.
// It mirrors level0.TRAVEL_TIMES.
type TWTT struct {
	schema.Row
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
var TWTTTable = schema.Define[TWTT]("travel_times",
	"Two-way travel times per transponder from SV3 range and interrogation "+
		"events (DFOP00, QCPIN). Stores the raw range and tat; the "+
		"tat/trigger-delay correction is applied when building Level 1.",
	schema.Time("T_transmit"),
	schema.Sources(DFOP00INTGRPLY, QCPININTGRPLY),
)

// INSPVA is one inspva row: a NovAtel INSPVAA log, or the NOV_INS block of
// an SV3 event. It mirrors level0.INSPVA.
type INSPVA struct {
	schema.Row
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
var INSPVATable = schema.Define[INSPVA]("inspva",
	"NovAtel INSPVAA position, velocity and attitude (NOV000.bin), and the "+
		"NOV_INS block of SV3 events (DFOP00) at each event.",
	schema.Time("time"),
	schema.Sources(NOV000INSPVAA, DFOP00INSPVAA),
)

// INSSTDEV is one insstdev row: an INSSTDEVA log. It mirrors
// level0.INSSTDEV. Time is UTC (converted from the log's GPS time). The cov_*
// columns hold the logged attitude std devs.
type INSSTDEV struct {
	schema.Row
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
var INSSTDEVTable = schema.Define[INSSTDEV]("insstdev",
	"NovAtel INSSTDEVA solution standard deviations (NOV000.bin). The "+
		"cov_* columns keep GNATSS's names but hold the logged attitude std "+
		"devs, not variances.",
	schema.Time("time"),
	schema.Sources(NOV000INSSTDEVA),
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
var GNSSObsTable = schema.DefineExternal[GNSSObs]("gnss_observations",
	"GNSS observations, one row per (epoch, satellite, signal), from RANGEA "+
		"(NOV000.bin, QCPIN) and RANGECMP/RANGECMP5 (NOV770), in the "+
		"gnsstools observations schema. stream_edid is "+
		"network.station.campaign.filetype.logsource.",
	gnsstoolsObservations, buildGNSSObs,
	schema.Time("time_gpst"),
	schema.Sources(NOV000RANGEA, NOV770RANGECMPB, NOV770RANGECMPB_1, NOV770RANGECMP5B, NOV770RANGECMP5B_1, QCPINRANGEA),
	schema.PartitionBy(
		schema.PartitionKey{Source: "time_gpst", Transform: iceberg.DayTransform{}, Name: "time_gpst_day"},
		schema.PartitionKey{Source: "stream_edid", Transform: iceberg.IdentityTransform{}},
	),
)

// AttitudeAHRS is one attitude_ahrs row (AHRS00 XSENS messages, QCPIN AHRS
// blocks). It mirrors level0.ATTITUDE_AHRS.
type AttitudeAHRS struct {
	schema.Row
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
var AttitudeAHRSTable = schema.Define[AttitudeAHRS]("attitude_ahrs",
	"Attitude from the Sonardyne AHRS block of SV3 events (QCPIN) "+
		"and the full-rate XSENS log (AHRS00). Measurement columns are "+
		"nullable: some events report only magnetic heading. time_start_count "+
		"and time_status come from the SV3 time block and are null for AHRS00.",
	schema.Time("time"),
	schema.Sources(AHRS00AHRS, QCPINAHRS),
)

// SoundSpeed is one sound_speed row: one depth of a profile. It mirrors
// level0.SOUND_SPEED.
type SoundSpeed struct {
	schema.Row
	Time  time.Time `col:"time" doc:"Cast/profile time, UTC"` // shared by every row of the profile
	Depth float64   `col:"depth" doc:"Depth [m]" check:"0..10000"`
	Speed float64   `col:"speed" doc:"Sound speed [m/s]" check:"0..3800"`
}

// SoundSpeedTable is the sound_speed table.
var SoundSpeedTable = schema.Define[SoundSpeed]("sound_speed",
	"Sound speed profiles from CTD casts and Sea-Bird profiles. speed must "+
		"be unique per profile (per time), not table-wide.",
	schema.Time("time"),
	schema.Sources(CTDCTD, SEABIRDSEABIRD),
)

// GNSSAntennaPositions is one gnss_antenna_positions row: an antenna fix in
// ECEF. It mirrors level0.GNSS_ANTENNA_POSITIONS.
type GNSSAntennaPositions struct {
	schema.Row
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
var GNSSAntennaPositionsTable = schema.Define[GNSSAntennaPositions]("gnss_antenna_positions",
	"Antenna positions from the GNSS block of SV3 events (QCPIN), "+
		"converted to ECEF at ingest. Sigmas are rotated from logged ENU; null "+
		"when Sonardyne reports the -1.0 'not available' sentinel.",
	schema.Time("time"),
	schema.Sources(QCPINGNSSINS, GNSS00GNSSPSEUDO),
)

// GNSSSatellitesInView is one gnss_satellites_in_view row: one satellite of
// a GSV group. It is Go-only: it has no Python TableDef counterpart.
type GNSSSatellitesInView struct {
	schema.Row
	Time       time.Time `col:"time" doc:"SV3 packet time of the group's first GSV sentence, UTC"`
	Talker     string    `col:"talker" doc:"NMEA talker, e.g. GP (GPS), GL (GLONASS), GN (multi-GNSS)"`
	SatsInView int32     `col:"sats_in_view" doc:"Satellites in view, as the group reports" check:">=0"`
	PRN        int32     `col:"prn" doc:"Satellite ID (PRN or NMEA satellite number)" check:">=1"`
	Elevation  *float64  `col:"elevation" doc:"Elevation [deg]; null when not reported" check:"-90..90"`
	Azimuth    *float64  `col:"azimuth" doc:"Azimuth from true north [deg]; null when not reported" check:"0..360"`
	SNR        *float64  `col:"snr" doc:"Carrier-to-noise density [dB-Hz]; null when not tracked" check:"0..99"`
}

// GNSSSatellitesInViewTable is the gnss_satellites_in_view table.
var GNSSSatellitesInViewTable = schema.Define[GNSSSatellitesInView]("gnss_satellites_in_view",
	"Satellites in view from NMEA GSV sentences of the SV3 GNSS receiver "+
		"(GNSS00): one row per satellite per GSV group. GSV carries no time, so "+
		"time is the SV3's packet time of the group's first sentence.",
	schema.Time("time"),
	schema.Sources(GNSS00GSV),
)

// GNSSDOP is one gnss_dop row: one GSA sentence. It is Go-only: it has no
// Python TableDef counterpart.
type GNSSDOP struct {
	schema.Row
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
var GNSSDOPTable = schema.Define[GNSSDOP]("gnss_dop",
	"Fix type, satellites used and dilutions of precision from NMEA GSA "+
		"sentences of the SV3 GNSS receiver (GNSS00). GSA carries no time, so "+
		"time is the SV3's packet time.",
	schema.Time("time"),
	schema.Sources(GNSS00GSA),
)

// GNSSCourseSpeed is one gnss_course_speed row: one VTG sentence. It is
// Go-only: it has no Python TableDef counterpart.
type GNSSCourseSpeed struct {
	schema.Row
	Time           time.Time `col:"time" doc:"SV3 packet time of the sentence, UTC"`
	Talker         string    `col:"talker" doc:"NMEA talker, e.g. GP"`
	CourseTrue     *float64  `col:"course_true" doc:"Course over ground, true [deg]" check:"0..360"`
	CourseMagnetic *float64  `col:"course_magnetic" doc:"Course over ground, magnetic [deg]" check:"0..360"`
	SpeedKnots     *float64  `col:"speed_knots" doc:"Speed over ground [knots]" check:">=0"`
	SpeedKmh       *float64  `col:"speed_kmh" doc:"Speed over ground [km/h]" check:">=0"`
	Mode           *string   `col:"mode" doc:"Mode indicator: A autonomous, D differential, E estimated, N not valid; null when not reported"`
}

// GNSSCourseSpeedTable is the gnss_course_speed table.
var GNSSCourseSpeedTable = schema.Define[GNSSCourseSpeed]("gnss_course_speed",
	"Course and speed over ground from NMEA VTG sentences of the SV3 GNSS "+
		"receiver (GNSS00), in the units logged. VTG carries no time, so time "+
		"is the SV3's packet time.",
	schema.Time("time"),
	schema.Sources(GNSS00VTG),
)

// TransceiverInterrogations is one transceiver_interrogations row: one ping.
// It is Go-only: it has no Python TableDef counterpart.
type TransceiverInterrogations struct {
	schema.Row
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
var TransceiverInterrogationsTable = schema.Define[TransceiverInterrogations]("transceiver_interrogations",
	"Acoustic interrogations (pings) from the SV3's dialogue with its "+
		"transceiver (TCVR00): one row per trigger, with the targets and "+
		"settings the transceiver acknowledged. time is when the SV3 sent the "+
		"trigger; the transmit time itself is in DFOP00's interrogation events.",
	schema.Time("time"),
	schema.Sources(TCVR00Interrogate),
)

// TransceiverRanges is one transceiver_ranges row: one transponder's result
// for one ping. It is Go-only: it has no Python TableDef counterpart.
type TransceiverRanges struct {
	schema.Row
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
var TransceiverRangesTable = schema.Define[TransceiverRanges]("transceiver_ranges",
	"Per-ping range results from the SV3's transceiver (TCVR00 BR): one "+
		"row per interrogated transponder, including pings with no reply "+
		"(detected false). TravelTime is the range DFOP00 logs for the same "+
		"reply; time is the trigger time of the ping it answers.",
	schema.Time("time"),
	schema.Sources(TCVR00RangeResult),
)

// TransceiverSettings is one transceiver_settings row: one key of a
// transceiver reply. It is Go-only: it has no Python TableDef counterpart.
type TransceiverSettings struct {
	schema.Row
	Time    time.Time `col:"time" doc:"SV3 packet time of the reply, UTC"`
	Unit    *string   `col:"unit" doc:"Transceiver unit ID, e.g. 2010"`
	Command string    `col:"command" doc:"Reply type: CS, PORT, US, FS or DIAG"`
	Key     string    `col:"key" doc:"Setting name, e.g. TAT"`
	Value   string    `col:"value" doc:"Setting value as logged, e.g. 640; empty for a bare flag"`
}

// TransceiverSettingsTable is the transceiver_settings table. One file's
// settings replies span two log sources, each row of its own stream.
var TransceiverSettingsTable = schema.Define[TransceiverSettings]("transceiver_settings",
	"Transceiver configuration and identity as it reported them (TCVR00): "+
		"one row per key of each reply. Log source TCVR_CONFIG holds the CS "+
		"(settings, including TAT) and PORT replies; TCVR_INFO holds US (unit), "+
		"FS (firmware) and DIAG (diagnostics).",
	schema.Time("time"),
	schema.Sources(TCVR00Config, TCVR00Info),
)
