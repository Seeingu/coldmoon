package runtime

import (
	"io"
	"os"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/std"
)

// TerminalOptions supplies the process-owned resources exposed by the terminal
// host bindings and built-in `std:*` standard library modules.
type TerminalOptions struct {
	Stdin  io.Reader
	Stdout io.Writer
	Stderr io.Writer
	Argv   []string
	Cwd    string
	Env    map[string]string
	Std    *std.Options
}

// RegisterTerminalRuntime installs the terminal host bindings for realm.
func RegisterTerminalRuntime(realm *coldmoon.Realm) {
	RegisterTerminalRuntimeWithOptions(realm, TerminalOptions{
		Stdin:  os.Stdin,
		Stdout: os.Stdout,
		Stderr: os.Stderr,
		Argv:   os.Args,
	})
}

// RegisterTerminalRuntimeWithOptions installs terminal host bindings using
// resources supplied by the embedding host.
func RegisterTerminalRuntimeWithOptions(realm *coldmoon.Realm, options TerminalOptions) {
	var stdOpts std.Options
	if options.Std != nil {
		stdOpts = *options.Std
	} else {
		stdOpts = std.Options{
			Stdin:        options.Stdin,
			Stdout:       options.Stdout,
			Stderr:       options.Stderr,
			Argv:         options.Argv,
			Cwd:          options.Cwd,
			Env:          options.Env,
			Capabilities: std.FullCapabilities(),
		}
	}
	realm.Agent.HostHooks.HostLoadModule = std.NewModuleLoader(FilesystemModuleLoader{}, stdOpts)
	global := realm.GlobalObject
	console := createConsole(realm, options.Stdout, options.Stderr, nil)
	global.CreateDataProperty(coldmoon.CMString("console").ToPropertyKey(), console.ToValue())
	process := coldmoon.OrdinaryObjectCreate(realm.Agent, realm.Intrinsics.ObjectPrototype, nil)
	argvValues := make([]coldmoon.Value, len(options.Argv))
	for index, argument := range options.Argv {
		argvValues[index] = coldmoon.NewStringValue(argument)
	}
	process.CreateDataProperty(
		coldmoon.NewStringPropertyKey("argv"),
		coldmoon.CreateArrayFromList(realm.Agent, argvValues).ToValue(),
	)
	global.CreateDataProperty(coldmoon.NewStringPropertyKey("process"), process.ToValue())
	CreateSetTimeout(realm)

	// --- Non standard---
	defineAssert(realm)
	definePrint(realm, options.Stdout)
}
