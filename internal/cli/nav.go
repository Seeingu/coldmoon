package cli

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
)

const navHelpText = `coldmoon nav - query symbols, definitions, and cross-file references in scoped JS/TS files

Usage:
  coldmoon nav <symbols|def|refs> [options] [path...]

Actions:
  symbols                       List symbols matching optional filters
  def                           Resolve definition(s) by position or --symbol
  refs                          List references by position or --symbol

Options:
      --symbol <name>           Filter or target by symbol name
      --kind <kind>             Filter symbols by kind (function, class, method, field, variable, parameter, interface, type, enum, enum_member, import)
      --file <path>             Target or filter by file path
      --line <n>                1-based line number for def/refs lookup
      --column <n>              1-based column number for def/refs lookup
      --exported                Show only exported symbols
      --limit <n>               Maximum number of results to return (default 100)
      --ts                      Parse all scoped files as TypeScript
      --json                    Emit structured JSON output to stdout
  -h, --help                    Show this help
      --                        End option parsing
`

type navOptions struct {
	action     string
	symbol     string
	kind       string
	file       string
	line       int
	column     int
	exported   bool
	limit      int
	typescript bool
	jsonOutput bool
	showHelp   bool
	targets    []string
}

type jsonNavReport struct {
	Action      string                  `json:"action"`
	Scope       coldmoon.NavScope       `json:"scope"`
	HasErrors   bool                    `json:"hasErrors"`
	Symbols     []coldmoon.NavSymbol    `json:"symbols,omitempty"`
	Target      *coldmoon.NavReference  `json:"target,omitempty"`
	Definitions []coldmoon.NavSymbol    `json:"definitions,omitempty"`
	Symbol      *coldmoon.NavSymbol     `json:"symbol,omitempty"`
	References  []coldmoon.NavReference `json:"references,omitempty"`
}

func parseNavArgs(args []string) (navOptions, error) {
	opts := navOptions{limit: 100}
	if len(args) > 0 && args[0] == "--json" {
		opts.jsonOutput = true
		args = args[1:]
	}
	if len(args) > 0 && args[0] == "nav" {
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
		case arg == "--exported":
			opts.exported = true
		case arg == "--ts":
			opts.typescript = true
		case arg == "--symbol":
			if i+1 >= len(args) {
				return navOptions{}, &usageError{message: "--symbol requires a value"}
			}
			i++
			opts.symbol = args[i]
		case strings.HasPrefix(arg, "--symbol="):
			opts.symbol = strings.TrimPrefix(arg, "--symbol=")
		case arg == "--kind":
			if i+1 >= len(args) {
				return navOptions{}, &usageError{message: "--kind requires a value"}
			}
			i++
			opts.kind = args[i]
		case strings.HasPrefix(arg, "--kind="):
			opts.kind = strings.TrimPrefix(arg, "--kind=")
		case arg == "--file":
			if i+1 >= len(args) {
				return navOptions{}, &usageError{message: "--file requires a path"}
			}
			i++
			opts.file = args[i]
		case strings.HasPrefix(arg, "--file="):
			opts.file = strings.TrimPrefix(arg, "--file=")
		case arg == "--line":
			if i+1 >= len(args) {
				return navOptions{}, &usageError{message: "--line requires a positive integer"}
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				return navOptions{}, &usageError{message: "--line must be a positive integer"}
			}
			opts.line = n
		case strings.HasPrefix(arg, "--line="):
			n, err := strconv.Atoi(strings.TrimPrefix(arg, "--line="))
			if err != nil || n <= 0 {
				return navOptions{}, &usageError{message: "--line must be a positive integer"}
			}
			opts.line = n
		case arg == "--column":
			if i+1 >= len(args) {
				return navOptions{}, &usageError{message: "--column requires a positive integer"}
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				return navOptions{}, &usageError{message: "--column must be a positive integer"}
			}
			opts.column = n
		case strings.HasPrefix(arg, "--column="):
			n, err := strconv.Atoi(strings.TrimPrefix(arg, "--column="))
			if err != nil || n <= 0 {
				return navOptions{}, &usageError{message: "--column must be a positive integer"}
			}
			opts.column = n
		case arg == "--limit":
			if i+1 >= len(args) {
				return navOptions{}, &usageError{message: "--limit requires a positive integer"}
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				return navOptions{}, &usageError{message: "--limit must be a positive integer"}
			}
			opts.limit = n
		case strings.HasPrefix(arg, "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(arg, "--limit="))
			if err != nil || n <= 0 {
				return navOptions{}, &usageError{message: "--limit must be a positive integer"}
			}
			opts.limit = n
		case arg == "--":
			for _, rem := range args[i+1:] {
				if opts.action == "" {
					opts.action = rem
				} else {
					opts.targets = append(opts.targets, rem)
				}
			}
			i = len(args)
		case strings.HasPrefix(arg, "-"):
			return navOptions{}, &usageError{message: fmt.Sprintf("unknown option %q", arg)}
		default:
			if opts.action == "" {
				opts.action = arg
			} else {
				opts.targets = append(opts.targets, arg)
			}
		}
	}

	switch opts.action {
	case "symbols", "def", "refs":
	case "":
		return navOptions{}, &usageError{message: "nav requires an action: symbols, def, or refs"}
	default:
		return navOptions{}, &usageError{message: fmt.Sprintf("unknown nav action %q (expected symbols, def, or refs)", opts.action)}
	}
	if opts.action == "def" || opts.action == "refs" {
		hasPos := opts.line > 0 && opts.column > 0
		if opts.symbol == "" && !hasPos {
			return navOptions{}, &usageError{message: fmt.Sprintf("nav %s requires --symbol or --line and --column", opts.action)}
		}
	}
	return opts, nil
}

