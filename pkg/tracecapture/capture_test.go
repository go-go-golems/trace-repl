package tracecapture

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
)

func needLLVM(t *testing.T) {
	t.Helper()
	for _, tool := range []string{"clang-18", "opt-18", "llc-18", "llvm-dis-18"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not on PATH: capture needs LLVM 18", tool)
		}
	}
}

// A capture of the fixture source for riscv32 at -O1 and -Os, with
// -print-changed, opens, verifies and answers the summaries.
func TestCaptureRiscv32PrintChanged(t *testing.T) {
	needLLVM(t)
	out := filepath.Join(t.TempDir(), "cap")
	res, err := Capture(context.Background(), Options{
		Inputs: []string{"../tracearchive/testdata/sum.c"}, Output: out, Functions: []string{"sum_squares"},
		Levels: []string{"1", "-Os"}, Targets: []string{"rv32"}, Print: PrintChanged, Backend: true, Remarks: true, Jobs: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Variants) != 2 || res.Variants[0].Variant != "riscv32-o1" || res.Variants[1].Variant != "riscv32-os" {
		t.Fatalf("variants %+v", res.Variants)
	}
	a, err := tracearchive.Open(out)
	if err != nil {
		t.Fatal(err)
	}
	v := a.Variant("riscv32-os")
	if v.Target != "riscv32-unknown-elf" || v.Level != "Os" || v.Print != PrintChanged {
		t.Fatalf("variant %+v", v)
	}
	if !strings.Contains(strings.Join(v.Steps[0].Command, " "), "-march=rv32imafc -mabi=ilp32f") ||
		!strings.Contains(strings.Join(v.Streams["middle"].Command, " "), "-print-changed=quiet") ||
		!strings.Contains(strings.Join(v.Streams["middle"].Command, " "), "default<Os>") {
		t.Fatalf("commands %v / %v", v.Steps[0].Command, v.Streams["middle"].Command)
	}
	steps, err := a.FunctionTimeline("riscv32-os", "middle", "sum_squares")
	if err != nil || len(steps) < 5 {
		t.Fatalf("timeline %d %v", len(steps), err)
	}
	for _, s := range steps[1:] {
		if !s.Changed {
			t.Fatalf("print-changed printed an unchanged function: %+v", s)
		}
	}
	if _, err := os.Stat(filepath.Join(out, "work")); !os.IsNotExist(err) {
		t.Fatalf("work directory left behind: %v", err)
	}
	// A second capture into the same directory needs Force.
	if _, err := Capture(context.Background(), Options{Inputs: []string{"../tracearchive/testdata/sum.c"}, Output: out}); err == nil ||
		!strings.Contains(err.Error(), "--force") {
		t.Fatalf("overwrote without force: %v", err)
	}
}

func TestOptionsAndShortNames(t *testing.T) {
	for in, want := range map[string]string{"2": "O2", "-O3": "O3", "os": "Os", "Oz": "Oz"} {
		if got, err := NormalizeLevel(in); err != nil || got != want {
			t.Fatalf("%s: %s %v", in, got, err)
		}
	}
	if _, err := NormalizeLevel("O0"); err == nil {
		t.Fatal("accepted O0")
	}
	if tg := ResolveTarget("wasm32"); tg.Triple != "wasm32-unknown-unknown" {
		t.Fatal(tg)
	}
	if tg := ResolveTarget("aarch64-linux-gnu"); tg.Name != "aarch64" || tg.Triple != "aarch64-linux-gnu" {
		t.Fatal(tg)
	}
	o := Options{Inputs: []string{"x.c"}, Output: t.TempDir(), Targets: []string{"x86_64"}, TargetCFlags: map[string][]string{"wasm32": {"-mbulk-memory"}}}
	if err := o.defaults(); err == nil || !strings.Contains(err.Error(), "wasm32") {
		t.Fatalf("flags for an absent target: %v", err)
	}
	o = Options{Inputs: []string{"x.c"}, Output: t.TempDir(), Functions: []string{"a,b"}}
	if err := o.defaults(); err == nil {
		t.Fatal("accepted a comma in a function name")
	}
	o = Options{Inputs: []string{"x.c"}, Output: t.TempDir(), Targets: []string{"x86_64", "wasm32"}, Variant: "one"}
	if err := o.defaults(); err != nil {
		t.Fatal(err)
	}
	if _, err := o.plans(); err == nil {
		t.Fatal("--variant with two variants")
	}
}
