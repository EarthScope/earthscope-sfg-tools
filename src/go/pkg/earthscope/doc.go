// Package earthscope declares EarthScope's SFG catalog: its databases, the
// table definitions with their row structs, table refs, log sources, file
// types and the log/product names in stream EDIDs. A table is a Go struct
// whose fields are its columns and a definition made from it with
// schema.Define (e.g. INSPVA and INSPVATable). It holds declarations only,
// built from package schema and edid; parsers are in fileparse.
package earthscope
