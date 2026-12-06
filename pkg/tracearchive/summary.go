package tracearchive

// Pass summaries: for one function, what every print of a stream shows about
// it (instruction and block counts, opcode counts, a body digest), and which
// passes changed it. They are computed in Go from the verified stream bytes,
// once per function and stream, and shared by every session; a timeline of a
// 20,000-line function takes well under a second here, where parsing each
// print in the session's JavaScript would not fit a cell's deadline.

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/pkg/errors"
)

// FunctionStats describes one function as one print shows it.
type FunctionStats struct {
	// Form is "ir" (LLVM IR) or "mir" (machine code).
	Form         string `json:"form"`
	Lines        int    `json:"lines"`
	Blocks       int    `json:"blocks"`
	Instructions int    `json:"instructions"`
	// Calls excludes calls to llvm.* intrinsics, which Intrinsics counts.
	Calls      int `json:"calls"`
	Intrinsics int `json:"intrinsics"`
	// Vector counts IR instructions with a vector type (<N x T>).
	Vector int `json:"vector"`
	// StackLoads and StackStores count machine instructions that read or
	// write a stack slot (spills, reloads and locals) after frame lowering.
	StackLoads  int            `json:"stackLoads,omitempty"`
	StackStores int            `json:"stackStores,omitempty"`
	Opcodes     map[string]int `json:"opcodes"`
	BodySHA256  string         `json:"bodySHA256"`
}

// PassStep is one event of a function's timeline in one stream.
type PassStep struct {
	Variant string `json:"variant"`
	Phase   string `json:"phase"`
	Ordinal int    `json:"ordinal"`
	Pass    string `json:"pass"`
	Header  string `json:"header"`
	// Printed is false for a pass that opt -print-changed reported as
	// "omitted because no change": it ran on the function and changed nothing.
	Printed bool `json:"printed"`
	// Changed: the function's text differs from its previous print in this
	// stream. The first print of a stream is compared with nothing (First).
	Changed bool           `json:"changed"`
	First   bool           `json:"first"`
	Stats   *FunctionStats `json:"stats"`
	// Delta is this step's stats minus the previous step's: instructions,
	// blocks, calls, intrinsics, vector, stackLoads, stackStores and every
	// opcode whose count changed (as "op:<opcode>").
	Delta map[string]int `json:"delta"`
	Ref   Ref            `json:"ref"`
	// LoopPasses are the passes that printed only loop fragments between the
	// previous print of the function and this one (LICMPass, LoopRotatePass,
	// IndVarSimplifyPass, ...). Their changes are invisible until this print,
	// so this step's Changed and Delta include them; LoopEvents counts those
	// fragment prints. Capture with -print-module-scope to separate them.
	LoopPasses []string `json:"loopPasses,omitempty"`
	LoopEvents int      `json:"loopEvents,omitempty"`
}

type summaryKey struct{ variant, phase, function string }

type summaryEntry struct {
	once  sync.Once
	steps []PassStep
	err   error
}

// FunctionTimeline lists the events of one stream that print the function
// (or, with -print-changed, report that a pass left it unchanged), with its
// statistics and the change from the previous step. Loop-fragment prints are
// left out: they show part of a function. A function that a pass renamed is
// followed only under the name each print uses.
func (a *Archive) FunctionTimeline(variant, phase, function string) ([]PassStep, error) {
	if function == "" {
		return nil, errors.New("FunctionTimeline needs a function name")
	}
	id := streamID{variant, phase}
	s := a.streams[id]
	if s == nil {
		return nil, errors.Errorf("unknown stream %q/%q; choose a variant from %s and a phase from %s", variant, phase,
			strings.Join(a.variants, ", "), strings.Join(a.Phases(), ", "))
	}
	v, _ := a.summaries.LoadOrStore(summaryKey{variant, phase, function}, &summaryEntry{})
	entry := v.(*summaryEntry)
	entry.once.Do(func() {
		text, err := a.verified(id, s)
		if err != nil {
			entry.err = err
			return
		}
		entry.steps = functionTimeline(text, s.events, s.dialect, function)
	})
	if entry.err != nil {
		return nil, entry.err
	}
	return clonePassSteps(entry.steps), nil
}

