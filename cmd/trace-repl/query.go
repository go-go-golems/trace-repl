package main

// Offline queries of a capture, without a running service: functions,
// passes, remarks and compare. Each opens the archive, reads (and verifies)
// only the streams it needs and emits rows.

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/go-go-golems/glazed/pkg/cmds"
	"github.com/go-go-golems/glazed/pkg/cmds/fields"
	"github.com/go-go-golems/glazed/pkg/cmds/schema"
	"github.com/go-go-golems/glazed/pkg/cmds/values"
	"github.com/go-go-golems/glazed/pkg/middlewares"
	"github.com/go-go-golems/glazed/pkg/types"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/pkg/errors"
)

type glazeFunc func(ctx context.Context, parsed *values.Values, gp middlewares.Processor) error

type glazeCommand struct {
	*cmds.CommandDescription
	run glazeFunc
}

var _ cmds.GlazeCommand = (*glazeCommand)(nil)

func (c *glazeCommand) RunIntoGlazeProcessor(ctx context.Context, parsed *values.Values, gp middlewares.Processor) error {
	return c.run(ctx, parsed, gp)
}

type querySettings struct {
	Archive       string   `glazed:"archive"`
	RightArchive  string   `glazed:"right-archive"`
	Variants      []string `glazed:"variant"`
	Phase         string   `glazed:"phase"`
	Function      string   `glazed:"function"`
	RightFunction string   `glazed:"right-function"`
	Left          string   `glazed:"left"`
	Right         string   `glazed:"right"`
	All           bool     `glazed:"all"`
	ByPass        bool     `glazed:"by-pass"`
	Kind          string   `glazed:"kind"`
	Pass          string   `glazed:"pass"`
	Name          string   `glazed:"name"`
	Summary       bool     `glazed:"summary"`
	Remarks       bool     `glazed:"remarks"`
}

func archiveFlag() *fields.Definition {
	return fields.New("archive", fields.TypeString, fields.WithShortFlag("a"), fields.WithRequired(true),
		fields.WithHelp("Capture directory (written by capture) or a PicoCalc ROW-IR ticket"))
}

func phaseFlag() *fields.Definition {
	return fields.New("phase", fields.TypeString, fields.WithDefault("middle"), fields.WithHelp("Stream: middle (opt) or backend (llc)"))
}

func functionFlag() *fields.Definition {
	return fields.New("function", fields.TypeString, fields.WithShortFlag("f"),
		fields.WithHelp("Function to follow (default: the capture's only --function, if it has exactly one)"))
}

func decodeQuery(parsed *values.Values) (querySettings, error) {
	var s querySettings
	err := parsed.DecodeSectionInto(schema.DefaultSlug, &s)
	return s, err
}

// defaultFunction: the one function every variant of a capture printed.
func defaultFunction(a *tracearchive.Archive, given string) (string, error) {
	if given != "" {
		return given, nil
	}
	set := map[string]bool{}
	if m := a.Manifest(); m != nil {
		for _, v := range m.Variants {
			for _, f := range v.Functions {
				set[f] = true
			}
		}
	}
	if len(set) == 1 {
		for f := range set {
			return f, nil
		}
	}
	return "", errors.New("give --function: the capture does not name exactly one printed function")
}

// chooseVariants picks the variants an offline query reads: LLVM's, whose
// per-pass dumps these queries summarize. Another domain's variants are read
// through serve and the query grammar.
func chooseVariants(a *tracearchive.Archive, given []string) ([]string, error) {
	llvm := a.VariantsOf("llvm")
	if len(given) == 0 {
		if len(llvm) == 0 {
			return nil, errors.Errorf("the capture has no LLVM variants (it has %s); the offline queries read LLVM's pass dumps: "+
				"open the capture with serve and query it with the grammar (trace-repl help trace-repl-v8)", strings.Join(a.Variants(), ", "))
		}
		return llvm, nil
	}
	for _, v := range given {
		if !contains(a.Variants(), v) {
			return nil, errors.Errorf("unknown variant %q; available: %s", v, strings.Join(a.Variants(), ", "))
		}
		if c := a.Compiler(v); c != "llvm" {
			have := "this capture has none"
			if len(llvm) > 0 {
				have = "this capture's are " + strings.Join(llvm, ", ")
			}
			return nil, errors.Errorf("variant %q is a %s variant; the offline queries read LLVM variants (%s): open the capture with serve for %s", v, c, have, v)
		}
	}
	return given, nil
}

