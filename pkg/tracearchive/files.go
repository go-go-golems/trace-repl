package tracearchive

// Plain files of a capture variant (VariantManifest.Files): evidence that is
// not a stream of pass dumps, such as V8's Turbolizer JSON or its log. Each is
// gzipped, named by a key, and checked against its manifest digest before a
// session can cite it.

import (
	"slices"
	"sort"
	"strings"
	"sync"

	"github.com/pkg/errors"
)

// FileRef cites verified evidence inside a plain file: the variant, the file's
// key in VariantManifest.Files, the digest of its uncompressed bytes, and an
// entry whose meaning the file's domain defines (a line of a log, a phase of a
// Turbolizer file).
type FileRef struct {
	Variant string `json:"variant"`
	File    string `json:"file"`
	FileSHA string `json:"fileSHA"`
	Entry   int    `json:"entry"`
}

type fileID struct{ variant, name string }

type plainFile struct {
	path string
	spec FileSpec

	mu   sync.Mutex
	data []byte // immutable after successful verification
}

func (a *Archive) openFiles(variant string, v *VariantManifest) error {
	for name, spec := range v.Files {
		if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "..") {
			return errors.Errorf("variant %s: invalid file name %q", variant, name)
		}
		path, err := a.within(spec.Path)
		if err != nil {
			return errors.Wrapf(err, "variant %s file %s", variant, name)
		}
		if a.files == nil {
			a.files = map[fileID]*plainFile{}
		}
		a.files[fileID{variant, name}] = &plainFile{path: path, spec: spec}
	}
	return nil
}

// Files lists a variant's plain files by key, sorted.
func (a *Archive) Files(variant string) []string {
	var out []string
	for id := range a.files {
		if id.variant == variant {
			out = append(out, id.name)
		}
	}
	sort.Strings(out)
	return out
}

// FileSpec returns the manifest entry of a variant's plain file.
func (a *Archive) FileSpec(variant, name string) (FileSpec, bool) {
	f := a.files[fileID{variant, name}]
	if f == nil {
		return FileSpec{}, false
	}
	return f.spec, true
}

// File returns a plain file's bytes after they have matched the manifest's
// length and SHA-256. The bytes are read once, kept, and shared: callers must
// not modify them. Failures are not cached.
func (a *Archive) File(variant, name string) ([]byte, error) {
	f := a.files[fileID{variant, name}]
	if f == nil {
		return nil, errors.Errorf("variant %s has no file %q; available: %s", variant, name, strings.Join(a.Files(variant), ", "))
	}
	return a.verifiedFile(variant, name, f)
}

func (a *Archive) verifiedFile(variant, name string, f *plainFile) ([]byte, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.data == nil {
		data, err := readGzipChecked(f.path, f.spec.SHA256, f.spec.RawBytes)
		if err != nil {
			return nil, errors.Wrapf(err, "verify file %s of %s", name, variant)
		}
		f.data = data
		a.fileLoads.Add(1)
		a.fileBytes.Add(uint64(len(data)))
	}
	return f.data, nil
}

// verifyFiles checks every plain file, in a stable order.
func (a *Archive) verifyFiles() error {
	ids := make([]fileID, 0, len(a.files))
	for id := range a.files {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool {
		if ids[i].variant != ids[j].variant {
			return ids[i].variant < ids[j].variant
		}
		return ids[i].name < ids[j].name
	})
	for _, id := range ids {
		if _, err := a.verifiedFile(id.variant, id.name, a.files[id]); err != nil {
			return err
		}
	}
	return nil
}

// FileRef returns the citation of entry in a variant's plain file.
func (a *Archive) FileRef(variant, name string, entry int) (FileRef, error) {
	f := a.files[fileID{variant, name}]
	if f == nil {
		return FileRef{}, errors.Errorf("variant %s has no file %q", variant, name)
	}
	return FileRef{Variant: variant, File: name, FileSHA: strings.ToLower(f.spec.SHA256), Entry: entry}, nil
}

// Compiler is the compiler that produced a variant: VariantManifest.Compiler
// for a capture, "llvm" for every variant of the original ticket layout.
// A variant without a compiler is read as LLVM's, as every capture before
// domains was.
func (a *Archive) Compiler(variant string) string {
	if !slices.Contains(a.variants, variant) {
		return ""
	}
	if v := a.Variant(variant); v != nil && v.Compiler != "" {
		return v.Compiler
	}
	return "llvm"
}

// VariantsOf lists the variants a compiler produced, sorted.
func (a *Archive) VariantsOf(compiler string) []string {
	var out []string
	for _, v := range a.variants {
		if a.Compiler(v) == compiler {
			out = append(out, v)
		}
	}
	return out
}
