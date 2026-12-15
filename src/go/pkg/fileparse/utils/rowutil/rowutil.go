// Package rowutil holds the small helpers the format packages share when they
// build rows: an optional-string constructor and the GPS to UTC time
// conversion.
package rowutil

import (
	"time"

	"gitlab.com/earthscope/gnsstools/core/gnss/gnsstime"
)

// OptString is &v, or nil when v is empty.
func OptString(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

// UTC is the GPS-scale time gps in UTC. Rows hold UTC, so a parser whose
// source time is GPS-scale converts it with UTC before filling the row.
func UTC(gps time.Time) time.Time { return gnsstime.GPSTimeToUTC(gps) }
