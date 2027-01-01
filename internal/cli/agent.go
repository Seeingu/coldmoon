package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"regexp"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/internal/migrate"
	"github.com/Seeingu/coldmoon/runtime"
	"github.com/Seeingu/coldmoon/std"
)

const jsonSchemaVersion = "1"

const (
	diagCodeUsage              = "ERR_USAGE"
	diagCodeIO                 = "ERR_IO"
	diagCodeSyntax             = "ERR_SYNTAX"
	diagCodeType               = "ERR_TYPE"
	diagCodeLink               = "ERR_LINK"
	diagCodeRuntime            = "ERR_RUNTIME"
	diagCodeUnhandledRejection = "ERR_UNHANDLED_REJECTION"
	diagCodeMigrateWarning     = "ERR_MIGRATE_WARNING"
	diagCodeMigrateDiff        = "ERR_MIGRATE_DIFF"
)

// ioError preserves the source name alongside an underlying read failure so
// text mode keeps its historical formatting while JSON mode emits a structured
// ERR_IO diagnostic.
type ioError struct {
	source string
	err    error
}

func (e *ioError) Error() string {
	return fmt.Sprintf("%s: IOError: %v", e.source, e.err)
}

func (e *ioError) Unwrap() error { return e.err }

type jsonEnvelope struct {
	SchemaVersion string                `json:"schemaVersion"`
	OK            bool                  `json:"ok"`
	Mode          string                `json:"mode"`
	ExitCode      int                   `json:"exitCode"`
	Version       string                `json:"version,omitempty"`
	Source        *jsonSourceInfo       `json:"source,omitempty"`
	Result        *jsonResultValue      `json:"result,omitempty"`
	Stdout        *string               `json:"stdout,omitempty"`
	Stderr        *string               `json:"stderr,omitempty"`
	Diagnostics   []jsonDiagnostic      `json:"diagnostics,omitempty"`
	Migration     *jsonMigrationReport  `json:"migration,omitempty"`
	Check         *jsonCheckReport      `json:"check,omitempty"`
	Test          *jsonTestReport       `json:"test,omitempty"`
	Nav           *jsonNavReport        `json:"nav,omitempty"`
	EngineStats   *coldmoon.EngineStats `json:"engineStats,omitempty"`
}

type jsonSourceInfo struct {
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Syntax string `json:"syntax"`
}

type jsonResultValue struct {
	Type      string          `json:"type"`
	Formatted string          `json:"formatted"`
	Value     json.RawMessage `json:"value,omitempty"`
}

type jsonDiagnostic struct {
	Category   string    `json:"category"`
	Code       string    `json:"code"`
	ErrorName  string    `json:"errorName,omitempty"`
	Message    string    `json:"message"`
	Source     string    `json:"source,omitempty"`
	Span       *jsonSpan `json:"span,omitempty"`
	SourceLine string    `json:"sourceLine,omitempty"`
	Incomplete bool      `json:"incomplete,omitempty"`
	Hint       string    `json:"hint,omitempty"`
}

type jsonSpan struct {
	StartLine   int `json:"startLine"`
	StartColumn int `json:"startColumn"`
	EndLine     int `json:"endLine"`
	EndColumn   int `json:"endColumn"`
	StartOffset int `json:"startOffset"`
	EndOffset   int `json:"endOffset"`
}

type describeDocument struct {
	SchemaVersion string              `json:"schemaVersion"`
	Name          string              `json:"name"`
	Version       string              `json:"version"`
	Usage         []string            `json:"usage"`
	Subcommands   []describeSubcmd    `json:"subcommands,omitempty"`
	Options       []describeOption    `json:"options"`
	ExitCodes     []describeExitCode  `json:"exitCodes"`
	Language      describeLanguage    `json:"language"`
	HostGlobals   []describeGlobal    `json:"hostGlobals"`
	StdModules    []describeStdModule `json:"stdModules"`
	Diagnostics   describeDiagnostics `json:"diagnostics"`
	AgentTips     []string            `json:"agentTips"`
}

