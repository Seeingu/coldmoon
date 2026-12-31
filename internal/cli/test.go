package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/Seeingu/coldmoon/coldmoon"
)

const testHelpText = `coldmoon test - discover and run std:testing suites in isolated Realms

Usage:
  coldmoon test [options] [path...]

Options:
      --filter <pattern>        Run only tests matching a substring or /regex/flags pattern
      --engine <mode>           Execution tier: ast (default), vm, or jit (experimental)
      --json                    Emit structured JSON output to stdout
  -h, --help                    Show this help
      --                        End option parsing
`

type testOptions struct {
	filter     string
	engine     string
	jsonOutput bool
	showHelp   bool
	targets    []string
}

type jsonTestReport struct {
	Files      []jsonTestFile `json:"files"`
	Total      int            `json:"total"`
	Passed     int            `json:"passed"`
	Failed     int            `json:"failed"`
	Skipped    int            `json:"skipped"`
	DurationMs int64          `json:"durationMs"`
}

type jsonTestFile struct {
	Source     string         `json:"source"`
	OK         bool           `json:"ok"`
	DurationMs int64          `json:"durationMs"`
	Cases      []jsonTestCase `json:"cases,omitempty"`
	Stdout     string         `json:"stdout,omitempty"`
	Stderr     string         `json:"stderr,omitempty"`
}

type jsonTestCase struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error,omitempty"`
}

type rawTestSummary struct {
	Total      int              `json:"total"`
	Passed     int              `json:"passed"`
	Failed     int              `json:"failed"`
	Skipped    int              `json:"skipped"`
	DurationMs int64            `json:"durationMs"`
	OK         bool             `json:"ok"`
	Results    []rawTestCaseRow `json:"results"`
}

type rawTestCaseRow struct {
	Name       string `json:"name"`
	Status     string `json:"status"`
	DurationMs int64  `json:"durationMs"`
	Error      string `json:"error"`
}

func parseTestArgs(args []string) (testOptions, error) {
	var opts testOptions
	if len(args) > 0 && args[0] == "--json" {
		opts.jsonOutput = true
		args = args[1:]
	}
	if len(args) > 0 && args[0] == "test" {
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
		case arg == "--filter":
			if i+1 >= len(args) {
				return testOptions{}, &usageError{message: "--filter requires a pattern"}
			}
			i++
			opts.filter = args[i]
		case strings.HasPrefix(arg, "--filter="):
			opts.filter = strings.TrimPrefix(arg, "--filter=")
		case arg == "--engine":
			if i+1 >= len(args) {
				return testOptions{}, &usageError{message: "--engine requires a value"}
			}
			i++
			if args[i] != "ast" && args[i] != "vm" && args[i] != "jit" {
				return testOptions{}, &usageError{message: `--engine must be "ast", "vm", or "jit"`}
			}
			opts.engine = args[i]
		case strings.HasPrefix(arg, "--engine="):
			val := strings.TrimPrefix(arg, "--engine=")
			if val != "ast" && val != "vm" && val != "jit" {
				return testOptions{}, &usageError{message: `--engine must be "ast", "vm", or "jit"`}
			}
			opts.engine = val
		case arg == "--":
			opts.targets = append(opts.targets, args[i+1:]...)
			return opts, nil
		case strings.HasPrefix(arg, "-"):
			return testOptions{}, &usageError{message: fmt.Sprintf("unknown option %q", arg)}
		default:
			opts.targets = append(opts.targets, arg)
		}
	}
	return opts, nil
}

func isTestFileName(name string) bool {
	lower := strings.ToLower(name)
	for _, suffix := range []string{"_test.ts", "_test.mts", "_test.js", "_test.mjs", ".test.ts", ".test.mts", ".test.js", ".test.mjs"} {
		if strings.HasSuffix(lower, suffix) {
			return true
		}
	}
	return false
}

func filterJSExpr(filter string) string {
	if filter == "" {
		return "undefined"
	}
	if len(filter) >= 2 && filter[0] == '/' {
		if last := strings.LastIndexByte(filter, '/'); last > 0 {
			pattern := filter[1:last]
			flags := filter[last+1:]
			patJSON, _ := json.Marshal(pattern)
			flagJSON, _ := json.Marshal(flags)
			return fmt.Sprintf("new RegExp(%s, %s)", string(patJSON), string(flagJSON))
		}
	}
	b, _ := json.Marshal(filter)
	return string(b)
}

