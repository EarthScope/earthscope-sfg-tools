package earthscope

// The file types, as they appear in stream EDIDs (edid.LogSource.FileType).
// The format packages take theirs from the log-source vars (logsources.go).
const (
	FileTypeAHRS00  = "AHRS00"
	FileTypeNOV770  = "NOV770"
	FileTypeNOV000  = "NOV000"
	FileTypeDFOP00  = "DFOP00"
	FileTypeGNSS00  = "GNSS00"
	FileTypeTCVR00  = "TCVR00"
	FileTypeQCPIN   = "QCPIN"
	FileTypeCTD     = "CTD"
	FileTypeSEABIRD = "SEABIRD"
)
