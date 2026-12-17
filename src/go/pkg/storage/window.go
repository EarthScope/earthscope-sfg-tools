package storage

import "github.com/apache/arrow-go/v18/arrow"

// A Window is the time span, inclusive, of one stream's rows in a table.
type Window struct{ Min, Max arrow.Timestamp }
