package tracearchive

// Optimization remarks: LLVM's -pass-remarks-output YAML, one record per
// decision a pass reported (inlined, vectorized, unrolled, hoisted, missed
// and why).

import (
	"bufio"
	"bytes"
	"io"
	"sort"
	"strconv"
	"strings"
	"sync"

	"github.com/pkg/errors"
	"gopkg.in/yaml.v3"
)

// Remark is one optimization remark.
type Remark struct {
	Variant string `json:"variant"`
	Phase   string `json:"phase"`
	// Index is the remark's position in its file, from 0.
	Index int `json:"index"`
	// Kind is passed, missed, analysis, analysisFPCommute, analysisAliasing or failure.
	Kind     string      `json:"kind"`
	Pass     string      `json:"pass"`
	Name     string      `json:"name"`
	Function string      `json:"function"`
	File     string      `json:"file,omitempty"`
	Line     int         `json:"line,omitempty"`
	Column   int         `json:"column,omitempty"`
	Hotness  *int64      `json:"hotness,omitempty"`
	Message  string      `json:"message"`
	Args     []RemarkArg `json:"args"`
}

// RemarkArg is one argument of a remark: a key such as String, Callee, Cost
// or VectorizationFactor, its value, and its own source location if it has one.
type RemarkArg struct {
	Key    string `json:"key"`
	Value  string `json:"value"`
	File   string `json:"file,omitempty"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"`
}

// RemarkFilter selects remarks; an empty field matches everything.
type RemarkFilter struct {
	Function string
	Kind     string
	Pass     string
	Name     string
}

func (f RemarkFilter) match(r *Remark) bool {
	return (f.Function == "" || f.Function == r.Function) && (f.Kind == "" || strings.EqualFold(f.Kind, r.Kind)) &&
		(f.Pass == "" || f.Pass == r.Pass) && (f.Name == "" || f.Name == r.Name)
}

type remarkFile struct {
	path    string
	spec    FileSpec
	once    sync.Once
	remarks []Remark
	err     error
}

var remarkKinds = map[string]string{
	"!Passed": "passed", "!Missed": "missed", "!Analysis": "analysis", "!AnalysisFPCommute": "analysisFPCommute",
	"!AnalysisAliasing": "analysisAliasing", "!Failure": "failure",
}

// RemarkPhases lists the phases of a variant that have a remarks file.
func (a *Archive) RemarkPhases(variant string) []string {
	var out []string
	for id := range a.remarks {
		if id.variant == variant {
			out = append(out, id.phase)
		}
	}
	sortPhases(out)
	return out
}

// HasRemarks reports whether any variant has a remarks file.
func (a *Archive) HasRemarks() bool { return len(a.remarks) > 0 }

// RemarkSpec describes a variant's remarks file of one phase, if it has one.
func (a *Archive) RemarkSpec(variant, phase string) (FileSpec, bool) {
	f := a.remarks[streamID{variant, phase}]
	if f == nil {
		return FileSpec{}, false
	}
	return f.spec, true
}

// Remarks returns the remarks of one variant (phase "" for all its phases)
// that match the filter, in phase and file order. The file is inflated,
// checked against the manifest digest and parsed once, on first use.
func (a *Archive) Remarks(variant, phase string, filter RemarkFilter) ([]Remark, error) {
	if !contains(a.variants, variant) {
		return nil, errors.Errorf("unknown variant %q; available: %s", variant, strings.Join(a.variants, ", "))
	}
	phases := a.RemarkPhases(variant)
	if phase != "" {
		if !contains(phases, phase) {
			return nil, errors.Errorf("variant %s has no remarks for phase %q; phases with remarks: %s", variant, phase, strings.Join(phases, ", "))
		}
		phases = []string{phase}
	}
	out := []Remark{}
	for _, p := range phases {
		f := a.remarks[streamID{variant, p}]
		f.once.Do(func() {
			data, err := readGzipChecked(f.path, f.spec.SHA256, f.spec.RawBytes)
			if err != nil {
				f.err = errors.Wrapf(err, "remarks of %s/%s", variant, p)
				return
			}
			f.remarks, f.err = ParseRemarks(bytes.NewReader(data), variant, p)
		})
		if f.err != nil {
			return nil, f.err
		}
		for i := range f.remarks {
			if filter.match(&f.remarks[i]) {
				out = append(out, f.remarks[i])
			}
		}
	}
	return out, nil
}

// ParseRemarks reads LLVM's YAML remark stream.
func ParseRemarks(r io.Reader, variant, phase string) ([]Remark, error) {
	var out []Remark
	err := splitRemarkDocuments(r, func(doc []byte) error {
		rem, err := parseRemark(doc)
		if err != nil {
			return errors.Wrapf(err, "remark %d", len(out))
		}
		rem.Variant, rem.Phase, rem.Index = variant, phase, len(out)
		out = append(out, rem)
		return nil
	})
	return out, err
}

