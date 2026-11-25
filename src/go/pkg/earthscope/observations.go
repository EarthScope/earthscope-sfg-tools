package earthscope

import (
	"fmt"
	"time"

	"github.com/apache/arrow-go/v18/arrow"
	"github.com/apache/arrow-go/v18/arrow/array"
	"github.com/apache/arrow-go/v18/arrow/memory"
	"gitlab.com/earthscope/gnsstools/core/gnss"
	"gitlab.com/earthscope/gnsstools/core/gnss/gnsstime"
	"gitlab.com/earthscope/gnsstools/core/gnss/observation"
	"gitlab.com/earthscope/gnsstools/geodata/gnssiceberg"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/edid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// GNSSObs is one epoch of one log source (a file's log source, or one
// antenna of a file) to be written to gnss_observations. GNSSObsTable's
// builder flattens it into one row per (satellite, signal). Unlike the other
// tables' rows it is not a struct of columns: the table's schema is
// gnsstools', and the epoch times are GPS time.
type GNSSObs struct {
	schema.Row
	Epoch observation.Epoch
}

// gnsstoolsObservations is GNSSObs's External definition: exactly what
// gnssiceberg.EnsureObservationsTable creates, from the definition gnsstools
// exports. EnsureObservationsTable adds the metadata-cleanup properties to
// ObservationsTableProperties, so this does too.
var gnsstoolsObservations = func() *schema.External {
	order, err := gnssiceberg.ObservationsSortOrder()
	if err != nil {
		panic(fmt.Sprintf("gnsstools observations sort order: %v", err))
	}
	return &schema.External{
		Schema:     gnssiceberg.ObservationsTableSchema(),
		Spec:       gnssiceberg.ObservationsPartitionSpec(),
		SortOrder:  order,
		Properties: gnssiceberg.WithMetadataCleanup(gnssiceberg.ObservationsTableProperties()),
	}
}()

// buildGNSSObs flattens epochs into gnss_observations rows, one per (epoch,
// satellite, signal), following gnsstools' gnssiceberg observations writer:
// epoch times are GPS time (time_gpst is that wall clock, time_utc the UTC
// instant), and zero code/phase/doppler/snr mean "not tracked" (null; a null
// phase also nulls the LLI bits).
//
// time_gpst is required and the partition source, so an epoch time that
// fails gnssiceberg.ValidateEpoch (zero, before 1980, or in the future) is an
// error here: parsers drop and count such epochs before calling this.
//
// Each row's stream_edid is edid.Stream(scope, its LogSource); an error names
// that log source and the row's index.
func buildGNSSObs(rows []GNSSObs, scope edid.Scope) (arrow.Table, error) {
	for i, r := range rows {
		if err := gnssiceberg.ValidateEpoch(r.Epoch.Time); err != nil {
			return nil, fmt.Errorf("%s epoch %d: %w", r.LogSource, i, err)
		}
	}
	// The schema is the external definition's: GNSSObsTable.Def() would be
	// an initialization cycle.
	sc, err := schema.TableDef{External: gnsstoolsObservations}.ArrowSchema()
	if err != nil {
		return nil, err
	}
	rb := array.NewRecordBuilder(memory.DefaultAllocator, sc)
	defer rb.Release()
	// col is the builder of the named column.
	col := func(name string) array.Builder {
		idx := sc.FieldIndices(name)
		if len(idx) != 1 {
			panic(fmt.Sprintf("gnss_observations: no column %q", name))
		}
		return rb.Field(idx[0])
	}
	var (
		edidCol       = col(schema.StreamEDID).(*array.StringBuilder)
		timeUTC       = col("time_utc").(*array.TimestampBuilder)
		timeGPST      = col("time_gpst").(*array.TimestampBuilder)
		timeSubUsPs   = col("time_sub_us_ps").(*array.Int32Builder)
		clockOffset   = col("clock_offset").(*array.Float64Builder)
		constellation = col("constellation").(*array.StringBuilder)
		satelliteID   = col("satellite_id").(*array.Int32Builder)
		signal        = col("signal").(*array.StringBuilder)
		code          = col("code").(*array.Float64Builder)
		phase         = col("phase").(*array.Float64Builder)
		doppler       = col("doppler").(*array.Float64Builder)
		snr           = col("snr").(*array.Float64Builder)
		lossOfLock    = col("loss_of_lock").(*array.BooleanBuilder)
		halfCycle     = col("half_cycle_ambiguity").(*array.BooleanBuilder)
		boc           = col("boc_tracking").(*array.BooleanBuilder)
		lockTime      = col("lock_time").(*array.Float64Builder)
		epochFlag     = col("epoch_flag").(*array.Int32Builder)
		fcn           = col("fcn").(*array.Int32Builder)
		writeTime     = col("write_time").(*array.TimestampBuilder)
	)
	wt := arrow.Timestamp(time.Now().UTC().UnixMicro())

	for _, r := range rows {
		epoch := r.Epoch
		utc := arrow.Timestamp(gnsstime.GPSTimeToUTC(epoch.Time).UnixMicro())
		gpst := arrow.Timestamp(epoch.Time.UnixMicro())
		stream := edid.Stream(scope, r.LogSource)
		subUsPs := int32(epoch.Time.Nanosecond()%1000)*1000 + int32(epoch.EpochPico)
		for _, sat := range epoch.Satellites {
			for _, obs := range sat.Observations {
				edidCol.Append(stream)
				timeUTC.Append(utc)
				timeGPST.Append(gpst)
				timeSubUsPs.Append(subUsPs)
				float64OrNull(clockOffset, epoch.ReceiverClockOffset, epoch.ReceiverClockOffset != 0)
				constellation.Append(sat.System.Char())
				satelliteID.Append(int32(sat.SatelliteID))
				signal.Append(obs.Code.String())
				float64OrNull(code, obs.Pseudorange, obs.Pseudorange != 0)
				float64OrNull(phase, obs.Phase, obs.Phase != 0)
				if obs.Phase == 0 {
					lossOfLock.AppendNull()
					halfCycle.AppendNull()
					boc.AppendNull()
				} else {
					flags := obs.Flags
					if epoch.ClockSteeringIndicator == 1 {
						flags.Set(observation.FlagClockSteering)
					}
					if epoch.ExternalClockIndicator == 1 {
						flags.Set(observation.FlagExternalClock)
					}
					if epoch.SmoothingIndicator == 1 {
						flags.Set(observation.FlagSmoothingApplied)
					}
					lossOfLock.Append(flags.LossOfLock())
					halfCycle.Append(flags.HalfCycleAmbiguity())
					boc.Append(flags.BocTracking())
				}
				float64OrNull(doppler, obs.Doppler, obs.Doppler != 0)
				float64OrNull(snr, obs.SNR, obs.SNR != 0)
				if obs.LockTime != nil {
					lockTime.Append(*obs.LockTime)
				} else {
					lockTime.AppendNull()
				}
				if epoch.EpochFlag != 0 {
					epochFlag.Append(int32(epoch.EpochFlag))
				} else {
					epochFlag.AppendNull()
				}
				if sat.System == gnss.GLONASS && observation.FcnValid(sat.Fcn) {
					fcn.Append(int32(sat.Fcn))
				} else {
					fcn.AppendNull()
				}
				writeTime.Append(wt)
			}
		}
	}
	// Columns of the schema that are never filled are all null.
	n := edidCol.Len()
	for i, f := range sc.Fields() {
		switch c := rb.Field(i); {
		case c.Len() == n:
		case c.Len() == 0 && f.Nullable:
			c.AppendNulls(n)
		default:
			return nil, fmt.Errorf("gnss_observations: column %q has %d rows, want %d", f.Name, c.Len(), n)
		}
	}
	rec := rb.NewRecordBatch()
	defer rec.Release()
	return array.NewTableFromRecords(sc, []arrow.RecordBatch{rec}), nil
}

// float64OrNull appends v, or null when ok is false.
func float64OrNull(col *array.Float64Builder, v float64, ok bool) {
	if ok {
		col.Append(v)
	} else {
		col.AppendNull()
	}
}