func runNav(invocation Invocation) int {
	opts, err := parseNavArgs(invocation.Argv[1:])
	if err != nil {
		if wantsSubcommandJSON(invocation.Argv[1:]) {
			return renderJSONUsageError(invocation.Stdout, err.Error())
		}
		return renderUsageError(invocation.Stderr, err.Error())
	}
	if opts.showHelp {
		fmt.Fprint(invocation.Stdout, navHelpText)
		return 0
	}

	files, collectDiags := collectFiles(invocation.Cwd, opts.targets, func(name string) bool {
		return isSourceFileExt(name, true)
	})
	if len(collectDiags) > 0 && len(files) == 0 {
		if opts.jsonOutput {
			writeJSON(invocation.Stdout, jsonEnvelope{
				SchemaVersion: jsonSchemaVersion,
				OK:            false,
				Mode:          "nav",
				ExitCode:      1,
				Diagnostics:   collectDiags,
			})
			return 1
		}
		for _, d := range collectDiags {
			renderJSONDiagnosticText(invocation.Stderr, d)
		}
		return 1
	}

	sources := make([]coldmoon.Source, 0, len(files))
	for _, p := range files {
		data, readErr := os.ReadFile(p)
		if readErr != nil {
			collectDiags = append(collectDiags, ioJSONDiagnostic(&ioError{source: p, err: readErr}))
			continue
		}
		syntax := coldmoon.SyntaxModeForPath(p)
		if opts.typescript {
			syntax = coldmoon.SyntaxTS
		}
		sources = append(sources, coldmoon.Source{
			Text:    string(data),
			Name:    p,
			BaseDir: filepath.Dir(p),
			Kind:    coldmoon.SourceModule,
			Syntax:  syntax,
		})
	}

	targetFile := ""
	if opts.file != "" {
		targetFile = absolutePath(invocation.Cwd, opts.file)
	} else if len(files) == 1 && opts.line > 0 && opts.column > 0 {
		targetFile = files[0]
	}

	realmInv := invocation
	realmInv.Stdout = io.Discard
	realmInv.Stderr = io.Discard
	realm, _ := newTerminalRealm(realmInv, []string{absolutePath(invocation.Cwd, invocation.Argv[0])})
	idx := coldmoon.BuildNavIndex(sources, realm)
	allDiags := append([]jsonDiagnostic(nil), collectDiags...)
	for _, d := range idx.Diagnostics {
		allDiags = append(allDiags, fromColdmoonDiagnostic(d, coldmoon.SyntaxModeForPath(d.SourceName)))
	}

	var report jsonNavReport
	report.Action = opts.action
	report.HasErrors = len(allDiags) > 0

	switch opts.action {
	case "symbols":
		res := idx.Symbols(coldmoon.NavSymbolsQuery{
			Query:        opts.symbol,
			Kind:         coldmoon.NavSymbolKind(opts.kind),
			File:         targetFile,
			ExportedOnly: opts.exported,
			Limit:        opts.limit,
		})
		report.Scope = res.Scope
		report.Symbols = res.Symbols
	case "def":
		res := idx.Definition(coldmoon.NavPositionQuery{
			File:   targetFile,
			Line:   opts.line,
			Column: opts.column,
			Symbol: opts.symbol,
			Limit:  opts.limit,
		})
		report.Scope = res.Scope
		report.Target = res.Target
		report.Definitions = res.Definitions
	case "refs":
		res := idx.References(coldmoon.NavPositionQuery{
			File:               targetFile,
			Line:               opts.line,
			Column:             opts.column,
			Symbol:             opts.symbol,
			IncludeDeclaration: true,
			Limit:              opts.limit,
		})
		report.Scope = res.Scope
		report.Symbol = res.Symbol
		report.References = res.References
	}

	if opts.jsonOutput {
		writeJSON(invocation.Stdout, jsonEnvelope{
			SchemaVersion: jsonSchemaVersion,
			OK:            true,
			Mode:          "nav",
			ExitCode:      0,
			Diagnostics:   allDiags,
			Nav:           &report,
		})
		return 0
	}

	switch opts.action {
	case "symbols":
		for _, s := range report.Symbols {
			label := displayPath(invocation.Cwd, s.Source)
			if s.Detail != "" {
				fmt.Fprintf(invocation.Stdout, "%s:%d:%d\t%s\t%s\t%s\n", label, s.Span.Start.Line, s.Span.Start.Column, s.Kind, s.Name, s.Detail)
			} else {
				fmt.Fprintf(invocation.Stdout, "%s:%d:%d\t%s\t%s\n", label, s.Span.Start.Line, s.Span.Start.Column, s.Kind, s.Name)
			}
		}
		fmt.Fprintf(invocation.Stdout, "scope: %d file(s), showing %d/%d symbol(s)\n", report.Scope.Files, len(report.Symbols), report.Scope.Total)
	case "def":
		for _, d := range report.Definitions {
			label := displayPath(invocation.Cwd, d.Source)
			fmt.Fprintf(invocation.Stdout, "%s:%d:%d\t%s\t%s\n", label, d.Span.Start.Line, d.Span.Start.Column, d.Kind, d.Name)
		}
		fmt.Fprintf(invocation.Stdout, "scope: %d file(s), showing %d/%d definition(s)\n", report.Scope.Files, len(report.Definitions), report.Scope.Total)
	case "refs":
		for _, r := range report.References {
			label := displayPath(invocation.Cwd, r.Source)
			fmt.Fprintf(invocation.Stdout, "%s:%d:%d\t%s\t%s\n", label, r.Span.Start.Line, r.Span.Start.Column, r.Kind, r.Name)
		}
		fmt.Fprintf(invocation.Stdout, "scope: %d file(s), showing %d/%d reference(s)\n", report.Scope.Files, len(report.References), report.Scope.Total)
	}
	for _, d := range allDiags {
		renderJSONDiagnosticText(invocation.Stderr, d)
	}
	return 0
}
