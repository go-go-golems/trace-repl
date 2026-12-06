package tracearchive

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// testdata/capture-sum is `trace-repl capture sum.c -f sum_squares -t x86_64
// -t wasm32 --debug-pass-manager=false` (clang/opt/llc 18.1.3): about 60 KB.
// The facts below were read off that capture with the CLI and checked by eye
// against its prints; they pin the generic reader, summaries and remarks.
const fixture = "testdata/capture-sum"

func openFixture(t testing.TB) *Archive {
	t.Helper()
	a, err := Open(fixture)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestCaptureFormatOpensAndVerifies(t *testing.T) {
	a := openFixture(t)
	if a.Format() != Format || a.Manifest() == nil || a.Label().Ticket != "sum-fixture" {
		t.Fatalf("format %q label %+v", a.Format(), a.Label())
	}
	if got := strings.Join(a.Variants(), ","); got != "wasm32-o2,x86_64-o2" {
		t.Fatal(got)
	}
	if got := strings.Join(a.Phases(), ","); got != "middle,backend" {
		t.Fatal(got)
	}
	if err := a.Verify(); err != nil {
		t.Fatal(err)
	}
	streams := a.Streams()
	if len(streams) != 4 || streams[0].Variant != "wasm32-o2" || streams[0].Phase != "middle" || streams[1].Phase != "backend" {
		t.Fatalf("streams %+v", streams)
	}
	v := a.Variant("x86_64-o2")
	if v.Target != "x86_64-unknown-linux-gnu" || v.Level != "O2" || v.Functions[0] != "sum_squares" || v.Print != "after-all" {
		t.Fatalf("variant %+v", v)
	}
	text, digest, err := a.InitialModule("x86_64-o2")
	if err != nil || digest != v.Modules["initial"].SHA256 || !strings.Contains(text, "define dso_local i32 @sum_squares(") {
		t.Fatalf("initial module: %v %s", err, digest)
	}
	final, err := a.Module("x86_64-o2", "final")
	if err != nil || !strings.Contains(final, "<4 x i32>") {
		t.Fatalf("final module: %v", err)
	}
	asm, err := a.Module("wasm32-o2", "assembly")
	if err != nil || !strings.Contains(asm, "sum_squares:") {
		t.Fatalf("assembly: %v", err)
	}
	if _, err := a.Module("x86_64-o2", "nope"); err == nil || !strings.Contains(err.Error(), "assembly, final, initial") {
		t.Fatalf("unknown module kind: %v", err)
	}
	middle, err := a.Events("x86_64-o2", "middle")
	if err != nil || len(middle) != 118 || middle[89].Pass != "LoopVectorizePass" {
		t.Fatalf("middle events: %d %v", len(middle), err)
	}
	backend, err := a.Events("x86_64-o2", "backend")
	if err != nil || len(backend) != 119 {
		t.Fatalf("backend events: %d %v", len(backend), err)
	}
}

func TestFunctionTimelineAndComparison(t *testing.T) {
	a := openFixture(t)
	x86, err := a.FunctionTimeline("x86_64-o2", "middle", "sum_squares")
	if err != nil {
		t.Fatal(err)
	}
	var vec *PassStep
	for i := range x86 {
		if x86[i].Pass == "LoopVectorizePass" {
			vec = &x86[i]
		}
	}
	if vec == nil || !vec.Changed || vec.Ordinal != 89 || vec.Delta["instructions"] != 29 || vec.Delta["vector"] != 10 || vec.Stats.Instructions != 46 {
		t.Fatalf("LoopVectorizePass step: %+v", vec)
	}
	if !x86[0].First || x86[0].Changed || x86[0].Stats.Instructions != 34 || x86[0].Stats.Opcodes["alloca"] != 4 {
		t.Fatalf("first step: %+v", x86[0])
	}
	totals := TotalsByPass(x86)
	for _, tt := range totals {
		if tt.Pass == "SROAPass" && (tt.Runs != 4 || tt.Changed != 2 || tt.Delta["instructions"] != -19) {
			t.Fatalf("SROA totals %+v", tt)
		}
	}
	wasm, err := a.FunctionTimeline("wasm32-o2", "middle", "sum_squares")
	if err != nil {
		t.Fatal(err)
	}
	only := map[string]string{}
	for _, c := range ComparePasses(x86, wasm) {
		only[c.Pass] = c.Only
	}
	if only["LoopVectorizePass"] != "left" || only["InlinerPass"] != "both" || only["LoopUnrollPass"] != "both" {
		t.Fatalf("comparison %v", only)
	}
	// The backend: the first machine print starts a new form; MIR slot indexes
	// do not count as changes, so slotindexes never appears as changing.
	mir, err := a.FunctionTimeline("wasm32-o2", "backend", "sum_squares")
	if err != nil {
		t.Fatal(err)
	}
	forms := map[string]bool{}
	for _, s := range mir {
		forms[s.Stats.Form] = true
		if s.Pass == "slotindexes" && s.Changed {
			t.Fatalf("slotindexes changed the function: %+v", s.Delta)
		}
		if s.Pass == "wasm-explicit-locals" && (!s.Changed || s.Delta["op:LOCAL_GET_I32"] <= 0) {
			t.Fatalf("wasm-explicit-locals: %+v", s)
		}
	}
	if !forms["ir"] || !forms["mir"] {
		t.Fatalf("forms %v", forms)
	}
	names, err := a.PrintedFunctions("x86_64-o2", "middle")
	if err != nil || len(names) != 1 || names[0] != "sum_squares" {
		t.Fatalf("printed functions %v %v", names, err)
	}
	if _, err := a.FunctionTimeline("x86_64-o2", "nope", "sum_squares"); err == nil {
		t.Fatal("accepted unknown phase")
	}
}

func TestRemarksOfACapture(t *testing.T) {
	a := openFixture(t)
	if got := strings.Join(a.RemarkPhases("x86_64-o2"), ","); got != "middle,backend" {
		t.Fatal(got)
	}
	vec, err := a.Remarks("x86_64-o2", "", RemarkFilter{Pass: "loop-vectorize"})
	if err != nil || len(vec) != 1 || vec[0].Kind != "passed" || vec[0].Name != "Vectorized" ||
		vec[0].Message != "vectorized loop (vectorization width: 4, interleaved count: 2)" || vec[0].Function != "sum_squares" {
		t.Fatalf("x86 vectorize remarks %+v %v", vec, err)
	}
	missed, err := a.Remarks("wasm32-o2", "middle", RemarkFilter{Kind: "missed", Pass: "loop-vectorize"})
	if err != nil || len(missed) != 2 {
		t.Fatalf("wasm missed %+v %v", missed, err)
	}
	inl, err := a.Remarks("wasm32-o2", "middle", RemarkFilter{Name: "Inlined"})
	if err != nil || len(inl) != 1 || !strings.Contains(inl[0].Message, "'square' inlined into 'sum_squares'") {
		t.Fatalf("inline %+v %v", inl, err)
	}
	counts := CountRemarks(must(a.Remarks("x86_64-o2", "backend", RemarkFilter{})))
	if counts[0].Name != "InstructionMix" || counts[0].Count != 9 {
		t.Fatalf("counts %+v", counts)
	}
	if spec, ok := a.RemarkSpec("x86_64-o2", "middle"); !ok || !strings.Contains(spec.Note, "sum_squares") {
		t.Fatalf("remark spec %+v", spec)
	}
	if _, err := a.Remarks("x86_64-o2", "nope", RemarkFilter{}); err == nil {
		t.Fatal("accepted unknown remark phase")
	}
}

func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

// A damaged capture must not open quietly: a stream whose bytes differ from
// the manifest fails verification, and a path may not leave the capture.
func TestCaptureRefusesDamage(t *testing.T) {
	dir := t.TempDir()
	if err := copyTree(fixture, dir); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	m := mustManifest(t, raw)
	sm := m.Variants["x86_64-o2"].Streams["middle"]
	sm.SHA256 = strings.Repeat("0", 64)
	m.Variants["x86_64-o2"].Streams["middle"] = sm
	writeManifest(t, dir, m)
	a, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := a.Verify(); err == nil || !strings.Contains(err.Error(), "x86_64-o2/middle") {
		t.Fatalf("damaged stream verified: %v", err)
	}
	m = mustManifest(t, raw)
	init := m.Variants["wasm32-o2"].Modules["initial"]
	init.Path = "../../etc/passwd"
	m.Variants["wasm32-o2"].Modules["initial"] = init
	writeManifest(t, dir, m)
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "leaves the capture") {
		t.Fatalf("escaping path: %v", err)
	}
	m = mustManifest(t, raw)
	m.Format = "trace-repl-capture/v9"
	writeManifest(t, dir, m)
	if _, err := Open(dir); err == nil || !strings.Contains(err.Error(), "trace-repl-capture/v1") {
		t.Fatalf("future format: %v", err)
	}
	if _, err := Open(t.TempDir()); err == nil || !strings.Contains(err.Error(), "expected a capture") {
		t.Fatalf("empty dir: %v", err)
	}
}

