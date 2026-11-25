package earthscope

// Log sources shared across file types, named for what the rows hold rather
// than the file they came from, so the same kind of stream has the same
// log source whichever file type it is parsed from.
const (
	LogINTGRPLY   = "INTG-RPLY"  // interrogations paired with their replies: travel_times, community_standard
	LogAHRS       = "AHRS"       // attitude_ahrs
	LogGNSSINS    = "GNSSINS"    // antenna positions from an INS solution: gnss_antenna_positions
	LogGNSSPSEUDO = "GNSSPSEUDO" // single-antenna pseudorange fixes, no INS: gnss_antenna_positions
	LogINSPVAA    = "INSPVAA"    // NovAtel INS position, velocity and attitude: inspva
)

// Derived products, the fourth field of a derived stream EDID.
const (
	ProductPRIDE    = "PRIDE"    // PRIDE PPP-AR kinematic positions
	ProductSmoothed = "SMOOTHED" // Kalman-smoothed antenna track
	ProductGNSSA    = "GNSSA"    // GNSS-A shots
)
