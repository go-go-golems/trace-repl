package ctk

import (
	"encoding/json"
	"strconv"
	"strings"

	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/pkg/errors"
)

// Format is the stages file's format, as apps/js writes it (src/stages.ts).
const Format = "ctk-stages/1"

// StagesFile is the name of the stages file in a ctk variant.
const StagesFile = "stages.json"

// Tracks are the compiler IRs and optional native measurements, in pipeline order.
var Tracks = []string{"ign", "tjs", "mid", "native"}

// Kinds are the event kinds of the ctk domain.
var Kinds = []string{"refused"}

// File is a stages file as apps/js writes it.
type File struct {
	Format   string `json:"format"`
	V8       string `json:"v8"`
	Producer struct {
		Tool string `json:"tool"`
	} `json:"producer"`
	Program struct {
		File   *string `json:"file"`
		SHA256 *string `json:"sha256"`
		Bytes  *int64  `json:"bytes"`
	} `json:"program"`
	Listing struct {
		SHA256 string `json:"sha256"`
		Bytes  int64  `json:"bytes"`
	} `json:"listing"`
	Functions []FileFunction `json:"functions"`
	Stages    []FileStage    `json:"stages"`
	Events    []FileEvent    `json:"events"`
}

// FileFunction is one function of the program.
type FileFunction struct {
	Key          string `json:"key"` // name#sha256(bytecode)[:12], the v8 domain's function id
	ID           string `json:"id"`  // apps/js's own name for it
	Name         string `json:"name"`
	Top          bool   `json:"top"`
	Compiled     bool   `json:"compiled"`
	Instructions []struct {
		Offset int    `json:"offset"`
		Text   string `json:"text"`
	} `json:"instructions"`
}

// FileStage is one function after one step of one track.
type FileStage struct {
	Seq   int      `json:"seq"`
	Track string   `json:"track"`
	Name  string   `json:"name"`
	Fn    string   `json:"fn"`
	Ops   []FileOp `json:"ops"`
}

// FileOp is one op of a stage; Site is "<function key>@<bytecode offset>".
type FileOp struct {
	ID    int            `json:"id"`
	Ref   string         `json:"ref"`
	Op    string         `json:"op"`
	Block string         `json:"block"`
	Args  []string       `json:"args"`
	Attrs map[string]any `json:"attrs"`
	Label string         `json:"label"`
	Site  *string        `json:"site"`
}

// FileEvent is a function the compiler refused.
type FileEvent struct {
	Kind   string  `json:"kind"`
	Type   string  `json:"type"`
	Fn     string  `json:"fn"`
	Site   *string `json:"site"`
	Reason string  `json:"reason"`
}

// ParseFile reads a stages file and checks that it holds together: a known
// format, functions with unique keys, stages and events of known functions and
// tracks.
func ParseFile(data []byte) (*File, error) {
	var f File
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, errors.Wrap(err, "parse the stages file")
	}
	if f.Format != Format {
		return nil, errors.Errorf("the stages file's format is %q; this trace-repl reads %s", f.Format, Format)
	}
	keys := map[string]bool{}
	for _, fn := range f.Functions {
		if fn.Key == "" || keys[fn.Key] {
			return nil, errors.Errorf("function %q: an empty or repeated key %q", fn.ID, fn.Key)
		}
		keys[fn.Key] = true
	}
	for _, st := range f.Stages {
		if !keys[st.Fn] {
			return nil, errors.Errorf("stage %d (%s %s) is of an unknown function %q", st.Seq, st.Track, st.Name, st.Fn)
		}
		if trackIndex(st.Track) < 0 {
			return nil, errors.Errorf("stage %d of %s: unknown track %q (tracks: %s)", st.Seq, st.Fn, st.Track, strings.Join(Tracks, ", "))
		}
	}
	for i, e := range f.Events {
		if e.Kind != "refused" || !keys[e.Fn] {
			return nil, errors.Errorf("event %d: kind %q of function %q is not a refusal of a known function", i, e.Kind, e.Fn)
		}
	}
	return &f, nil
}

func trackIndex(track string) int {
	for i, t := range Tracks {
		if t == track {
			return i
		}
	}
	return -1
}

// Site is one bytecode instruction of a function, keyed as the v8 domain keys
// it: the same program's instruction has the same key in both domains.
type Site struct {
	Key      string `json:"key"`
	Variant  string `json:"variant"`
	Function string `json:"function"`
	Offset   int    `json:"offset"`
	Position int    `json:"position"`
	File     string `json:"file"`
	Line     *int   `json:"line"`
	Column   *int   `json:"column"`
	Text     string `json:"text"`
}

