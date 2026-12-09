// Package tracearchive reads a capture: indexed compiler pass dumps (LLVM's
// -print-after-all or -print-changed output of opt and llc, or another
// compiler's dumps), the module given to the pipeline, optimization remarks and
// optional execution summaries. It reads the format `trace-repl capture` writes
// (manifest.json with format trace-repl-capture/v1) and the original PicoCalc
// ROW-IR ticket layout. All query sessions can share one Archive.
package tracearchive

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/pkg/errors"
)

// Ref identifies a half-open byte range of a decompressed stream. The ordinal
// is local to that stream. A JS consumer must use byte offsets on the source.
type Ref struct {
	Variant   string `json:"variant"`
	Phase     string `json:"phase"`
	StreamSHA string `json:"streamSHA"`
	Ordinal   int    `json:"ordinal"`
	Start     int    `json:"start"`
	End       int    `json:"end"`
}

type Event struct {
	Variant string `json:"variant"`
	Phase   string `json:"phase"`
	Ordinal int    `json:"ordinal"`
	Pass    string `json:"pass"`
	Header  string `json:"header"`
	Ref     Ref    `json:"ref"`
	// Omitted is set when the pass ran but printed nothing because it changed
	// nothing (opt -print-changed: "... omitted because no change").
	Omitted bool `json:"omitted,omitempty"`
	// Function is the function a generic-dialect index entry names.
	Function string `json:"indexFunction,omitempty"`
}

type streamSpec struct {
	SHA256   string `json:"sha256"`
	RawBytes int    `json:"rawBytes"`
	Dumps    int    `json:"dumps"`
}

type indexEntry struct {
	Offset   int    `json:"offset"`
	Header   string `json:"header"`
	Pass     string `json:"pass,omitempty"`
	Function string `json:"function,omitempty"`
}

type streamID struct{ variant, phase string }

type stream struct {
	path    string
	dialect string
	spec    streamSpec
	events  []Event

	mu      sync.Mutex
	text    string   // immutable after successful inflation and verification
	renames []Rename // computed once from text, nil until then
}

type profile struct {
	path   string
	mu     sync.Mutex
	value  interface{} // immutable JSON tree, never lent to a caller
	digest string
}

type initialModule struct {
	path string
	// want is the manifest's digest of the uncompressed module, when it has one.
	want         string
	mu           sync.Mutex
	text, digest string
}

type Archive struct {
	dir              string
	label            Label
	manifestSHA      string
	manifestPath     string
	format           string    // Format, or "picocalc-row-ir" for the original ticket layout
	manifest         *Manifest // nil for the original layout
	remarks          map[streamID]*remarkFile
	summaries        sync.Map // summaryKey -> *summaryEntry
	initialModules   map[string]*initialModule
	moduleLoads      atomic.Uint64
	streams          map[streamID]*stream
	order            []streamID
	variants         []string
	profiles         map[string]*profile
	files            map[fileID]*plainFile
	streamInflations atomic.Uint64
	inflatedBytes    atomic.Uint64
	textReads        atomic.Uint64
	profileReads     atomic.Uint64
	profileLoads     atomic.Uint64
	fileLoads        atomic.Uint64
	fileBytes        atomic.Uint64
}

// Open reads the manifest and validates the indexes. Event bodies are inflated,
// checked against the manifest digest and cross-checked with the index upon the
// first Text call for each stream, or all at once by Verify. Until then, Events
// and their Refs repeat what the index and manifest claim. No filesystem paths
// come from query code.
//
// dir is a capture directory (manifest.json with format trace-repl-capture/v1),
// the manifest.json itself, or a PicoCalc ROW-IR ticket directory.
func Open(dir string) (*Archive, error) {
	if st, err := os.Stat(dir); err == nil && !st.IsDir() && filepath.Base(dir) == "manifest.json" {
		dir = filepath.Dir(dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "manifest.json")); err == nil {
		return openCapture(dir)
	}
	if _, err := os.Stat(filepath.Join(dir, "various", "llvm-pipeline", "manifest.json")); err == nil {
		return openTicket(dir)
	}
	return nil, errors.Errorf("open archive %s: expected a capture (manifest.json, written by trace-repl capture) or a PicoCalc ROW-IR ticket (various/llvm-pipeline/manifest.json)", dir)
}

