// Package cli implements Coldmoon's CLI and REPL boundary for its modernized
// strict JavaScript and zero-config TypeScript runtime.
package cli

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/runtime"
)

const helpText = `coldmoon - modernized strict JavaScript & zero-config TypeScript runtime

Usage:
  coldmoon [options] [file|-] [arguments...]
  coldmoon -e <code> [arguments...]
  coldmoon -p <code> [arguments...]
  coldmoon check [options] [path...]
  coldmoon test [options] [path...]
  coldmoon nav <symbols|def|refs> [options] [path...]
  coldmoon migrate [options] [path|-]

Subcommands:
  check                         Syntax-check JS and type-check TS files or directories
  test                          Discover and run std:testing test files in isolated Realms
  nav                           Query symbols, definitions, and references in scoped files
  migrate                       Migrate standard JavaScript to Coldmoon strict JavaScript

Options:
  -e, --eval <code>             Evaluate code
  -p, --print <code>            Evaluate code and print its result
  -i, --interactive             Enter the REPL after initial input
      --check                   Parse (and type-check TypeScript) without executing
      --input-type <type>       Treat input as script or module
      --ts                      Enable TypeScript mode for inline, stdin, or REPL input
      --engine <mode>           Execution tier: jit (default), vm, or ast (spec oracle)
      --dump-bytecode           Dump compiled Tier-1 bytecode (with --engine vm|jit)
      --dump-ir                 Dump Tier-2 micro-IR passes (with --engine jit)
      --jit-stats               Print VM/JIT execution statistics
      --json                    Emit structured JSON output to stdout
      --describe                Emit machine-readable CLI and language metadata as JSON
  -h, --help                    Show this help
  -v, --version                 Show version information
      --                        End option parsing
`

// Invocation contains the process state needed to run one CLI invocation.
// Keeping these values explicit lets command tests use the same interface as
// main without mutating process-global arguments, streams, or working state.
type Invocation struct {
	Argv       []string
	Cwd        string
	Stdin      io.Reader
	Stdout     io.Writer
	Stderr     io.Writer
	Version    string
	StdinIsTTY bool
}

// Run executes a Coldmoon command and returns its process exit code without
// terminating the caller. main is responsible for passing the result to
// os.Exit.
func subcommandName(args []string) string {
	if len(args) == 0 {
		return ""
	}
	candidate := args[0]
	if candidate == "--json" && len(args) > 1 {
		candidate = args[1]
	}
	switch candidate {
	case "migrate", "check", "test", "nav":
		return candidate
	default:
		return ""
	}
}