func clonePassSteps(in []PassStep) []PassStep {
	out := make([]PassStep, len(in))
	for i, s := range in {
		out[i] = s
		if s.Stats != nil {
			st := *s.Stats
			st.Opcodes = cloneCounts(s.Stats.Opcodes)
			out[i].Stats = &st
		}
		out[i].Delta = cloneCounts(s.Delta)
	}
	return out
}

func cloneCounts(m map[string]int) map[string]int {
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func functionTimeline(text string, events []Event, dialect, function string) []PassStep {
	steps := []PassStep{}
	var prev *FunctionStats
	var loopPasses []string
	loopEvents := 0
	for _, e := range events {
		body := text[e.Ref.Start:e.Ref.End]
		step := PassStep{Variant: e.Variant, Phase: e.Phase, Ordinal: e.Ordinal, Pass: e.Pass, Header: e.Header, Ref: e.Ref}
		if e.Omitted {
			if prev == nil || !headerNamesFunction(e.Header, function) {
				continue
			}
			st := *prev
			step.Stats, step.Delta = &st, map[string]int{}
			steps = append(steps, step)
			continue
		}
		var fnText, form string
		if dialect == DialectGeneric {
			if e.Function != function {
				continue
			}
			fnText, form = body, "text"
		} else {
			fnText, form = extractFunction(body, function)
			if fnText == "" {
				if prev != nil && isLoopFragment(e.Header, body) {
					loopEvents++
					if len(loopPasses) == 0 || !containsString(loopPasses, e.Pass) {
						loopPasses = append(loopPasses, e.Pass)
					}
				}
				continue
			}
		}
		st := measureFunction(fnText, form)
		step.Printed, step.Stats = true, st
		if prev == nil || prev.Form != st.Form {
			step.First, step.Changed = true, false
			step.Delta = map[string]int{}
		} else {
			step.Changed = prev.BodySHA256 != st.BodySHA256
			step.Delta = statsDelta(prev, st)
		}
		if loopEvents > 0 {
			step.LoopPasses, step.LoopEvents = loopPasses, loopEvents
			loopPasses, loopEvents = nil, 0
		}
		prev = st
		steps = append(steps, step)
	}
	return steps
}

// isLoopFragment: a new-PM loop pass's print, which shows the loop's blocks
// ("; Preheader:" ... ) and no definition. With -filter-print-funcs, loop
// passes print only loops of the chosen functions.
func isLoopFragment(header, print string) bool {
	if !strings.Contains(print, "\n; Preheader:") && !strings.Contains(print, "\n; Loop:") {
		return false
	}
	return !strings.Contains(print, "\ndefine ") && !strings.Contains(print, "# Machine code for function ")
}

func containsString(xs []string, x string) bool {
	for _, v := range xs {
		if v == x {
			return true
		}
	}
	return false
}

// headerNamesFunction: an omitted new-PM header "X on f", "X on [module]" or
// "X on (f, g)" covers the function.
func headerNamesFunction(header, function string) bool {
	h := strings.TrimSuffix(header, omittedSuffix)
	_, scope, ok := strings.Cut(h, " on ")
	if !ok {
		return false
	}
	scope = strings.TrimSpace(scope)
	if scope == "[module]" || strings.Trim(scope, `"`) == function {
		return true
	}
	if strings.HasPrefix(scope, "(") && strings.HasSuffix(scope, ")") {
		for _, f := range strings.Split(scope[1:len(scope)-1], ",") {
			if strings.Trim(strings.TrimSpace(f), `"`) == function {
				return true
			}
		}
	}
	return false
}

// extractFunction returns the function's text in one print: its IR
// definition (from "define" to the closing "}") or its machine function
// ("# Machine code for function f:" to "# End machine code for function f.").
func extractFunction(print, function string) (string, string) {
	if start := strings.Index(print, "# Machine code for function "+function+":"); start >= 0 {
		end := strings.Index(print[start:], "# End machine code for function "+function+".")
		if end < 0 {
			return print[start:], "mir"
		}
		return print[start : start+end], "mir"
	}
	for _, name := range []string{"@" + function + "(", `@"` + function + `"(`} {
		for from := 0; ; {
			i := strings.Index(print[from:], name)
			if i < 0 {
				break
			}
			i += from
			lineStart := strings.LastIndexByte(print[:i], '\n') + 1
			if strings.HasPrefix(print[lineStart:], "define ") {
				// The printer lists the function's attributes in a comment line
				// just above it ("; Function Attrs: nounwind ..."); attribute
				// changes (FunctionAttrs inferring memory(none)) show only there.
				if lineStart > 0 {
					prev := strings.LastIndexByte(print[:lineStart-1], '\n') + 1
					if strings.HasPrefix(print[prev:], "; Function Attrs:") {
						lineStart = prev
					}
				}
				end := strings.Index(print[i:], "\n}")
				if end < 0 {
					return print[lineStart:], "ir"
				}
				return print[lineStart : i+end+2], "ir"
			}
			from = i + len(name)
		}
	}
	return "", ""
}

var (
	vectorType = regexp.MustCompile(`<(\d+|vscale) x `)
	slotIndex  = regexp.MustCompile(`^\d+B\t`)
	// Metadata (!12) and attribute-group (#3) numbers are assigned by the
	// printer: module-wide in a module print, per function in a function
	// print. The digest renumbers them by first appearance in the function.
	numbered = regexp.MustCompile(`[!#]\d+`)
	irAssign = regexp.MustCompile(`^(%[-\w$.]+|%"[^"]*"|%\d+) = `)
	mirFlags = map[string]bool{"frame-setup": true, "frame-destroy": true, "nnan": true, "ninf": true, "nsz": true, "arcp": true,
		"contract": true, "afn": true, "reassoc": true, "nuw": true, "nsw": true, "exact": true, "nofpexcept": true, "nomerge": true,
		"unpredictable": true, "noconvergent": true, "disjoint": true, "nneg": true}
)

// canonicalNumbers returns a line rewriter that renames !N and #N in order
// of first appearance across the lines it is given.
func canonicalNumbers() func(string) string {
	seen := map[string]string{}
	counts := map[byte]int{}
	return func(line string) string {
		if !strings.ContainsAny(line, "!#") {
			return line
		}
		return numbered.ReplaceAllStringFunc(line, func(ref string) string {
			if c, ok := seen[ref]; ok {
				return c
			}
			c := ref[:1] + "$" + strconv.Itoa(counts[ref[0]])
			counts[ref[0]]++
			seen[ref] = c
			return c
		})
	}
}

func measureFunction(text, form string) *FunctionStats {
	lines := strings.Split(strings.TrimRight(text, "\n"), "\n")
	if form == "mir" {
		// After SlotIndexes the machine printer prefixes lines with their slot
		// index ("16B\t  %1:i32 = ..."); a pass that only renumbers them has not
		// changed the function, so they are dropped before hashing and counting.
		for i, line := range lines {
			if m := slotIndex.FindStringIndex(line); m != nil {
				line = line[m[1]:]
			}
			lines[i] = strings.TrimPrefix(line, "\t")
		}
	}
	h := sha256.New()
	canon := canonicalNumbers()
	for _, line := range lines {
		if form == "ir" {
			line = canon(line)
		}
		h.Write([]byte(line))
		h.Write([]byte{'\n'})
	}
	st := &FunctionStats{Form: form, Opcodes: map[string]int{}, BodySHA256: hex.EncodeToString(h.Sum(nil))}
	st.Lines = len(lines)
	switch form {
	case "ir":
		measureIR(lines, st)
	case "mir":
		measureMIR(lines, st)
	}
	return st
}

func measureIR(lines []string, st *FunctionStats) {
	// An unnamed entry block has no label line; a named one ("entry:") does.
	if strings.HasPrefix(lines[0], "; Function Attrs:") {
		lines = lines[1:]
	}
	if len(lines) > 1 && (strings.HasPrefix(lines[1], " ") || strings.HasPrefix(lines[1], "\t")) {
		st.Blocks = 1
	}
	for i, line := range lines {
		if i == 0 || line == "" || line == "}" || strings.HasPrefix(line, "define ") {
			continue
		}
		if line[0] != ' ' && line[0] != '\t' {
			if !strings.HasPrefix(line, ";") {
				st.Blocks++ // a label line: "name:" with an optional "; preds = ..." comment
			}
			continue
		}
		inst := strings.TrimSpace(line)
		if inst == "" || strings.HasPrefix(inst, ";") || strings.HasPrefix(inst, "#dbg_") {
			continue
		}
		rest := inst
		if m := irAssign.FindStringIndex(rest); m != nil {
			rest = rest[m[1]:]
		}
		op, _, _ := strings.Cut(rest, " ")
		for op == "tail" || op == "musttail" || op == "notail" {
			rest = strings.TrimPrefix(rest, op+" ")
			op, _, _ = strings.Cut(rest, " ")
		}
		if op == "call" || op == "invoke" || op == "callbr" {
			if isIntrinsicCall(rest) {
				if strings.Contains(rest, "@llvm.dbg.") {
					continue // debug-info records are not instructions of the program
				}
				st.Intrinsics++
			} else {
				st.Calls++
			}
		}
		st.Instructions++
		st.Opcodes[op]++
		if vectorType.MatchString(rest) {
			st.Vector++
		}
	}
}

// isIntrinsicCall: the callee (the first "@name(" of a call) is an llvm.* intrinsic.
func isIntrinsicCall(call string) bool {
	at := strings.Index(call, "@")
	for at >= 0 {
		rest := call[at+1:]
		paren := strings.IndexAny(rest, "( ,")
		if paren >= 0 && rest[paren] == '(' {
			return strings.HasPrefix(rest, "llvm.")
		}
		next := strings.Index(rest, "@")
		if next < 0 {
			break
		}
		at += 1 + next
	}
	return false
}

func measureMIR(lines []string, st *FunctionStats) {
	inBlock := false
	for _, line := range lines {
		if strings.HasPrefix(line, "bb.") {
			st.Blocks++
			inBlock = true
			continue
		}
		if !inBlock || line == "" || (line[0] != ' ' && line[0] != '\t') {
			continue
		}
		inst := strings.TrimSpace(line)
		if inst == "" || strings.HasPrefix(inst, ";") || strings.HasPrefix(inst, "#") || strings.HasPrefix(inst, "successors:") ||
			strings.HasPrefix(inst, "liveins:") {
			continue
		}
		rest := inst
		if _, right, ok := strings.Cut(rest, " = "); ok {
			rest = right
		}
		fields := strings.Fields(rest)
		op := ""
		for _, f := range fields {
			if !mirFlags[f] {
				op = f
				break
			}
		}
		if op == "" {
			continue
		}
		st.Instructions++
		st.Opcodes[op]++
		if op == "CALL" || strings.HasPrefix(op, "CALL") || op == "PseudoCALL" || op == "PseudoTAIL" || strings.HasPrefix(op, "TAILJMP") ||
			op == "CALL_INDIRECT" || op == "RETURN_CALL" {
			st.Calls++
		}
		if strings.Contains(inst, "into %stack.") || strings.Contains(inst, "into %fixed-stack.") {
			st.StackStores++
		}
		if strings.Contains(inst, "from %stack.") || strings.Contains(inst, "from %fixed-stack.") {
			st.StackLoads++
		}
	}
}

func statsDelta(prev, cur *FunctionStats) map[string]int {
	d := map[string]int{}
	add := func(k string, v int) {
		if v != 0 {
			d[k] = v
		}
	}
	add("lines", cur.Lines-prev.Lines)
	add("blocks", cur.Blocks-prev.Blocks)
	add("instructions", cur.Instructions-prev.Instructions)
	add("calls", cur.Calls-prev.Calls)
	add("intrinsics", cur.Intrinsics-prev.Intrinsics)
	add("vector", cur.Vector-prev.Vector)
	add("stackLoads", cur.StackLoads-prev.StackLoads)
	add("stackStores", cur.StackStores-prev.StackStores)
	for op, n := range cur.Opcodes {
		add("op:"+op, n-prev.Opcodes[op])
	}
	for op, n := range prev.Opcodes {
		if _, ok := cur.Opcodes[op]; !ok {
			add("op:"+op, -n)
		}
	}
	return d
}

// PassTotal aggregates one pass's steps in a timeline.
type PassTotal struct {
	Pass    string         `json:"pass"`
	Runs    int            `json:"runs"`
	Changed int            `json:"changed"`
	Delta   map[string]int `json:"delta"`
	// Ordinals lists the ordinals of the runs that changed the function.
	Ordinals []int `json:"ordinals"`
	// Mixed counts changed runs whose delta also holds the changes of loop
	// passes printed only as fragments before them (PassStep.LoopPasses).
	Mixed int `json:"mixed"`
}

// TotalsByPass sums a timeline by pass, in order of each pass's first run.
func TotalsByPass(steps []PassStep) []PassTotal {
	index := map[string]int{}
	var out []PassTotal
	for _, s := range steps {
		i, ok := index[s.Pass]
		if !ok {
			i = len(out)
			index[s.Pass] = i
			out = append(out, PassTotal{Pass: s.Pass, Delta: map[string]int{}, Ordinals: []int{}})
		}
		t := &out[i]
		t.Runs++
		if s.Changed {
			t.Changed++
			t.Ordinals = append(t.Ordinals, s.Ordinal)
			if len(s.LoopPasses) > 0 {
				t.Mixed++
			}
		}
		for k, v := range s.Delta {
			t.Delta[k] += v
		}
	}
	for i := range out {
		for k, v := range out[i].Delta {
			if v == 0 {
				delete(out[i].Delta, k)
			}
		}
	}
	return out
}

// PassComparison is one pass in two timelines.
type PassComparison struct {
	Pass  string     `json:"pass"`
	Left  *PassTotal `json:"left"`
	Right *PassTotal `json:"right"`
	// Only is "left" or "right" when the pass changed the function in one
	// timeline only, "both" when in both, and "neither" otherwise.
	Only string `json:"only"`
}

// ComparePasses lines up two timelines by pass name: which passes changed
// the function on one side and not the other, and by how much.
func ComparePasses(left, right []PassStep) []PassComparison {
	l, r := TotalsByPass(left), TotalsByPass(right)
	byName := map[string]*PassComparison{}
	var order []string
	for i := range l {
		byName[l[i].Pass] = &PassComparison{Pass: l[i].Pass, Left: &l[i]}
		order = append(order, l[i].Pass)
	}
	for i := range r {
		c := byName[r[i].Pass]
		if c == nil {
			c = &PassComparison{Pass: r[i].Pass}
			byName[r[i].Pass] = c
			order = append(order, r[i].Pass)
		}
		c.Right = &r[i]
	}
	out := make([]PassComparison, 0, len(order))
	for _, name := range order {
		c := byName[name]
		lc, rc := c.Left != nil && c.Left.Changed > 0, c.Right != nil && c.Right.Changed > 0
		switch {
		case lc && rc:
			c.Only = "both"
		case lc:
			c.Only = "left"
		case rc:
			c.Only = "right"
		default:
			c.Only = "neither"
		}
		out = append(out, *c)
	}
	return out
}

// PrintedFunctions lists the functions a stream's prints define, by first
// appearance: what FunctionTimeline can follow.
func (a *Archive) PrintedFunctions(variant, phase string) ([]string, error) {
	id := streamID{variant, phase}
	s := a.streams[id]
	if s == nil {
		return nil, errors.Errorf("unknown stream %q/%q", variant, phase)
	}
	text, err := a.verified(id, s)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []string
	for _, e := range s.events {
		if e.Omitted {
			continue
		}
		if s.dialect == DialectGeneric {
			if e.Function != "" && !seen[e.Function] {
				seen[e.Function] = true
				out = append(out, e.Function)
			}
			continue
		}
		for _, name := range printedNames(text[e.Ref.Start:e.Ref.End]) {
			if !seen[name] {
				seen[name] = true
				out = append(out, name)
			}
		}
	}
	return out, nil
}

var (
	printedDefine  = regexp.MustCompile(`(?m)^define [^@\n]*@("(?:[^"\\]|\\.)*"|[-\w$.]+)\(`)
	printedMachine = regexp.MustCompile(`(?m)^# Machine code for function (.+?):`)
)

func printedNames(print string) []string {
	var out []string
	for _, m := range printedDefine.FindAllStringSubmatch(print, -1) {
		out = append(out, strings.Trim(m[1], `"`))
	}
	for _, m := range printedMachine.FindAllStringSubmatch(print, -1) {
		out = append(out, m[1])
	}
	return out
}
