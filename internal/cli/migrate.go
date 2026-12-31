package cli

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/internal/migrate"
)

const migrateHelpText = `coldmoon migrate - migrate standard JavaScript to Coldmoon strict JavaScript

Usage:
  coldmoon migrate [options] [path|-]

Options:
  -o, --output <path>           Write output to a file or directory
  -w, --write                   Rewrite file(s) in place
      --check                   Migrate and verify without writing files
      --fail-on-diff            With --check, fail (exit 1) when any file needs migration
      --strict                  Fail (exit 1) when non-lowerable warnings are emitted
      --no-verify               Skip post-migration Coldmoon syntax verification
      --input-type <type>       Verify output as script or module
      --loose-equality <mode>   How to lower == and !=: helper (default) or strict
      --typeof-null <mode>      How to handle typeof null: compat (default) or native
      --json                    Emit structured JSON output to stdout
  -h, --help                    Show this help
`

type migrateOptions struct {
	output        string
	writeInPlace  bool
	check         bool
	failOnDiff    bool
	strict        bool
	noVerify      bool
	inputType     string
	looseEquality migrate.LooseEqualityMode
	typeofNull    migrate.TypeofNullMode
	jsonOutput    bool
	showHelp      bool
	target        string
	hasTarget     bool
	stdin         bool
}

type jsonMigrationReport struct {
	Files        []jsonMigratedFile `json:"files"`
	Totals       migrate.Stats      `json:"totals"`
	Warnings     []migrate.Warning  `json:"warnings,omitempty"`
	Verified     bool               `json:"verified"`
	CheckOnly    bool               `json:"checkOnly,omitempty"`
	ChangedFiles int                `json:"changedFiles"`
	WarningCount int                `json:"warningCount"`
	Output       *string            `json:"output,omitempty"`
}

type jsonMigratedFile struct {
	Source   string        `json:"source"`
	Output   string        `json:"output,omitempty"`
	Changed  bool          `json:"changed"`
	Verified bool          `json:"verified"`
	Stats    migrate.Stats `json:"stats"`
}

func isMigrateCommand(args []string) bool {
	if len(args) == 0 {
		return false
	}
	if args[0] == "migrate" {
		return true
	}
	if args[0] == "--json" && len(args) > 1 && args[1] == "migrate" {
		return true
	}
	return false
}