func Run(invocation Invocation) int {
	invocation = normalizeInvocation(invocation)
	switch subcommandName(invocation.Argv[1:]) {
	case "migrate":
		return runMigrate(invocation)
	case "check":
		return runCheck(invocation)
	case "test":
		return runTest(invocation)
	case "nav":
		return runNav(invocation)
	}
	options, err := parseOptions(invocation.Argv[1:])
	if err != nil {
		if wantsJSONOutput(invocation.Argv[1:]) {
			return renderJSONUsageError(invocation.Stdout, err.Error())
		}
		fmt.Fprintf(invocation.Stderr, "coldmoon: error: %s\n", err)
		fmt.Fprintln(invocation.Stderr, "Try 'coldmoon --help' for more information.")
		return 2
	}
	if options.describe {
		writeJSON(invocation.Stdout, buildDescribeDocument(invocation.Version))
		return 0
	}
	if options.showHelp {
		fmt.Fprint(invocation.Stdout, helpText)
		return 0
	}
	if options.showVersion {
		if options.jsonOutput {
			writeJSON(invocation.Stdout, jsonEnvelope{
				SchemaVersion: jsonSchemaVersion,
				OK:            true,
				Mode:          "version",
				ExitCode:      0,
				Version:       invocation.Version,
			})
			return 0
		}
		fmt.Fprintf(invocation.Stdout, "coldmoon %s\n", invocation.Version)
		return 0
	}

	prepared, err := prepareInput(invocation, options)
	if err != nil {
		if options.jsonOutput {
			writeJSON(invocation.Stdout, jsonEnvelope{
				SchemaVersion: jsonSchemaVersion,
				OK:            false,
				Mode:          invocationMode(options),
				ExitCode:      1,
				Diagnostics:   []jsonDiagnostic{ioJSONDiagnostic(err)},
			})
			return 1
		}
		renderError(invocation.Stderr, err)
		return 1
	}
	if !prepared.hasSource {
		if options.check {
			msg := "--check requires a file, eval source, or non-TTY stdin"
			if options.jsonOutput {
				return renderJSONUsageError(invocation.Stdout, msg)
			}
			return renderUsageError(invocation.Stderr, msg)
		}
		if options.jsonOutput {
			return renderJSONUsageError(invocation.Stdout, "--json requires a file, eval/print source, --version, --describe, or non-TTY stdin")
		}
		realm, tracker := newTerminalRealm(invocation, prepared.processArgv)
		return runREPL(invocation, realm, tracker, prepared.replSyntax)
	}

	if options.check {
		realmInvocation := invocation
		if options.jsonOutput {
			realmInvocation.Stdout = io.Discard
			realmInvocation.Stderr = io.Discard
		}
		realm, _ := newTerminalRealm(realmInvocation, prepared.processArgv)
		diags := coldmoon.CheckSourceDiagnostics(prepared.source, realm)
		if options.jsonOutput {
			jsonDiags := make([]jsonDiagnostic, 0, len(diags))
			for _, d := range diags {
				jsonDiags = append(jsonDiags, fromColdmoonDiagnostic(d, prepared.source.Syntax))
			}
			exitCode := 0
			if len(jsonDiags) > 0 {
				exitCode = 1
			}
			writeJSON(invocation.Stdout, jsonEnvelope{
				SchemaVersion: jsonSchemaVersion,
				OK:            len(jsonDiags) == 0,
				Mode:          "check",
				ExitCode:      exitCode,
				Source:        makeJSONSourceInfo(prepared.source),
				Diagnostics:   jsonDiags,
			})
			return exitCode
		}
		if len(diags) > 0 {
			for _, d := range diags {
				renderError(invocation.Stderr, d)
			}
			return 1
		}
		return 0
	}

	if options.jsonOutput {
		var progStdout bytes.Buffer
		var progStderr bytes.Buffer
		realmInvocation := invocation
		realmInvocation.Stdout = &progStdout
		realmInvocation.Stderr = &progStderr
		realm, tracker := newTerminalRealm(realmInvocation, prepared.processArgv)
		configureEngine(realm, options, &progStderr)

		var value coldmoon.Value
		if prepared.moduleIdentity != "" {
			value, err = coldmoon.EvaluateSourceWithModuleIdentity(prepared.source, prepared.moduleIdentity, realm)
		} else {
			value, err = coldmoon.EvaluateSource(prepared.source, realm)
		}

		var jsonDiags []jsonDiagnostic
		if err != nil {
			jsonDiags = append(jsonDiags, fromColdmoonError(err, prepared.source))
		}
		if rejections := tracker.takeRejections(); len(rejections) > 0 {
			jsonDiags = append(jsonDiags, fromUnhandledRejections(prepared.source.Name, rejections)...)
		}

		stdoutStr := progStdout.String()
		stderrStr := progStderr.String()
		ok := len(jsonDiags) == 0
		exitCode := 0
		if !ok {
			exitCode = 1
		}
		env := jsonEnvelope{
			SchemaVersion: jsonSchemaVersion,
			OK:            ok,
			Mode:          invocationMode(options),
			ExitCode:      exitCode,
			Source:        makeJSONSourceInfo(prepared.source),
			Stdout:        &stdoutStr,
			Stderr:        &stderrStr,
			Diagnostics:   jsonDiags,
		}
		if ok && options.hasPrint {
			env.Result = makeJSONResultValue(value)
		}
		if options.jitStats {
			stats := realm.Agent.EngineStats()
			env.EngineStats = &stats
		}
		writeJSON(invocation.Stdout, env)
		return exitCode
	}

	realm, tracker := newTerminalRealm(invocation, prepared.processArgv)
	configureEngine(realm, options, invocation.Stderr)
	var value coldmoon.Value
	if prepared.moduleIdentity != "" {
		value, err = coldmoon.EvaluateSourceWithModuleIdentity(prepared.source, prepared.moduleIdentity, realm)
	} else {
		value, err = coldmoon.EvaluateSource(prepared.source, realm)
	}
	if err != nil {
		renderError(invocation.Stderr, err)
		return 1
	}
	// The scheduler has drained by now; any still-unhandled rejection is a
	// real failure the caller should see.
	if tracker.report(invocation.Stderr, prepared.source.Name) {
		return 1
	}
	if options.hasPrint {
		fmt.Fprintln(invocation.Stdout, runtime.FormatValue(value))
	}
	if options.jitStats {
		stats := realm.Agent.EngineStats()
		fmt.Fprintf(
			invocation.Stderr,
			"[engine=%s] bc=%d fallback=%d vmCalls=%d jit=%d unboxed=%d jitCalls=%d deopts=%d icHit=%d icMiss=%d\n",
			realm.Agent.ExecutionEngine(),
			stats.BytecodeCompiled,
			stats.BytecodeFallbacks,
			stats.VMCalls,
			stats.JITCompiled,
			stats.JITUnboxedCompiled,
			stats.JITCalls,
			stats.JITDeopts,
			stats.ICHits,
			stats.ICMisses,
		)
	}
	if options.interactive {
		return runREPL(invocation, realm, tracker, prepared.replSyntax)
	}
	return 0
}