func runTest(invocation Invocation) int {
	opts, err := parseTestArgs(invocation.Argv[1:])
	if err != nil {
		if wantsSubcommandJSON(invocation.Argv[1:]) {
			return renderJSONUsageError(invocation.Stdout, err.Error())
		}
		return renderUsageError(invocation.Stderr, err.Error())
	}
	if opts.showHelp {
		fmt.Fprint(invocation.Stdout, testHelpText)
		return 0
	}

	files, collectDiags := collectFiles(invocation.Cwd, opts.targets, isTestFileName)
	report := &jsonTestReport{
		Files: make([]jsonTestFile, 0, len(files)),
	}
	allDiags := append([]jsonDiagnostic(nil), collectDiags...)

	suiteStart := time.Now()
	for _, path := range files {
		tf, fileDiags := runSingleTestFile(invocation, path, opts)
		report.Files = append(report.Files, tf)
		allDiags = append(allDiags, fileDiags...)
		for _, c := range tf.Cases {
			report.Total++
			switch c.Status {
			case "passed":
				report.Passed++
			case "failed":
				report.Failed++
			case "skipped":
				report.Skipped++
			}
		}
		if len(tf.Cases) == 0 && !tf.OK {
			report.Total++
			report.Failed++
		}
	}
	report.DurationMs = time.Since(suiteStart).Milliseconds()

	ok := len(collectDiags) == 0 && report.Failed == 0
	for _, tf := range report.Files {
		if !tf.OK {
			ok = false
			break
		}
	}
	exitCode := 0
	if !ok {
		exitCode = 1
	}

	if opts.jsonOutput {
		writeJSON(invocation.Stdout, jsonEnvelope{
			SchemaVersion: jsonSchemaVersion,
			OK:            ok,
			Mode:          "test",
			ExitCode:      exitCode,
			Diagnostics:   allDiags,
			Test:          report,
		})
		return exitCode
	}

	for _, tf := range report.Files {
		for _, c := range tf.Cases {
			label := displayPath(invocation.Cwd, tf.Source)
			switch c.Status {
			case "passed":
				fmt.Fprintf(invocation.Stdout, "PASS %s :: %s (%dms)\n", label, c.Name, c.DurationMs)
			case "skipped":
				fmt.Fprintf(invocation.Stdout, "SKIP %s :: %s\n", label, c.Name)
			case "failed":
				fmt.Fprintf(invocation.Stdout, "FAIL %s :: %s (%dms)\n", label, c.Name, c.DurationMs)
				if c.Error != "" {
					fmt.Fprintf(invocation.Stdout, "  %s\n", c.Error)
				}
			}
		}
	}
	for _, d := range allDiags {
		if d.Code != diagCodeRuntime || !hasCaseError(report, d.Source, d.Message) {
			renderJSONDiagnosticText(invocation.Stderr, d)
		}
	}
	fmt.Fprintf(invocation.Stdout, "test summary: %d total, %d passed, %d failed, %d skipped (%dms)\n",
		report.Total, report.Passed, report.Failed, report.Skipped, report.DurationMs)
	return exitCode
}

func hasCaseError(report *jsonTestReport, source, msg string) bool {
	for _, f := range report.Files {
		if f.Source != source {
			continue
		}
		for _, c := range f.Cases {
			if c.Status == "failed" && c.Error != "" && strings.Contains(msg, c.Error) {
				return true
			}
		}
	}
	return false
}

func displayPath(cwd, full string) string {
	if !filepath.IsAbs(full) {
		return full
	}
	if rel, err := filepath.Rel(cwd, full); err == nil && !strings.HasPrefix(rel, "..") {
		return filepath.ToSlash(rel)
	}
	return full
}