// Function is one function of a ctk variant.
type Function struct {
	Key, ID, Name, Label string
	Top, Compiled        bool
	Sites                []*Site
	siteAt               map[int]*Site
	stages               map[string][]*stage // by track, in order
}

type stage struct {
	file     *FileStage
	measures map[string]int
}

// StageRecord is one stage as the bridge serves it: the core's stage fields.
type StageRecord struct {
	Track    string               `json:"track"`
	Compile  *int                 `json:"compile"` // apps/js compiles a function once: null
	Ordinal  int                  `json:"ordinal"`
	Name     string               `json:"name"`
	Changed  bool                 `json:"changed"`
	Measures map[string]int       `json:"measures"`
	Delta    map[string]int       `json:"delta"`
	Ref      tracearchive.FileRef `json:"ref"`
	Variant  string               `json:"variant"`
	Function string               `json:"function"`
}

// NodeRecord is one op of a stage as the bridge serves it.
type NodeRecord struct {
	ID     int            `json:"id"`
	Op     string         `json:"op"`
	Label  string         `json:"label"`
	Inputs []int          `json:"inputs"` // the ids of the args defined in the stage (block parameters are not ops)
	Site   *Site          `json:"site"`
	Attrs  map[string]any `json:"attrs"`
	Ref    string         `json:"ref"`
	Block  string         `json:"block"`
	Args   []string       `json:"args"`
}

// Event is one event: the core's event fields, then the kind's own.
type Event map[string]any

// Variant is one ctk variant: a program compiled whole by apps/js.
type Variant struct {
	Name      string
	Program   string // the program's file name
	File      *File
	Functions []*Function
	Events    map[string][]Event
	byLabel   map[string]*Function
	byKey     map[string]*Function
}

// Build joins a stages file into a variant.
func Build(name string, f *File, fileRef func(entry int) tracearchive.FileRef) *Variant {
	v := &Variant{Name: name, File: f, Events: map[string][]Event{}, byLabel: map[string]*Function{}, byKey: map[string]*Function{}}
	if f.Program.File != nil {
		v.Program = *f.Program.File
	}
	names := map[string]int{}
	for _, ff := range f.Functions {
		names[ff.Name]++
	}
	for _, ff := range f.Functions {
		fn := &Function{Key: ff.Key, ID: ff.ID, Name: ff.Name, Top: ff.Top, Compiled: ff.Compiled, siteAt: map[int]*Site{}, stages: map[string][]*stage{}}
		// the v8 domain's labels: "(top)", a debug name that is unique in the program, else the key
		switch {
		case ff.Top:
			fn.Label = "(top)"
		case ff.Name != "" && names[ff.Name] == 1 && ff.Name != "(top)":
			fn.Label = ff.Name
		default:
			fn.Label = ff.Key
		}
		for _, in := range ff.Instructions {
			s := &Site{Key: ff.Key + "@" + strconv.Itoa(in.Offset), Variant: name, Function: fn.Label, Offset: in.Offset, Position: -1,
				File: v.Program, Text: in.Text}
			fn.Sites = append(fn.Sites, s)
			fn.siteAt[in.Offset] = s
		}
		v.Functions = append(v.Functions, fn)
		v.byLabel[fn.Label] = fn
		v.byKey[fn.Key] = fn
	}
	for i := range f.Stages {
		st := &f.Stages[i]
		fn := v.byKey[st.Fn]
		fn.stages[st.Track] = append(fn.stages[st.Track], &stage{file: st, measures: measure(st.Ops)})
	}
	for i, e := range f.Events {
		fn := v.byKey[e.Fn]
		var site any
		if e.Site != nil {
			site = v.siteOf(*e.Site)
		}
		v.Events[e.Kind] = append(v.Events[e.Kind], Event{"kind": e.Kind, "type": e.Type, "variant": name, "function": fn.Label,
			"site": site, "time": nil, "ref": fileRef(i), "reason": e.Reason})
	}
	return v
}

// measure counts a stage's ops: nodes (every op), blocks, sited (ops with a
// site) and op:<op> for each op.
func measure(ops []FileOp) map[string]int {
	m := map[string]int{"nodes": len(ops), "sited": 0}
	blocks := map[string]bool{}
	for _, o := range ops {
		m["op:"+o.Op]++
		blocks[o.Block] = true
		if o.Site != nil {
			m["sited"]++
		}
	}
	m["blocks"] = len(blocks)
	return m
}

