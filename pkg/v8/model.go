package v8

// The joined model of one V8 variant (TRACE-002 design-doc 01 §5.3–5.4): the
// program's functions with their canonical ids, their bytecode instructions as
// sites, their TurboFan compiles as stages, and the records of v8.log and of
// the traces as events at those sites. Addresses and ids join records inside
// one run only; the model resolves them into functions and bytecode offsets.

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
)

// Function is one function of the program.
type Function struct {
	Label  string // the name queries use: "(top)", a debug name that is unique in the program, or the id
	ID     string // canonical: debug name, '#', 12 hex digits of the bytecode's SHA-256, then '.rank' when repeated
	Name   string // V8's debug name, "" when anonymous
	Top    bool   // the program's own top-level function (the driver's vm.compileFunction)
	SFI    uint64 // untagged
	From   int    // extent in the script
	To     int
	Line   int // 1-based line and column where code-creation places it
	Column int

	BytecodeStart uint64
	BytecodeSize  uint64
	Listing       *Listing
	Codes         []*CodeRecord
	Compiles      []*Compile // in optimization-id order
	Sites         []*Site
	siteAt        map[int]*Site
	slotSites     map[int][]*Site
}

// Site is one bytecode instruction of a function: the place every event and
// graph node of the v8 domain is attributed to.
type Site struct {
	Key      string  `json:"key"`
	Variant  string  `json:"variant"`
	Function string  `json:"function"`
	Offset   int     `json:"offset"`
	Position int     `json:"position"`
	File     string  `json:"file"`
	Line     *int    `json:"line"`
	Column   *int    `json:"column"`
	Text     string  `json:"text"`
	Slot     int     `json:"slot"`
	Feedback *string `json:"feedback"`
}

// Compile is one TurboFan compilation of a program function.
type Compile struct {
	OptID    int
	Turbo    *Turbo
	Function *Function
	Code     *CodeRecord
	Feedback *FeedbackRecord
	Slots    []Slot
	OSR      *bool
	Deopts   []*Deopt

	tfFirst map[int]*GraphNode // each graph node id at its first appearance
	shafts  []*Phase
	shaftAt map[string]int
	nodes   map[int][]NodeRecord // by phase index
}

// Deopt is one deoptimization: the bailout header of the trace and the
// code-deopt record, joined.
type Deopt struct {
	OptID          int
	Compile        *Compile
	Function       *Function
	Kind           string
	Reason         string
	BytecodeOffset int
	PC             uint64
	CodeObject     uint64
	Trace          *TraceLine
	Log            *CodeDeopt
}

// NodeRecord is a graph node or Turboshaft operation as the bridge serves it.
type NodeRecord struct {
	ID     int            `json:"id"`
	Op     string         `json:"op"`
	Label  string         `json:"label"`
	Inputs []int          `json:"inputs"`
	Site   *Site          `json:"site"`
	Attrs  map[string]any `json:"attrs"`
}

// StageRecord is one phase of one compile, as the bridge serves it.
type StageRecord struct {
	Track    string               `json:"track"`
	Compile  int                  `json:"compile"`
	Ordinal  int                  `json:"ordinal"`
	Name     string               `json:"name"`
	Changed  bool                 `json:"changed"`
	Measures map[string]int       `json:"measures"`
	Delta    map[string]int       `json:"delta"`
	Ref      tracearchive.FileRef `json:"ref"`
	Variant  string               `json:"variant"`
	Function string               `json:"function"`
	Type     string               `json:"type"`
	OSR      *bool                `json:"osr"`
}

// Event is one event at a site (or of a whole function): its kind, type,
// variant, function, site, time and ref, then the kind's own fields.
type Event map[string]any

// Variant is one V8 variant, joined.
type Variant struct {
	Name       string
	ScriptName string
	Script     *Script
	Functions  []*Function
	byLabel    map[string]*Function
	byID       map[string]*Function
	byExtent   map[[2]int]*Function
	bySFI      map[uint64]*Function
	Compiles   map[int]*Compile
	Events     map[string][]Event // by kind, every function's
	Unjoined   map[string]int     // records of the program's kinds that joined no program function
	Missing    map[string]string  // kinds this variant was captured without, and why
	OtherTurbo int                // TurboFan files of functions outside the program
	lineStarts []int              // in UTF-16 units of the program's source

	refs refSource
}

