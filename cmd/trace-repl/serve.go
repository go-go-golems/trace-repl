package main

// serve: the workbench service, its inventory of evidence and its listener.

import (
	"context"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/ctk"
	"github.com/go-go-golems/trace-repl/pkg/llvm"
	"github.com/go-go-golems/trace-repl/pkg/picocalc"
	"github.com/go-go-golems/trace-repl/pkg/traceapi"
	"github.com/go-go-golems/trace-repl/pkg/tracearchive"
	"github.com/go-go-golems/trace-repl/pkg/tracedomain"
	"github.com/go-go-golems/trace-repl/pkg/traceplugin"
	"github.com/go-go-golems/trace-repl/pkg/tracerepl"
	"github.com/go-go-golems/trace-repl/pkg/tracerepo"
	"github.com/go-go-golems/trace-repl/pkg/traceresults"
	v8 "github.com/go-go-golems/trace-repl/pkg/v8"
	"github.com/pkg/errors"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"golang.org/x/sync/errgroup"
)

// domains are the compilers serve reads. Every session gets each domain's
// bridge methods and query files, whether or not the capture has its variants.
var domains = []tracedomain.Domain{llvm.Domain{}, v8.Domain{}, ctk.Domain{}}

func serve(ctx context.Context, cfg settings) error {
	logger := log.Logger
	service, err := newService(ctx, cfg, logger)
	if err != nil {
		return err
	}
	defer service.Close(context.Background())
	ln, err := net.Listen("tcp", cfg.Addr)
	if err != nil {
		return errors.Wrap(err, "listen")
	}
	return serveListener(ctx, ln, service, logger)
}

// newService opens the evidence once for all sessions. It verifies every
// stream before serving, so a damaged capture fails here rather than after a
// researcher has cited one of its references, and no first query pays for
// decompression. Plugins (the PicoCalc workbench) are opened only when asked
// for, and their globals are absent otherwise.
func newService(ctx context.Context, cfg settings, logger zerolog.Logger) (*tracerepl.Service, error) {
	archive, err := tracearchive.Open(cfg.Archive)
	if err != nil {
		return nil, errors.Wrap(err, "open evidence archive")
	}
	started := time.Now()
	if err := archive.Verify(); err != nil {
		return nil, errors.Wrap(err, "verify evidence archive")
	}
	stats := archive.Stats()
	logger.Info().Str("format", archive.Format()).Strs("variants", archive.Variants()).Interface("streams", stats["streamInflations"]).
		Interface("bytes", stats["inflatedBytes"]).Dur("elapsed", time.Since(started)).Msg("verified pass-dump streams against the manifest and indexes")
	var opened []tracedomain.Data
	for _, d := range domains {
		data, err := d.Open(archive)
		if err != nil {
			return nil, errors.Wrapf(err, "open the %s variants", d.Name())
		}
		opened = append(opened, data)
	}
	repo, err := openRepo(cfg)
	if err != nil {
		return nil, err
	}
	for _, m := range repo.Mounts() {
		logger.Info().Str("name", m.Name).Str("path", m.Path).Str("sha256", m.SHA256).Int("bytes", m.Bytes).Msg("mounted read-only file")
	}
	logger.Info().Str("root", repo.Root()).Str("head", repo.Head()).Msg("repository available read-only")
	var plugins []traceplugin.Plugin
	if cfg.PicoCalc || cfg.DeviceStudy != "" || cfg.SIMDStudy != "" {
		pc, err := picocalc.Open(picocalc.Config{DeviceStudy: cfg.DeviceStudy, SIMDStudy: cfg.SIMDStudy}, repo, absPath, logger)
		if err != nil {
			return nil, err
		}
		plugins = append(plugins, pc)
		logger.Info().Msg("PicoCalc plugin: compiler, rv32, hardware and simd are installed in every session")
	}
	store, err := openResults(cfg)
	if err != nil {
		return nil, err
	}
	logger.Info().Str("dir", store.Dir()).Msg("results.save writes here")
	// A record names the commit checked out when it was saved, not at startup.
	provenance := func() map[string]any {
		head := repo.Head()
		if commit, err := repo.Resolve("HEAD"); err == nil {
			head = commit
		}
		return map[string]any{"root": repo.Root(), "head": head}
	}
	maxJob := tracerepl.DefaultMaxJob
	if cfg.MaxJob != "" {
		if maxJob, err = time.ParseDuration(cfg.MaxJob); err != nil || maxJob <= 0 {
			return nil, errors.Errorf("--max-job %q: give a positive Go duration such as 10m", cfg.MaxJob)
		}
	}
	idleFor := tracerepl.DefaultIdle
	if cfg.Idle != "" {
		if idleFor, err = time.ParseDuration(cfg.Idle); err != nil || idleFor < 0 {
			return nil, errors.Errorf("--idle %q: give a Go duration such as 2h, or 0 to keep sessions", cfg.Idle)
		}
	}
	inputs := inventory{archive: archive, repo: repo, plugins: plugins}
	return tracerepl.New(ctx, func(vm *goja.Runtime) error {
		if err := traceapi.Install(vm, archive, opened...); err != nil {
			return err
		}
		if err := traceapi.InstallRepo(vm, repo); err != nil {
			return err
		}
		for _, p := range plugins {
			if err := p.Install(vm); err != nil {
				return errors.Wrapf(err, "install plugin %s", p.Name())
			}
		}
		return traceapi.InstallStats(vm)
	}, logger, tracerepl.WithInventory(inputs.describe), tracerepl.WithMaxJob(maxJob), tracerepl.WithIdle(idleFor),
		tracerepl.WithResults(store, provenance))
}