// The printer numbers metadata and attribute groups module-wide in a module
// print and per function in a function print; the body digest must not see
// that, but must still see a change in which nodes are shared.
func TestBodyDigestIgnoresPrinterNumbering(t *testing.T) {
	body := func(a, b, c string) string {
		return "; Function Attrs: nounwind\ndefine i32 @f(ptr %p) " + c + " {\nentry:\n" +
			"  %x = load i32, ptr %p, align 4, !tbaa " + a + "\n" +
			"  %y = load i32, ptr %p, align 4, !tbaa " + b + "\n  ret i32 %x\n}\n"
	}
	same1 := measureFunction(body("!5", "!5", "#0"), "ir")
	same2 := measureFunction(body("!12", "!12", "#3"), "ir")
	other := measureFunction(body("!12", "!13", "#3"), "ir")
	if same1.BodySHA256 != same2.BodySHA256 {
		t.Fatal("renumbered metadata changed the digest")
	}
	if other.BodySHA256 == same2.BodySHA256 {
		t.Fatal("a different metadata sharing kept the digest")
	}
}

// Loop passes print loop fragments only; their changes appear at the next
// whole-function print, which names them.
func TestLoopPassesFoldIntoTheNextPrint(t *testing.T) {
	a := openFixture(t)
	steps, err := a.FunctionTimeline("x86_64-o2", "middle", "sum_squares")
	if err != nil {
		t.Fatal(err)
	}
	var at43 *PassStep
	for i := range steps {
		if steps[i].Ordinal == 43 {
			at43 = &steps[i]
		}
	}
	if at43 == nil || at43.Pass != "SimplifyCFGPass" || !containsString(at43.LoopPasses, "LoopRotatePass") ||
		!containsString(at43.LoopPasses, "LICMPass") || at43.LoopEvents == 0 {
		t.Fatalf("ordinal 43: %+v", at43)
	}
	for _, tt := range TotalsByPass(steps) {
		if tt.Pass == "SimplifyCFGPass" && tt.Mixed == 0 {
			t.Fatalf("SimplifyCFGPass totals count no mixed run: %+v", tt)
		}
	}
}