type refSource struct {
	variant   string
	logRef    func(line int) tracearchive.FileRef
	streamRef func(offset int) *tracearchive.Ref
}

// Inputs is what Build reads for one variant.
type Inputs struct {
	Variant    string
	ScriptName string // the program's script name: the base name the capture ran it under
	Log        *Log
	Stdout     *Stdout
	Turbos     []*Turbo
	Flags      []string // the capture flags, which say which event kinds can exist
	LogRef     func(line int) tracearchive.FileRef
	StreamRef  func(offset int) *tracearchive.Ref
}

// kindFlags names, for each event kind, the flag a capture needs for it.
var kindFlags = map[string]string{
	"tier": "--log-function-events", "compile": "--trace-opt-verbose", "ic": "--log-ic", "map": "--log-maps",
	"feedback": "--log-feedback-vector", "deopt": "--trace-deopt-verbose",
}

// Kinds are the v8 domain's event kinds.
var Kinds = []string{"tier", "compile", "ic", "map", "feedback", "deopt"}

// Build joins one variant's records.
func Build(in Inputs) (*Variant, error) {
	v := &Variant{Name: in.Variant, ScriptName: in.ScriptName, byLabel: map[string]*Function{}, byID: map[string]*Function{},
		byExtent: map[[2]int]*Function{}, bySFI: map[uint64]*Function{}, Compiles: map[int]*Compile{}, Events: map[string][]Event{},
		Unjoined: map[string]int{}, Missing: map[string]string{},
		refs: refSource{variant: in.Variant, logRef: in.LogRef, streamRef: in.StreamRef}}
	for _, s := range in.Log.Scripts {
		if s.Name == in.ScriptName {
			if v.Script != nil {
				return nil, fmt.Errorf("variant %s: two scripts are named %s", in.Variant, in.ScriptName)
			}
			v.Script = s
		}
	}
	if v.Script == nil {
		return nil, fmt.Errorf("variant %s: v8.log has no script named %s (was it captured with --log-code?)", in.Variant, in.ScriptName)
	}
	v.lineStarts = lineStarts(v.Script.Source)
	// V8 reads its flags in order: the last of --x and --no-x decides.
	have := map[string]bool{}
	for _, f := range in.Flags {
		name, _, _ := strings.Cut(f, "=")
		if rest, ok := strings.CutPrefix(name, "--no-"); ok {
			have["--"+rest] = false
		} else {
			have[name] = true
		}
	}
	for _, k := range Kinds {
		if f := kindFlags[k]; !have[f] {
			v.Missing[k] = f
		}
	}
	if !have["--log-deopt"] && v.Missing["deopt"] == "" {
		v.Missing["deopt"] = "--log-deopt"
	}
	v.functions(in)
	v.sites()
	if err := v.compiles(in); err != nil {
		return nil, err
	}
	v.events(in)
	return v, nil
}

// functions finds the program's functions: its bytecode arrays (code-creation
// kind 9, tag JS) in the program's script, with their source position tables
// and listings. The vm.compileFunction wrapper (tag Eval) is node's, not the
// program's.
func (v *Variant) functions(in Inputs) {
	listings := map[uint64]*Listing{}
	for _, l := range in.Stdout.Listings {
		if _, dup := listings[l.SFI]; !dup {
			listings[l.SFI] = l
		}
	}
	marked := map[uint64]bool{}
	for _, m := range in.Stdout.Marked {
		marked[m] = true
	}
	for _, c := range in.Log.Codes {
		if c.Script != in.ScriptName || c.SFI == 0 {
			continue
		}
		if f := v.bySFI[c.SFI]; f != nil {
			f.Codes = append(f.Codes, c)
			continue
		}
		if c.Kind != 9 || c.Tag != "JS" {
			continue
		}
		f := &Function{Name: c.Name, SFI: c.SFI, Line: c.Line1, Column: c.Column, BytecodeStart: c.Start, BytecodeSize: c.Size,
			Codes: []*CodeRecord{c}, Listing: listings[c.SFI+1], Top: marked[c.SFI+1], From: -1, To: -1}
		if si := in.Log.Sources[c.Start]; si != nil {
			f.From, f.To = si.From, si.To
		}
		v.bySFI[c.SFI] = f
		v.Functions = append(v.Functions, f)
	}
	sort.SliceStable(v.Functions, func(i, j int) bool {
		if v.Functions[i].From != v.Functions[j].From {
			return v.Functions[i].From < v.Functions[j].From
		}
		return v.Functions[i].To > v.Functions[j].To
	})
	// ids: name#digest, ranked when a name and a digest repeat
	seen := map[string]int{}
	names := map[string]int{}
	for _, f := range v.Functions {
		digest := "nolisting"
		if f.Listing != nil {
			d := sha256.Sum256(f.Listing.Bytes())
			digest = hex.EncodeToString(d[:])[:12]
		}
		base := f.Name + "#" + digest
		seen[base]++
		f.ID = base
		names[f.Name]++
	}
	rank := map[string]int{}
	for _, f := range v.Functions {
		if seen[f.ID] > 1 {
			rank[f.ID]++
			f.ID += "." + strconv.Itoa(rank[f.ID])
		}
	}
	for _, f := range v.Functions {
		switch {
		case f.Top:
			f.Label = "(top)"
		case f.Name != "" && names[f.Name] == 1 && f.Name != "(top)":
			f.Label = f.Name
		default:
			f.Label = f.ID
		}
		v.byLabel[f.Label] = f
		v.byID[f.ID] = f
		if f.From >= 0 {
			v.byExtent[[2]int{f.From, f.To}] = f
		}
	}
}