func parseMigrateArgs(args []string) (migrateOptions, error) {
	opts := migrateOptions{
		looseEquality: migrate.LooseEqualityHelper,
		typeofNull:    migrate.TypeofNullCompat,
	}
	if len(args) > 0 && args[0] == "--json" {
		opts.jsonOutput = true
		args = args[1:]
	}
	// Drop leading "migrate" token.
	if len(args) > 0 && args[0] == "migrate" {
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
		case arg == "-w" || arg == "--write":
			opts.writeInPlace = true
		case arg == "--check":
			opts.check = true
		case arg == "--fail-on-diff":
			opts.failOnDiff = true
		case arg == "--strict":
			opts.strict = true
		case arg == "--no-verify":
			opts.noVerify = true
		case arg == "-o" || arg == "--output":
			if i+1 >= len(args) {
				return migrateOptions{}, &usageError{message: arg + " requires a path"}
			}
			i++
			opts.output = args[i]
		case strings.HasPrefix(arg, "--output="):
			opts.output = strings.TrimPrefix(arg, "--output=")
		case arg == "--input-type":
			if i+1 >= len(args) {
				return migrateOptions{}, &usageError{message: "--input-type requires a value"}
			}
			i++
			if err := setMigrateInputType(&opts, args[i]); err != nil {
				return migrateOptions{}, err
			}
		case strings.HasPrefix(arg, "--input-type="):
			if err := setMigrateInputType(&opts, strings.TrimPrefix(arg, "--input-type=")); err != nil {
				return migrateOptions{}, err
			}
		case arg == "--loose-equality":
			if i+1 >= len(args) {
				return migrateOptions{}, &usageError{message: "--loose-equality requires a value"}
			}
			i++
			if err := setMigrateLooseEq(&opts, args[i]); err != nil {
				return migrateOptions{}, err
			}
		case strings.HasPrefix(arg, "--loose-equality="):
			if err := setMigrateLooseEq(&opts, strings.TrimPrefix(arg, "--loose-equality=")); err != nil {
				return migrateOptions{}, err
			}
		case arg == "--typeof-null":
			if i+1 >= len(args) {
				return migrateOptions{}, &usageError{message: "--typeof-null requires a value"}
			}
			i++
			if err := setMigrateTypeofNull(&opts, args[i]); err != nil {
				return migrateOptions{}, err
			}
		case strings.HasPrefix(arg, "--typeof-null="):
			if err := setMigrateTypeofNull(&opts, strings.TrimPrefix(arg, "--typeof-null=")); err != nil {
				return migrateOptions{}, err
			}
		case arg == "-":
			if opts.hasTarget || opts.stdin {
				return migrateOptions{}, &usageError{message: "only one input path may be specified"}
			}
			opts.stdin = true
		case arg == "--":
			if i+1 < len(args) {
				if opts.hasTarget || opts.stdin {
					return migrateOptions{}, &usageError{message: "only one input path may be specified"}
				}
				if args[i+1] == "-" {
					opts.stdin = true
				} else {
					opts.target = args[i+1]
					opts.hasTarget = true
				}
			}
			if i+2 < len(args) {
				return migrateOptions{}, &usageError{message: "unexpected extra argument " + args[i+2]}
			}
			i = len(args)
		case strings.HasPrefix(arg, "-"):
			return migrateOptions{}, &usageError{message: fmt.Sprintf("unknown option %q", arg)}
		default:
			if opts.hasTarget || opts.stdin {
				return migrateOptions{}, &usageError{message: "only one input path may be specified"}
			}
			opts.target = arg
			opts.hasTarget = true
		}
	}

	if opts.writeInPlace && opts.output != "" {
		return migrateOptions{}, &usageError{message: "-w/--write and -o/--output cannot be combined"}
	}
	if opts.writeInPlace && opts.stdin {
		return migrateOptions{}, &usageError{message: "-w/--write cannot be combined with stdin '-'"}
	}
	if opts.failOnDiff && !opts.check {
		return migrateOptions{}, &usageError{message: "--fail-on-diff requires --check"}
	}
	if opts.failOnDiff && (opts.writeInPlace || opts.output != "") {
		return migrateOptions{}, &usageError{message: "--fail-on-diff cannot be combined with -w/--write or -o/--output"}
	}
	return opts, nil
}

func setMigrateInputType(opts *migrateOptions, v string) error {
	if v != "script" && v != "module" {
		return &usageError{message: `--input-type must be "script" or "module"`}
	}
	opts.inputType = v
	return nil
}

func setMigrateLooseEq(opts *migrateOptions, v string) error {
	if v != string(migrate.LooseEqualityHelper) && v != string(migrate.LooseEqualityStrict) {
		return &usageError{message: `--loose-equality must be "helper" or "strict"`}
	}
	opts.looseEquality = migrate.LooseEqualityMode(v)
	return nil
}

func setMigrateTypeofNull(opts *migrateOptions, v string) error {
	if v != string(migrate.TypeofNullCompat) && v != string(migrate.TypeofNullNative) {
		return &usageError{message: `--typeof-null must be "compat" or "native"`}
	}
	opts.typeofNull = migrate.TypeofNullMode(v)
	return nil
}

func wantsMigrateJSON(args []string) bool {
	for _, a := range args {
		if a == "--" {
			return false
		}
		if a == "--json" {
			return true
		}
	}
	return false
}

