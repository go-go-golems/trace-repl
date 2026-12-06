// Package picocalc is the PicoCalc workbench plugin of trace-repl: the
// globals that only make sense for the PicoCalc ray-tracer studies the tool
// was first built for.
//
//   - compiler: the Typed compiler (ds-js-os compiler/typed/*.js) at a git
//     revision of the served repository, or its working tree;
//   - rv32: a native RV32IMF interpreter with the reference's interface;
//   - hardware: physical ESP32-P4 trials (--device-study, a PICOCALC-PIE-LOOPS ticket);
//   - simd: SIMD decisions joined to per-PC traces (--simd-study, p4-simd-evidence-v1 JSON).
//
// serve enables it with --picocalc, or implicitly with --device-study or
// --simd-study. Without it, none of these globals exist in a session.
package picocalc

import (
	"github.com/dop251/goja"
	"github.com/go-go-golems/trace-repl/pkg/traceapi"
	"github.com/go-go-golems/trace-repl/pkg/tracecompiler"
	"github.com/go-go-golems/trace-repl/pkg/tracehardware"
	"github.com/go-go-golems/trace-repl/pkg/traceplugin"
	"github.com/go-go-golems/trace-repl/pkg/tracerepo"
	"github.com/go-go-golems/trace-repl/pkg/tracesimd"
	"github.com/pkg/errors"
	"github.com/rs/zerolog"
)

// Config is the plugin's part of serve's settings.
type Config struct {
	// DeviceStudy is a PICOCALC-PIE-LOOPS ticket directory with measured trials.
	DeviceStudy string
	// SIMDStudy is a p4-simd-evidence-v1 JSON file.
	SIMDStudy string
}

// Plugin holds the studies and the compiler provider shared by all sessions.
type Plugin struct {
	hardware     *tracehardware.Study
	hardwarePath string
	simd         *tracesimd.Study
	simdPath     string
	compilers    *tracecompiler.Provider
}

var _ traceplugin.Plugin = (*Plugin)(nil)

// Open verifies the optional studies and prepares the compiler provider over
// the served repository. absPath makes the recorded paths absolute.
func Open(cfg Config, repo *tracerepo.Repo, absPath func(string) string, logger zerolog.Logger) (*Plugin, error) {
	if repo == nil {
		return nil, errors.New("the PicoCalc plugin needs the served repository (the ds-js-os checkout) for compiler.at")
	}
	p := &Plugin{compilers: tracecompiler.New(repo), hardwarePath: absPath(cfg.DeviceStudy), simdPath: absPath(cfg.SIMDStudy)}
	var err error
	if cfg.DeviceStudy != "" {
		if p.hardware, err = tracehardware.Open(cfg.DeviceStudy); err != nil {
			return nil, errors.Wrap(err, "open physical trial study")
		}
		meta := p.hardware.Metadata()
		logger.Info().Str("sourceSHA", meta.SourceSHA).Int("pairs", len(p.hardware.Rows())).Int("loads", len(p.hardware.Loads())).Msg("device study available")
	} else {
		logger.Info().Msg("no --device-study: hardware.* reports device timings as unavailable")
	}
	if cfg.SIMDStudy != "" {
		if p.simd, err = tracesimd.Open(cfg.SIMDStudy); err != nil {
			return nil, errors.Wrap(err, "open SIMD study")
		}
		logger.Info().Str("sha256", p.simd.SHA256()).Bool("empty", p.simd.Empty()).Int("decisions", len(p.simd.Decisions())).
			Int("traces", len(p.simd.Traces())).Msg("SIMD study verified")
	} else {
		logger.Info().Msg("no --simd-study: simd.* reports SIMD attribution as unavailable")
	}
	return p, nil
}

// Name is the plugin's /info key.
func (p *Plugin) Name() string { return "picocalc" }

// Install binds rv32, compiler, hardware and simd in one session.
func (p *Plugin) Install(vm *goja.Runtime) error {
	if err := traceapi.InstallRV32(vm); err != nil {
		return err
	}
	if err := traceapi.InstallCompiler(vm, p.compilers); err != nil {
		return err
	}
	if err := traceapi.InstallHardware(vm, p.hardware); err != nil {
		return err
	}
	return traceapi.InstallSIMD(vm, p.simd)
}

// Info reports the studies (or null) and the compiler revisions cached so far.
func (p *Plugin) Info() map[string]any {
	info := map[string]any{
		"compiler":    map[string]any{"modules": tracecompiler.Modules, "cachedCommits": p.compilers.Cached()},
		"deviceStudy": nil,
		"simdStudy":   nil,
	}
	if p.hardware != nil {
		meta := p.hardware.Metadata()
		info["deviceStudy"] = map[string]any{"path": p.hardwarePath, "sourceSHA": meta.SourceSHA, "firmwareSHA": meta.FirmwareSHA,
			"pairs": len(p.hardware.Rows()), "loads": len(p.hardware.Loads())}
	}
	if p.simd != nil {
		info["simdStudy"] = map[string]any{"path": p.simdPath, "sha256": p.simd.SHA256(), "empty": p.simd.Empty(),
			"decisions": len(p.simd.Decisions()), "traces": len(p.simd.Traces())}
	}
	return info
}
