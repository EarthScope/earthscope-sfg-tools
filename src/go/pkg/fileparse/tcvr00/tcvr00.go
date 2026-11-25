// Package tcvr00 parses Sonardyne TCVR00.bin logs: the SV3's text dialogue
// with its acoustic transceiver, one message per GPSA packet, each packet
// stamped with the SV3's UTC time. Requests from the SV3 start with "<" and
// the transceiver's replies with ">", e.g.
//
//	<IR:,IR5209,IR5210                          interrogate these transponders
//	>IR:2010,EVT0,RXW3600,IR5209;RG0;W3600;LG26,...
//	<IT:CI4805;D130.000000                      transmit channel and delay [ms]
//	>IT:2010,EVT0,CI4805;D130;NPL196
//	<TRG,BR                                     trigger the ping
//	>BR:2010,EVT0,SQ0,IR5209;R3464032[XC93,SNR25,DBV-20,TEL;NONE,DOP0.00],...
//	>CS:2010,TAT640,BLK100,RXW3600,...          settings
//	>US:2010,SN341391-001,TDR3,TYPE8290         unit identity
//
// Its log sources:
//   - INTERROGATE: one transceiver_interrogations row per trigger.
//   - RANGE_RESULT: one transceiver_ranges row per transponder of each BR
//     result. R is the two-way range in microseconds, the range DFOP00 logs
//     for the same reply; R0 means no reply was detected.
//   - TCVR_CONFIG (CS, PORT replies) and TCVR_INFO (US, FS, DIAG replies):
//     transceiver_settings rows, one per key.
//
// The transceiver's own unit ID (e.g. 2010) leads every reply.
package tcvr00

import (
	"bufio"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/earthscope"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/edid"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/internal/gpsa"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/internal/rowutil"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/fileparse/parsed"
	"github.com/EarthScope/earthscope-sfg-tools/src/go/pkg/schema"
)

// settingsLogSource is the log source of each settings reply type.
var settingsLogSource = map[string]edid.LogSource{
	"CS": earthscope.TCVR00Config, "PORT": earthscope.TCVR00Config,
	"US": earthscope.TCVR00Info, "FS": earthscope.TCVR00Info, "DIAG": earthscope.TCVR00Info,
}

// tcvr00Message is one request or reply and the time of the packet carrying it.
type tcvr00Message struct {
	at      time.Time // packet common time, UTC
	reply   bool      // ">" (transceiver) rather than "<" (SV3)
	command string    // e.g. IR, BR, CS
	body    string    // after the command and its ":" separator
}

// Parse parses the messages of the TCVR00.bin file at path, read once, into:
//
//   - transceiver_interrogations rows (TCVR00Interrogate): one per trigger,
//     with the targets and settings of the IR and IT exchange before it.
//     Triggers with no known targets are skipped and counted.
//   - transceiver_ranges rows (TCVR00RangeResult): one per transponder of
//     each BR result, timed by the trigger it answers. Results with no
//     trigger before them, and targets that do not parse, are skipped and
//     counted.
//   - transceiver_settings rows (TCVR_CONFIG and TCVR_INFO): one per key of
//     each settings reply.
func Parse(path string) (parsed.ParseResults, error) {
	res := parsed.New(path, earthscope.FileTypeTCVR00)
	msgs, corrupt, err := readTCVR00File(path)
	if err != nil {
		return res, err
	}
	name := filepath.Base(path)

	irs, noTargets := interrogations(msgs)
	for i := range irs {
		irs[i].LogSource = earthscope.TCVR00Interrogate
	}
	rgs, noTrigger, bad := ranges(msgs)
	for i := range rgs {
		rgs[i].LogSource = earthscope.TCVR00RangeResult
	}
	sets := settings(msgs)
	slog.Debug("parsed TCVR00", "file", name, "messages", len(msgs), "corrupt_packets", corrupt,
		"interrogations", len(irs), "no_targets", noTargets,
		"ranges", len(rgs), "no_trigger", noTrigger, "bad_targets", bad,
		"settings", len(sets))

	parsed.Add(&res, irs...)
	parsed.Add(&res, rgs...)
	parsed.Add(&res, sets...)
	return res, nil
}

// readTCVR00File reads the messages of the TCVR00.bin file at path.
func readTCVR00File(path string) ([]tcvr00Message, int, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	return readMessages(f)
}