type describeSubcmd struct {
	Name        string           `json:"name"`
	Usage       string           `json:"usage"`
	Description string           `json:"description"`
	Options     []describeOption `json:"options"`
}

type describeOption struct {
	Short       string   `json:"short,omitempty"`
	Long        string   `json:"long,omitempty"`
	Arg         string   `json:"arg,omitempty"`
	Values      []string `json:"values,omitempty"`
	Description string   `json:"description"`
	Conflicts   []string `json:"conflicts,omitempty"`
}

type describeExitCode struct {
	Code    int    `json:"code"`
	Meaning string `json:"meaning"`
}

type describeLanguage struct {
	JSProfile          string              `json:"jsProfile"`
	TSProfile          string              `json:"tsProfile"`
	AutoTSExtensions   []string            `json:"autoTSExtensions"`
	ReservedKeywords   []string            `json:"reservedKeywords"`
	ContextualKeywords []string            `json:"contextualKeywords"`
	RemovedFeatures    []string            `json:"removedFeatures"`
	Divergences        []string            `json:"divergences"`
	TSExcluded         []string            `json:"tsExcluded"`
	Replacements       []describePreferred `json:"replacements"`
}

type describePreferred struct {
	Avoid string `json:"avoid"`
	Use   string `json:"use"`
}

type describeGlobal struct {
	Name        string `json:"name"`
	Description string `json:"description"`
}

type describeStdModule struct {
	Name        string `json:"name"`
	Specifier   string `json:"specifier"`
	Pure        bool   `json:"pure"`
	Capability  string `json:"capability,omitempty"`
	Description string `json:"description"`
}

type describeDiagnostics struct {
	Categories []string `json:"categories"`
	Codes      []string `json:"codes"`
}

var (
	reRemovedVar      = regexp.MustCompile(`\bvar\b`)
	reRemovedDelete   = regexp.MustCompile(`\bdelete\b`)
	reRemovedIn       = regexp.MustCompile(`\bin\b`)
	reRemovedDo       = regexp.MustCompile(`\bdo\b`)
	reRemovedWith     = regexp.MustCompile(`\bwith\b`)
	reRemovedVoid     = regexp.MustCompile(`\bvoid\b`)
	reRemovedDebugger = regexp.MustCompile(`\bdebugger\b`)
	reTSAnnotation    = regexp.MustCompile(`\b(?:interface|type)\s+[A-Za-z_$]|\b(?:const\s+)?enum\s+[A-Za-z_$]|:\s*(?:string|number|boolean|unknown|never|void|any|bigint|symbol)\b|\bsatisfies\b|\bas\s+const\b`)
)

func writeJSON(writer io.Writer, payload any) {
	encoder := json.NewEncoder(writer)
	encoder.SetEscapeHTML(false)
	_ = encoder.Encode(payload)
}

func makeJSONSourceInfo(source coldmoon.Source) *jsonSourceInfo {
	kind := "script"
	if source.Kind == coldmoon.SourceModule {
		kind = "module"
	}
	syntax := "js"
	if source.Syntax == coldmoon.SyntaxTS {
		syntax = "ts"
	}
	return &jsonSourceInfo{
		Name:   source.Name,
		Kind:   kind,
		Syntax: syntax,
	}
}

func makeJSONResultValue(value coldmoon.Value) *jsonResultValue {
	if value == nil || value == coldmoon.UndefinedValue {
		return &jsonResultValue{
			Type:      "undefined",
			Formatted: "undefined",
		}
	}
	if value == coldmoon.NullValue {
		return &jsonResultValue{
			Type:      "null",
			Formatted: "null",
			Value:     json.RawMessage("null"),
		}
	}
	switch v := value.(type) {
	case *coldmoon.BooleanValue:
		raw := json.RawMessage("false")
		if v.Data {
			raw = json.RawMessage("true")
		}
		return &jsonResultValue{
			Type:      "boolean",
			Formatted: v.String(),
			Value:     raw,
		}
	case *coldmoon.NumberValue:
		f := float64(v.Data)
		res := &jsonResultValue{
			Type:      "number",
			Formatted: runtime.FormatValue(value),
		}
		if !math.IsNaN(f) && !math.IsInf(f, 0) {
			if f == 0 {
				f = 0
			}
			if raw, err := json.Marshal(f); err == nil {
				res.Value = raw
			}
		}
		return res
	case *coldmoon.StringValue:
		raw, _ := json.Marshal(v.Data)
		return &jsonResultValue{
			Type:      "string",
			Formatted: v.Data,
			Value:     raw,
		}
	default:
		return &jsonResultValue{
			Type:      value.TypeString(),
			Formatted: runtime.FormatValue(value),
		}
	}
}

