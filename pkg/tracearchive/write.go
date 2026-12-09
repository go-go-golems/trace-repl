package tracearchive

// Writing captures: the helpers a domain's capture uses to store what a
// compiler produced in the form Open reads and Verify checks (streams with an
// offset index, plain gzip files, the manifest). The LLVM capture predates
// them and keeps its own streaming writer.

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"runtime/debug"

	"github.com/pkg/errors"
)

// IndexEntry is one entry of a stream's offset index: the byte offset of a
// dump's first line and that line as the dialect normalizes it (HeaderOf). A
// generic-dialect entry names its own pass and, optionally, its function.
type IndexEntry struct {
	Offset   int    `json:"offset"`
	Header   string `json:"header"`
	Pass     string `json:"pass,omitempty"`
	Function string `json:"function,omitempty"`
}

// WriteFile gzips data into dir/rel and describes the uncompressed bytes.
// rel is slash-separated and becomes the FileSpec's Path.
func WriteFile(dir, rel string, data []byte) (FileSpec, error) {
	if rel == "" || path.IsAbs(rel) || path.Clean(rel) != rel {
		return FileSpec{}, errors.Errorf("file path %q must be relative and clean", rel)
	}
	if err := writeGzipFile(filepath.Join(dir, filepath.FromSlash(rel)), data); err != nil {
		return FileSpec{}, err
	}
	d := sha256.Sum256(data)
	return FileSpec{Path: rel, SHA256: hex.EncodeToString(d[:]), RawBytes: len(data)}, nil
}

// WriteStream stores data as a stream at dir/<rel>.log.gz with its index at
// dir/<rel>.index.json.gz. Entries must be in increasing offset order and each
// must begin a line whose normalized form is its Header, as Verify checks.
func WriteStream(dir, rel, dialect string, data []byte, entries []IndexEntry) (StreamManifest, error) {
	sm := StreamManifest{Dialect: dialect, Dumps: len(entries)}
	last := -1
	for i, e := range entries {
		if e.Offset <= last || e.Offset >= len(data) || (e.Offset > 0 && data[e.Offset-1] != '\n') {
			return sm, errors.Errorf("stream %s: index entry %d at byte %d does not begin a new line after the previous entry", rel, i, e.Offset)
		}
		line, _, _ := bytes.Cut(data[e.Offset:], []byte("\n"))
		if header, ok := HeaderOf(dialect, string(line)); !ok || header != e.Header {
			return sm, errors.Errorf("stream %s: index entry %d's header differs from the line at byte %d", rel, i, e.Offset)
		}
		if dialect == DialectGeneric && e.Pass == "" {
			return sm, errors.Errorf("stream %s: generic index entry %d names no pass", rel, i)
		}
		last = e.Offset
	}
	if entries == nil {
		entries = []IndexEntry{}
	}
	spec, err := WriteFile(dir, rel+".log.gz", data)
	if err != nil {
		return sm, err
	}
	index, err := json.Marshal(entries)
	if err != nil {
		return sm, err
	}
	if _, err := WriteFile(dir, rel+".index.json.gz", index); err != nil {
		return sm, err
	}
	sm.FileSpec = spec
	sm.Index = rel + ".index.json.gz"
	return sm, nil
}

// WriteManifest writes dir/manifest.json.
func WriteManifest(dir string, m *Manifest) error {
	raw, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "manifest.json"), append(raw, '\n'), 0o644)
}

func writeGzipFile(dst string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	f, err := os.Create(dst)
	if err != nil {
		return err
	}
	zw, _ := gzip.NewWriterLevel(f, 6)
	if _, err := zw.Write(data); err != nil {
		_ = f.Close()
		return err
	}
	if err := zw.Close(); err != nil {
		_ = f.Close()
		return err
	}
	return f.Close()
}

// Producer describes the binary that writes a capture: the manifest's producer.
func Producer(tool string) map[string]any {
	out := map[string]any{"tool": tool}
	if info, ok := debug.ReadBuildInfo(); ok {
		out["module"] = info.Main.Path
		out["version"] = info.Main.Version
		for _, s := range info.Settings {
			if s.Key == "vcs.revision" {
				out["revision"] = s.Value
			}
		}
	}
	return out
}