type preparedInput struct {
	source         coldmoon.Source
	moduleIdentity string
	processArgv    []string
	hasSource      bool
	replSyntax     coldmoon.SyntaxMode
}

func prepareInput(invocation Invocation, options commandOptions) (preparedInput, error) {
	executable := absolutePath(invocation.Cwd, invocation.Argv[0])
	forcedSyntax := coldmoon.SyntaxJS
	if options.typescript {
		forcedSyntax = coldmoon.SyntaxTS
	}
	if options.hasEval || options.hasPrint {
		text := options.evalCode
		if options.hasPrint {
			text = options.printCode
		}
		return preparedInput{
			source: coldmoon.Source{
				Text:    text,
				Name:    "<eval>",
				BaseDir: invocation.Cwd,
				Kind:    selectedSourceKind(options.inputType, coldmoon.SourceScript),
				Syntax:  forcedSyntax,
			},
			processArgv: append([]string{executable}, options.arguments...),
			hasSource:   true,
			replSyntax:  forcedSyntax,
		}, nil
	}
	if options.hasFile {
		path := absolutePath(invocation.Cwd, options.file)
		text, err := os.ReadFile(path)
		if err != nil {
			return preparedInput{}, &ioError{source: path, err: err}
		}
		fileSyntax := coldmoon.SyntaxModeForPath(path)
		if options.typescript {
			fileSyntax = coldmoon.SyntaxTS
		}
		return preparedInput{
			source: coldmoon.Source{
				Text:    string(text),
				Name:    path,
				BaseDir: filepath.Dir(path),
				Kind:    selectedSourceKind(options.inputType, coldmoon.SourceModule),
				Syntax:  fileSyntax,
			},
			moduleIdentity: path,
			processArgv:    append([]string{executable, path}, options.arguments...),
			hasSource:      true,
			replSyntax:     fileSyntax,
		}, nil
	}
	if options.stdin || (!invocation.StdinIsTTY && !options.interactive) {
		text, err := io.ReadAll(invocation.Stdin)
		if err != nil {
			return preparedInput{}, &ioError{source: "<stdin>", err: err}
		}
		argv := []string{executable}
		if options.stdin {
			argv = append(argv, "-")
			argv = append(argv, options.arguments...)
		}
		return preparedInput{
			source: coldmoon.Source{
				Text:    string(text),
				Name:    "<stdin>",
				BaseDir: invocation.Cwd,
				Kind:    selectedSourceKind(options.inputType, coldmoon.SourceScript),
				Syntax:  forcedSyntax,
			},
			processArgv: argv,
			hasSource:   true,
			replSyntax:  forcedSyntax,
		}, nil
	}
	return preparedInput{processArgv: []string{executable}, replSyntax: forcedSyntax}, nil
}

