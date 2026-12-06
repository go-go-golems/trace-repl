// Package traceplugin is the boundary between the generic trace REPL (a
// capture, its query language, repository files, statistics and saved
// results) and optional domain mounts such as the PicoCalc workbench.
//
// A plugin is opened once per service, before it listens, from its own
// command-line settings. It then installs its globals into every session VM
// and describes itself in GET /info. A service started without a plugin has
// none of its globals: `typeof hardware === "undefined"`, not a stub.
package traceplugin

import "github.com/dop251/goja"

// Plugin adds globals to every session of a service.
type Plugin interface {
	// Name is the key of the plugin's entry in GET /info.
	Name() string
	// Install binds the plugin's globals in one session VM. It runs in the
	// session's initializer, before the VM evaluates user input.
	Install(vm *goja.Runtime) error
	// Info describes what the plugin mounted. It is called concurrently and
	// must only read state fixed when the plugin was opened.
	Info() map[string]any
}
