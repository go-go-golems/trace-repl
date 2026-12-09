package tracearchive

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// gzipInto writes data gzipped to dir/rel and returns its FileSpec.
func gzipInto(t *testing.T, dir, rel string, data []byte) FileSpec {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(data); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(rel)), buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return FileSpec{Path: rel, SHA256: hex.EncodeToString(sum[:]), RawBytes: len(data)}
}

func TestPlainFilesAreVerifiedAndCited(t *testing.T) {
	dir := t.TempDir()
	if err := copyTree(fixture, dir); err != nil {
		t.Fatal(err)
	}
	m := mustManifest(t, must(os.ReadFile(filepath.Join(dir, "manifest.json"))))
	body := []byte(`{"phases": []}` + "\n")
	m.Variants["x86_64-o2"].Files = map[string]FileSpec{"turbo/one.json": gzipInto(t, dir, "x86_64-o2/one.json.gz", body)}
	writeManifest(t, dir, m)

	a, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(a.Files("x86_64-o2"), ","); got != "turbo/one.json" {
		t.Fatalf("files %q", got)
	}
	if a.Stats()["fileLoads"] != uint64(0) {
		t.Fatal("a file was read before Verify or File")
	}
	if err := a.Verify(); err != nil {
		t.Fatal(err)
	}
	if s := a.Stats(); s["fileLoads"] != uint64(1) || s["fileBytes"] != uint64(len(body)) {
		t.Fatalf("stats %v", s)
	}
	data, err := a.File("x86_64-o2", "turbo/one.json")
	if err != nil || !bytes.Equal(data, body) {
		t.Fatalf("File: %q %v", data, err)
	}
	ref, err := a.FileRef("x86_64-o2", "turbo/one.json", 3)
	if err != nil || ref.FileSHA != m.Variants["x86_64-o2"].Files["turbo/one.json"].SHA256 || ref.Entry != 3 {
		t.Fatalf("FileRef %+v %v", ref, err)
	}
	if _, err := a.File("x86_64-o2", "missing.json"); err == nil || !strings.Contains(err.Error(), "turbo/one.json") {
		t.Fatalf("missing file: %v", err)
	}

	// A file whose bytes differ from the manifest fails Verify, before any session cites it.
	gzipInto(t, dir, "x86_64-o2/one.json.gz", []byte(`{"phases": [1]}`+"\n"))
	damaged, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err := damaged.Verify(); err == nil || !strings.Contains(err.Error(), "turbo/one.json") {
		t.Fatalf("damaged file verified: %v", err)
	}
}

func TestCompilerOfAVariant(t *testing.T) {
	dir := t.TempDir()
	if err := copyTree(fixture, dir); err != nil {
		t.Fatal(err)
	}
	m := mustManifest(t, must(os.ReadFile(filepath.Join(dir, "manifest.json"))))
	m.Variants["wasm32-o2"].Compiler = ""
	m.Variants["x86_64-o2"].Compiler = "other"
	writeManifest(t, dir, m)
	a, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	// A variant that names no compiler is LLVM's, as every capture before domains was.
	if a.Compiler("wasm32-o2") != "llvm" || a.Compiler("x86_64-o2") != "other" || a.Compiler("nope") != "" {
		t.Fatal(a.Compiler("wasm32-o2"), a.Compiler("x86_64-o2"))
	}
	if got := strings.Join(a.VariantsOf("llvm"), ","); got != "wasm32-o2" {
		t.Fatal(got)
	}
}

// renamedCopy is the fixture with its x86_64-o2 variant renamed, as a separate capture.
func renamedCopy(t *testing.T, name string) string {
	t.Helper()
	dir := t.TempDir()
	if err := copyTree(fixture, dir); err != nil {
		t.Fatal(err)
	}
	m := mustManifest(t, must(os.ReadFile(filepath.Join(dir, "manifest.json"))))
	v := m.Variants["x86_64-o2"]
	move := func(p string) string { return name + strings.TrimPrefix(p, "x86_64-o2") }
	for k, f := range v.Modules {
		f.Path = move(f.Path)
		v.Modules[k] = f
	}
	for k, s := range v.Streams {
		s.Path, s.Index = move(s.Path), move(s.Index)
		v.Streams[k] = s
	}
	for k, f := range v.Remarks {
		f.Path = move(f.Path)
		v.Remarks[k] = f
	}
	m.Variants = map[string]*VariantManifest{name: v}
	if err := os.RemoveAll(filepath.Join(dir, "wasm32-o2")); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(filepath.Join(dir, "x86_64-o2"), filepath.Join(dir, name)); err != nil {
		t.Fatal(err)
	}
	writeManifest(t, dir, m)
	return dir
}

func TestMergeAddsVariants(t *testing.T) {
	target := t.TempDir()
	if err := copyTree(fixture, target); err != nil {
		t.Fatal(err)
	}
	source := renamedCopy(t, "x86-again")
	names, err := Merge(target, source)
	if err != nil || strings.Join(names, ",") != "x86-again" {
		t.Fatalf("merge: %v %v", names, err)
	}
	a, err := Open(target)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(a.Variants(), ","); got != "wasm32-o2,x86-again,x86_64-o2" || a.Label().Ticket != "sum-fixture" {
		t.Fatalf("variants %q, name %q", got, a.Label().Ticket)
	}
	if err := a.Verify(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(source, "x86-again")); !os.IsNotExist(err) {
		t.Fatal("the merged variant is still in the source")
	}
	if _, err := os.Stat(filepath.Join(target, ".manifest.json.before-merge")); !os.IsNotExist(err) {
		t.Fatal("the previous manifest was left behind after a successful merge")
	}

	// A name the target has is refused before anything moves.
	again := renamedCopy(t, "x86-again")
	if _, err := Merge(target, again); err == nil || !strings.Contains(err.Error(), "already has a variant") {
		t.Fatalf("duplicate variant: %v", err)
	}
	if _, err := os.Stat(filepath.Join(again, "x86-again")); err != nil {
		t.Fatal("a refused merge moved files")
	}
}

func TestMergeRefusesFilesOutsideTheVariant(t *testing.T) {
	target := t.TempDir()
	if err := copyTree(fixture, target); err != nil {
		t.Fatal(err)
	}
	source := renamedCopy(t, "elsewhere")
	m := mustManifest(t, must(os.ReadFile(filepath.Join(source, "manifest.json"))))
	m.Variants["elsewhere"].Files = map[string]FileSpec{"stray": gzipInto(t, source, "stray.gz", []byte("x"))}
	writeManifest(t, source, m)
	if _, err := Merge(target, source); err == nil || !strings.Contains(err.Error(), "not below elsewhere/") {
		t.Fatalf("stray file: %v", err)
	}
}