// sites: one per instruction of each function's listing.
func (v *Variant) sites() {
	for _, f := range v.Functions {
		f.siteAt, f.slotSites = map[int]*Site{}, map[int][]*Site{}
		if f.Listing == nil {
			continue
		}
		for _, in := range f.Listing.Instrs {
			s := &Site{Key: f.ID + "@" + strconv.Itoa(in.Offset), Variant: v.Name, Function: f.Label, Offset: in.Offset, Position: in.Position,
				File: v.ScriptName, Text: in.Text, Slot: SlotOf(in.Text)}
			if in.Position >= 0 {
				l, c := v.lineColumn(in.Position)
				s.Line, s.Column = &l, &c
			}
			f.Sites = append(f.Sites, s)
			f.siteAt[in.Offset] = s
			if s.Slot >= 0 {
				f.slotSites[s.Slot] = append(f.slotSites[s.Slot], s)
			}
		}
	}
}

// siteOf is the site at a bytecode offset; an offset that starts no listed
// instruction still gets a site, without text.
func (f *Function) siteOf(variant string, offset int) *Site {
	if s := f.siteAt[offset]; s != nil {
		return s
	}
	return &Site{Key: f.ID + "@" + strconv.Itoa(offset), Variant: variant, Function: f.Label, Offset: offset, Position: -1, Slot: -1}
}

// compiles joins each program function's TurboFan files with their code
// objects (the disassembly's first address is the code-creation start), the
// feedback vector logged with that code, and the trace's OSR marks.
func (v *Variant) compiles(in Inputs) error {
	codeAt := map[uint64]*CodeRecord{}
	for _, c := range in.Log.Codes {
		if c.Kind == 12 {
			codeAt[c.Start] = c
		}
	}
	feedbackAt := map[uint64]*FeedbackRecord{}
	for i := range in.Log.Feedback {
		feedbackAt[in.Log.Feedback[i].Code] = &in.Log.Feedback[i]
	}
	turbos := append([]*Turbo(nil), in.Turbos...)
	sort.Slice(turbos, func(i, j int) bool { return turbos[i].OptID < turbos[j].OptID })
	for _, t := range turbos {
		f := v.byExtent[[2]int{t.Function.Start, t.Function.End}]
		if f == nil || t.Function.Script != v.ScriptName {
			v.OtherTurbo++
			continue
		}
		if v.Compiles[t.OptID] != nil {
			return fmt.Errorf("variant %s: two TurboFan files have optimization id %d", v.Name, t.OptID)
		}
		c := &Compile{OptID: t.OptID, Turbo: t, Function: f, Code: codeAt[t.CodeStart], Feedback: feedbackAt[t.CodeStart], shaftAt: map[string]int{}}
		if c.Feedback != nil {
			c.Slots = ParseSlots(c.Feedback.Printed)
		}
		f.Compiles = append(f.Compiles, c)
		v.Compiles[t.OptID] = c
		c.index()
	}
	// OSR: the k-th completed TurboFan compile of a function in the trace is its k-th compile.
	done := map[*Function][]TraceLine{}
	for _, tr := range in.Stdout.Trace {
		if tr.Kind == "completed" && tr.Target == "TURBOFAN" {
			if f := v.bySFI[tr.SFI-1]; f != nil {
				done[f] = append(done[f], tr)
			}
		}
	}
	for _, f := range v.Functions {
		if len(done[f]) != len(f.Compiles) {
			continue
		}
		for i, c := range f.Compiles {
			osr := done[f][i].OSR
			c.OSR = &osr
		}
	}
	// the feedback each site saw at the function's last compile
	for _, f := range v.Functions {
		if len(f.Compiles) == 0 {
			continue
		}
		last := f.Compiles[len(f.Compiles)-1]
		for _, s := range last.Slots {
			for _, site := range f.slotSites[s.Slot] {
				state := s.Kind + " " + s.State
				site.Feedback = &state
			}
		}
	}
	for _, c := range v.Compiles {
		c.buildNodes(v)
	}
	return nil
}

