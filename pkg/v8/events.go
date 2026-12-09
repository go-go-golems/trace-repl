package v8

// The v8 domain's events (design-doc 01 §5.5): tier (function events),
// compile (the optimization trace), ic and map (records whose pc lies in a
// program function's bytecode array: pc - start is the bytecode offset),
// feedback (each slot of the vector logged with a TurboFan compile) and deopt
// (the bailout header joined to its code-deopt record).

import (
	"sort"
	"strings"
)

// icStates are the IC state marks of ic.cc.
var icStates = map[string]string{"X": "NO_FEEDBACK", "0": "UNINITIALIZED", "1": "MONOMORPHIC", "^": "RECOMPUTE_HANDLER",
	"P": "POLYMORPHIC", "N": "MEGAMORPHIC", "D": "MEGADOM", "G": "GENERIC"}

func (v *Variant) event(kind, typ string, f *Function, site *Site, time any, ref any) Event {
	e := Event{"kind": kind, "type": typ, "variant": v.Name, "function": nil, "site": site, "time": time, "ref": ref}
	if f != nil {
		e["function"] = f.Label
	}
	return e
}

func (v *Variant) logRef(line int) any {
	if v.refs.logRef == nil {
		return nil
	}
	return v.refs.logRef(line)
}

func (v *Variant) streamRef(offset int) any {
	if v.refs.streamRef == nil {
		return nil
	}
	if r := v.refs.streamRef(offset); r != nil {
		return *r
	}
	return nil
}

// inBytecode finds the program function whose bytecode array holds pc.
func (v *Variant) inBytecode(pc uint64) (*Function, int) {
	for _, f := range v.Functions {
		if pc >= f.BytecodeStart && pc < f.BytecodeStart+f.BytecodeSize {
			return f, int(pc - f.BytecodeStart)
		}
	}
	return nil, -1
}