// splitRemarkDocuments calls fn with each "--- !Kind" document of a remark
// stream (the document's bytes, including its first line).
func splitRemarkDocuments(r io.Reader, fn func(doc []byte) error) error {
	br := bufio.NewReaderSize(r, 1<<20)
	var doc []byte
	flush := func() error {
		if len(bytes.TrimSpace(doc)) == 0 {
			doc = doc[:0]
			return nil
		}
		err := fn(doc)
		doc = nil
		return err
	}
	for {
		line, err := br.ReadBytes('\n')
		if len(line) > 0 {
			if bytes.HasPrefix(line, []byte("--- ")) {
				if ferr := flush(); ferr != nil {
					return ferr
				}
			}
			if !bytes.Equal(bytes.TrimRight(line, "\r\n"), []byte("...")) {
				doc = append(doc, line...)
			}
		}
		if err == io.EOF {
			return flush()
		}
		if err != nil {
			return err
		}
	}
}

func parseRemark(doc []byte) (Remark, error) {
	var node yaml.Node
	if err := yaml.Unmarshal(doc, &node); err != nil {
		return Remark{}, err
	}
	if node.Kind == yaml.DocumentNode && len(node.Content) == 1 {
		node = *node.Content[0]
	}
	if node.Kind != yaml.MappingNode {
		return Remark{}, errors.New("a remark must be a mapping")
	}
	rem := Remark{Kind: remarkKinds[node.Tag], Args: []RemarkArg{}}
	if rem.Kind == "" {
		rem.Kind = strings.TrimPrefix(node.Tag, "!")
	}
	var msg strings.Builder
	for i := 0; i+1 < len(node.Content); i += 2 {
		key, value := node.Content[i].Value, node.Content[i+1]
		switch key {
		case "Pass":
			rem.Pass = value.Value
		case "Name":
			rem.Name = value.Value
		case "Function":
			rem.Function = value.Value
		case "DebugLoc":
			rem.File, rem.Line, rem.Column = debugLoc(value)
		case "Hotness":
			if n, err := strconv.ParseInt(value.Value, 10, 64); err == nil {
				rem.Hotness = &n
			}
		case "Args":
			for _, arg := range value.Content {
				if arg.Kind != yaml.MappingNode || len(arg.Content) < 2 {
					continue
				}
				a := RemarkArg{Key: arg.Content[0].Value, Value: arg.Content[1].Value}
				for j := 2; j+1 < len(arg.Content); j += 2 {
					if arg.Content[j].Value == "DebugLoc" {
						a.File, a.Line, a.Column = debugLoc(arg.Content[j+1])
					}
				}
				msg.WriteString(a.Value)
				rem.Args = append(rem.Args, a)
			}
		}
	}
	rem.Message = msg.String()
	return rem, nil
}

func debugLoc(n *yaml.Node) (file string, line, column int) {
	for i := 0; i+1 < len(n.Content); i += 2 {
		v := n.Content[i+1].Value
		switch n.Content[i].Value {
		case "File":
			file = v
		case "Line":
			line, _ = strconv.Atoi(v)
		case "Column":
			column, _ = strconv.Atoi(v)
		}
	}
	return file, line, column
}

// FilterRemarks copies the documents of a remark stream whose Function
// satisfies keep, and counts them. A capture of chosen functions keeps their
// remarks only: a whole-program remark file can be hundreds of megabytes.
func FilterRemarks(r io.Reader, w io.Writer, keep func(function string) bool) (kept, total int, err error) {
	err = splitRemarkDocuments(r, func(doc []byte) error {
		total++
		if keep != nil && !keep(remarkFunction(doc)) {
			return nil
		}
		kept++
		_, werr := w.Write(doc)
		return werr
	})
	return kept, total, err
}

// remarkFunction reads the top-level "Function:" value of one document
// without parsing the rest.
func remarkFunction(doc []byte) string {
	for _, line := range bytes.Split(doc, []byte("\n")) {
		if v, ok := bytes.CutPrefix(line, []byte("Function:")); ok {
			return unquoteYAMLScalar(strings.TrimSpace(string(v)))
		}
	}
	return ""
}

func unquoteYAMLScalar(s string) string {
	switch {
	case len(s) >= 2 && s[0] == '\'' && s[len(s)-1] == '\'':
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	case len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"':
		var v string
		if err := yaml.Unmarshal([]byte(s), &v); err == nil {
			return v
		}
		return s[1 : len(s)-1]
	}
	return s
}

// RemarkCount is one row of a remark tally.
type RemarkCount struct {
	Kind  string `json:"kind"`
	Pass  string `json:"pass"`
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// CountRemarks tallies remarks by kind, pass and name, most frequent first.
func CountRemarks(remarks []Remark) []RemarkCount {
	type key struct{ kind, pass, name string }
	counts := map[key]int{}
	for _, r := range remarks {
		counts[key{r.Kind, r.Pass, r.Name}]++
	}
	out := make([]RemarkCount, 0, len(counts))
	for k, n := range counts {
		out = append(out, RemarkCount{Kind: k.kind, Pass: k.pass, Name: k.name, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		if out[i].Kind != out[j].Kind {
			return out[i].Kind < out[j].Kind
		}
		if out[i].Pass != out[j].Pass {
			return out[i].Pass < out[j].Pass
		}
		return out[i].Name < out[j].Name
	})
	return out
}
