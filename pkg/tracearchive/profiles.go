package tracearchive

// Execution summaries (profiles) and the initial module of a variant.

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"sort"
	"strings"

	"github.com/pkg/errors"
)

func (a *Archive) loadProfile(name string) (*profile, error) {
	p := a.profiles[name]
	if p == nil {
		var names []string
		for n := range a.profiles {
			names = append(names, n)
		}
		sort.Strings(names)
		return nil, errors.Errorf("unknown profile %q; available: %s", name, strings.Join(names, ", "))
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.digest == "" {
		raw, err := os.ReadFile(p.path)
		if err != nil {
			return nil, errors.Wrapf(err, "read profile %q", name)
		}
		var value interface{}
		if err = json.Unmarshal(raw, &value); err != nil {
			return nil, errors.Wrapf(err, "decode profile %q", name)
		}
		sum := sha256.Sum256(raw)
		p.value = value
		p.digest = hex.EncodeToString(sum[:])
		a.profileLoads.Add(1)
	}
	return p, nil
}

// Profile returns private JSON data that a caller may mutate, independent of
// other sessions. A successful load parses and hashes each profile file once.
func (a *Archive) Profile(name string) (interface{}, error) {
	p, err := a.loadProfile(name)
	if err != nil {
		return nil, err
	}
	a.profileReads.Add(1)
	return cloneJSON(p.value), nil
}

// ProfileSHA returns the SHA-256 of the original file bytes for JSON citations.
func (a *Archive) ProfileSHA(name string) (string, error) {
	p, err := a.loadProfile(name)
	if err != nil {
		return "", err
	}
	return p.digest, nil
}

func cloneJSON(value interface{}) interface{} {
	switch x := value.(type) {
	case map[string]interface{}:
		m := make(map[string]interface{}, len(x))
		for k, v := range x {
			m[k] = cloneJSON(v)
		}
		return m
	case []interface{}:
		items := make([]interface{}, len(x))
		for i, v := range x {
			items[i] = cloneJSON(v)
		}
		return items
	default:
		return value
	}
}

// InitialModule returns the archived pre-optimization IR module and the digest
// of its uncompressed bytes. Its digest is calculated on first use because
// the stream manifest enumerates pass dumps, not the standalone modules.
func (a *Archive) InitialModule(variant string) (text, digest string, err error) {
	m := a.initialModules[variant]
	if m == nil {
		return "", "", errors.Errorf("unknown initial-module variant %q; available: %s", variant, strings.Join(a.variants, ", "))
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.digest != "" {
		return m.text, m.digest, nil
	}
	f, err := os.Open(m.path)
	if err != nil {
		return "", "", errors.Wrap(err, "open initial LLVM module")
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		return "", "", errors.Wrap(err, "open gzipped initial LLVM module")
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return "", "", errors.Wrap(err, "inflate initial LLVM module")
	}
	sum := sha256.Sum256(data)
	got := hex.EncodeToString(sum[:])
	if m.want != "" && got != m.want {
		return "", "", errors.Errorf("initial module of %s: SHA-256 %s differs from the manifest's %s", variant, got, m.want)
	}
	m.text = string(data)
	m.digest = got
	a.moduleLoads.Add(1)
	return m.text, m.digest, nil
}

// Module returns one of a capture variant's modules ("initial", "final" or
// "assembly"), inflated and checked against the manifest digest. It is read
// on every call and not cached.
func (a *Archive) Module(variant, kind string) (string, error) {
	v := a.Variant(variant)
	if v == nil {
		return "", errors.Errorf("variant %q has no capture manifest modules; available variants: %s", variant, strings.Join(a.variants, ", "))
	}
	spec, ok := v.Modules[kind]
	if !ok {
		var kinds []string
		for k := range v.Modules {
			kinds = append(kinds, k)
		}
		sort.Strings(kinds)
		return "", errors.Errorf("variant %s has no %q module; available: %s", variant, kind, strings.Join(kinds, ", "))
	}
	path, err := a.within(spec.Path)
	if err != nil {
		return "", err
	}
	data, err := readGzipChecked(path, spec.SHA256, spec.RawBytes)
	if err != nil {
		return "", errors.Wrapf(err, "%s module of %s", kind, variant)
	}
	return string(data), nil
}

// readGzipChecked inflates a gzip file and checks its length and SHA-256.
func readGzipChecked(path, want string, rawBytes int) ([]byte, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	r, err := gzip.NewReader(f)
	if err != nil {
		return nil, errors.Wrap(err, "open gzip stream")
	}
	defer r.Close()
	data, err := io.ReadAll(io.LimitReader(r, int64(rawBytes)+1))
	if err != nil {
		return nil, errors.Wrap(err, "inflate")
	}
	if len(data) != rawBytes {
		return nil, errors.Errorf("inflated length %d differs from manifest %d", len(data), rawBytes)
	}
	sum := sha256.Sum256(data)
	if hex.EncodeToString(sum[:]) != strings.ToLower(want) {
		return nil, errors.New("inflated SHA-256 differs from manifest")
	}
	return data, nil
}