func newArchive(dir string, manifest []byte, manifestPath, format string) (*Archive, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, errors.Wrap(err, "resolve archive directory")
	}
	sum := sha256.Sum256(manifest)
	return &Archive{dir: abs, manifestSHA: hex.EncodeToString(sum[:]), manifestPath: manifestPath, format: format,
		streams: make(map[streamID]*stream), profiles: make(map[string]*profile), initialModules: make(map[string]*initialModule),
		remarks: make(map[streamID]*remarkFile)}, nil
}

// openTicket reads the original layout: a docmgr ticket whose
// various/llvm-pipeline holds <variant>-{middle,backend}.{log,index.json}.gz,
// <variant>-raw.ll.gz and a manifest {variant: {phase: {sha256, rawBytes, dumps}}},
// and whose various/passes holds the execution summaries.
func openTicket(dir string) (*Archive, error) {
	pipeline := filepath.Join(dir, "various", "llvm-pipeline")
	manifestPath := filepath.Join(pipeline, "manifest.json")
	manifest, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, errors.Wrap(err, "open ROW-IR ticket: expected various/llvm-pipeline/manifest.json below the ticket root")
	}
	var specs map[string]map[string]streamSpec
	if err := json.Unmarshal(manifest, &specs); err != nil {
		return nil, errors.Wrap(err, "decode stream manifest")
	}
	if len(specs) == 0 {
		return nil, errors.New("stream manifest contains no variants")
	}
	a, err := newArchive(dir, manifest, manifestPath, "picocalc-row-ir")
	if err != nil {
		return nil, err
	}
	a.label = readLabel(a.dir)
	for variant, phases := range specs {
		if !validVariant(variant) || len(phases) == 0 {
			return nil, errors.Errorf("invalid manifest variant %q or empty phase list", variant)
		}
		a.variants = append(a.variants, variant)
		a.initialModules[variant] = &initialModule{path: filepath.Join(pipeline, variant+"-raw.ll.gz")}
		for phase, spec := range phases {
			if phase != "middle" && phase != "backend" {
				return nil, errors.Errorf("unknown manifest phase %q for %s: expected middle or backend", phase, variant)
			}
			id := streamID{variant, phase}
			dialect := DialectLLVMNewPM
			if phase == "backend" {
				dialect = DialectLLVMLegacyPM
			}
			stem := filepath.Join(pipeline, variant+"-"+phase)
			s, err := openStream(stem+".log.gz", stem+".index.json.gz", dialect, id, spec)
			if err != nil {
				return nil, errors.Wrapf(err, "open %s/%s", variant, phase)
			}
			a.streams[id] = s
			a.order = append(a.order, id)
		}
	}
	a.sortStreams()
	for name, file := range map[string]string{"execution": "execution.json", "typed": "typed-counts.json", "metrics": "pass-metrics.json"} {
		a.profiles[name] = &profile{path: filepath.Join(dir, "various", "passes", file)}
	}
	return a, nil
}

