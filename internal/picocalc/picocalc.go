// Package picocalc locates the PicoCalc evidence that trace-repl was first
// built on, for the tests that still check against it.
//
// That evidence lives in the ds-js-os repository (the PICOCALC-ROW-IR,
// PICOCALC-SHADOW-LLVM and PICOCALC-PIE-LOOPS tickets, the RV32 reference
// interpreter and conformance vectors, and the Typed compiler's git history).
// It is about 30 MB and is not copied into this repository. Set
// TRACE_REPL_PICOCALC_ROOT to a ds-js-os checkout to run those tests; without
// it they skip, and the fixture-based tests still cover the generic core.
package picocalc

import (
	"os"
	"path/filepath"
	"testing"
)

// EnvRoot names the environment variable that points at a ds-js-os checkout.
const EnvRoot = "TRACE_REPL_PICOCALC_ROOT"

// Root returns the ds-js-os checkout, or skips the test when none is set.
func Root(t testing.TB) string {
	t.Helper()
	root := os.Getenv(EnvRoot)
	if root == "" {
		t.Skipf("%s is not set: this test reads the PicoCalc evidence in a ds-js-os checkout", EnvRoot)
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(abs, "ttmp")); err != nil {
		t.Fatalf("%s=%s is not a ds-js-os checkout: %v", EnvRoot, root, err)
	}
	return abs
}

// Ticket returns the one ticket directory under ttmp/2026/11/21 that matches
// pattern, such as "PICOCALC-ROW-IR--*".
func Ticket(t testing.TB, pattern string) string {
	t.Helper()
	dirs, err := filepath.Glob(filepath.Join(Root(t), "ttmp", "2026", "11", "21", pattern))
	if err != nil || len(dirs) != 1 {
		t.Fatalf("locate %s in %s: %v %v", pattern, os.Getenv(EnvRoot), dirs, err)
	}
	return dirs[0]
}

// Path joins a slash-separated path below the checkout.
func Path(t testing.TB, rel string) string {
	t.Helper()
	return filepath.Join(Root(t), filepath.FromSlash(rel))
}