// readMessages reads the messages of a GPSA stream; corrupt counts packets
// dropped by the GPSA reader. Lines that are neither requests nor replies
// (e.g. empty packets) are skipped.
func readMessages(r io.Reader) (out []tcvr00Message, corrupt int, err error) {
	g := gpsa.NewReader(r)
	for {
		p, err := g.Next()
		if errors.Is(err, io.EOF) {
			return out, g.Corrupt, nil
		}
		if err != nil {
			return nil, 0, err
		}
		at := time.UnixMicro(int64(p.CommonTime)).UTC()
		sc := bufio.NewScanner(strings.NewReader(string(p.Data)))
		for sc.Scan() {
			if m, ok := parseMessage(strings.TrimSpace(strings.Trim(sc.Text(), "\x00"))); ok {
				m.at = at
				out = append(out, m)
			}
		}
	}
}

// parseMessage splits "<CMD:body", "<CMD,body" or ">CMD:body" into its parts.
func parseMessage(s string) (tcvr00Message, bool) {
	if len(s) < 2 || (s[0] != '<' && s[0] != '>') {
		return tcvr00Message{}, false
	}
	rest := s[1:]
	n := 0
	for n < len(rest) && rest[n] >= 'A' && rest[n] <= 'Z' {
		n++
	}
	if n == 0 {
		return tcvr00Message{}, false
	}
	body := strings.TrimPrefix(strings.TrimPrefix(rest[n:], ":"), ",")
	return tcvr00Message{reply: s[0] == '>', command: rest[:n], body: body}, true
}

// splitTop splits s on commas outside square brackets.
func splitTop(s string) []string {
	var (
		out   []string
		depth int
		start int
	)
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '[':
			depth++
		case ']':
			depth--
		case ',':
			if depth == 0 {
				out = append(out, s[start:i])
				start = i + 1
			}
		}
	}
	return append(out, s[start:])
}

// unitAndItems splits a reply body into the transceiver unit ID (its first,
// all-digit item) and the remaining items.
func unitAndItems(body string) (*string, []string) {
	items := splitTop(body)
	if len(items) > 0 && items[0] != "" && strings.Trim(items[0], "0123456789") == "" {
		u := items[0]
		return &u, items[1:]
	}
	return nil, items
}

// keyValue splits an item into its leading upper-case key and the rest, e.g.
// TAT640 -> TAT, 640 and TEL;NONE -> TEL, NONE. An item with a ";" whose
// first part is more than a key (P0;BR9600;CF0) keys on that first part.
func keyValue(item string) (string, string) {
	if k, v, ok := strings.Cut(item, ";"); ok {
		return k, v
	}
	return leadingKey(item)
}

// leadingKey splits s into its leading upper-case letters and the rest, e.g.
// D130 -> D, 130.
func leadingKey(s string) (string, string) {
	n := 0
	for n < len(s) && s[n] >= 'A' && s[n] <= 'Z' {
		n++
	}
	return s[:n], s[n:]
}

func optInt32(v string) *int32 {
	n, err := strconv.ParseInt(v, 10, 32)
	if err != nil {
		return nil
	}
	x := int32(n)
	return &x
}

func tryFloat(v string) *float64 {
	x, err := strconv.ParseFloat(v, 64)
	if err != nil {
		return nil
	}
	return &x
}

// interrogations is one row per trigger (<TRG), carrying the targets of the
// last <IR request and the settings of the last >IR and >IT replies, all
// cleared by the next <IR. noTargets counts triggers with no known targets.
func interrogations(msgs []tcvr00Message) (rs []earthscope.TransceiverInterrogations, noTargets int) {
	var (
		cur      earthscope.TransceiverInterrogations
		targets  []string
		settings []string
	)
	for _, m := range msgs {
		switch {
		case !m.reply && m.command == "IR":
			cur, targets, settings = earthscope.TransceiverInterrogations{}, nil, nil
			for _, t := range strings.Split(m.body, ",") {
				if t != "" {
					targets = append(targets, t)
				}
			}
		case m.reply && m.command == "IR":
			unit, items := unitAndItems(m.body)
			cur.Unit = unit
			for _, it := range items {
				switch k, v := keyValue(it); {
				case strings.Contains(it, ";"):
					settings = append(settings, it)
				case k == "EVT":
					cur.Event = optInt32(v)
				case k == "RXW":
					cur.RxWindow = optInt32(v)
				}
			}
		case m.reply && m.command == "IT":
			unit, items := unitAndItems(m.body)
			if cur.Unit == nil {
				cur.Unit = unit
			}
			// e.g. EVT0, CI4805;D130;NPL196: the channel's settings follow it
			// after semicolons.
			for _, it := range items {
				for i, part := range strings.Split(it, ";") {
					k, v := leadingKey(part)
					switch {
					case k == "CI" && i == 0:
						cur.TxChannel = rowutil.OptString(part)
					case k == "D":
						cur.Delay = tryFloat(v)
					case k == "NPL":
						cur.NPL = optInt32(v)
					case k == "EVT" && cur.Event == nil:
						cur.Event = optInt32(v)
					}
				}
			}
		case !m.reply && m.command == "TRG":
			if len(targets) == 0 {
				noTargets++
				continue
			}
			r := cur
			r.Time = m.at
			r.Targets = strings.Join(targets, ",")
			if len(settings) > 0 {
				r.TargetSettings = rowutil.OptString(strings.Join(settings, ","))
			}
			rs = append(rs, r)
		}
	}
	return rs, noTargets
}