func selectedSourceKind(inputType string, fallback coldmoon.SourceKind) coldmoon.SourceKind {
	if inputType == "script" {
		return coldmoon.SourceScript
	}
	if inputType == "module" {
		return coldmoon.SourceModule
	}
	return fallback
}

func normalizeInvocation(invocation Invocation) Invocation {
	if len(invocation.Argv) == 0 {
		invocation.Argv = []string{"coldmoon"}
	}
	if invocation.Cwd == "" {
		invocation.Cwd = "."
	}
	if cwd, err := filepath.Abs(invocation.Cwd); err == nil {
		invocation.Cwd = cwd
	}
	if invocation.Stdin == nil {
		invocation.Stdin = strings.NewReader("")
	}
	if invocation.Stdout == nil {
		invocation.Stdout = io.Discard
	}
	if invocation.Stderr == nil {
		invocation.Stderr = io.Discard
	}
	if invocation.Version == "" {
		invocation.Version = "devel"
	}
	return invocation
}

func renderUsageError(writer io.Writer, message string) int {
	fmt.Fprintf(writer, "coldmoon: error: %s\n", message)
	fmt.Fprintln(writer, "Try 'coldmoon --help' for more information.")
	return 2
}

func renderError(writer io.Writer, err error) {
	var diagnostic *coldmoon.Diagnostic
	if !errors.As(err, &diagnostic) {
		fmt.Fprintln(writer, err)
		return
	}
	if diagnostic.Span == nil {
		if diagnostic.ErrorName == "Uncaught" {
			fmt.Fprintf(writer, "%s: Uncaught %s\n", diagnostic.SourceName, diagnostic.Message)
			return
		}
		fmt.Fprintf(writer, "%s: %s\n", diagnostic.SourceName, diagnostic.Error())
		return
	}

	line := diagnostic.Span.Start.Line
	column := diagnostic.Span.Start.Column
	fmt.Fprintf(writer, "%s:%d:%d: %s\n", diagnostic.SourceName, line, column, diagnostic.Error())
	lineLabel := strconv.Itoa(line)
	fmt.Fprintf(writer, "  %s | %s\n", lineLabel, diagnostic.SourceLine)
	indent := strings.Repeat(" ", len(lineLabel)+3)
	caretPadding := strings.Repeat(" ", max(column-1, 0))
	fmt.Fprintf(writer, "%s| %s^\n", indent, caretPadding)
}

func absolutePath(cwd, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	return filepath.Clean(filepath.Join(cwd, path))
}

func newTerminalRealm(invocation Invocation, argv []string) (*coldmoon.Realm, *rejectionTracker) {
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	tracker := newRejectionTracker()
	agent.HostHooks.HostPromiseRejectionTracker = tracker.hook
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	runtime.RegisterTerminalRuntimeWithOptions(realm, runtime.TerminalOptions{
		Stdin:  invocation.Stdin,
		Stdout: invocation.Stdout,
		Stderr: invocation.Stderr,
		Argv:   argv,
		Cwd:    invocation.Cwd,
	})
	return realm, tracker
}

func configureEngine(realm *coldmoon.Realm, options commandOptions, dumpWriter io.Writer) {
	mode := realm.Agent.ExecutionEngine()
	if options.engine != "" {
		if parsed, err := coldmoon.ParseExecutionEngine(options.engine); err == nil {
			mode = parsed
		}
	}
	cfg := coldmoon.EngineConfig{Mode: mode}
	if options.dumpBytecode {
		cfg.DumpBytecode = dumpWriter
	}
	if options.dumpIR {
		cfg.DumpIR = dumpWriter
	}
	realm.Agent.SetEngineConfig(cfg)
}
