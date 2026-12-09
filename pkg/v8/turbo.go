package v8

// The Turbolizer JSON that --trace-turbo writes, one file per TurboFan
// compilation (turbo-<function or SFI>-<optimization id>.json), read into
// stages of three tracks (TRACE-002 D7): "turbofan" (the sea-of-nodes graph
// phases), "turboshaft" (Turboshaft's graphs) and "codegen" (the schedule, the
// instruction sequences, code generation and the disassembly, as text).

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/pkg/errors"
)

// Tracks are the v8 domain's stage tracks, in pipeline order.
var Tracks = []string{"turbofan", "turboshaft", "codegen"}

// Turbo is one compilation's file, decoded.
type Turbo struct {
	File       string // the files{} key, e.g. "turbo/turbo-pt-1.json"
	OptID      int
	Function   TurboSource
	Sources    map[int]TurboSource // by source id (-1: the compiled function)
	Inlinings  map[int]Inlining    // by inlining id
	Phases     []*Phase
	CodeStart  uint64 // the first instruction's address in the disassembly: the code-creation start
	CodeObject uint64 // the Code object's address ("address = …"), which --trace-deopt-verbose prints
}

// TurboSource is a function TurboFan compiled or inlined.
type TurboSource struct {
	Name       string
	Script     string
	Start, End int
}

// Inlining is one inlined call: the inlined function's source and the call's position.
type Inlining struct {
	Source       int
	ScriptOffset int
	Parent       int // the inlining id of the caller (-1: the compiled function)
}

// Phase is one entry of the file's phases. Custom-data entries are attached to
// the Turboshaft phase they follow and do not appear as phases of their own.
type Phase struct {
	Index    int // position in the file's phases: a stage's ordinal and its FileRef entry
	Name     string
	Type     string
	Track    string
	Nodes    []*GraphNode
	Edges    int
	Blocks   int
	Text     string
	Custom   map[string]map[int]string // Turboshaft side tables by name ("Types"), then by operation id
	Measures map[string]int
	Digest   string
}

// GraphNode is a sea-of-nodes node or a Turboshaft operation.
type GraphNode struct {
	ID        int
	Op        string
	Label     string
	Inputs    []int
	EdgeTypes []string // by input, for graph nodes: value, effect, control, context, frame-state
	Block     int      // Turboshaft only; -1 otherwise
	Position  int      // script offset, -1 when none
	Inlining  int
	Type      string // the typer's type of a graph node
	Origin    Origin
	Effects   string
	// Dead marks a graph node Turbolizer printed with "live": false: no longer
	// reachable from the graph's end. It stays in Phase.Nodes, because origin
	// chains can pass through it, but it is neither counted nor queried.
	Dead bool
}

// Origin is a node's NodeOrigin: the bytecode offset a graph builder node came
// from, or the node (in the input graph of Phase) a later reducer made it from.
type Origin struct {
	BytecodePosition int // -1 when the origin is a node
	NodeID           int // -1 when the origin is a bytecode position
	Reducer          string
	Phase            string
}

type turboJSON struct {
	Function struct {
		FunctionName  string `json:"functionName"`
		SourceName    string `json:"sourceName"`
		StartPosition int    `json:"startPosition"`
		EndPosition   int    `json:"endPosition"`
	} `json:"function"`
	Phases  []json.RawMessage `json:"phases"`
	Sources map[string]struct {
		FunctionName  string `json:"functionName"`
		SourceName    string `json:"sourceName"`
		StartPosition int    `json:"startPosition"`
		EndPosition   int    `json:"endPosition"`
	} `json:"sources"`
	Inlinings map[string]struct {
		SourceID         int `json:"sourceId"`
		InliningPosition struct {
			ScriptOffset int `json:"scriptOffset"`
			InliningID   int `json:"inliningId"`
		} `json:"inliningPosition"`
	} `json:"inlinings"`
}

type phaseHead struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	DataTarget string `json:"data_target"`
}

type jsonNode struct {
	ID             int    `json:"id"`
	Label          string `json:"label"`
	Title          string `json:"title"`
	Opcode         string `json:"opcode"`
	Type           string `json:"type"`
	BlockID        *int   `json:"block_id"`
	OpEffects      string `json:"op_effects"`
	Live           *bool  `json:"live"`
	SourcePosition *struct {
		ScriptOffset int `json:"scriptOffset"`
		InliningID   int `json:"inliningId"`
	} `json:"sourcePosition"`
	Origin *struct {
		BytecodePosition *int   `json:"bytecodePosition"`
		NodeID           *int   `json:"nodeId"`
		Reducer          string `json:"reducer"`
		Phase            string `json:"phase"`
	} `json:"origin"`
}

type jsonEdge struct {
	Source int    `json:"source"`
	Target int    `json:"target"`
	Index  int    `json:"index"`
	Type   string `json:"type"`
}