// ranges is one row per transponder of each >BR result, timed by the <TRG
// before it. noTrigger counts results with no trigger since the previous
// result; bad counts target entries that do not parse.
func ranges(msgs []tcvr00Message) (rs []earthscope.TransceiverRanges, noTrigger, bad int) {
	var trigger *time.Time
	for _, m := range msgs {
		switch {
		case !m.reply && m.command == "TRG":
			t := m.at
			trigger = &t
		case m.reply && m.command == "BR":
			if trigger == nil {
				noTrigger++
				continue
			}
			unit, items := unitAndItems(m.body)
			var event, seq *int32
			for _, it := range items {
				k, v := keyValue(it)
				switch {
				case k == "EVT" && !strings.Contains(it, ";"):
					event = optInt32(v)
				case k == "SQ" && !strings.Contains(it, ";"):
					seq = optInt32(v)
				case strings.Contains(it, ";"):
					r, ok := rangeTarget(it)
					if !ok {
						bad++
						continue
					}
					r.Time, r.ReplyTime = *trigger, m.at
					r.Unit, r.Event, r.Sequence = unit, event, seq
					rs = append(rs, r)
				}
			}
			trigger = nil
		}
	}
	return rs, noTrigger, bad
}

// rangeTarget parses one BR target, IR5209;R3464032[XC93,SNR25,DBV-20,TEL;NONE,DOP0.00].
func rangeTarget(item string) (earthscope.TransceiverRanges, bool) {
	addr, rest, _ := strings.Cut(item, ";")
	open, closing := strings.IndexByte(rest, '['), strings.LastIndexByte(rest, ']')
	if addr == "" || !strings.HasPrefix(rest, "R") || open < 0 || closing < open {
		return earthscope.TransceiverRanges{}, false
	}
	us, err := strconv.ParseInt(rest[1:open], 10, 64)
	if err != nil || us < 0 {
		return earthscope.TransceiverRanges{}, false
	}
	r := earthscope.TransceiverRanges{MTID: addr, Detected: us != 0}
	if us != 0 {
		s := float64(us) / 1e6
		r.TravelTime = &s
	}
	for _, kv := range strings.Split(rest[open+1:closing], ",") {
		k, v := keyValue(kv)
		switch k {
		case "XC":
			r.Acc = optInt32(v)
		case "SNR":
			r.ASNR = tryFloat(v)
		case "DBV":
			if x := tryFloat(v); x != nil {
				f := float32(*x)
				r.DBV = &f
			}
		case "TEL":
			r.Telemetry = rowutil.OptString(v)
		case "DOP":
			r.Doppler = tryFloat(v)
		}
	}
	return r, true
}

// settings is one row per key of each settings reply, in the stream of the
// reply type's log source.
func settings(msgs []tcvr00Message) (rs []earthscope.TransceiverSettings) {
	for _, m := range msgs {
		logSource, ok := settingsLogSource[m.command]
		if !m.reply || !ok {
			continue
		}
		unit, items := unitAndItems(m.body)
		for _, it := range items {
			k, v := keyValue(it)
			if k == "" {
				continue
			}
			rs = append(rs, earthscope.TransceiverSettings{Row: schema.Row{LogSource: logSource}, Time: m.at, Unit: unit, Command: m.command, Key: k, Value: v})
		}
	}
	return rs
}
