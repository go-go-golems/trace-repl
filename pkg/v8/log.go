package v8

// v8.log: the records --log-code, --log-ic, --log-maps, --log-deopt,
// --log-feedback-vector and --log-function-events write (V8 12.4's
// src/logging/log.cc). One record per line, fields separated by commas; inside
// a field V8 escapes a comma as \x2C, a newline as \n, a backslash as \\ and
// other characters as \xNN or \uNNNN (Log::MessageBuilder::AppendCharacter),
// so splitting on commas is exact and each text field is unescaped afterwards.

import (
	"bytes"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

// Script is one script-details/script-source pair.
type Script struct {
	ID     int
	Name   string
	Source string // only for the scripts the parser was asked to keep
}

// CodeRecord is one code-creation record: a code object and what it is.
type CodeRecord struct {
	Line   int // 1-based line of the record in v8.log
	Tag    string
	Kind   int // CodeKind: 9 interpreted (bytecode), 10 baseline, 11 Maglev, 12 TurboFan, 2 builtin
	Time   int64
	Start  uint64
	Size   uint64
	Name   string // the function's debug name ("" for an anonymous function)
	Script string // the script name of a JS code object, from "<name> <script>:<line>:<column>"
	Line1  int    // the function's 1-based line and column in its script
	Column int
	SFI    uint64 // untagged SharedFunctionInfo address; 0 when the record has none
	Marker string
}

// SourceInfo is a code-source-info record: a code object's source position
// table (code offset -> script offset, with inlining ids) and extent.
type SourceInfo struct {
	Start      uint64
	Script     int
	From, To   int // the function's extent in the script
	Positions  []SourcePos
	Inlinings  string // the raw inlining positions and inlined functions fields
	Inlined    string
	HasRecords bool
}

// SourcePos is one entry of a source position table: C<code>O<script>[I<inlining>].
type SourcePos struct {
	Code, Script int
	Inlining     int // -1 for the function itself
}

// FunctionEvent is a `function` record (--log-function-events).
type FunctionEvent struct {
	Line     int
	Reason   string
	Script   int
	From, To int
	Ms       float64
	Time     int64
	Name     string
}

// ICRecord is an inline-cache record (--log-ic): <type>,<pc>,<time>,<line>,
// <column>,<old>,<new>,<map>,<key>,<modifier>,<slow reason>.
type ICRecord struct {
	Line                      int
	Type                      string
	PC                        uint64
	Time                      int64
	Line1, Column             int
	Old, New                  string
	Map                       uint64
	Key, Modifier, SlowReason string
}

// MapRecord is a `map` record (--log-maps): <type>,<time>,<from>,<to>,<pc>,
// <line>,<column>,<reason>,<name or function>.
type MapRecord struct {
	Line          int
	Type          string
	Time          int64
	From, To, PC  uint64
	Line1, Column int
	Reason, Name  string
}

// FeedbackRecord is a feedback-vector record: the vector logged with a code
// object (in practice right before each TurboFan code-creation), printed.
type FeedbackRecord struct {
	Line        int
	Time        int64
	Vector      uint64
	Length      int
	Code        uint64 // the start of the code object the vector was logged with
	Tiering     string
	Invocations int64
	Printed     string
}

// CodeDeopt is a code-deopt record (--log-deopt).
type CodeDeopt struct {
	Line         int
	Time         int64
	CodeSize     uint64
	Code         uint64
	Inlining     int
	ScriptOffset int
	Kind         string
	Location     string
	Reason       string
}

// Log is a parsed v8.log, or the part of one a filter kept.
type Log struct {
	Version   string
	Scripts   map[int]*Script
	Codes     []*CodeRecord
	Sources   map[uint64]*SourceInfo
	Functions []FunctionEvent
	ICs       []ICRecord
	Maps      []MapRecord
	Feedback  []FeedbackRecord
	Deopts    []CodeDeopt
	// MapDetails holds the printed map of every map-details record, by map.
	MapDetails map[uint64]string
	Lines      int
}

// ParseLog reads v8.log. keepSource says which scripts' sources to keep
// (every script's name is kept).
func ParseLog(data []byte, keepSource func(name string) bool) (*Log, error) {
	l := &Log{Scripts: map[int]*Script{}, Sources: map[uint64]*SourceInfo{}, MapDetails: map[uint64]string{}}
	line := 0
	for len(data) > 0 {
		var rec []byte
		rec, data, _ = bytes.Cut(data, []byte("\n"))
		line++
		if len(rec) == 0 {
			continue
		}
		f := strings.Split(string(rec), ",")
		if err := l.record(line, f, keepSource); err != nil {
			return nil, errors.Wrapf(err, "v8.log line %d", line)
		}
	}
	l.Lines = line
	return l, nil
}

func (l *Log) record(line int, f []string, keepSource func(string) bool) error {
	switch kind := f[0]; {
	case kind == "v8-version":
		if len(f) >= 6 {
			l.Version = strings.Join(f[1:5], ".") + f[5]
		}
	case kind == "script-details":
		if len(f) < 3 {
			return errors.New("short script-details record")
		}
		id, err := strconv.Atoi(f[1])
		if err != nil {
			return err
		}
		l.script(id).Name = unescape(f[2])
	case kind == "script-source":
		if len(f) < 4 {
			return errors.New("short script-source record")
		}
		id, err := strconv.Atoi(f[1])
		if err != nil {
			return err
		}
		s := l.script(id)
		s.Name = unescape(f[2])
		if keepSource == nil || keepSource(s.Name) {
			s.Source = unescape(strings.Join(f[3:], ","))
		}
	case kind == "code-creation":
		c, err := parseCodeCreation(line, f)
		if err != nil {
			return err
		}
		l.Codes = append(l.Codes, c)
	case kind == "code-source-info":
		if len(f) < 8 {
			return errors.New("short code-source-info record")
		}
		start, err := addr(f[1])
		if err != nil {
			return err
		}
		si := &SourceInfo{Start: start, Script: atoi(f[2]), From: atoi(f[3]), To: atoi(f[4]), Inlinings: f[6], Inlined: f[7], HasRecords: true}
		if si.Positions, err = parsePositions(f[5]); err != nil {
			return err
		}
		l.Sources[start] = si
	case kind == "function":
		if len(f) < 8 {
			return errors.New("short function record")
		}
		ms, _ := strconv.ParseFloat(f[5], 64)
		l.Functions = append(l.Functions, FunctionEvent{Line: line, Reason: f[1], Script: atoi(f[2]), From: atoi(f[3]), To: atoi(f[4]),
			Ms: ms, Time: atoi64(f[6]), Name: unescape(strings.Join(f[7:], ","))})
	case strings.HasSuffix(kind, "IC") && len(f) == 11:
		pc, err := addr(f[1])
		if err != nil {
			return err
		}
		m, _ := addr(f[7])
		l.ICs = append(l.ICs, ICRecord{Line: line, Type: kind, PC: pc, Time: atoi64(f[2]), Line1: atoi(f[3]), Column: atoi(f[4]),
			Old: f[5], New: f[6], Map: m, Key: unescape(f[8]), Modifier: unescape(f[9]), SlowReason: unescape(f[10])})
	case kind == "map":
		if len(f) < 10 {
			return errors.New("short map record")
		}
		from, _ := addr(f[3])
		to, _ := addr(f[4])
		pc, _ := addr(f[5])
		l.Maps = append(l.Maps, MapRecord{Line: line, Type: f[1], Time: atoi64(f[2]), From: from, To: to, PC: pc,
			Line1: atoi(f[6]), Column: atoi(f[7]), Reason: unescape(f[8]), Name: unescape(strings.Join(f[9:], ","))})
	case kind == "map-details":
		if len(f) < 4 {
			return errors.New("short map-details record")
		}
		m, err := addr(f[2])
		if err != nil {
			return err
		}
		l.MapDetails[m] = unescape(strings.Join(f[3:], ","))
	case kind == "feedback-vector":
		fb, err := parseFeedbackRecord(line, f)
		if err != nil {
			return err
		}
		l.Feedback = append(l.Feedback, fb)
	case kind == "code-deopt":
		if len(f) < 9 {
			return errors.New("short code-deopt record")
		}
		code, err := addr(f[3])
		if err != nil {
			return err
		}
		size, _ := strconv.ParseUint(f[2], 10, 64)
		l.Deopts = append(l.Deopts, CodeDeopt{Line: line, Time: atoi64(f[1]), CodeSize: size, Code: code, Inlining: atoi(f[4]),
			ScriptOffset: atoi(f[5]), Kind: f[6], Location: unescape(f[7]), Reason: unescape(strings.Join(f[8:], ","))})
	}
	return nil
}

func (l *Log) script(id int) *Script {
	s := l.Scripts[id]
	if s == nil {
		s = &Script{ID: id}
		l.Scripts[id] = s
	}
	return s
}

// parseCodeCreation reads code-creation,<tag>,<kind>,<time>,<start>,<size>,
// <name>[,<sfi>,<marker>]; a JS code object's name is "<fn> <script>:<l>:<c>".
func parseCodeCreation(line int, f []string) (*CodeRecord, error) {
	if len(f) < 7 {
		return nil, errors.New("short code-creation record")
	}
	start, err := addr(f[4])
	if err != nil {
		return nil, err
	}
	size, _ := strconv.ParseUint(f[5], 10, 64)
	c := &CodeRecord{Line: line, Tag: f[1], Kind: atoi(f[2]), Time: atoi64(f[3]), Start: start, Size: size, Name: unescape(f[6])}
	if len(f) >= 9 {
		c.SFI, _ = addr(f[len(f)-2])
		c.Marker = f[len(f)-1]
		name := unescape(strings.Join(f[6:len(f)-2], ","))
		if sp := strings.LastIndexByte(name, ' '); sp >= 0 {
			loc := name[sp+1:]
			if parts := strings.Split(loc, ":"); len(parts) >= 3 {
				col, errC := strconv.Atoi(parts[len(parts)-1])
				ln, errL := strconv.Atoi(parts[len(parts)-2])
				if errC == nil && errL == nil {
					c.Name, c.Script, c.Line1, c.Column = name[:sp], strings.Join(parts[:len(parts)-2], ":"), ln, col
					return c, nil
				}
			}
		}
		c.Name = name
	}
	return c, nil
}

// parseFeedbackRecord reads feedback-vector,<time>,<vector>,<length>,<code>,
// <tiering state>,<maybe maglev>,<maybe turbofan>,<invocations><printed>: the
// invocation count is followed directly by the printed vector, which begins
// with its own address ("0x…: [FeedbackVector]").
func parseFeedbackRecord(line int, f []string) (FeedbackRecord, error) {
	if len(f) < 9 {
		return FeedbackRecord{}, errors.New("short feedback-vector record")
	}
	vec, err := addr(f[2])
	if err != nil {
		return FeedbackRecord{}, err
	}
	code, _ := addr(f[4])
	tail := unescape(strings.Join(f[8:], ","))
	fb := FeedbackRecord{Line: line, Time: atoi64(f[1]), Vector: vec, Length: atoi(f[3]), Code: code, Tiering: f[5]}
	at := strings.Index(tail, ": [FeedbackVector]")
	if at < 0 {
		return fb, errors.New("feedback-vector record without a printed vector")
	}
	x := strings.LastIndex(tail[:at], "0x")
	if x < 0 {
		return fb, errors.New("feedback-vector record: no vector address before the printed vector")
	}
	fb.Invocations = atoi64(tail[:x])
	fb.Printed = tail[x:]
	return fb, nil
}

// parsePositions reads C<code offset>O<script offset>[I<inlining id>]…
func parsePositions(s string) ([]SourcePos, error) {
	var out []SourcePos
	i := 0
	num := func() (int, error) {
		j := i
		for j < len(s) && (s[j] >= '0' && s[j] <= '9' || s[j] == '-') {
			j++
		}
		n, err := strconv.Atoi(s[i:j])
		i = j
		return n, err
	}
	for i < len(s) {
		if s[i] != 'C' {
			return nil, errors.Errorf("source positions %q: expected C at %d", s, i)
		}
		i++
		code, err := num()
		if err != nil {
			return nil, err
		}
		if i >= len(s) || s[i] != 'O' {
			return nil, errors.Errorf("source positions %q: expected O at %d", s, i)
		}
		i++
		script, err := num()
		if err != nil {
			return nil, err
		}
		p := SourcePos{Code: code, Script: script, Inlining: -1}
		if i < len(s) && s[i] == 'I' {
			i++
			if p.Inlining, err = num(); err != nil {
				return nil, err
			}
		}
		out = append(out, p)
	}
	return out, nil
}

// unescape undoes V8's log escapes: \xNN, \uNNNN, \n, \\.
func unescape(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c != '\\' || i+1 >= len(s) {
			b.WriteByte(c)
			continue
		}
		switch s[i+1] {
		case 'n':
			b.WriteByte('\n')
			i++
		case '\\':
			b.WriteByte('\\')
			i++
		case 'x':
			if i+3 < len(s) {
				if v, err := strconv.ParseUint(s[i+2:i+4], 16, 8); err == nil {
					b.WriteRune(rune(v))
					i += 3
					continue
				}
			}
			b.WriteByte(c)
		case 'u':
			if i+5 < len(s) {
				if v, err := strconv.ParseUint(s[i+2:i+6], 16, 16); err == nil {
					b.WriteRune(rune(v))
					i += 5
					continue
				}
			}
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

func addr(s string) (uint64, error) {
	if s == "" || s == "0" {
		return 0, nil
	}
	return strconv.ParseUint(strings.TrimPrefix(s, "0x"), 16, 64)
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

func atoi64(s string) int64 {
	n, _ := strconv.ParseInt(s, 10, 64)
	return n
}
