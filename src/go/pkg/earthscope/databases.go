package earthscope

import "github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"

// The SFG catalog's shape (see schema.CatalogDef): one database per
// level. gnssa_l0 holds parsed records, gnssa_l1 and gnssa_l2 products built
// from them. A table definition carries no level, so one can be listed in
// several databases (community_standard is in all three).

// The SFG databases, one per level.
var (
	GNSSA_L0 = schema.DatabaseDef{
		Name: "gnssa_l0",
		Doc:  "Level 0: records parsed from raw files, one table per record type, and GNSS-A shots parsed from DFOP00.",
		Tables: []schema.TableDef{
			TWTTTable.Def(),
			INSPVATable.Def(),
			INSSTDEVTable.Def(),
			GNSSObsTable.Def(),
			AttitudeAHRSTable.Def(),
			SoundSpeedTable.Def(),
			GNSSAntennaPositionsTable.Def(),
			GNSSSatellitesInViewTable.Def(),
			GNSSDOPTable.Def(),
			GNSSCourseSpeedTable.Def(),
			TransceiverInterrogationsTable.Def(),
			TransceiverRangesTable.Def(),
			TransceiverSettingsTable.Def(),
			CommunityStandardTable.Def(),
		},
	}
	GNSSA_L1 = schema.DatabaseDef{
		Name:   "gnssa_l1",
		Doc:    "Level 1: PPP and smoothed antenna tracks, and GNSS-A built with Level 0 antenna positions.",
		Tables: []schema.TableDef{GNSSAntennaPositionsPPPTable.Def()},
	}
	GNSSA_L2 = schema.DatabaseDef{
		Name:   "gnssa_l2",
		Doc:    "Level 2: GNSS-A built with the Level 1 smoothed antenna track.",
		Tables: []schema.TableDef{GarposTable.Def(), CommunityStandardTable.Def()},
	}
)

// SFG is the seafloor geodesy catalog: every database and table.
var SFG = schema.CatalogDef{
	Name:      "sfg",
	Doc:       "Seafloor geodesy (GNSS-A) data, Level 0 to 2.",
	Databases: []schema.DatabaseDef{GNSSA_L0, GNSSA_L1, GNSSA_L2},
}