func invocationMode(options commandOptions) string {
	switch {
	case options.check:
		return "check"
	case options.hasPrint:
		return "print"
	case options.hasEval:
		return "eval"
	default:
		return "run"
	}
}

func renderJSONUsageError(writer io.Writer, message string) int {
	writeJSON(writer, jsonEnvelope{
		SchemaVersion: jsonSchemaVersion,
		OK:            false,
		Mode:          "usage",
		ExitCode:      2,
		Diagnostics: []jsonDiagnostic{
			{
				Category:  "usage",
				Code:      diagCodeUsage,
				ErrorName: "UsageError",
				Message:   message,
				Hint:      "Run 'coldmoon --describe' or 'coldmoon --help' to inspect valid options.",
			},
		},
	})
	return 2
}

func ioJSONDiagnostic(err error) jsonDiagnostic {
	var ioErr *ioError
	if errors.As(err, &ioErr) {
		hint := "Check that the file path exists and is readable."
		if ioErr.source == "<stdin>" {
			hint = "Verify that stdin is readable and not closed prematurely."
		}
		return jsonDiagnostic{
			Category:  "io",
			Code:      diagCodeIO,
			ErrorName: "IOError",
			Message:   ioErr.err.Error(),
			Source:    ioErr.source,
			Hint:      hint,
		}
	}
	return jsonDiagnostic{
		Category:  "io",
		Code:      diagCodeIO,
		ErrorName: "IOError",
		Message:   err.Error(),
		Hint:      "Check that the input source exists and is readable.",
	}
}

func fromColdmoonError(err error, source coldmoon.Source) jsonDiagnostic {
	var diagnostic *coldmoon.Diagnostic
	if errors.As(err, &diagnostic) {
		return fromColdmoonDiagnostic(diagnostic, source.Syntax)
	}
	return jsonDiagnostic{
		Category:  "runtime",
		Code:      diagCodeRuntime,
		ErrorName: "Error",
		Message:   err.Error(),
		Source:    source.Name,
	}
}

func fromColdmoonDiagnostic(d *coldmoon.Diagnostic, syntax coldmoon.SyntaxMode) jsonDiagnostic {
	category := string(d.Category)
	if category == "" {
		category = string(coldmoon.DiagnosticRuntime)
	}
	code := diagnosticCodeForCategory(d.Category)
	out := jsonDiagnostic{
		Category:   category,
		Code:       code,
		ErrorName:  d.ErrorName,
		Message:    d.Message,
		Source:     d.SourceName,
		SourceLine: d.SourceLine,
		Incomplete: d.Incomplete,
	}
	if d.Span != nil {
		out.Span = &jsonSpan{
			StartLine:   d.Span.Start.Line,
			StartColumn: d.Span.Start.Column,
			EndLine:     d.Span.End.Line,
			EndColumn:   d.Span.End.Column,
			StartOffset: d.Span.Start.Offset,
			EndOffset:   d.Span.End.Offset,
		}
	}
	out.Hint = diagnosticHint(out, syntax)
	return out
}