var (
	reTurboName  = regexp.MustCompile(`^turbo-(.*)-(\d+)\.json$`)
	reDisasmAddr = regexp.MustCompile(`(?m)^address = (0x[0-9a-f]+)$`)
	reFirstInstr = regexp.MustCompile(`(?m)^(0x[0-9a-f]+) +0 +[0-9a-f]+ `)
)

// ParseTurbo decodes one file. name is its base name (turbo-pt-1.json).
func ParseTurbo(key, name string, data []byte) (*Turbo, error) {
	m := reTurboName.FindStringSubmatch(name)
	if m == nil {
		return nil, errors.Errorf("%s: not a turbo-<function>-<id>.json file", name)
	}
	var raw turboJSON
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, errors.Wrapf(err, "decode %s", name)
	}
	t := &Turbo{File: key, Sources: map[int]TurboSource{}, Inlinings: map[int]Inlining{},
		Function: TurboSource{Name: raw.Function.FunctionName, Script: raw.Function.SourceName, Start: raw.Function.StartPosition, End: raw.Function.EndPosition}}
	t.OptID, _ = strconv.Atoi(m[2])
	for k, s := range raw.Sources {
		id, err := strconv.Atoi(k)
		if err != nil {
			return nil, errors.Errorf("%s: source id %q", name, k)
		}
		t.Sources[id] = TurboSource{Name: s.FunctionName, Script: s.SourceName, Start: s.StartPosition, End: s.EndPosition}
	}
	for k, in := range raw.Inlinings {
		id, err := strconv.Atoi(k)
		if err != nil {
			return nil, errors.Errorf("%s: inlining id %q", name, k)
		}
		t.Inlinings[id] = Inlining{Source: in.SourceID, ScriptOffset: in.InliningPosition.ScriptOffset, Parent: in.InliningPosition.InliningID}
	}
	var lastShaft *Phase
	for i, rp := range raw.Phases {
		var h phaseHead
		if err := json.Unmarshal(rp, &h); err != nil {
			return nil, errors.Wrapf(err, "%s phase %d", name, i)
		}
		p := &Phase{Index: i, Name: h.Name, Type: h.Type}
		switch h.Type {
		case "graph":
			p.Track = "turbofan"
			if err := p.readGraph(rp, false); err != nil {
				return nil, errors.Wrapf(err, "%s phase %d (%s)", name, i, h.Name)
			}
		case "turboshaft_graph":
			p.Track = "turboshaft"
			if err := p.readGraph(rp, true); err != nil {
				return nil, errors.Wrapf(err, "%s phase %d (%s)", name, i, h.Name)
			}
			lastShaft = p
		case "turboshaft_custom_data":
			if lastShaft != nil {
				if err := lastShaft.readCustom(rp); err != nil {
					return nil, errors.Wrapf(err, "%s phase %d (%s)", name, i, h.Name)
				}
			}
			continue
		case "schedule", "disassembly":
			p.Track = "codegen"
			var d struct {
				Data string `json:"data"`
			}
			if err := json.Unmarshal(rp, &d); err != nil {
				return nil, errors.Wrapf(err, "%s phase %d (%s)", name, i, h.Name)
			}
			p.Text = d.Data
			if h.Type == "disassembly" {
				if a := reDisasmAddr.FindStringSubmatch(d.Data); a != nil {
					t.CodeObject, _ = addr(a[1])
				}
				if a := reFirstInstr.FindStringSubmatch(d.Data); a != nil {
					t.CodeStart, _ = addr(a[1])
				}
			}
		case "sequence":
			p.Track = "codegen"
			text, err := sequenceText(rp)
			if err != nil {
				return nil, errors.Wrapf(err, "%s phase %d (%s)", name, i, h.Name)
			}
			p.Text = text
		default:
			// "instructions" (code generation: instruction offsets to pc offsets) and any other entry: kept as its JSON.
			p.Track = "codegen"
			p.Text = string(rp)
		}
		t.Phases = append(t.Phases, p)
	}
	t.summarize()
	return t, nil
}