// openCapture reads the format trace-repl capture writes.
func openCapture(dir string) (*Archive, error) {
	manifestPath := filepath.Join(dir, "manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		return nil, errors.Wrap(err, "read capture manifest")
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, errors.Wrap(err, "decode capture manifest")
	}
	if m.Format != Format {
		return nil, errors.Errorf("capture manifest format %q: this trace-repl reads %q", m.Format, Format)
	}
	if len(m.Variants) == 0 {
		return nil, errors.New("capture manifest contains no variants")
	}
	a, err := newArchive(dir, raw, manifestPath, Format)
	if err != nil {
		return nil, err
	}
	a.manifest = &m
	name := m.Name
	if name == "" {
		name = filepath.Base(a.dir)
	}
	a.label = Label{Ticket: name, Title: m.Title, Dir: a.dir}
	for variant, v := range m.Variants {
		// a variant's evidence is in streams (LLVM's dumps, V8's stdout), plain files (V8's log and TurboFan's
		// JSON), or both; compiler-toolkit's stages file is a plain file alone
		if !validName(variant) || v == nil || len(v.Streams)+len(v.Files) == 0 {
			return nil, errors.Errorf("invalid capture variant %q: names use a-z, 0-9, '.', '_' and '-', and a variant needs at least one stream or file", variant)
		}
		a.variants = append(a.variants, variant)
		initial, ok := v.Modules["initial"]
		if !ok {
			return nil, errors.Errorf("variant %s has no initial module", variant)
		}
		path, err := a.within(initial.Path)
		if err != nil {
			return nil, errors.Wrapf(err, "variant %s initial module", variant)
		}
		a.initialModules[variant] = &initialModule{path: path, want: strings.ToLower(initial.SHA256)}
		for phase, sm := range v.Streams {
			if !validName(phase) {
				return nil, errors.Errorf("variant %s: invalid phase name %q", variant, phase)
			}
			switch sm.Dialect {
			case DialectLLVMNewPM, DialectLLVMLegacyPM, DialectGeneric:
			default:
				return nil, errors.Errorf("variant %s phase %s: unknown dialect %q (expected %s, %s or %s)", variant, phase, sm.Dialect,
					DialectLLVMNewPM, DialectLLVMLegacyPM, DialectGeneric)
			}
			logPath, err := a.within(sm.Path)
			if err != nil {
				return nil, errors.Wrapf(err, "%s/%s stream", variant, phase)
			}
			indexPath, err := a.within(sm.Index)
			if err != nil {
				return nil, errors.Wrapf(err, "%s/%s index", variant, phase)
			}
			id := streamID{variant, phase}
			s, err := openStream(logPath, indexPath, sm.Dialect, id, streamSpec{SHA256: sm.SHA256, RawBytes: sm.RawBytes, Dumps: sm.Dumps})
			if err != nil {
				return nil, errors.Wrapf(err, "open %s/%s", variant, phase)
			}
			a.streams[id] = s
			a.order = append(a.order, id)
		}
		for phase, spec := range v.Remarks {
			path, err := a.within(spec.Path)
			if err != nil {
				return nil, errors.Wrapf(err, "%s/%s remarks", variant, phase)
			}
			a.remarks[streamID{variant, phase}] = &remarkFile{path: path, spec: spec}
		}
		if err := a.openFiles(variant, v); err != nil {
			return nil, err
		}
	}
	a.sortStreams()
	for name, spec := range m.Profiles {
		path, err := a.within(spec.Path)
		if err != nil {
			return nil, errors.Wrapf(err, "profile %s", name)
		}
		a.profiles[name] = &profile{path: path}
	}
	return a, nil
}

// within resolves a manifest path below the capture directory.
func (a *Archive) within(rel string) (string, error) {
	if rel == "" || filepath.IsAbs(rel) {
		return "", errors.Errorf("path %q must be relative to the capture", rel)
	}
	clean := filepath.Clean(filepath.FromSlash(rel))
	if clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return "", errors.Errorf("path %q leaves the capture", rel)
	}
	return filepath.Join(a.dir, clean), nil
}

func (a *Archive) sortStreams() {
	sort.Strings(a.variants)
	sort.Slice(a.order, func(i, j int) bool {
		left, right := a.order[i], a.order[j]
		if left.variant != right.variant {
			return left.variant < right.variant
		}
		if ri, rj := phaseRank(left.phase), phaseRank(right.phase); ri != rj {
			return ri < rj
		}
		return left.phase < right.phase
	})
}

func validVariant(s string) bool {
	return s != "" && strings.IndexFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-')
	}) < 0
}

func openStream(logPath, indexPath, dialect string, id streamID, spec streamSpec) (*stream, error) {
	digest, err := hex.DecodeString(spec.SHA256)
	if err != nil || len(digest) != sha256.Size || spec.RawBytes < 0 || spec.Dumps < 0 {
		return nil, errors.New("invalid sha256, rawBytes, or dumps in manifest")
	}
	spec.SHA256 = strings.ToLower(spec.SHA256)
	compressed, err := os.Open(indexPath)
	if err != nil {
		return nil, errors.Wrap(err, "open index")
	}
	defer compressed.Close()
	r, err := gzip.NewReader(compressed)
	if err != nil {
		return nil, errors.Wrap(err, "open gzipped index")
	}
	defer r.Close()
	var items []indexEntry
	dec := json.NewDecoder(r)
	if err := dec.Decode(&items); err != nil {
		return nil, errors.Wrap(err, "decode index")
	}
	if err := dec.Decode(new(interface{})); err != io.EOF {
		return nil, errors.Errorf("unexpected trailing index data or gzip error: %v", err)
	}
	if len(items) != spec.Dumps {
		return nil, errors.Errorf("index has %d dumps, manifest says %d", len(items), spec.Dumps)
	}
	s := &stream{path: logPath, dialect: dialect, spec: spec, events: make([]Event, len(items))}
	for i, item := range items {
		end := spec.RawBytes
		if i+1 < len(items) {
			end = items[i+1].Offset
		}
		if item.Offset < 0 || end <= item.Offset || end > spec.RawBytes {
			return nil, errors.Errorf("index entry %d invalid byte range [%d,%d) for %d bytes", i, item.Offset, end, spec.RawBytes)
		}
		pass, omitted, err := parsePass(dialect, item)
		if err != nil {
			return nil, errors.Wrapf(err, "index entry %d", i)
		}
		s.events[i] = Event{Variant: id.variant, Phase: id.phase, Ordinal: i, Pass: pass, Header: item.Header, Omitted: omitted,
			Function: item.Function,
			Ref:      Ref{Variant: id.variant, Phase: id.phase, StreamSHA: spec.SHA256, Ordinal: i, Start: item.Offset, End: end}}
	}
	return s, nil
}