// inventory is what GET /info reports about the service's verified inputs.
// Every field is fixed at startup, so concurrent requests only read it.
type inventory struct {
	archive *tracearchive.Archive
	repo    *tracerepo.Repo
	plugins []traceplugin.Plugin
}

// openResults opens --results, or the user cache directory's
// picocalc-trace-repl/results, so saving never writes into the repository.
func openResults(cfg settings) (*traceresults.Store, error) {
	dir := cfg.Results
	if dir == "" {
		cache, err := os.UserCacheDir()
		if err != nil {
			return nil, errors.Wrap(err, "no --results directory and no user cache directory")
		}
		dir = filepath.Join(cache, "picocalc-trace-repl", "results")
	}
	store, err := traceresults.Open(dir)
	return store, errors.Wrap(err, "open --results")
}

// openRepo confines file access to --repo, or to the git work tree that
// contains the current directory (or the current directory itself outside
// any work tree), and reads every --mount now.
func openRepo(cfg settings) (*tracerepo.Repo, error) {
	root := cfg.Repo
	if root == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		if root, err = tracerepo.Discover(cwd); err != nil {
			root = cwd
		}
	}
	mounts := map[string]string{}
	for _, spec := range cfg.Mounts {
		name, file, ok := strings.Cut(spec, "=")
		if !ok || name == "" || file == "" {
			return nil, errors.Errorf("--mount %q: use NAME=PATH", spec)
		}
		if _, dup := mounts[name]; dup {
			return nil, errors.Errorf("--mount %s given twice", name)
		}
		mounts[name] = file
	}
	repo, err := tracerepo.Open(root, mounts)
	return repo, errors.Wrap(err, "open repository")
}

func (in inventory) describe() map[string]any {
	mounts := []tracerepo.MountInfo{}
	for _, m := range in.repo.Mounts() {
		mounts = append(mounts, m.Info())
	}
	label := in.archive.Label()
	info := map[string]any{
		"repo":   map[string]any{"root": in.repo.Root(), "head": in.repo.Head()},
		"mounts": mounts,
		"build":  buildInfo(),
		"archive": map[string]any{
			"path": in.archive.Dir(), "label": label, "name": label.String(), "format": in.archive.Format(),
			"manifestSHA256": in.archive.ManifestSHA256(), "variants": in.archive.Variants(), "phases": in.archive.Phases(),
			"streams": in.archive.Streams(),
		},
		"plugins":     []string{},
		"deviceStudy": nil,
		"simdStudy":   nil,
	}
	names := []string{}
	for _, p := range in.plugins {
		names = append(names, p.Name())
		pinfo := p.Info()
		info[p.Name()] = pinfo
		// The PicoCalc plugin's studies stay top-level keys, as before the plugin boundary.
		for _, k := range []string{"deviceStudy", "simdStudy", "compiler"} {
			if v, ok := pinfo[k]; ok {
				info[k] = v
			}
		}
	}
	info["plugins"] = names
	return info
}

// buildInfo reports the toolchain's VCS stamp. `go build` in a checkout
// records it; `go run` does not, and then revision is absent.
func buildInfo() map[string]any {
	out := map[string]any{"revision": nil}
	info, ok := debug.ReadBuildInfo()
	if !ok {
		return out
	}
	out["goVersion"] = info.GoVersion
	out["module"] = info.Main.Path
	for _, setting := range info.Settings {
		switch setting.Key {
		case "vcs.revision":
			out["revision"] = setting.Value
		case "vcs.time":
			out["revisionTime"] = setting.Value
		case "vcs.modified":
			out["modified"] = setting.Value == "true"
		}
	}
	return out
}

func absPath(path string) string {
	if path == "" {
		return ""
	}
	if abs, err := filepath.Abs(path); err == nil {
		return abs
	}
	return path
}

func serveListener(ctx context.Context, ln net.Listener, service *tracerepl.Service, logger zerolog.Logger) error {
	srv := &http.Server{
		Handler:           tracerepl.Handler(service, logger),
		ReadHeaderTimeout: 4 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      25 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	logger.Info().Str("addr", ln.Addr().String()).Msg("trace REPL ready")
	group, groupCtx := errgroup.WithContext(ctx)
	group.Go(func() error {
		err := srv.Serve(ln)
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	})
	group.Go(func() error {
		<-groupCtx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	})
	return group.Wait()
}
