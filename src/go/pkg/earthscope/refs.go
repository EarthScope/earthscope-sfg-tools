package earthscope

import "github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"

// Table refs: every (database, table) of SFG, declared once. Callers name a
// table with one of these rather than rebuilding it with Database.Ref.
// L0, L1 and L2 are the database's level; CommunityStandard is listed at
// Level 0 and Level 2.
var (
	L0TWTT                      = GNSSA_L0.Ref(TWTTTable.Def())
	L0INSPVA                    = GNSSA_L0.Ref(INSPVATable.Def())
	L0INSSTDEV                  = GNSSA_L0.Ref(INSSTDEVTable.Def())
	L0GNSSObs                   = GNSSA_L0.Ref(GNSSObsTable.Def())
	L0AttitudeAHRS              = GNSSA_L0.Ref(AttitudeAHRSTable.Def())
	L0SoundSpeed                = GNSSA_L0.Ref(SoundSpeedTable.Def())
	L0GNSSAntennaPositions      = GNSSA_L0.Ref(GNSSAntennaPositionsTable.Def())
	L0GNSSSatellitesInView      = GNSSA_L0.Ref(GNSSSatellitesInViewTable.Def())
	L0GNSSDOP                   = GNSSA_L0.Ref(GNSSDOPTable.Def())
	L0GNSSCourseSpeed           = GNSSA_L0.Ref(GNSSCourseSpeedTable.Def())
	L0TransceiverInterrogations = GNSSA_L0.Ref(TransceiverInterrogationsTable.Def())
	L0TransceiverRanges         = GNSSA_L0.Ref(TransceiverRangesTable.Def())
	L0TransceiverSettings       = GNSSA_L0.Ref(TransceiverSettingsTable.Def())
	L0CommunityStandard         = GNSSA_L0.Ref(CommunityStandardTable.Def())

	L1GNSSAntennaPositionsPPP = GNSSA_L1.Ref(GNSSAntennaPositionsPPPTable.Def())

	L2Garpos            = GNSSA_L2.Ref(GarposTable.Def())
	L2CommunityStandard = GNSSA_L2.Ref(CommunityStandardTable.Def())
)

// Refs lists every ref var above, in database order. CheckDefinitions
// checks that it matches SFG.Refs().
var Refs = []schema.TableRef{
	L0TWTT, L0INSPVA, L0INSSTDEV, L0GNSSObs, L0AttitudeAHRS, L0SoundSpeed,
	L0GNSSAntennaPositions, L0GNSSSatellitesInView, L0GNSSDOP, L0GNSSCourseSpeed,
	L0TransceiverInterrogations, L0TransceiverRanges, L0TransceiverSettings,
	L0CommunityStandard,
	L1GNSSAntennaPositionsPPP,
	L2Garpos, L2CommunityStandard,
}