// omittedSuffix ends the header of a pass that opt -print-changed did not print
// because it changed nothing.
const omittedSuffix = " omitted because no change"

func parsePass(dialect string, item indexEntry) (pass string, omitted bool, err error) {
	header := item.Header
	if dialect == DialectGeneric {
		if item.Pass == "" {
			return "", false, errors.Errorf("generic index entry %q names no pass", header)
		}
		return item.Pass, false, nil
	}
	name, ok := strings.CutPrefix(header, "IR Dump After ")
	if !ok {
		return "", false, errors.Errorf("unrecognized pass header %q", header)
	}
	if dialect == DialectLLVMNewPM {
		name, omitted = strings.CutSuffix(name, omittedSuffix)
		if pass, _, ok := strings.Cut(name, " on "); ok && pass != "" {
			return pass, omitted, nil
		}
	} else {
		name = strings.TrimSuffix(name, " ***:")
		left := strings.LastIndex(name, "(")
		if left >= 0 && strings.HasSuffix(name, ")") && left+1 < len(name)-1 {
			return name[left+1 : len(name)-1], false, nil
		}
	}
	return "", false, errors.Errorf("unrecognized %s pass header %q", dialect, header)
}

// Events lists occurrences in stable variant, phase (middle before backend),
// and original ordinal order. Either selector may be empty to match all.
func (a *Archive) Events(variant, phase string) ([]Event, error) {
	if variant != "" && !slices.Contains(a.variants, variant) {
		return nil, errors.Errorf("unknown variant %q; available: %s", variant, strings.Join(a.variants, ", "))
	}
	if phase != "" && !a.hasPhase(phase) {
		return nil, errors.Errorf("unknown phase %q; available: %s", phase, strings.Join(a.Phases(), ", "))
	}
	if variant != "" && phase != "" && a.streams[streamID{variant, phase}] == nil {
		return nil, errors.Errorf("missing stream %s/%s", variant, phase)
	}
	out := make([]Event, 0)
	for _, id := range a.order {
		if (variant == "" || variant == id.variant) && (phase == "" || phase == id.phase) {
			out = append(out, a.streams[id].events...)
		}
	}
	return out, nil
}

// Text returns the full indexed dump: its printed header, the IR, and whatever
// the tools wrote before the next header. In middle-end streams that tail is
// -debug-pass-manager output for the following pass ("Running pass: <next>
// on row", "Running analysis: ..."), so a text search for a pass name must
// stop at the first such line. Go string slicing here uses bytes.
func (a *Archive) Text(variant, phase string, ordinal int) (string, error) {
	s := a.streams[streamID{variant, phase}]
	if s == nil {
		return "", errors.Errorf("unknown stream %q/%q; choose a variant from %s and a phase from %s", variant, phase, strings.Join(a.variants, ", "), strings.Join(a.Phases(), ", "))
	}
	if ordinal < 0 || ordinal >= len(s.events) {
		return "", errors.Errorf("ordinal %d outside %s/%s: choose 0..%d", ordinal, variant, phase, len(s.events)-1)
	}
	text, err := a.verified(streamID{variant, phase}, s)
	if err != nil {
		return "", err
	}
	a.textReads.Add(1)
	ref := s.events[ordinal].Ref
	return text[ref.Start:ref.End], nil
}

// verified returns the stream's bytes after they have matched the manifest
// digest and every index header once. Failures are not cached.
func (a *Archive) verified(id streamID, s *stream) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.text == "" {
		data, err := s.inflate()
		if err != nil {
			return "", errors.Wrapf(err, "verify %s/%s", id.variant, id.phase)
		}
		s.text = string(data)
		a.streamInflations.Add(1)
		a.inflatedBytes.Add(uint64(len(data)))
	}
	return s.text, nil
}

