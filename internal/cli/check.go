package cli

import (
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
)

const checkHelpText = `coldmoon check - syntax-check JavaScript and type-check TypeScript files or directories

Usage:
  coldmoon check [options] [path...]

Options:
      --input-type <type>       Override source kind as script or module
      --ts                      Force TypeScript syntax and type checking
      --json                    Emit structured JSON output to stdout
  -h, --help                    Show this help
      --                        End option parsing
`

type checkOptions struct {
	inputType  string
	typescript bool
	jsonOutput bool
	showHelp   bool
	targets    []string
}

type jsonCheckReport struct {
	Files        []jsonCheckedFile `json:"files"`
	CheckedFiles int               `json:"checkedFiles"`
	PassedFiles  int               `json:"passedFiles"`
	FailedFiles  int               `json:"failedFiles"`
}

type jsonCheckedFile struct {
	Source          string `json:"source"`
	Syntax          string `json:"syntax"`
	Kind            string `json:"kind"`
	OK              bool   `json:"ok"`
	DiagnosticCount int    `json:"diagnosticCount"`
}

func parseCheckArgs(args []string) (checkOptions, error) {
	var opts checkOptions
	if len(args) > 0 && args[0] == "--json" {
		opts.jsonOutput = true
		args = args[1:]
	}
	if len(args) > 0 && args[0] == "check" {
		args = args[1:]
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		switch {
		case arg == "-h" || arg == "--help":
			opts.showHelp = true
			return opts, nil
		case arg == "--json":
			opts.jsonOutput = true
		case arg == "--ts":
			opts.typescript = true
		case arg == "--input-type":
			if i+1 >= len(args) {
				return checkOptions{}, &usageError{message: "--input-type requires a value"}
			}
			i++
			if args[i] != "script" && args[i] != "module" {
				return checkOptions{}, &usageError{message: `--input-type must be "script" or "module"`}
			}
			opts.inputType = args[i]
		case strings.HasPrefix(arg, "--input-type="):
			val := strings.TrimPrefix(arg, "--input-type=")
			if val != "script" && val != "module" {
				return checkOptions{}, &usageError{message: `--input-type must be "script" or "module"`}
			}
			opts.inputType = val
		case arg == "--":
			opts.targets = append(opts.targets, args[i+1:]...)
			return opts, nil
		case arg == "-":
			opts.targets = append(opts.targets, "-")
		case strings.HasPrefix(arg, "-"):
			return checkOptions{}, &usageError{message: fmt.Sprintf("unknown option %q", arg)}
		default:
			opts.targets = append(opts.targets, arg)
		}
	}
	return opts, nil
}

func shouldSkipWalkDir(dirRoot, currentPath, name string) bool {
	if currentPath == dirRoot {
		return false
	}
	switch name {
	case ".git", "node_modules", "test262", "bin":
		return true
	}
	return strings.HasPrefix(name, ".")
}

func isSourceFileExt(name string, includeDTS bool) bool {
	lower := strings.ToLower(name)
	if !includeDTS && strings.HasSuffix(lower, ".d.ts") {
		return false
	}
	return strings.HasSuffix(lower, ".ts") ||
		strings.HasSuffix(lower, ".mts") ||
		strings.HasSuffix(lower, ".js") ||
		strings.HasSuffix(lower, ".mjs")
}

func collectFiles(cwd string, targets []string, matcher func(name string) bool) ([]string, []jsonDiagnostic) {
	if len(targets) == 0 {
		targets = []string{"."}
	}
	seen := make(map[string]bool)
	var files []string
	var diags []jsonDiagnostic
	for _, target := range targets {
		abs := absolutePath(cwd, target)
		info, err := os.Stat(abs)
		if err != nil {
			diags = append(diags, ioJSONDiagnostic(&ioError{source: abs, err: err}))
			continue
		}
		if !info.IsDir() {
			if !seen[abs] {
				seen[abs] = true
				files = append(files, abs)
			}
			continue
		}
		err = filepath.WalkDir(abs, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return walkErr
			}
			if d.IsDir() {
				if shouldSkipWalkDir(abs, path, d.Name()) {
					return filepath.SkipDir
				}
				return nil
			}
			if matcher(d.Name()) && !seen[path] {
				seen[path] = true
				files = append(files, path)
			}
			return nil
		})
		if err != nil {
			diags = append(diags, ioJSONDiagnostic(&ioError{source: abs, err: err}))
		}
	}
	sort.Strings(files)
	return files, diags
}