func runMigrate(invocation Invocation) int {
	opts, err := parseMigrateArgs(invocation.Argv[1:])
	if err != nil {
		if wantsMigrateJSON(invocation.Argv[1:]) {
			return renderJSONUsageError(invocation.Stdout, err.Error())
		}
		return renderUsageError(invocation.Stderr, err.Error())
	}
	if opts.showHelp {
		fmt.Fprint(invocation.Stdout, migrateHelpText)
		return 0
	}

	// Determine input mode: stdin, single file, or directory.
	if opts.stdin || (!opts.hasTarget && !invocation.StdinIsTTY) {
		return runMigrateStdin(invocation, opts)
	}
	if !opts.hasTarget {
		msg := "migrate requires a file, directory, or non-TTY stdin"
		if opts.jsonOutput {
			return renderJSONUsageError(invocation.Stdout, msg)
		}
		return renderUsageError(invocation.Stderr, msg)
	}

	targetPath := absolutePath(invocation.Cwd, opts.target)
	info, err := os.Stat(targetPath)
	if err != nil {
		ioErr := &ioError{source: targetPath, err: err}
		if opts.jsonOutput {
			writeJSON(invocation.Stdout, jsonEnvelope{
				SchemaVersion: jsonSchemaVersion,
				OK:            false,
				Mode:          "migrate",
				ExitCode:      1,
				Diagnostics:   []jsonDiagnostic{ioJSONDiagnostic(ioErr)},
			})
			return 1
		}
		renderError(invocation.Stderr, ioErr)
		return 1
	}

	if info.IsDir() {
		return runMigrateDir(invocation, opts, targetPath)
	}
	return runMigrateFile(invocation, opts, targetPath)
}

func runMigrateStdin(invocation Invocation, opts migrateOptions) int {
	if opts.writeInPlace {
		msg := "-w/--write cannot be combined with stdin"
		if opts.jsonOutput {
			return renderJSONUsageError(invocation.Stdout, msg)
		}
		return renderUsageError(invocation.Stderr, msg)
	}
	data, err := io.ReadAll(invocation.Stdin)
	if err != nil {
		ioErr := &ioError{source: "<stdin>", err: err}
		if opts.jsonOutput {
			writeJSON(invocation.Stdout, jsonEnvelope{
				SchemaVersion: jsonSchemaVersion,
				OK:            false,
				Mode:          "migrate",
				ExitCode:      1,
				Diagnostics:   []jsonDiagnostic{ioJSONDiagnostic(ioErr)},
			})
			return 1
		}
		renderError(invocation.Stderr, ioErr)
		return 1
	}

	kind := selectedSourceKind(opts.inputType, coldmoon.SourceScript)
	res, diags := migrateAndVerifyOne("<stdin>", string(data), kind, opts)
	var report *jsonMigrationReport
	if res != nil {
		changedFiles := 0
		if res.Changed {
			changedFiles = 1
		}
		report = &jsonMigrationReport{
			Files: []jsonMigratedFile{{
				Source:   "<stdin>",
				Changed:  res.Changed,
				Verified: !opts.noVerify && len(diags) == 0,
				Stats:    res.Stats,
			}},
			Totals:       res.Stats,
			Warnings:     res.Warnings,
			Verified:     !opts.noVerify && len(diags) == 0,
			CheckOnly:    opts.check,
			ChangedFiles: changedFiles,
			WarningCount: len(res.Warnings),
		}
	}
	if len(diags) > 0 {
		return emitMigrateFailure(invocation, opts, diags, report)
	}

	outPath := ""
	if !opts.check && opts.output != "" {
		outPath = absolutePath(invocation.Cwd, opts.output)
		if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
			ioErr := &ioError{source: outPath, err: err}
			return emitMigrateFailure(invocation, opts, []jsonDiagnostic{ioJSONDiagnostic(ioErr)}, report)
		}
		if err := os.WriteFile(outPath, []byte(res.Code), 0o644); err != nil {
			ioErr := &ioError{source: outPath, err: err}
			return emitMigrateFailure(invocation, opts, []jsonDiagnostic{ioJSONDiagnostic(ioErr)}, report)
		}
	}

	if report != nil {
		report.Files[0].Output = outPath
	}
	if opts.jsonOutput {
		if !opts.check && outPath == "" {
			code := res.Code
			report.Output = &code
		}
		writeJSON(invocation.Stdout, jsonEnvelope{
			SchemaVersion: jsonSchemaVersion,
			OK:            true,
			Mode:          "migrate",
			ExitCode:      0,
			Migration:     report,
		})
		return 0
	}

	printMigrateWarningsText(invocation.Stderr, res.Warnings)
	if !opts.check && outPath == "" {
		_, _ = io.WriteString(invocation.Stdout, res.Code)
	}
	return 0
}