func renderJSONDiagnosticText(writer io.Writer, d jsonDiagnostic) {
	if d.Span != nil {
		fmt.Fprintf(writer, "%s:%d:%d: %s: %s\n", d.Source, d.Span.StartLine, d.Span.StartColumn, d.ErrorName, d.Message)
		if d.SourceLine != "" {
			lineLabel := fmt.Sprintf("%d", d.Span.StartLine)
			fmt.Fprintf(writer, "  %s | %s\n", lineLabel, d.SourceLine)
			indent := strings.Repeat(" ", len(lineLabel)+3)
			caretPadding := strings.Repeat(" ", max(d.Span.StartColumn-1, 0))
			fmt.Fprintf(writer, "%s| %s^\n", indent, caretPadding)
		}
	} else if d.Source != "" {
		fmt.Fprintf(writer, "%s: %s: %s\n", d.Source, d.ErrorName, d.Message)
	} else if d.ErrorName != "" {
		fmt.Fprintf(writer, "%s: %s\n", d.ErrorName, d.Message)
	} else {
		fmt.Fprintln(writer, d.Message)
	}
	if d.Hint != "" {
		fmt.Fprintf(writer, "  hint: %s\n", d.Hint)
	}
}

func migrateParseErrorHint(pe *migrate.ParseError) string {
	if pe == nil {
		return "Check the input JavaScript syntax at the reported location."
	}
	msgLower := strings.ToLower(pe.Message)
	line := pe.SourceLine
	switch {
	case reTSAnnotation.MatchString(line):
		return "Input appears to contain TypeScript syntax; run .ts/.mts files directly with 'coldmoon' or pass '--ts' instead of 'coldmoon migrate'."
	case strings.Contains(msgLower, "import") || strings.Contains(msgLower, "export"):
		return "Pass '--input-type module' when migrating ES modules read from stdin or .cjs files."
	default:
		return "Fix the standard JavaScript syntax error at the reported line and column, then re-run 'coldmoon migrate --check'."
	}
}

func fromUnhandledRejections(sourceName string, rejections []unhandledRejection) []jsonDiagnostic {
	out := make([]jsonDiagnostic, 0, len(rejections))
	for _, rej := range rejections {
		diag := jsonDiagnostic{
			Category:  "unhandled_rejection",
			Code:      diagCodeUnhandledRejection,
			ErrorName: rej.ErrorName,
			Message:   rej.Message,
			Source:    sourceName,
		}
		diag.Hint = "Attach a .catch(...) handler or await the promise inside a try/catch block."
		out = append(out, diag)
	}
	return out
}

func diagnosticCodeForCategory(category coldmoon.DiagnosticCategory) string {
	switch category {
	case coldmoon.DiagnosticSyntax:
		return diagCodeSyntax
	case coldmoon.DiagnosticType:
		return diagCodeType
	case coldmoon.DiagnosticLink:
		return diagCodeLink
	default:
		return diagCodeRuntime
	}
}

