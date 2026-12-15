package earthscope

import (
	"fmt"
	"strings"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileid"
)

// CheckDefinitions reports inconsistencies between the declarations: a ref
// naming a database that does not exist, a ref whose table is not in its
// database, SFG.Refs() and Refs differing, or a table listing the same log source twice.
func CheckDefinitions() error {
	var errs []string
	declared := map[string]bool{}
	for _, ref := range Refs {
		declared[ref.String()] = true
		db, ok := SFG.Database(ref.Database)
		if !ok {
			errs = append(errs, fmt.Sprintf("ref %s: no database %q", ref, ref.Database))
		} else if !db.Has(ref.Def) {
			errs = append(errs, fmt.Sprintf("ref %s: table not in database", ref))
		}
	}
	inCatalog := map[string]bool{}
	for _, ref := range SFG.Refs() {
		inCatalog[ref.String()] = true
		if !declared[ref.String()] {
			errs = append(errs, fmt.Sprintf("SFG table %s has no entry in Refs", ref))
		}
	}
	for _, ref := range Refs {
		if !inCatalog[ref.String()] {
			errs = append(errs, fmt.Sprintf("Refs entry %s is not in SFG", ref))
		}
	}
	for _, ref := range SFG.Refs() {
		seen := map[fileid.LogSource]bool{}
		for _, s := range ref.Def.Sources {
			if seen[s] {
				errs = append(errs, fmt.Sprintf("table %s lists log source %s twice", ref, s))
			}
			seen[s] = true
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("definitions:\n  %s", strings.Join(errs, "\n  "))
	}
	return nil
}