func (p *Phase) readGraph(raw json.RawMessage, shaft bool) error {
	var d struct {
		Data struct {
			Nodes  []jsonNode        `json:"nodes"`
			Edges  []jsonEdge        `json:"edges"`
			Blocks []json.RawMessage `json:"blocks"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return err
	}
	byID := map[int]*GraphNode{}
	for _, n := range d.Data.Nodes {
		g := &GraphNode{ID: n.ID, Op: n.Opcode, Label: n.Label, Block: -1, Position: -1, Inlining: -1, Type: n.Type, Effects: n.OpEffects,
			Origin: Origin{BytecodePosition: -1, NodeID: -1}, Dead: n.Live != nil && !*n.Live}
		if shaft {
			g.Op, g.Label = n.Title, n.Title
			if n.BlockID != nil {
				g.Block = *n.BlockID
			}
		}
		if n.SourcePosition != nil {
			g.Position, g.Inlining = n.SourcePosition.ScriptOffset, n.SourcePosition.InliningID
		}
		if n.Origin != nil {
			g.Origin.Reducer, g.Origin.Phase = n.Origin.Reducer, n.Origin.Phase
			if n.Origin.BytecodePosition != nil {
				g.Origin.BytecodePosition = *n.Origin.BytecodePosition
			}
			if n.Origin.NodeID != nil {
				g.Origin.NodeID = *n.Origin.NodeID
			}
		}
		byID[n.ID] = g
		p.Nodes = append(p.Nodes, g)
	}
	// A node's inputs are the sources of the edges into it, in input order.
	edges := append([]jsonEdge(nil), d.Data.Edges...)
	sort.SliceStable(edges, func(i, j int) bool {
		if edges[i].Target != edges[j].Target {
			return edges[i].Target < edges[j].Target
		}
		return edges[i].Index < edges[j].Index
	})
	for _, e := range edges {
		if g := byID[e.Target]; g != nil {
			g.Inputs = append(g.Inputs, e.Source)
			if !shaft {
				g.EdgeTypes = append(g.EdgeTypes, e.Type)
			}
		}
	}
	// Edges into dead nodes are not counted: a live node's inputs are all live.
	for _, e := range d.Data.Edges {
		if g := byID[e.Target]; g == nil || !g.Dead {
			p.Edges++
		}
	}
	p.Blocks = len(d.Data.Blocks)
	return nil
}

func (p *Phase) readCustom(raw json.RawMessage) error {
	var d struct {
		Name       string `json:"name"`
		DataTarget string `json:"data_target"`
		Data       []struct {
			Key   int    `json:"key"`
			Value string `json:"value"`
		} `json:"data"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return err
	}
	if d.DataTarget != "operations" {
		return nil
	}
	if p.Custom == nil {
		p.Custom = map[string]map[int]string{}
	}
	m := map[int]string{}
	for _, e := range d.Data {
		m[e.Key] = e.Value
	}
	p.Custom[d.Name] = m
	return nil
}

// sequenceText renders an instruction sequence one block and one instruction
// per line: "B0 → B2 B1" and "  3: v9 = ArchStackPointerGreaterThan #-96, …".
func sequenceText(raw json.RawMessage) (string, error) {
	type operand struct {
		Text string `json:"text"`
	}
	var d struct {
		Blocks []struct {
			ID           int   `json:"id"`
			Deferred     bool  `json:"deferred"`
			LoopHeader   int   `json:"loop_header"`
			Predecessors []int `json:"predecessors"`
			Successors   []int `json:"successors"`
			Instructions []struct {
				ID      int       `json:"id"`
				Opcode  string    `json:"opcode"`
				Flags   string    `json:"flags"`
				Outputs []operand `json:"outputs"`
				Inputs  []operand `json:"inputs"`
			} `json:"instructions"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		return "", err
	}
	var b strings.Builder
	texts := func(ops []operand) string {
		out := make([]string, len(ops))
		for i, o := range ops {
			out[i] = o.Text
		}
		return strings.Join(out, ", ")
	}
	for _, bl := range d.Blocks {
		fmt.Fprintf(&b, "B%d", bl.ID)
		if bl.Deferred {
			b.WriteString(" (deferred)")
		}
		if len(bl.Successors) > 0 {
			b.WriteString(" →")
			for _, s := range bl.Successors {
				fmt.Fprintf(&b, " B%d", s)
			}
		}
		b.WriteByte('\n')
		for _, in := range bl.Instructions {
			fmt.Fprintf(&b, "  %d: ", in.ID)
			if len(in.Outputs) > 0 {
				b.WriteString(texts(in.Outputs) + " = ")
			}
			b.WriteString(in.Opcode + in.Flags)
			if len(in.Inputs) > 0 {
				b.WriteString(" " + texts(in.Inputs))
			}
			b.WriteByte('\n')
		}
	}
	return b.String(), nil
}

// summarize computes each phase's measures (live node, edge and block counts,
// op:<opcode> counts, and dead when Turbolizer printed dead nodes; lines for
// text) and a digest of its live contents, which says whether a stage changed
// anything since the previous stage of its track.
func (t *Turbo) summarize() {
	for _, p := range t.Phases {
		m := map[string]int{}
		h := sha256.New()
		if p.Track == "codegen" {
			m["lines"] = strings.Count(p.Text, "\n")
			if p.Text != "" && !strings.HasSuffix(p.Text, "\n") {
				m["lines"]++
			}
			h.Write([]byte(p.Text))
		} else {
			m["nodes"], m["edges"] = 0, p.Edges
			if p.Track == "turboshaft" {
				m["blocks"] = p.Blocks
			}
			for _, n := range p.Nodes {
				if n.Dead {
					m["dead"]++
					continue
				}
				m["nodes"]++
				m["op:"+n.Op]++
				fmt.Fprintf(h, "%d %s %v\n", n.ID, n.Label, n.Inputs)
			}
		}
		p.Measures = m
		p.Digest = hex.EncodeToString(h.Sum(nil))
	}
}