func diagnosticHint(d jsonDiagnostic, syntax coldmoon.SyntaxMode) string {
	msg := d.Message
	msgLower := strings.ToLower(msg)
	line := d.SourceLine

	switch d.Category {
	case string(coldmoon.DiagnosticSyntax):
		switch {
		case strings.Contains(msg, "'=='") || strings.Contains(msgLower, "loose equality"):
			return "Coldmoon disables loose equality; replace '==' with '==='."
		case strings.Contains(msg, "'!='") || strings.Contains(msgLower, "loose inequality"):
			return "Coldmoon disables loose inequality; replace '!=' with '!=='."
		case strings.Contains(msg, "runtime 'namespace'"):
			return "Runtime namespace blocks are excluded; use ES module import/export instead."
		case strings.Contains(msg, "import = require") || strings.Contains(msg, "export =") || strings.Contains(msg, "export as namespace"):
			return "CommonJS import/export syntax is excluded; use ES module import/export instead."
		case strings.Contains(msgLower, "parameter propert"):
			return "Constructor parameter properties are excluded; declare class fields explicitly."
		case strings.Contains(msgLower, "prefix") && strings.Contains(msgLower, "cast"):
			return "Legacy prefix casts (<Type>expr) are excluded; use 'expr as Type' instead."
		case syntax == coldmoon.SyntaxJS && reTSAnnotation.MatchString(line):
			return "Pass --ts or use a .ts/.mts file extension to enable TypeScript mode."
		case reRemovedVar.MatchString(line):
			return "Coldmoon removes 'var'; use block-scoped 'let' or 'const' instead."
		case reRemovedDelete.MatchString(line):
			return "Coldmoon removes unary 'delete'; use Reflect.deleteProperty(obj, key) instead."
		case reRemovedIn.MatchString(line):
			return "Coldmoon removes 'in' and 'for...in'; use Reflect.has(obj, key), Object.hasOwn(obj, key), or for...of with Object.keys()/entries()."
		case reRemovedDo.MatchString(line):
			return "Coldmoon removes 'do...while'; use 'while' or 'for'."
		case reRemovedWith.MatchString(line):
			return "Coldmoon removes 'with'; reference properties explicitly."
		case reRemovedVoid.MatchString(line):
			return "Coldmoon removes unary 'void'; use 'undefined' directly."
		case reRemovedDebugger.MatchString(line):
			return "Coldmoon removes 'debugger'; remove the statement."
		}
	case string(coldmoon.DiagnosticType):
		if strings.Contains(msgLower, "type-only") || strings.Contains(msgLower, "verbatim") || strings.Contains(msgLower, "import type") {
			return "Use 'import type', 'export type', or inline 'type' modifiers for type-only bindings (verbatimModuleSyntax is always enabled)."
		}
		return "Run 'coldmoon --check --json <file>' to inspect all static type diagnostics before execution."
	case string(coldmoon.DiagnosticLink):
		return "Use a built-in 'std:*' module specifier (run 'coldmoon --describe' to list them) or explicit ESM file extensions (.ts, .mts, .js, .mjs) and verify exported binding names."
	case string(coldmoon.DiagnosticRuntime):
		if d.ErrorName == "ReferenceError" {
			for _, unavailable := range []string{"require", "module", "exports", "fetch", "Buffer", "setInterval", "eval", "arguments"} {
				if strings.Contains(msg, unavailable) {
					switch unavailable {
					case "eval":
						return "Coldmoon removes 'eval'; avoid dynamic string evaluation."
					case "arguments":
						return "Coldmoon removes the magic 'arguments' object; use rest parameters (...args)."
					case "require", "module", "exports":
						return "CommonJS globals are not provided; use ES module import/export."
					case "fetch":
						return "'fetch' is not a global; import { get, post, request } from \"std:http\" instead."
					case "Buffer":
						return "'Buffer' is not a global; import { Buffer } from \"std:io\" or helpers from \"std:bytes\" instead."
					default:
						return fmt.Sprintf("'%s' is not provided by Coldmoon's terminal host; run 'coldmoon --describe' to see available hostGlobals and stdModules.", unavailable)
					}
				}
			}
		}
	}
	return ""
}