func runSingleTestFile(invocation Invocation, filePath string, opts testOptions) (jsonTestFile, []jsonDiagnostic) {
	start := time.Now()
	data, err := os.ReadFile(filePath)
	if err != nil {
		return jsonTestFile{
			Source:     filePath,
			OK:         false,
			DurationMs: time.Since(start).Milliseconds(),
		}, []jsonDiagnostic{ioJSONDiagnostic(&ioError{source: filePath, err: err})}
	}

	var progStdout, progStderr bytes.Buffer
	realmInv := invocation
	realmInv.Stdout = &progStdout
	realmInv.Stderr = &progStderr
	execPath := absolutePath(invocation.Cwd, invocation.Argv[0])
	realm, tracker := newTerminalRealm(realmInv, []string{execPath, filePath})
	configureEngine(realm, commandOptions{engine: opts.engine}, &progStderr)

	src := coldmoon.Source{
		Text:    string(data),
		Name:    filePath,
		BaseDir: filepath.Dir(filePath),
		Kind:    coldmoon.SourceModule,
		Syntax:  coldmoon.SyntaxModeForPath(filePath),
	}

	var diags []jsonDiagnostic
	if _, evalErr := coldmoon.EvaluateSourceWithModuleIdentity(src, filePath, realm); evalErr != nil {
		diags = append(diags, fromColdmoonError(evalErr, src))
		if rejs := tracker.takeRejections(); len(rejs) > 0 {
			diags = append(diags, fromUnhandledRejections(filePath, rejs)...)
		}
		return jsonTestFile{
			Source:     filePath,
			OK:         false,
			DurationMs: time.Since(start).Milliseconds(),
			Stdout:     progStdout.String(),
			Stderr:     progStderr.String(),
		}, diags
	}
	if rejs := tracker.takeRejections(); len(rejs) > 0 {
		diags = append(diags, fromUnhandledRejections(filePath, rejs)...)
		return jsonTestFile{
			Source:     filePath,
			OK:         false,
			DurationMs: time.Since(start).Milliseconds(),
			Stdout:     progStdout.String(),
			Stderr:     progStderr.String(),
		}, diags
	}

	// Execute any registered std:testing cases using a private callback installed
	// only after the test file itself has finished evaluating.
	var summaryJSON string
	const reportHook = "__coldmoonReportTestSummary"
	coldmoon.DefineBuiltinFunction(
		realm,
		coldmoon.CMString(reportHook),
		realm.GlobalObject,
		func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			if len(args) > 0 && args[0] != nil {
				summaryJSON = args[0].String()
			}
			return coldmoon.UndefinedValue
		},
		1,
	)

	driverCode := fmt.Sprintf(`import { runTests } from "std:testing";
const summary = await runTests({ filter: %s, silent: true });
const payload = {
  total: summary.total,
  passed: summary.passed,
  failed: summary.failed,
  skipped: summary.skipped,
  durationMs: summary.durationMs,
  ok: summary.ok,
  results: summary.results.map((r) => ({
    name: r.name,
    status: r.status,
    durationMs: r.durationMs,
    error: r.error === undefined ? "" : (r.error instanceof Error ? (r.error.name + ": " + r.error.message) : String(r.error)),
  })),
};
globalThis.%s(JSON.stringify(payload));
`, filterJSExpr(opts.filter), reportHook)

	driverSrc := coldmoon.Source{
		Text:    driverCode,
		Name:    "<coldmoon-test-driver>",
		BaseDir: filepath.Dir(filePath),
		Kind:    coldmoon.SourceModule,
		Syntax:  coldmoon.SyntaxJS,
	}
	if _, drvErr := coldmoon.EvaluateSource(driverSrc, realm); drvErr != nil {
		diags = append(diags, fromColdmoonError(drvErr, src))
		return jsonTestFile{
			Source:     filePath,
			OK:         false,
			DurationMs: time.Since(start).Milliseconds(),
			Stdout:     progStdout.String(),
			Stderr:     progStderr.String(),
		}, diags
	}
	if rejs := tracker.takeRejections(); len(rejs) > 0 {
		diags = append(diags, fromUnhandledRejections(filePath, rejs)...)
	}

	var summary rawTestSummary
	if summaryJSON != "" {
		if err := json.Unmarshal([]byte(summaryJSON), &summary); err != nil {
			diags = append(diags, jsonDiagnostic{
				Category:  "runtime",
				Code:      diagCodeRuntime,
				ErrorName: "Error",
				Message:   fmt.Sprintf("invalid test summary payload: %v", err),
				Source:    filePath,
			})
			return jsonTestFile{
				Source:     filePath,
				OK:         false,
				DurationMs: time.Since(start).Milliseconds(),
				Stdout:     progStdout.String(),
				Stderr:     progStderr.String(),
			}, diags
		}
	}

	elapsed := time.Since(start).Milliseconds()
	cases := make([]jsonTestCase, 0, len(summary.Results))
	for _, r := range summary.Results {
		cases = append(cases, jsonTestCase{
			Name:       r.Name,
			Status:     r.Status,
			DurationMs: r.DurationMs,
			Error:      r.Error,
		})
		if r.Status == "failed" {
			msg := r.Name
			if r.Error != "" {
				msg = r.Name + ": " + r.Error
			}
			diags = append(diags, jsonDiagnostic{
				Category:  "runtime",
				Code:      diagCodeRuntime,
				ErrorName: "TestFailure",
				Message:   msg,
				Source:    filePath,
			})
		}
	}

	// Plain assertion files (no std:testing registrations) count as a single passing case when unfiltered.
	if summary.Total == 0 && opts.filter == "" && len(diags) == 0 {
		cases = append(cases, jsonTestCase{
			Name:       displayPath(invocation.Cwd, filePath),
			Status:     "passed",
			DurationMs: elapsed,
		})
		return jsonTestFile{
			Source:     filePath,
			OK:         true,
			DurationMs: elapsed,
			Cases:      cases,
			Stdout:     progStdout.String(),
			Stderr:     progStderr.String(),
		}, diags
	}

	fileOK := summary.OK && len(diags) == 0
	return jsonTestFile{
		Source:     filePath,
		OK:         fileOK,
		DurationMs: elapsed,
		Cases:      cases,
		Stdout:     progStdout.String(),
		Stderr:     progStderr.String(),
	}, diags
}