func runMigrateFile(invocation Invocation, opts migrateOptions, path string) int {
	data, err := os.ReadFile(path)
	if err != nil {
		ioErr := &ioError{source: path, err: err}
		return emitMigrateFailure(invocation, opts, []jsonDiagnostic{ioJSONDiagnostic(ioErr)}, nil)
	}
	defaultKind := coldmoon.SourceModule
	if strings.HasSuffix(strings.ToLower(path), ".cjs") {
		defaultKind = coldmoon.SourceScript
	}
	kind := selectedSourceKind(opts.inputType, defaultKind)
	res, diags := migrateAndVerifyOne(path, string(data), kind, opts)
	var report *jsonMigrationReport
	if res != nil {
		changedFiles := 0
		if res.Changed {
			changedFiles = 1
		}
		report = &jsonMigrationReport{
			Files: []jsonMigratedFile{{
				Source:   path,
				Changed:  res.Changed,
				Verified: !opts.noVerify && len(diags) == 0,
				Stats:    res.Stats,
			}},
			Totals:       res.Stats,
			Warnings:     res.Warnings,
			Verified:     !opts.noVerify && len(diags) == 0,
			CheckOnly:    opts.check,
			ChangedFiles: changedFiles,
			WarningCount: len(res.Warnings),
		}
	}
	if len(diags) > 0 {
		return emitMigrateFailure(invocation, opts, diags, report)
	}

	outPath := ""
	if !opts.check {
		if opts.writeInPlace {
			outPath = path
		} else if opts.output != "" {
			outPath = absolutePath(invocation.Cwd, opts.output)
		}
		if outPath != "" {
			if err := os.MkdirAll(filepath.Dir(outPath), 0o755); err != nil {
				ioErr := &ioError{source: outPath, err: err}
				return emitMigrateFailure(invocation, opts, []jsonDiagnostic{ioJSONDiagnostic(ioErr)}, report)
			}
			if err := os.WriteFile(outPath, []byte(res.Code), 0o644); err != nil {
				ioErr := &ioError{source: outPath, err: err}
				return emitMigrateFailure(invocation, opts, []jsonDiagnostic{ioJSONDiagnostic(ioErr)}, report)
			}
		}
	}

	if report != nil {
		report.Files[0].Output = outPath
	}
	if opts.jsonOutput {
		if !opts.check && outPath == "" {
			code := res.Code
			report.Output = &code
		}
		writeJSON(invocation.Stdout, jsonEnvelope{
			SchemaVersion: jsonSchemaVersion,
			OK:            true,
			Mode:          "migrate",
			ExitCode:      0,
			Migration:     report,
		})
		return 0
	}

	printMigrateWarningsText(invocation.Stderr, res.Warnings)
	if !opts.check && outPath == "" {
		_, _ = io.WriteString(invocation.Stdout, res.Code)
	}
	return 0
}