func (c *Compile) index() {
	c.tfFirst = map[int]*GraphNode{}
	for _, p := range c.Turbo.Phases {
		switch p.Track {
		case "turbofan":
			for _, n := range p.Nodes {
				if _, ok := c.tfFirst[n.ID]; !ok {
					c.tfFirst[n.ID] = n
				}
			}
		case "turboshaft":
			c.shaftAt[p.Name] = len(c.shafts)
			c.shafts = append(c.shafts, p)
		}
	}
}

// functionAt is the function whose bytecode a node of this compile came from:
// the compiled function, or an inlined one.
func (c *Compile) functionAt(v *Variant, inlining int) *Function {
	if inlining < 0 {
		return c.Function
	}
	in, ok := c.Turbo.Inlinings[inlining]
	if !ok {
		return nil
	}
	src, ok := c.Turbo.Sources[in.Source]
	if !ok {
		return nil
	}
	return v.byExtent[[2]int{src.Start, src.End}]
}

// Hop is one step of a node's origin chain.
type Hop struct {
	Phase    string `json:"phase"`
	Node     int    `json:"node"`
	Op       string `json:"op"`
	Reducer  string `json:"reducer,omitempty"`
	Bytecode *int   `json:"bytecode,omitempty"`
}

// tfSite follows a graph node's origin to the bytecode offset it came from: a
// node made by the graph builder (or the inliner) names its bytecode position,
// a node made by a later reducer the node it was made from.
func (c *Compile) tfSite(v *Variant, n *GraphNode, chain []Hop) (*Site, []Hop) {
	cur := n
	for depth := 0; depth < 64 && cur != nil; depth++ {
		if cur.Origin.BytecodePosition >= 0 {
			f := c.functionAt(v, cur.Inlining)
			if f == nil {
				return nil, chain
			}
			b := cur.Origin.BytecodePosition
			chain = append(chain, Hop{Phase: cur.Origin.Phase, Node: cur.ID, Op: cur.Op, Reducer: cur.Origin.Reducer, Bytecode: &b})
			return f.siteOf(v.Name, b), chain
		}
		if cur.Origin.NodeID < 0 {
			return nil, chain
		}
		chain = append(chain, Hop{Phase: cur.Origin.Phase, Node: cur.ID, Op: cur.Op, Reducer: cur.Origin.Reducer})
		next := c.tfFirst[cur.Origin.NodeID]
		if next == cur {
			return nil, chain
		}
		cur = next
	}
	return nil, chain
}

// shaftSite follows a Turboshaft operation's origin: {phase P, node n} names
// operation n of P's input graph, which is the previous Turboshaft phase's
// output, or for the first Turboshaft phase the graph's node n (observed on
// mandel's point: every FloatBinop of StoreStoreElim names a FloatBinop of
// MachineLowering).
func (c *Compile) shaftSite(v *Variant, k int, op *GraphNode, chain []Hop) (*Site, []Hop) {
	cur, at := op, k
	for depth := 0; depth < 64 && cur != nil; depth++ {
		if cur.Origin.NodeID < 0 {
			return nil, chain
		}
		chain = append(chain, Hop{Phase: cur.Origin.Phase, Node: cur.ID, Op: cur.Op, Reducer: cur.Origin.Reducer})
		j, ok := c.shaftAt[cur.Origin.Phase]
		if !ok {
			j = at
		}
		if j == 0 {
			return c.tfSite(v, c.tfFirst[cur.Origin.NodeID], chain)
		}
		var next *GraphNode
		for _, n := range c.shafts[j-1].Nodes {
			if n.ID == cur.Origin.NodeID {
				next = n
				break
			}
		}
		cur, at = next, j-1
	}
	return nil, chain
}

