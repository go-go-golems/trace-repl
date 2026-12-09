package tracearchive

// The capture format: the manifest that `trace-repl capture` writes, and that
// any other producer (another compiler's pass dumps) can write as well.

import (
	"sort"
	"strings"
)

// Format names version 1 of the capture manifest. A directory with a
// manifest.json whose "format" is this string is a capture; a docmgr ticket
// with various/llvm-pipeline/manifest.json is the original PicoCalc layout,
// which Open still reads.
const Format = "trace-repl-capture/v1"

// Stream dialects say how a stream's index headers name passes and scopes.
const (
	// DialectLLVMNewPM is opt's -print-after-all / -print-changed output:
	// "IR Dump After <Pass> on <scope>", optionally "omitted because no change".
	DialectLLVMNewPM = "llvm-new-pm"
	// DialectLLVMLegacyPM is llc's output: "IR Dump After <Name> (<pass-id>)".
	DialectLLVMLegacyPM = "llvm-legacy-pm"
	// DialectGeneric is any other compiler's dump: every index entry carries
	// its own "pass" (and optionally "function"), and the header is the dump's
	// first line verbatim.
	DialectGeneric = "generic"
)

// Manifest is a capture's manifest.json.
type Manifest struct {
	Format   string                      `json:"format"`
	Name     string                      `json:"name,omitempty"`
	Title    string                      `json:"title,omitempty"`
	Created  string                      `json:"created,omitempty"`
	Producer map[string]any              `json:"producer,omitempty"`
	Variants map[string]*VariantManifest `json:"variants"`
	// Profiles are optional JSON files that profiles.source(name) serves.
	Profiles map[string]FileSpec `json:"profiles,omitempty"`
}

// VariantManifest is one run of one compiler on one input: a target, an
// optimization level (or another compiler's settings) and the streams of pass
// dumps and plain files it produced. Compiler names the domain that reads it.
type VariantManifest struct {
	Compiler string `json:"compiler"`
	Target   string `json:"target,omitempty"`
	Level    string `json:"level,omitempty"`
	// Functions printed; empty when every function was printed.
	Functions []string `json:"functions,omitempty"`
	// Print is the printing mode: "after-all" (every pass prints the
	// functions it ran on) or "changed" (only passes that changed them).
	Print  string            `json:"print,omitempty"`
	Inputs []InputFile       `json:"inputs,omitempty"`
	Tools  map[string]string `json:"tools,omitempty"`
	Steps  []Step            `json:"steps,omitempty"`
	// Modules: "initial" (the module given to the pipeline; required),
	// "final" (after the middle end) and "assembly" (llc's output).
	Modules map[string]FileSpec       `json:"modules"`
	Streams map[string]StreamManifest `json:"streams"`
	// Remarks are optimization-remark YAML files by phase.
	Remarks map[string]FileSpec `json:"remarks,omitempty"`
	// Files are plain gzip files that are not pass-dump streams, by key
	// (for example "turbo/turbo-point-0.json"): evidence a domain parses as a
	// whole. Absent in LLVM captures.
	Files map[string]FileSpec `json:"files,omitempty"`
}

// FileSpec names one gzip file of a capture and the digest and length of its
// uncompressed bytes. Paths are slash-separated and relative to the capture.
type FileSpec struct {
	Path     string `json:"path"`
	SHA256   string `json:"sha256"`
	RawBytes int    `json:"rawBytes"`
	// Count is the number of records for remark files.
	Count int `json:"count,omitempty"`
	// Note says how the stored bytes relate to the tool's output, when they
	// are not that output verbatim (for example remarks kept for some functions).
	Note string `json:"note,omitempty"`
}

// StreamManifest is one stream of pass dumps and its offset index.
type StreamManifest struct {
	FileSpec
	Index   string   `json:"index"`
	Dialect string   `json:"dialect"`
	Dumps   int      `json:"dumps"`
	Command []string `json:"command,omitempty"`
}

// InputFile is a source the capture compiled; only its identity is kept.
type InputFile struct {
	Path   string `json:"path"`
	SHA256 string `json:"sha256"`
	Bytes  int64  `json:"bytes"`
}

// Step is one tool invocation of a capture.
type Step struct {
	Name      string   `json:"name"`
	Command   []string `json:"command"`
	Seconds   float64  `json:"seconds"`
	MaxRSSKiB int64    `json:"maxRSSKiB,omitempty"`
	Output    string   `json:"output,omitempty"`
}

// phaseRank orders streams: LLVM's middle end, then its backend, then any
// other phase by name.
func phaseRank(phase string) int {
	switch phase {
	case "middle":
		return 0
	case "backend":
		return 1
	}
	return 2
}

func sortPhases(phases []string) {
	sort.Slice(phases, func(i, j int) bool {
		ri, rj := phaseRank(phases[i]), phaseRank(phases[j])
		if ri != rj {
			return ri < rj
		}
		return phases[i] < phases[j]
	})
}

func validName(s string) bool {
	return s != "" && strings.IndexFunc(s, func(c rune) bool {
		return !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-' || c == '.')
	}) < 0 && !strings.HasPrefix(s, ".")
}