func contains(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

func newFunctionsCommand() *glazeCommand {
	return &glazeCommand{CommandDescription: cmds.NewCommandDescription("functions",
		cmds.WithShort("List each variant's streams and the functions their prints define"),
		cmds.WithFlags(archiveFlag(), fields.New("variant", fields.TypeStringList, fields.WithHelp("Variants (default all)")), phaseFlag()),
	), run: func(ctx context.Context, parsed *values.Values, gp middlewares.Processor) error {
		s, err := decodeQuery(parsed)
		if err != nil {
			return err
		}
		a, err := tracearchive.Open(s.Archive)
		if err != nil {
			return err
		}
		variants, err := chooseVariants(a, s.Variants)
		if err != nil {
			return err
		}
		for _, v := range variants {
			names, err := a.PrintedFunctions(v, s.Phase)
			if err != nil {
				return err
			}
			for _, f := range names {
				steps, err := a.FunctionTimeline(v, s.Phase, f)
				if err != nil {
					return err
				}
				changed, last := 0, (*tracearchive.FunctionStats)(nil)
				for _, st := range steps {
					if st.Changed {
						changed++
					}
					if st.Stats != nil {
						last = st.Stats
					}
				}
				row := types.NewRow(types.MRP("variant", v), types.MRP("phase", s.Phase), types.MRP("function", f),
					types.MRP("prints", len(steps)), types.MRP("changedBy", changed))
				if last != nil {
					row.Set("finalInstructions", last.Instructions)
					row.Set("finalBlocks", last.Blocks)
				}
				if err := gp.AddRow(ctx, row); err != nil {
					return err
				}
			}
		}
		return nil
	}}
}

func newPassesCommand() *glazeCommand {
	return &glazeCommand{CommandDescription: cmds.NewCommandDescription("passes",
		cmds.WithShort("What each pass did to one function: instruction, block, call and opcode deltas per print"),
		cmds.WithLong(`One row per print of the function in a stream (by default only the passes that changed it),
with its size after the pass and the change from the previous print. --by-pass sums the
runs of each pass instead.

    trace-repl passes -a /tmp/vdbe --variant x86_64-o2 -f sqlite3VdbeExec
    trace-repl passes -a /tmp/vdbe --variant wasm32-o2 --phase backend --by-pass`),
		cmds.WithFlags(archiveFlag(), fields.New("variant", fields.TypeStringList, fields.WithHelp("Variants (default all)")), phaseFlag(), functionFlag(),
			fields.New("all", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("Include passes that left the function unchanged")),
			fields.New("by-pass", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("One row per pass: runs, runs that changed the function, summed deltas"))),
	), run: func(ctx context.Context, parsed *values.Values, gp middlewares.Processor) error {
		s, err := decodeQuery(parsed)
		if err != nil {
			return err
		}
		a, err := tracearchive.Open(s.Archive)
		if err != nil {
			return err
		}
		fn, err := defaultFunction(a, s.Function)
		if err != nil {
			return err
		}
		variants, err := chooseVariants(a, s.Variants)
		if err != nil {
			return err
		}
		for _, v := range variants {
			steps, err := a.FunctionTimeline(v, s.Phase, fn)
			if err != nil {
				return err
			}
			if s.ByPass {
				for _, t := range tracearchive.TotalsByPass(steps) {
					if !s.All && t.Changed == 0 {
						continue
					}
					if err := gp.AddRow(ctx, types.NewRow(types.MRP("variant", v), types.MRP("phase", s.Phase), types.MRP("pass", t.Pass),
						types.MRP("runs", t.Runs), types.MRP("changed", t.Changed), types.MRP("dInstructions", t.Delta["instructions"]),
						types.MRP("dBlocks", t.Delta["blocks"]), types.MRP("dCalls", t.Delta["calls"]), types.MRP("delta", formatDelta(t.Delta)),
						types.MRP("mixed", t.Mixed), types.MRP("ordinals", t.Ordinals))); err != nil {
						return err
					}
				}
				continue
			}
			for _, st := range steps {
				if !s.All && !st.Changed && !st.First {
					continue
				}
				row := types.NewRow(types.MRP("variant", v), types.MRP("phase", s.Phase), types.MRP("ordinal", st.Ordinal), types.MRP("pass", st.Pass),
					types.MRP("changed", st.Changed))
				if st.Stats != nil {
					row.Set("instructions", st.Stats.Instructions)
					row.Set("blocks", st.Stats.Blocks)
					row.Set("calls", st.Stats.Calls)
				}
				row.Set("dInstructions", st.Delta["instructions"])
				row.Set("dBlocks", st.Delta["blocks"])
				row.Set("dCalls", st.Delta["calls"])
				row.Set("delta", formatDelta(st.Delta))
				// Loop passes print fragments only; their changes show up here.
				row.Set("alsoLoopPasses", strings.Join(st.LoopPasses, ","))
				if err := gp.AddRow(ctx, row); err != nil {
					return err
				}
			}
		}
		return nil
	}}
}

// formatDelta renders the deltas other than the main columns, largest first:
// "op:load -12, op:phi +3, vector +8".
func formatDelta(d map[string]int) string {
	type kv struct {
		k string
		v int
	}
	var items []kv
	for k, v := range d {
		switch k {
		case "instructions", "blocks", "calls", "lines":
			continue
		}
		items = append(items, kv{k, v})
	}
	sort.Slice(items, func(i, j int) bool {
		ai, aj := abs(items[i].v), abs(items[j].v)
		if ai != aj {
			return ai > aj
		}
		return items[i].k < items[j].k
	})
	parts := make([]string, len(items))
	for i, it := range items {
		parts[i] = fmt.Sprintf("%s %+d", it.k, it.v)
	}
	return strings.Join(parts, ", ")
}

func abs(x int) int {
	if x < 0 {
		return -x
	}
	return x
}

func newRemarksCommand() *glazeCommand {
	return &glazeCommand{CommandDescription: cmds.NewCommandDescription("remarks",
		cmds.WithShort("Optimization remarks: inlined, vectorized, unrolled, hoisted, missed and why"),
		cmds.WithLong(`Rows of the optimization remarks opt and llc recorded (-pass-remarks-output), filtered by
function, kind (passed, missed, analysis), remark pass (inline, loop-vectorize, licm, gvn,
loop-unroll, slp-vectorizer, regalloc, ...) and name. --summary counts them instead.

    trace-repl remarks -a /tmp/vdbe --variant x86_64-o2 --kind missed --pass loop-vectorize
    trace-repl remarks -a /tmp/vdbe --summary`),
		cmds.WithFlags(archiveFlag(), fields.New("variant", fields.TypeStringList, fields.WithHelp("Variants (default all)")),
			fields.New("phase", fields.TypeString, fields.WithHelp("middle or backend (default both)")),
			fields.New("function", fields.TypeString, fields.WithShortFlag("f"), fields.WithHelp("Only remarks in this function")),
			fields.New("kind", fields.TypeString, fields.WithHelp("passed, missed, analysis, analysisFPCommute, analysisAliasing or failure")),
			fields.New("pass", fields.TypeString, fields.WithHelp("Remark pass, e.g. inline, loop-vectorize, licm, gvn, loop-unroll, regalloc")),
			fields.New("name", fields.TypeString, fields.WithHelp("Remark name, e.g. Inlined, NoDefinition, Vectorized, Hoisted")),
			fields.New("summary", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("Count remarks by variant, kind, pass and name"))),
	), run: func(ctx context.Context, parsed *values.Values, gp middlewares.Processor) error {
		s, err := decodeQuery(parsed)
		if err != nil {
			return err
		}
		a, err := tracearchive.Open(s.Archive)
		if err != nil {
			return err
		}
		variants, err := chooseVariants(a, s.Variants)
		if err != nil {
			return err
		}
		filter := tracearchive.RemarkFilter{Function: s.Function, Kind: s.Kind, Pass: s.Pass, Name: s.Name}
		for _, v := range variants {
			if len(a.RemarkPhases(v)) == 0 {
				continue
			}
			rs, err := a.Remarks(v, s.Phase, filter)
			if err != nil {
				return err
			}
			if s.Summary {
				for _, c := range tracearchive.CountRemarks(rs) {
					if err := gp.AddRow(ctx, types.NewRow(types.MRP("variant", v), types.MRP("kind", c.Kind), types.MRP("pass", c.Pass),
						types.MRP("name", c.Name), types.MRP("count", c.Count))); err != nil {
						return err
					}
				}
				continue
			}
			for _, r := range rs {
				loc := ""
				if r.Line > 0 {
					loc = fmt.Sprintf("%s:%d:%d", r.File, r.Line, r.Column)
				}
				if err := gp.AddRow(ctx, types.NewRow(types.MRP("variant", v), types.MRP("phase", r.Phase), types.MRP("kind", r.Kind),
					types.MRP("pass", r.Pass), types.MRP("name", r.Name), types.MRP("function", r.Function), types.MRP("location", loc),
					types.MRP("message", r.Message))); err != nil {
					return err
				}
			}
		}
		return nil
	}}
}

func newCompareCommand() *glazeCommand {
	return &glazeCommand{CommandDescription: cmds.NewCommandDescription("compare",
		cmds.WithShort("Compare one function in two variants or two captures: which passes changed it on one side only, and by how much"),
		cmds.WithLong(`Lines up two timelines of a function by pass name: two levels or two targets of one capture
(--left x86_64-o2 --right wasm32-o2), or the same variant of two captures (--right-archive),
for example before and after a source change. With --remarks, compares remark counts by kind,
pass and name instead.

    trace-repl compare -a /tmp/vdbe --left x86_64-o2 --right wasm32-o2 -f sqlite3VdbeExec
    trace-repl compare -a /tmp/before --right-archive /tmp/after --left x86_64-o2 --right x86_64-o2
    trace-repl compare -a /tmp/vdbe --left x86_64-o2 --right wasm32-o2 --remarks`),
		cmds.WithFlags(archiveFlag(),
			fields.New("right-archive", fields.TypeString, fields.WithHelp("A second capture for the right side (default: --archive)")),
			fields.New("left", fields.TypeString, fields.WithRequired(true), fields.WithHelp("Left variant")),
			fields.New("right", fields.TypeString, fields.WithRequired(true), fields.WithHelp("Right variant")),
			phaseFlag(), functionFlag(),
			fields.New("right-function", fields.TypeString, fields.WithHelp("Function on the right side (default: --function)")),
			fields.New("all", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("Include passes that changed the function on neither side")),
			fields.New("remarks", fields.TypeBool, fields.WithDefault(false), fields.WithHelp("Compare remark counts (kind, pass, name) instead of pass timelines"))),
	), run: func(ctx context.Context, parsed *values.Values, gp middlewares.Processor) error {
		s, err := decodeQuery(parsed)
		if err != nil {
			return err
		}
		left, err := tracearchive.Open(s.Archive)
		if err != nil {
			return err
		}
		right := left
		if s.RightArchive != "" {
			if right, err = tracearchive.Open(s.RightArchive); err != nil {
				return err
			}
		}
		fn, err := defaultFunction(left, s.Function)
		if err != nil {
			return err
		}
		rfn := s.RightFunction
		if rfn == "" {
			rfn = fn
		}
		if s.Remarks {
			return compareRemarks(ctx, gp, left, right, s.Left, s.Right, fn, rfn)
		}
		l, err := left.FunctionTimeline(s.Left, s.Phase, fn)
		if err != nil {
			return errors.Wrap(err, "left")
		}
		r, err := right.FunctionTimeline(s.Right, s.Phase, rfn)
		if err != nil {
			return errors.Wrap(err, "right")
		}
		for _, c := range tracearchive.ComparePasses(l, r) {
			if !s.All && c.Only == "neither" {
				continue
			}
			row := types.NewRow(types.MRP("pass", c.Pass), types.MRP("changedOn", c.Only))
			for _, side := range []struct {
				prefix string
				t      *tracearchive.PassTotal
			}{{"left", c.Left}, {"right", c.Right}} {
				if side.t == nil {
					row.Set(side.prefix+"Runs", 0)
					row.Set(side.prefix+"Changed", 0)
					row.Set(side.prefix+"DInstructions", 0)
					row.Set(side.prefix+"Delta", "")
					continue
				}
				row.Set(side.prefix+"Runs", side.t.Runs)
				row.Set(side.prefix+"Changed", side.t.Changed)
				row.Set(side.prefix+"DInstructions", side.t.Delta["instructions"])
				row.Set(side.prefix+"Delta", formatDelta(side.t.Delta))
			}
			if err := gp.AddRow(ctx, row); err != nil {
				return err
			}
		}
		return nil
	}}
}

func compareRemarks(ctx context.Context, gp middlewares.Processor, left, right *tracearchive.Archive, lv, rv, lfn, rfn string) error {
	l, err := left.Remarks(lv, "", tracearchive.RemarkFilter{Function: lfn})
	if err != nil {
		return errors.Wrap(err, "left")
	}
	r, err := right.Remarks(rv, "", tracearchive.RemarkFilter{Function: rfn})
	if err != nil {
		return errors.Wrap(err, "right")
	}
	type key struct{ kind, pass, name string }
	counts := map[key][2]int{}
	for _, c := range tracearchive.CountRemarks(l) {
		k := key{c.Kind, c.Pass, c.Name}
		v := counts[k]
		v[0] = c.Count
		counts[k] = v
	}
	for _, c := range tracearchive.CountRemarks(r) {
		k := key{c.Kind, c.Pass, c.Name}
		v := counts[k]
		v[1] = c.Count
		counts[k] = v
	}
	keys := make([]key, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		di, dj := abs(counts[keys[i]][1]-counts[keys[i]][0]), abs(counts[keys[j]][1]-counts[keys[j]][0])
		if di != dj {
			return di > dj
		}
		if keys[i].pass != keys[j].pass {
			return keys[i].pass < keys[j].pass
		}
		if keys[i].kind != keys[j].kind {
			return keys[i].kind < keys[j].kind
		}
		return keys[i].name < keys[j].name
	})
	for _, k := range keys {
		v := counts[k]
		if err := gp.AddRow(ctx, types.NewRow(types.MRP("kind", k.kind), types.MRP("pass", k.pass), types.MRP("name", k.name),
			types.MRP("left", v[0]), types.MRP("right", v[1]), types.MRP("difference", v[1]-v[0]))); err != nil {
			return err
		}
	}
	return nil
}