func runCheck(invocation Invocation) int {
	opts, err := parseCheckArgs(invocation.Argv[1:])
	if err != nil {
		if wantsSubcommandJSON(invocation.Argv[1:]) {
			return renderJSONUsageError(invocation.Stdout, err.Error())
		}
		return renderUsageError(invocation.Stderr, err.Error())
	}
	if opts.showHelp {
		fmt.Fprint(invocation.Stdout, checkHelpText)
		return 0
	}

	// Non-TTY stdin with no explicit targets checks stdin directly.
	if len(opts.targets) == 0 && !invocation.StdinIsTTY {
		opts.targets = []string{"-"}
	}

	report := &jsonCheckReport{
		Files: make([]jsonCheckedFile, 0),
	}
	var allDiags []jsonDiagnostic

	checkOne := func(src coldmoon.Source) {
		realmInv := invocation
		realmInv.Stdout = io.Discard
		realmInv.Stderr = io.Discard
		realm, _ := newTerminalRealm(realmInv, []string{absolutePath(invocation.Cwd, invocation.Argv[0])})
		diags := coldmoon.CheckSourceDiagnostics(src, realm)
		jsonDiags := make([]jsonDiagnostic, 0, len(diags))
		for _, d := range diags {
			jsonDiags = append(jsonDiags, fromColdmoonDiagnostic(d, src.Syntax))
		}
		allDiags = append(allDiags, jsonDiags...)
		syntax := "js"
		if src.Syntax == coldmoon.SyntaxTS {
			syntax = "ts"
		}
		kind := "script"
		if src.Kind == coldmoon.SourceModule {
			kind = "module"
		}
		ok := len(jsonDiags) == 0
		report.Files = append(report.Files, jsonCheckedFile{
			Source:          src.Name,
			Syntax:          syntax,
			Kind:            kind,
			OK:              ok,
			DiagnosticCount: len(jsonDiags),
		})
		report.CheckedFiles++
		if ok {
			report.PassedFiles++
		} else {
			report.FailedFiles++
		}
	}

	var fsTargets []string
	hasStdin := false
	for _, t := range opts.targets {
		if t == "-" {
			hasStdin = true
		} else {
			fsTargets = append(fsTargets, t)
		}
	}

	if hasStdin {
		data, readErr := io.ReadAll(invocation.Stdin)
		if readErr != nil {
			allDiags = append(allDiags, ioJSONDiagnostic(&ioError{source: "<stdin>", err: readErr}))
			report.CheckedFiles++
			report.FailedFiles++
		} else {
			syntax := coldmoon.SyntaxJS
			if opts.typescript {
				syntax = coldmoon.SyntaxTS
			}
			checkOne(coldmoon.Source{
				Text:    string(data),
				Name:    "<stdin>",
				BaseDir: invocation.Cwd,
				Kind:    selectedSourceKind(opts.inputType, coldmoon.SourceScript),
				Syntax:  syntax,
			})
		}
	}

	if len(fsTargets) > 0 || !hasStdin {
		files, collectDiags := collectFiles(invocation.Cwd, fsTargets, func(name string) bool {
			return isSourceFileExt(name, false)
		})
		allDiags = append(allDiags, collectDiags...)
		for _, path := range files {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				allDiags = append(allDiags, ioJSONDiagnostic(&ioError{source: path, err: readErr}))
				report.Files = append(report.Files, jsonCheckedFile{
					Source:          path,
					OK:              false,
					DiagnosticCount: 1,
				})
				report.CheckedFiles++
				report.FailedFiles++
				continue
			}
			syntax := coldmoon.SyntaxModeForPath(path)
			if opts.typescript {
				syntax = coldmoon.SyntaxTS
			}
			checkOne(coldmoon.Source{
				Text:    string(data),
				Name:    path,
				BaseDir: filepath.Dir(path),
				Kind:    selectedSourceKind(opts.inputType, coldmoon.SourceModule),
				Syntax:  syntax,
			})
		}
	}

	ok := len(allDiags) == 0 && report.FailedFiles == 0
	exitCode := 0
	if !ok {
		exitCode = 1
	}
	if opts.jsonOutput {
		writeJSON(invocation.Stdout, jsonEnvelope{
			SchemaVersion: jsonSchemaVersion,
			OK:            ok,
			Mode:          "check",
			ExitCode:      exitCode,
			Diagnostics:   allDiags,
			Check:         report,
		})
		return exitCode
	}

	for _, d := range allDiags {
		renderJSONDiagnosticText(invocation.Stderr, d)
	}
	fmt.Fprintf(invocation.Stdout, "checked %d file(s): %d passed, %d failed\n", report.CheckedFiles, report.PassedFiles, report.FailedFiles)
	return exitCode
}

func wantsSubcommandJSON(args []string) bool {
	return wantsMigrateJSON(args)
}