func buildDescribeDocument(version string) describeDocument {
	return describeDocument{
		SchemaVersion: jsonSchemaVersion,
		Name:          "coldmoon",
		Version:       version,
		Usage: []string{
			"coldmoon [options] [file|-] [arguments...]",
			"coldmoon -e <code> [arguments...]",
			"coldmoon -p <code> [arguments...]",
			"coldmoon check [options] [path...]",
			"coldmoon test [options] [path...]",
			"coldmoon nav <symbols|def|refs> [options] [path...]",
			"coldmoon migrate [options] [path|-]",
		},
		Subcommands: []describeSubcmd{
			{
				Name:        "check",
				Usage:       "coldmoon check [options] [path...]",
				Description: "Syntax-check JavaScript and type-check TypeScript files or directories without executing user code.",
				Options: []describeOption{
					{Long: "--input-type", Arg: "<type>", Values: []string{"script", "module"}, Description: "Override source kind as script or module."},
					{Long: "--ts", Description: "Force TypeScript syntax and type checking for all checked inputs."},
					{Long: "--json", Description: "Emit structured JSON output (mode: \"check\") to stdout."},
					{Short: "-h", Long: "--help", Description: "Show check subcommand usage."},
					{Long: "--", Description: "End option parsing; remaining tokens are paths."},
				},
			},
			{
				Name:        "test",
				Usage:       "coldmoon test [options] [path...]",
				Description: "Discover and execute *_test.{ts,mts,js,mjs} and *.test.{ts,mts,js,mjs} files using std:testing in isolated Realms.",
				Options: []describeOption{
					{Long: "--filter", Arg: "<pattern>", Description: "Run only tests matching a substring or /regex/flags pattern."},
					{Long: "--engine", Arg: "<mode>", Values: []string{"ast", "vm", "jit"}, Description: "Select execution tier for test files: jit (default), vm, or ast (spec oracle)."},
					{Long: "--json", Description: "Emit structured JSON output (mode: \"test\") to stdout."},
					{Short: "-h", Long: "--help", Description: "Show test subcommand usage."},
					{Long: "--", Description: "End option parsing; remaining tokens are paths."},
				},
			},
			{
				Name:        "nav",
				Usage:       "coldmoon nav <symbols|def|refs> [options] [path...]",
				Description: "Query symbols, definitions, and cross-file references across scoped JS/TS files without loading the whole repo.",
				Options: []describeOption{
					{Long: "--symbol", Arg: "<name>", Description: "Filter or target by symbol name."},
					{Long: "--kind", Arg: "<kind>", Description: "Filter symbols by kind (function, class, method, field, variable, parameter, interface, type, enum, enum_member, import)."},
					{Long: "--file", Arg: "<path>", Description: "Target or filter by file path."},
					{Long: "--line", Arg: "<n>", Description: "1-based line number for def/refs lookup."},
					{Long: "--column", Arg: "<n>", Description: "1-based column number for def/refs lookup."},
					{Long: "--exported", Description: "Show only exported symbols."},
					{Long: "--limit", Arg: "<n>", Description: "Maximum number of results to return (default 100)."},
					{Long: "--ts", Description: "Parse all scoped files as TypeScript."},
					{Long: "--json", Description: "Emit structured JSON output (mode: \"nav\") to stdout."},
					{Short: "-h", Long: "--help", Description: "Show nav subcommand usage."},
					{Long: "--", Description: "End option parsing; remaining tokens are paths."},
				},
			},
			{
				Name:        "migrate",
				Usage:       "coldmoon migrate [options] [path|-]",
				Description: "Migrate standard JavaScript files, directories, or stdin into Coldmoon's strict 26-keyword JavaScript subset.",
				Options: []describeOption{
					{Short: "-o", Long: "--output", Arg: "<path>", Description: "Write migrated output to a file or directory.", Conflicts: []string{"-w/--write"}},
					{Short: "-w", Long: "--write", Description: "Rewrite file(s) in place.", Conflicts: []string{"-o/--output", "-"}},
					{Long: "--check", Description: "Migrate and verify without writing output files."},
					{Long: "--fail-on-diff", Description: "With --check, fail with ERR_MIGRATE_DIFF (exit 1) when any file needs migration.", Conflicts: []string{"-w/--write", "-o/--output"}},
					{Long: "--strict", Description: "Fail with ERR_MIGRATE_WARNING (exit 1) when non-lowerable migration warnings are emitted."},
					{Long: "--no-verify", Description: "Skip post-migration Coldmoon syntax verification."},
					{Long: "--input-type", Arg: "<type>", Values: []string{"script", "module"}, Description: "Verify migrated output as script or module."},
					{Long: "--loose-equality", Arg: "<mode>", Values: []string{"helper", "strict"}, Description: "Lower == and != via an ECMAScript helper (default) or directly to === / !==."},
					{Long: "--typeof-null", Arg: "<mode>", Values: []string{"compat", "native"}, Description: "Accepted for compatibility (Coldmoon now natively matches standard JS typeof null === \"object\")."},
					{Long: "--json", Description: "Emit structured JSON output (mode: \"migrate\") to stdout."},
					{Short: "-h", Long: "--help", Description: "Show migrate subcommand usage."},
				},
			},
		},
		Options: []describeOption{
			{
				Short:       "-e",
				Long:        "--eval",
				Arg:         "<code>",
				Description: "Evaluate source text as script (or module with --input-type module).",
				Conflicts:   []string{"-p/--print"},
			},
			{
				Short:       "-p",
				Long:        "--print",
				Arg:         "<code>",
				Description: "Evaluate source text and print its result.",
				Conflicts:   []string{"-e/--eval", "--check", "--input-type module"},
			},
			{
				Short:       "-i",
				Long:        "--interactive",
				Description: "Enter the REPL after successful initial input.",
				Conflicts:   []string{"--check", "--json", "-"},
			},
			{
				Long:        "--check",
				Description: "Parse (and type-check TypeScript) without executing user code.",
				Conflicts:   []string{"-p/--print", "-i/--interactive"},
			},
			{
				Long:        "--input-type",
				Arg:         "<type>",
				Values:      []string{"script", "module"},
				Description: "Treat batch input as script or module.",
			},
			{
				Long:        "--ts",
				Description: "Enable zero-config strict TypeScript mode for inline, stdin, or REPL input.",
			},
			{
				Long:        "--engine",
				Arg:         "<mode>",
				Values:      []string{"ast", "vm", "jit"},
				Description: "Select execution tier: jit (default, Tier-2 IR/JIT with native ARM64 or portable fallback), vm (Tier-1 bytecode VM), or ast (spec oracle).",
			},
			{
				Long:        "--dump-bytecode",
				Description: "Dump compiled Tier-1 bytecode listings when running with --engine vm or --engine jit.",
			},
			{
				Long:        "--dump-ir",
				Description: "Dump Tier-2 micro-IR snapshots across optimization passes when running with --engine jit.",
			},
			{
				Long:        "--jit-stats",
				Description: "Report VM/JIT compilation, call, deoptimization, and inline-cache counters.",
			},
			{
				Long:        "--json",
				Description: "Emit a single structured JSON envelope to stdout (schemaVersion \"1\").",
				Conflicts:   []string{"-i/--interactive"},
			},
			{
				Long:        "--describe",
				Description: "Emit machine-readable CLI and language-profile metadata as JSON.",
			},
			{
				Short:       "-h",
				Long:        "--help",
				Description: "Show human-readable usage text.",
			},
			{
				Short:       "-v",
				Long:        "--version",
				Description: "Show version information (structured when combined with --json).",
			},
			{
				Long:        "--",
				Description: "End option parsing; remaining tokens are passed as file/program arguments.",
			},
		},
		ExitCodes: []describeExitCode{
			{Code: 0, Meaning: "success, --help, --version, or --describe"},
			{Code: 1, Meaning: "syntax, type, I/O, module link, runtime, or unhandled promise rejection failure"},
			{Code: 2, Meaning: "invalid CLI arguments or incompatible option combination"},
		},
		Language: describeLanguage{
			JSProfile:        "experimental minimal-keyword strict TS/JS subset (valid Coldmoon programs are valid standard TS)",
			TSProfile:        "zero-config strict TypeScript subset (no tsconfig.json, verbatimModuleSyntax always on, no custom language features)",
			AutoTSExtensions: []string{".ts", ".mts"},
			ReservedKeywords: coldmoon.ReservedKeywords(),
			ContextualKeywords: []string{
				"async", "from", "as", "of",
			},
			RemovedFeatures: []string{
				"var", "with", "void", "debugger", "do", "delete", "in", "for...in",
				"==", "!=", "eval", "arguments", "sloppy mode",
				"Function.prototype.caller", "Function.prototype.arguments",
				"legacy octal escapes", "Annex B __defineGetter__/__defineSetter__/__lookupGetter__/__lookupSetter__",
				"object literal __proto__ mutation",
			},
			Divergences: []string{
				"strict subset of standard TypeScript: valid Coldmoon programs run identically under standard TS/Node (typeof null === \"object\")",
				"standard strict-mode reserved words (extends, catch, finally, static, yield, implements, interface, package, private, protected, public) remain forbidden as ordinary identifiers",
				"global undefined, NaN, and Infinity are non-writable and non-configurable",
				"strict equality only (=== and !==); == and != are parse errors",
				"relative imports in files resolve from the file directory; inline/stdin modules resolve from cwd",
				"TypeScript .js/.mjs import specifiers fall back to sibling .ts/.mts when the .js/.mjs file is absent",
			},
			TSExcluded: []string{
				"tsconfig.json",
				"runtime namespace blocks",
				"CommonJS import = require(...) and export =",
				"legacy prefix casts <Type>expr",
				"constructor parameter properties",
			},
			Replacements: []describePreferred{
				{Avoid: "var", Use: "let / const"},
				{Avoid: "== / !=", Use: "=== / !=="},
				{Avoid: "delete obj.k", Use: "Reflect.deleteProperty(obj, k)"},
				{Avoid: "k in obj", Use: "Reflect.has(obj, k) or Object.hasOwn(obj, k)"},
				{Avoid: "for (k in obj)", Use: "for (const k of Object.keys(obj))"},
				{Avoid: "do { ... } while (cond)", Use: "while / for"},
				{Avoid: "arguments", Use: "...args"},
				{Avoid: "<Type>expr", Use: "expr as Type"},
			},
		},
		HostGlobals: []describeGlobal{
			{Name: "console", Description: "Stateful WHATWG-style console (log, info, debug, warn, error, assert, count, countReset, group, groupCollapsed, groupEnd, time, timeLog, timeEnd, clear, trace, dir, dirxml, table)."},
			{Name: "process.argv", Description: "Mutable JavaScript Array of invocation arguments. No other Node.js process API is exposed."},
			{Name: "setTimeout", Description: "Schedule a callback on the Agent scheduler (clamped to [0, 2^31-1] ms)."},
			{Name: "clearTimeout", Description: "Cancel a pending timer by id."},
			{Name: "assert", Description: "Non-standard helper that throws an Error when the condition is falsy."},
			{Name: "assertEqual", Description: "Non-standard helper that throws an Error when two values are not strictly equal (===)."},
			{Name: "print", Description: "Non-standard helper that writes formatted values to stdout."},
		},
		StdModules: buildDescribeStdModules(),
		Diagnostics: describeDiagnostics{
			Categories: []string{"usage", "io", "syntax", "type", "link", "runtime", "unhandled_rejection", "migrate"},
			Codes: []string{
				diagCodeUsage,
				diagCodeIO,
				diagCodeSyntax,
				diagCodeType,
				diagCodeLink,
				diagCodeRuntime,
				diagCodeUnhandledRejection,
				diagCodeMigrateWarning,
				diagCodeMigrateDiff,
			},
		},
		AgentTips: []string{
			"Use --json for machine-readable output: CLI stderr stays empty and program stdout/stderr are captured inside the envelope.",
			"Use --check --json or 'coldmoon check --json [path...]' to collect all static TypeScript/JavaScript diagnostics without executing user code.",
			"Use 'coldmoon test --json [path...]' to run std:testing suites in isolated Realms with structured per-case results.",
			"Use 'coldmoon nav symbols|def|refs --json [path...]' for scoped semantic navigation with explicit scope, truncation, and in-scope diagnostics.",
			"Use 'coldmoon migrate --json --check --strict --fail-on-diff [path]' in CI to fail on files needing migration or containing non-lowerable warnings.",
			"Always place --json before the script path or -e/-p operand; tokens after the entry operand are forwarded to process.argv.",
			"Use explicit file extensions (.ts, .mts, .js, .mjs) in module imports.",
			"Import built-in utilities from 'std:*' modules (e.g. 'std:fs', 'std:path', 'std:http', 'std:result', 'std:collections', 'std:iter'); see stdModules in this document.",
		},
	}
}

func buildDescribeStdModules() []describeStdModule {
	catalog := std.Catalog()
	out := make([]describeStdModule, len(catalog))
	for i, m := range catalog {
		out[i] = describeStdModule{
			Name:        m.Name,
			Specifier:   m.Specifier,
			Pure:        m.Pure,
			Capability:  m.Capability,
			Description: m.Description,
		}
	}
	return out
}