// Verify inflates every stream and checks it against the manifest digest and
// its index, as the first Text call would, and checks every plain file against
// its digest, as the first File call would. A service calls it before serving
// so that each Ref or FileRef it hands out cites bytes that were actually
// checked, and so the first query does not pay for decompression. It is
// idempotent.
func (a *Archive) Verify() error {
	for _, id := range a.order {
		if _, err := a.verified(id, a.streams[id]); err != nil {
			return err
		}
	}
	return a.verifyFiles()
}

func (s *stream) inflate() ([]byte, error) {
	f, err := os.Open(s.path)
	if err != nil {
		return nil, errors.Wrap(err, "open compressed log")
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		return nil, errors.Wrap(err, "open gzip stream")
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, int64(s.spec.RawBytes)+1))
	if err != nil {
		return nil, errors.Wrap(err, "inflate stream")
	}
	if len(data) != s.spec.RawBytes {
		return nil, errors.Errorf("inflated length %d differs from manifest %d", len(data), s.spec.RawBytes)
	}
	d := sha256.Sum256(data)
	if hex.EncodeToString(d[:]) != s.spec.SHA256 {
		return nil, errors.New("inflated stream SHA-256 differs from manifest")
	}
	for _, event := range s.events {
		ref := event.Ref
		if ref.Start != 0 && data[ref.Start-1] != '\n' {
			return nil, errors.Errorf("index entry %d does not begin at a line boundary", ref.Ordinal)
		}
		line, _, _ := bytes.Cut(data[ref.Start:ref.End], []byte("\n"))
		if header, ok := HeaderOf(s.dialect, string(line)); !ok || header != event.Header {
			return nil, errors.Errorf("index header at ordinal %d differs from log at byte %d", ref.Ordinal, ref.Start)
		}
	}
	return data, nil
}

// Stats describes successful operations since Open, across all sessions.
// inflatedBytes counts retained decompressed streams and fileBytes retained
// plain files, both excluding metadata. streamInflations equals the number of
// streams whose bytes have been verified, fileLoads the number of plain files.
func (a *Archive) Stats() map[string]interface{} {
	return map[string]interface{}{
		"streamInflations": a.streamInflations.Load(), "inflatedBytes": a.inflatedBytes.Load(),
		"moduleLoads": a.moduleLoads.Load(), "textReads": a.textReads.Load(), "profileReads": a.profileReads.Load(), "profileLoads": a.profileLoads.Load(),
		"fileLoads": a.fileLoads.Load(), "fileBytes": a.fileBytes.Load(),
	}
}

// HeaderOf normalizes a dump's first line to its index header, as the
// original archiver did: LLVM headers lose their leading "; ", "# " and
// "*** " and their trailing " ***" (the machine printer's " ***:" keeps its
// colon). A generic dialect's header is the line itself.
func HeaderOf(dialect, line string) (string, bool) {
	line = strings.TrimSuffix(line, "\r")
	if dialect == DialectGeneric {
		return line, line != ""
	}
	header, ok := strings.CutPrefix(strings.TrimLeft(line, ";# "), "*** ")
	return strings.TrimSuffix(header, " ***"), ok
}

// Phases lists the phases of every stream, middle and backend first.
func (a *Archive) Phases() []string {
	var out []string
	for _, id := range a.order {
		if !slices.Contains(out, id.phase) {
			out = append(out, id.phase)
		}
	}
	sortPhases(out)
	return out
}

func (a *Archive) hasPhase(phase string) bool {
	for _, id := range a.order {
		if id.phase == phase {
			return true
		}
	}
	return false
}

// Variants lists the variant names, sorted.
func (a *Archive) Variants() []string { return slices.Clone(a.variants) }

// Format is Format for a capture, or "picocalc-row-ir" for the original
// ticket layout.
func (a *Archive) Format() string { return a.format }

// Manifest is the capture's manifest, or nil for the original ticket layout.
// Callers must not modify it.
func (a *Archive) Manifest() *Manifest { return a.manifest }

// Variant describes one variant from the capture manifest (nil for the
// original ticket layout). Callers must not modify it.
func (a *Archive) Variant(name string) *VariantManifest {
	if a.manifest == nil {
		return nil
	}
	return a.manifest.Variants[name]
}