// siteOf resolves a site key; an instruction the file does not list still gets
// a site, without text.
func (v *Variant) siteOf(key string) *Site {
	at := strings.LastIndexByte(key, '@')
	if at < 0 {
		return &Site{Key: key, Variant: v.Name, Position: -1, Offset: -1}
	}
	offset, err := strconv.Atoi(key[at+1:])
	if err != nil {
		offset = -1
	}
	fn := v.byKey[key[:at]]
	if fn == nil {
		return &Site{Key: key, Variant: v.Name, Offset: offset, Position: -1}
	}
	if s := fn.siteAt[offset]; s != nil {
		return s
	}
	return &Site{Key: key, Variant: v.Name, Function: fn.Label, Offset: offset, Position: -1}
}

// Function finds a function by its label, its key or apps/js's id.
func (v *Variant) Function(name string) (*Function, bool) {
	if f, ok := v.byLabel[name]; ok {
		return f, true
	}
	if f, ok := v.byKey[name]; ok {
		return f, true
	}
	for _, f := range v.Functions {
		if f.ID == name {
			return f, true
		}
	}
	return nil, false
}

// Stages are one function's stages of one track, with the delta of each
// stage's measures from the one before.
func (v *Variant) Stages(f *Function, track string, fileRef func(entry int) tracearchive.FileRef) []StageRecord {
	out := []StageRecord{}
	var prev *stage
	for i, st := range f.stages[track] {
		r := StageRecord{Track: track, Ordinal: i, Name: st.file.Name, Changed: true, Measures: st.measures,
			Ref: fileRef(st.file.Seq), Variant: v.Name, Function: f.Label}
		if prev != nil {
			r.Delta = map[string]int{}
			for k, n := range st.measures {
				if d := n - prev.measures[k]; d != 0 {
					r.Delta[k] = d
				}
			}
			for k, n := range prev.measures {
				if _, ok := st.measures[k]; !ok {
					r.Delta[k] = -n
				}
			}
		}
		out = append(out, r)
		prev = st
	}
	return out
}

func (f *Function) stage(track string, ordinal int) (*stage, error) {
	list := f.stages[track]
	if ordinal < 0 || ordinal >= len(list) {
		return nil, errors.Errorf("%s has no %s stage %d (it has %d)", f.Label, track, ordinal, len(list))
	}
	return list[ordinal], nil
}

// Nodes are the ops of one stage, each with its site.
func (v *Variant) Nodes(f *Function, track string, ordinal int) ([]NodeRecord, error) {
	st, err := f.stage(track, ordinal)
	if err != nil {
		return nil, err
	}
	byRef := map[string]int{}
	for _, o := range st.file.Ops {
		byRef[o.Ref] = o.ID
	}
	out := make([]NodeRecord, 0, len(st.file.Ops))
	for _, o := range st.file.Ops {
		n := NodeRecord{ID: o.ID, Op: o.Op, Label: o.Label, Inputs: []int{}, Attrs: o.Attrs, Ref: o.Ref, Block: o.Block, Args: o.Args}
		if n.Attrs == nil {
			n.Attrs = map[string]any{}
		}
		if n.Args == nil {
			n.Args = []string{}
		}
		for _, a := range o.Args {
			if id, ok := byRef[a]; ok {
				n.Inputs = append(n.Inputs, id)
			}
		}
		if o.Site != nil {
			n.Site = v.siteOf(*o.Site)
		}
		out = append(out, n)
	}
	return out, nil
}

// Text prints one stage: its ops by block, each with the instruction it came
// from.
func (v *Variant) Text(f *Function, track string, ordinal int) (string, error) {
	st, err := f.stage(track, ordinal)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	block := ""
	for i, o := range st.file.Ops {
		if i == 0 || o.Block != block {
			block = o.Block
			b.WriteString(block + ":\n")
		}
		b.WriteString("  " + o.Label)
		if o.Site != nil {
			s := v.siteOf(*o.Site)
			b.WriteString("    ; " + s.Function + "@" + strconv.Itoa(s.Offset))
			if s.Text != "" {
				b.WriteString(" " + s.Text)
			}
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

// trackCounts is how many stages each track has, over every function.
func (v *Variant) trackCounts() map[string]int {
	out := map[string]int{}
	for _, f := range v.Functions {
		for t, l := range f.stages {
			out[t] += len(l)
		}
	}
	return out
}