func runMigrateDir(invocation Invocation, opts migrateOptions, dir string) int {
	if !opts.check && !opts.writeInPlace && opts.output == "" {
		msg := "migrating a directory requires -o/--output, -w/--write, or --check"
		if opts.jsonOutput {
			return renderJSONUsageError(invocation.Stdout, msg)
		}
		return renderUsageError(invocation.Stderr, msg)
	}
	var outDir string
	if !opts.check && !opts.writeInPlace {
		outDir = absolutePath(invocation.Cwd, opts.output)
	}

	var files []string
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if shouldSkipWalkDir(dir, path, d.Name()) {
				return filepath.SkipDir
			}
			return nil
		}
		lower := strings.ToLower(d.Name())
		if strings.HasSuffix(lower, ".js") || strings.HasSuffix(lower, ".mjs") || strings.HasSuffix(lower, ".cjs") {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		ioErr := &ioError{source: dir, err: err}
		return emitMigrateFailure(invocation, opts, []jsonDiagnostic{ioJSONDiagnostic(ioErr)}, nil)
	}
	sort.Strings(files)

	report := &jsonMigrationReport{
		Files:     make([]jsonMigratedFile, 0, len(files)),
		Verified:  !opts.noVerify,
		CheckOnly: opts.check,
	}
	var diags []jsonDiagnostic
	for _, srcPath := range files {
		rel, err := filepath.Rel(dir, srcPath)
		if err != nil {
			diags = append(diags, ioJSONDiagnostic(&ioError{source: srcPath, err: err}))
			continue
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			diags = append(diags, ioJSONDiagnostic(&ioError{source: srcPath, err: err}))
			continue
		}
		defaultKind := coldmoon.SourceModule
		if strings.HasSuffix(strings.ToLower(srcPath), ".cjs") {
			defaultKind = coldmoon.SourceScript
		}
		kind := selectedSourceKind(opts.inputType, defaultKind)
		res, fileDiags := migrateAndVerifyOne(srcPath, string(data), kind, opts)
		if res != nil {
			report.Totals.Add(res.Stats)
			report.Warnings = append(report.Warnings, res.Warnings...)
			report.WarningCount += len(res.Warnings)
			if res.Changed {
				report.ChangedFiles++
			}
		}
		if len(fileDiags) > 0 {
			diags = append(diags, fileDiags...)
			changed := false
			var stats migrate.Stats
			if res != nil {
				changed = res.Changed
				stats = res.Stats
			}
			report.Files = append(report.Files, jsonMigratedFile{
				Source:   srcPath,
				Changed:  changed,
				Verified: false,
				Stats:    stats,
			})
			continue
		}

		destPath := ""
		if !opts.check {
			if opts.writeInPlace {
				destPath = srcPath
			} else {
				destPath = filepath.Join(outDir, rel)
			}
			if err := os.MkdirAll(filepath.Dir(destPath), 0o755); err != nil {
				diags = append(diags, ioJSONDiagnostic(&ioError{source: destPath, err: err}))
				continue
			}
			if err := os.WriteFile(destPath, []byte(res.Code), 0o644); err != nil {
				diags = append(diags, ioJSONDiagnostic(&ioError{source: destPath, err: err}))
				continue
			}
		}

		report.Files = append(report.Files, jsonMigratedFile{
			Source:   srcPath,
			Output:   destPath,
			Changed:  res.Changed,
			Verified: !opts.noVerify,
			Stats:    res.Stats,
		})
	}

	ok := len(diags) == 0
	report.Verified = !opts.noVerify && ok
	exitCode := 0
	if !ok {
		exitCode = 1
	}
	if opts.jsonOutput {
		writeJSON(invocation.Stdout, jsonEnvelope{
			SchemaVersion: jsonSchemaVersion,
			OK:            ok,
			Mode:          "migrate",
			ExitCode:      exitCode,
			Diagnostics:   diags,
			Migration:     report,
		})
		return exitCode
	}

	printMigrateWarningsText(invocation.Stderr, report.Warnings)
	for _, d := range diags {
		renderJSONDiagnosticText(invocation.Stderr, d)
	}
	if opts.check {
		fmt.Fprintf(invocation.Stdout, "checked %d file(s) (%d need migration, %d warning(s))\n", len(report.Files), report.ChangedFiles, report.WarningCount)
	} else {
		fmt.Fprintf(invocation.Stdout, "migrated %d file(s)\n", len(report.Files))
	}
	return exitCode
}

func migrateSpanToJSON(sp *migrate.Span) *jsonSpan {
	if sp == nil {
		return nil
	}
	return &jsonSpan{
		StartLine:   sp.Start.Line,
		StartColumn: sp.Start.Column,
		EndLine:     sp.End.Line,
		EndColumn:   sp.End.Column,
		StartOffset: sp.Start.Offset,
		EndOffset:   sp.End.Offset,
	}
}

