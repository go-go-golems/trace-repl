package tracearchive

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func copyTree(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		in, err := os.Open(path)
		if err != nil {
			return err
		}
		defer in.Close()
		out, err := os.Create(target)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, in); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	})
}

func mustManifest(t *testing.T, raw []byte) *Manifest {
	t.Helper()
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return &m
}

func writeManifest(t *testing.T, dir string, m *Manifest) {
	t.Helper()
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "manifest.json"), raw, 0o644); err != nil {
		t.Fatal(err)
	}
}

// LLVM's remark YAML: quoted scalars, a DebugLoc on the remark and on an
// argument, a multi-line block of arguments, and the "..." terminators.
const remarkYAML = `--- !Passed
Pass:            inline
Name:            Inlined
DebugLoc:        { File: 'a b.c', Line: 6, Column: 10 }
Function:        sum_squares
Args:
  - String:          ''''
  - Callee:          square
    DebugLoc:        { File: 'a b.c', Line: 1, Column: 0 }
  - String:          ''' inlined into '''
  - Caller:          sum_squares
  - String:          ''''
...
--- !Missed
Pass:            loop-vectorize
Name:            MissedDetails
Function:        'odd name'
Hotness:         42
Args:
  - String:          loop not vectorized
...
--- !Analysis
Pass:            prologepilog
Name:            StackSize
Function:        sum_squares
Args:
  - NumStackBytes:   '16'
  - String:          ' stack bytes in function '
  - Function:        sum_squares
...
`

func TestParseRemarks(t *testing.T) {
	rs, err := ParseRemarks(strings.NewReader(remarkYAML), "v", "middle")
	if err != nil {
		t.Fatal(err)
	}
	if len(rs) != 3 {
		t.Fatalf("%d remarks", len(rs))
	}
	r := rs[0]
	if r.Kind != "passed" || r.Pass != "inline" || r.Name != "Inlined" || r.File != "a b.c" || r.Line != 6 || r.Column != 10 ||
		r.Message != "'square' inlined into 'sum_squares'" || len(r.Args) != 5 || r.Args[1].Key != "Callee" || r.Args[1].Line != 1 {
		t.Fatalf("remark 0: %+v", r)
	}
	if rs[1].Kind != "missed" || rs[1].Function != "odd name" || rs[1].Hotness == nil || *rs[1].Hotness != 42 || rs[1].Index != 1 {
		t.Fatalf("remark 1: %+v", rs[1])
	}
	if rs[2].Kind != "analysis" || rs[2].Message != "16 stack bytes in function sum_squares" {
		t.Fatalf("remark 2: %+v", rs[2])
	}
}

func TestFilterRemarksKeepsWholeDocuments(t *testing.T) {
	var out bytes.Buffer
	kept, total, err := FilterRemarks(strings.NewReader(remarkYAML), &out, func(fn string) bool { return fn == "odd name" })
	if err != nil || kept != 1 || total != 3 {
		t.Fatalf("kept %d of %d: %v", kept, total, err)
	}
	rs, err := ParseRemarks(&out, "v", "middle")
	if err != nil || len(rs) != 1 || rs[0].Name != "MissedDetails" {
		t.Fatalf("filtered: %+v %v", rs, err)
	}
}