func (c *Compile) buildNodes(v *Variant) {
	c.nodes = map[int][]NodeRecord{}
	for _, p := range c.Turbo.Phases {
		if p.Track == "codegen" {
			continue
		}
		k := c.shaftAt[p.Name]
		out := make([]NodeRecord, 0, len(p.Nodes))
		for _, n := range p.Nodes {
			if n.Dead {
				continue
			}
			var site *Site
			var chain []Hop
			attrs := map[string]any{"position": n.Position, "inlining": n.Inlining}
			origin := map[string]any{"reducer": n.Origin.Reducer, "phase": n.Origin.Phase}
			if n.Origin.BytecodePosition >= 0 {
				origin["bytecodePosition"] = n.Origin.BytecodePosition
			}
			if n.Origin.NodeID >= 0 {
				origin["nodeId"] = n.Origin.NodeID
			}
			attrs["origin"] = origin
			if p.Track == "turbofan" {
				site, chain = c.tfSite(v, n, nil)
				attrs["edges"] = n.EdgeTypes
				if n.Type != "" {
					attrs["type"] = n.Type
				}
			} else {
				site, chain = c.shaftSite(v, k, n, nil)
				attrs["block"] = n.Block
				for name, m := range p.Custom {
					if val, ok := m[n.ID]; ok {
						attrs[customKey(name)] = val
					}
				}
			}
			attrs["chain"] = chain
			inputs := n.Inputs
			if inputs == nil {
				inputs = []int{}
			}
			out = append(out, NodeRecord{ID: n.ID, Op: n.Op, Label: n.Label, Inputs: inputs, Site: site, Attrs: attrs})
		}
		c.nodes[p.Index] = out
	}
}

func customKey(name string) string {
	switch name {
	case "Properties":
		return "properties"
	case "Types":
		return "types"
	case "Representations":
		return "representations"
	}
	if strings.HasPrefix(name, "Use Count") {
		return "uses"
	}
	return strings.ToLower(strings.ReplaceAll(name, " ", "_"))
}

// Stages lists one compile's stages of one track.
func (v *Variant) Stages(c *Compile, track string, fileRef func(file string, entry int) tracearchive.FileRef) []StageRecord {
	var out []StageRecord
	var prev *Phase
	for _, p := range c.Turbo.Phases {
		if p.Track != track {
			continue
		}
		st := StageRecord{Track: track, Compile: c.OptID, Ordinal: p.Index, Name: p.Name, Measures: p.Measures, Variant: v.Name,
			Function: c.Function.Label, Type: p.Type, OSR: c.OSR, Ref: fileRef(c.Turbo.File, p.Index), Changed: true}
		if prev != nil {
			st.Changed = p.Digest != prev.Digest
			st.Delta = map[string]int{}
			for k, n := range p.Measures {
				if d := n - prev.Measures[k]; d != 0 {
					st.Delta[k] = d
				}
			}
			for k, n := range prev.Measures {
				if _, ok := p.Measures[k]; !ok {
					st.Delta[k] = -n
				}
			}
		}
		out = append(out, st)
		prev = p
	}
	return out
}

// lineStarts indexes a source by UTF-16 unit, as V8 counts positions.
func lineStarts(src string) []int {
	starts := []int{0}
	pos := 0
	for _, r := range src {
		n := 1
		if r >= 0x10000 {
			n = len(utf16.Encode([]rune{r}))
		}
		pos += n
		if r == '\n' {
			starts = append(starts, pos)
		}
	}
	return starts
}

// lineColumn is a script position's 1-based line and column.
func (v *Variant) lineColumn(pos int) (int, int) {
	i := sort.Search(len(v.lineStarts), func(i int) bool { return v.lineStarts[i] > pos }) - 1
	if i < 0 {
		i = 0
	}
	return i + 1, pos - v.lineStarts[i] + 1
}

// Function finds a function by label, id, or "" (the top-level function).
func (v *Variant) Function(name string) (*Function, bool) {
	if name == "" {
		name = "(top)"
	}
	if f := v.byLabel[name]; f != nil {
		return f, true
	}
	f := v.byID[name]
	return f, f != nil
}

func hexAddr(a uint64) string {
	if a == 0 {
		return ""
	}
	return "0x" + strconv.FormatUint(a, 16)
}