func migrateAndVerifyOne(name, text string, kind coldmoon.SourceKind, opts migrateOptions) (*migrate.Result, []jsonDiagnostic) {
	res, err := migrate.Migrate(text, migrate.Options{
		SourceName:    name,
		LooseEquality: opts.looseEquality,
		TypeofNull:    opts.typeofNull,
		Module:        kind == coldmoon.SourceModule,
	})
	if err != nil {
		var pe *migrate.ParseError
		if errors.As(err, &pe) {
			return nil, []jsonDiagnostic{{
				Category:   "syntax",
				Code:       diagCodeSyntax,
				ErrorName:  "SyntaxError",
				Message:    pe.Message,
				Source:     name,
				SourceLine: pe.SourceLine,
				Span:       migrateSpanToJSON(&pe.Span),
				Hint:       migrateParseErrorHint(pe),
			}}
		}
		return nil, []jsonDiagnostic{{
			Category:  "syntax",
			Code:      diagCodeSyntax,
			ErrorName: "SyntaxError",
			Message:   err.Error(),
			Source:    name,
			Hint:      "Fix the standard JavaScript syntax error and re-run 'coldmoon migrate --check'.",
		}}
	}

	var outDiags []jsonDiagnostic
	if !opts.noVerify {
		src := coldmoon.Source{
			Text:   res.Code,
			Name:   name,
			Kind:   kind,
			Syntax: coldmoon.SyntaxJS,
		}
		for _, cd := range coldmoon.CheckSourceDiagnostics(src, nil) {
			outDiags = append(outDiags, fromColdmoonDiagnostic(cd, coldmoon.SyntaxJS))
		}
	}
	if opts.strict {
		for _, warn := range res.Warnings {
			src := warn.Source
			if src == "" {
				src = name
			}
			outDiags = append(outDiags, jsonDiagnostic{
				Category:   "migrate",
				Code:       diagCodeMigrateWarning,
				ErrorName:  warn.Code,
				Message:    warn.Message,
				Source:     src,
				SourceLine: warn.SourceLine,
				Span:       migrateSpanToJSON(warn.Span),
				Hint:       warn.Hint,
			})
		}
	}
	if opts.failOnDiff && res.Changed {
		outDiags = append(outDiags, migrateDiffDiagnostic(name))
	}
	return res, outDiags
}

func migrateDiffDiagnostic(source string) jsonDiagnostic {
	hint := "Run 'coldmoon migrate -w <path>' or 'coldmoon migrate <path> -o <out>' to apply the migration."
	if source == "<stdin>" {
		hint = "Run 'coldmoon migrate -' without --check to emit migrated output."
	}
	return jsonDiagnostic{
		Category:  "migrate",
		Code:      diagCodeMigrateDiff,
		ErrorName: "MigrationRequired",
		Message:   "file requires migration to Coldmoon strict JavaScript",
		Source:    source,
		Hint:      hint,
	}
}

func emitMigrateFailure(invocation Invocation, opts migrateOptions, diags []jsonDiagnostic, report *jsonMigrationReport) int {
	if opts.jsonOutput {
		writeJSON(invocation.Stdout, jsonEnvelope{
			SchemaVersion: jsonSchemaVersion,
			OK:            false,
			Mode:          "migrate",
			ExitCode:      1,
			Diagnostics:   diags,
			Migration:     report,
		})
		return 1
	}
	if report != nil && !opts.strict {
		printMigrateWarningsText(invocation.Stderr, report.Warnings)
	}
	for _, d := range diags {
		renderJSONDiagnosticText(invocation.Stderr, d)
	}
	return 1
}

func printMigrateWarningsText(w io.Writer, warnings []migrate.Warning) {
	for _, warn := range warnings {
		if warn.Span != nil {
			fmt.Fprintf(w, "%s:%d:%d: warning [%s]: %s\n", warn.Source, warn.Span.Start.Line, warn.Span.Start.Column, warn.Code, warn.Message)
			if warn.SourceLine != "" {
				lineLabel := fmt.Sprintf("%d", warn.Span.Start.Line)
				fmt.Fprintf(w, "  %s | %s\n", lineLabel, warn.SourceLine)
				indent := strings.Repeat(" ", len(lineLabel)+3)
				caretPadding := strings.Repeat(" ", max(warn.Span.Start.Column-1, 0))
				fmt.Fprintf(w, "%s| %s^\n", indent, caretPadding)
			}
		} else {
			fmt.Fprintf(w, "%s: warning [%s]: %s\n", warn.Source, warn.Code, warn.Message)
		}
		if warn.Hint != "" {
			fmt.Fprintf(w, "  hint: %s\n", warn.Hint)
		}
	}
}