func (v *Variant) events(in Inputs) {
	add := func(kind string, e Event) { v.Events[kind] = append(v.Events[kind], e) }

	// tier: the function events of the program's script, in log order; the k-th
	// "turbofan" event of a function is its k-th compile.
	turbofanSeen := map[*Function]int{}
	for _, fe := range in.Log.Functions {
		if fe.Script != v.Script.ID {
			continue
		}
		f := v.byExtent[[2]int{fe.From, fe.To}]
		if f == nil {
			v.Unjoined["tier"]++
			continue
		}
		e := v.event("tier", fe.Reason, f, nil, fe.Time, v.logRef(fe.Line))
		e["ms"], e["compile"] = fe.Ms, nil
		if fe.Reason == "turbofan" {
			if k := turbofanSeen[f]; k < len(f.Compiles) {
				e["compile"] = f.Compiles[k].OptID
			}
			turbofanSeen[f]++
		}
		add("tier", e)
	}

	// compile: marks, compiles and completions of the program's functions.
	started, completed := map[*Function]int{}, map[*Function]int{}
	for i := range in.Stdout.Trace {
		tr := &in.Stdout.Trace[i]
		f := v.bySFI[tr.SFI-1]
		if tr.Kind == "deopt" {
			continue
		}
		if f == nil {
			continue
		}
		e := v.event("compile", tr.Kind, f, nil, nil, v.streamRef(tr.Offset))
		e["compile"], e["osr"], e["target"], e["reason"], e["took"] = nil, tr.OSR, tr.Target, nilIfEmpty(tr.Reason), nil
		counter := map[string]map[*Function]int{"compile": started, "completed": completed}[tr.Kind]
		if counter != nil && tr.Target == "TURBOFAN" {
			if k := counter[f]; k < len(f.Compiles) {
				e["compile"] = f.Compiles[k].OptID
			}
			counter[f]++
		}
		if tr.Kind == "completed" {
			e["took"] = tr.Took
		}
		add("compile", e)
	}

	// ic: records whose pc is in a program function's bytecode.
	for _, r := range in.Log.ICs {
		f, off := v.inBytecode(r.PC)
		if f == nil {
			continue
		}
		site := f.siteOf(v.Name, off)
		e := v.event("ic", r.Type, f, site, r.Time, v.logRef(r.Line))
		e["from"], e["to"], e["fromState"], e["toState"] = r.Old, r.New, icStates[r.Old], icStates[r.New]
		e["map"], e["key"], e["modifier"], e["slowReason"] = hexAddr(r.Map), r.Key, nilIfEmpty(r.Modifier), nilIfEmpty(r.SlowReason)
		e["line"], e["column"], e["slot"] = r.Line1, r.Column, site.Slot
		add("ic", e)
	}

	// map: transitions and other map records made at a program instruction.
	for _, r := range in.Log.Maps {
		f, off := v.inBytecode(r.PC)
		if f == nil {
			continue
		}
		e := v.event("map", r.Type, f, f.siteOf(v.Name, off), r.Time, v.logRef(r.Line))
		e["from"], e["to"], e["reason"], e["name"] = hexAddr(r.From), hexAddr(r.To), nilIfEmpty(r.Reason), nilIfEmpty(r.Name)
		e["line"], e["column"] = r.Line1, r.Column
		add("map", e)
	}

	// feedback: each slot of the vector logged with each compile, at the
	// instruction that reads the slot.
	opt := make([]int, 0, len(v.Compiles))
	for id := range v.Compiles {
		opt = append(opt, id)
	}
	sort.Ints(opt)
	for _, id := range opt {
		c := v.Compiles[id]
		if c.Feedback == nil {
			continue
		}
		for _, s := range c.Slots {
			var site *Site
			if sites := c.Function.slotSites[s.Slot]; len(sites) > 0 {
				site = sites[0]
			}
			e := v.event("feedback", s.Kind, c.Function, site, c.Feedback.Time, v.logRef(c.Feedback.Line))
			maps := make([]string, len(s.Maps))
			for i, m := range s.Maps {
				maps[i] = hexAddr(m)
			}
			e["compile"], e["slot"], e["state"], e["maps"], e["invocations"], e["text"] = id, s.Slot, s.State, maps, c.Feedback.Invocations, s.Text
			add("feedback", e)
		}
	}

	// deopt: bailout headers of program compiles, in order, joined to the
	// code-deopt records of their code objects, in order.
	logDeopts := map[uint64][]*CodeDeopt{}
	for i := range in.Log.Deopts {
		d := &in.Log.Deopts[i]
		logDeopts[d.Code] = append(logDeopts[d.Code], d)
	}
	for i := range in.Stdout.Trace {
		tr := &in.Stdout.Trace[i]
		if tr.Kind != "deopt" {
			continue
		}
		c := v.Compiles[tr.OptID]
		f := v.bySFI[tr.SFI-1]
		if c != nil {
			f = c.Function
		}
		if f == nil {
			continue
		}
		d := &Deopt{OptID: tr.OptID, Compile: c, Function: f, Kind: tr.DeoptKind, Reason: tr.Reason, BytecodeOffset: tr.BytecodeOffset,
			PC: tr.PC, CodeObject: tr.CodeObject, Trace: tr}
		if c != nil && c.Code != nil {
			if l := logDeopts[c.Code.Start]; len(l) > 0 && l[0].Reason == tr.Reason {
				d.Log, logDeopts[c.Code.Start] = l[0], l[1:]
			}
			c.Deopts = append(c.Deopts, d)
		}
		site := f.siteOf(v.Name, tr.BytecodeOffset)
		e := v.event("deopt", tr.DeoptKind, f, site, nil, v.streamRef(tr.Offset))
		e["compile"], e["reason"], e["pc"], e["code"] = tr.OptID, tr.Reason, hexAddr(tr.PC), hexAddr(tr.CodeObject)
		e["scriptOffset"], e["inlining"], e["location"], e["logRef"] = nil, nil, nil, nil
		if d.Log != nil {
			e["time"], e["scriptOffset"], e["inlining"], e["location"], e["logRef"] = d.Log.Time, d.Log.ScriptOffset, d.Log.Inlining, d.Log.Location, v.logRef(d.Log.Line)
		}
		e["feedbackAtCompile"] = nil
		if c != nil && site.Slot >= 0 {
			for _, s := range c.Slots {
				if s.Slot == site.Slot {
					e["feedbackAtCompile"] = s.Kind + " " + s.State
				}
			}
		}
		add("deopt", e)
	}
	for k := range v.Missing {
		if len(v.Events[k]) > 0 {
			delete(v.Missing, k)
		}
	}
}

func nilIfEmpty(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}
