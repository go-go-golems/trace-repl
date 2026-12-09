package tracearchive

// Merging captures: `trace-repl capture --into DIR` writes new variants into a
// staging capture and then moves them into an existing one, so one capture can
// hold runs of several programs and compilers (a V8 run beside an LLVM one).

import (
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pkg/errors"
)

// Merge moves every variant of the capture at source into the capture at
// target, rewrites target's manifest, and verifies the result. It refuses a
// variant name target already has, a source with profiles, and a variant whose
// files do not all lie below its own directory (<variant>/...), so that moving
// that directory moves exactly its evidence. On success source is left without
// those variants. It returns the merged variants' names, sorted.
func Merge(target, source string) ([]string, error) {
	tm, traw, err := readManifest(target)
	if err != nil {
		return nil, errors.Wrap(err, "target capture")
	}
	sm, _, err := readManifest(source)
	if err != nil {
		return nil, errors.Wrap(err, "new variants")
	}
	if len(sm.Profiles) > 0 {
		return nil, errors.New("the new capture has profiles; --into merges variants only")
	}
	var names []string
	for name, v := range sm.Variants {
		if _, dup := tm.Variants[name]; dup {
			return nil, errors.Errorf("%s already has a variant %q; choose another variant name", target, name)
		}
		if _, err := os.Stat(filepath.Join(target, name)); err == nil {
			return nil, errors.Errorf("%s already has a directory %q", target, name)
		}
		for _, p := range variantPaths(v) {
			if !strings.HasPrefix(path.Clean(p), name+"/") {
				return nil, errors.Errorf("variant %s: file %q is not below %s/, so it cannot be moved with the variant", name, p, name)
			}
		}
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if err := os.Rename(filepath.Join(source, name), filepath.Join(target, name)); err != nil {
			return nil, errors.Wrapf(err, "move variant %s", name)
		}
		tm.Variants[name] = sm.Variants[name]
	}
	raw, err := json.MarshalIndent(tm, "", "  ")
	if err != nil {
		return nil, err
	}
	// Keep the previous manifest until the new one is in place.
	tmp := filepath.Join(target, ".manifest.json.new")
	if err := os.WriteFile(tmp, append(raw, '\n'), 0o644); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(target, ".manifest.json.before-merge"), traw, 0o644); err != nil {
		return nil, err
	}
	if err := os.Rename(tmp, filepath.Join(target, "manifest.json")); err != nil {
		return nil, err
	}
	merged, err := Open(target)
	if err == nil {
		err = merged.Verify()
	}
	if err != nil {
		return nil, errors.Wrapf(err, "verify the merged capture (the previous manifest is %s)", filepath.Join(target, ".manifest.json.before-merge"))
	}
	_ = os.Remove(filepath.Join(target, ".manifest.json.before-merge"))
	return names, nil
}

func readManifest(dir string) (*Manifest, []byte, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "manifest.json"))
	if err != nil {
		return nil, nil, errors.Wrap(err, "read manifest.json")
	}
	var m Manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		return nil, nil, errors.Wrap(err, "decode manifest.json")
	}
	if m.Format != Format {
		return nil, nil, errors.Errorf("manifest format %q: expected %q", m.Format, Format)
	}
	if m.Variants == nil {
		m.Variants = map[string]*VariantManifest{}
	}
	return &m, raw, nil
}

// variantPaths lists every capture-relative path a variant's manifest names.
func variantPaths(v *VariantManifest) []string {
	var out []string
	for _, f := range v.Modules {
		out = append(out, f.Path)
	}
	for _, s := range v.Streams {
		out = append(out, s.Path, s.Index)
	}
	for _, f := range v.Remarks {
		out = append(out, f.Path)
	}
	for _, f := range v.Files {
		out = append(out, f.Path)
	}
	return out
}
