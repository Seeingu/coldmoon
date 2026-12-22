package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
)

func decodeEnvelope(t *testing.T, stdout string) jsonEnvelope {
	t.Helper()
	var env jsonEnvelope
	if err := json.Unmarshal([]byte(stdout), &env); err != nil {
		t.Fatalf("stdout is not valid JSON: %v\nraw=%q", err, stdout)
	}
	if env.SchemaVersion != jsonSchemaVersion {
		t.Fatalf("schemaVersion = %q, want %q", env.SchemaVersion, jsonSchemaVersion)
	}
	return env
}

func TestDescribeOutputsContractAndKeywords(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:    []string{"/tmp/coldmoon", "--describe", "/must/not/be/read.js"},
		Cwd:     t.TempDir(),
		Stdin:   errorReader{err: errors.New("must not read stdin")},
		Stdout:  &stdout,
		Stderr:  &stderr,
		Version: "v1.0.0-test",
	})
	if code != 0 {
		t.Fatalf("exitCode = %d, want 0; stderr=%q", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("stderr = %q, want empty", stderr.String())
	}

	var doc describeDocument
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatalf("invalid describe JSON: %v\nraw=%q", err, stdout.String())
	}
	if doc.SchemaVersion != jsonSchemaVersion || doc.Name != "coldmoon" || doc.Version != "v1.0.0-test" {
		t.Fatalf("unexpected header: %#v", doc)
	}
	if !reflect.DeepEqual(doc.Language.ReservedKeywords, coldmoon.ReservedKeywords()) || len(doc.Language.ReservedKeywords) != 26 {
		t.Fatalf("reservedKeywords mismatch: got %d (%v)", len(doc.Language.ReservedKeywords), doc.Language.ReservedKeywords)
	}

	seenLong := make(map[string]bool)
	for _, opt := range doc.Options {
		if opt.Long != "" {
			seenLong[opt.Long] = true
		}
	}
	for _, required := range []string{"--eval", "--print", "--interactive", "--check", "--input-type", "--ts", "--json", "--describe", "--help", "--version", "--"} {
		if !seenLong[required] {
			t.Fatalf("describe missing option %q", required)
		}
		if !strings.Contains(helpText, required) {
			t.Fatalf("helpText missing option %q", required)
		}
	}
}

func TestVersionJSONAndTextModes(t *testing.T) {
	for _, args := range [][]string{
		{"--json", "--version"},
		{"--version", "--json"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(Invocation{
				Argv:    append([]string{"/tmp/coldmoon"}, args...),
				Stdout:  &stdout,
				Stderr:  &stderr,
				Version: "v2.3.4",
			})
			if code != 0 || stderr.Len() != 0 {
				t.Fatalf("code=%d stderr=%q", code, stderr.String())
			}
			env := decodeEnvelope(t, stdout.String())
			if !env.OK || env.Mode != "version" || env.ExitCode != 0 || env.Version != "v2.3.4" {
				t.Fatalf("unexpected envelope: %#v", env)
			}
		})
	}

	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:    []string{"/tmp/coldmoon", "--version", "ignored.js"},
		Stdout:  &stdout,
		Stderr:  &stderr,
		Version: "v2.3.4",
	})
	if code != 0 || stdout.String() != "coldmoon v2.3.4\n" || stderr.Len() != 0 {
		t.Fatalf("text version changed: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}

func TestJSONPrintValueTypes(t *testing.T) {
	tests := []struct {
		expr      string
		wantType  string
		wantValue string // empty means omit JSON value field
		wantFmt   string
	}{
		{expr: "42", wantType: "number", wantValue: "42", wantFmt: "42"},
		{expr: "0", wantType: "number", wantValue: "0", wantFmt: "0"},
		{expr: "-0", wantType: "number", wantValue: "0", wantFmt: "0"},
		{expr: "NaN", wantType: "number", wantValue: "", wantFmt: "NaN"},
		{expr: "Infinity", wantType: "number", wantValue: "", wantFmt: "Infinity"},
		{expr: `"hello"`, wantType: "string", wantValue: `"hello"`, wantFmt: "hello"},
		{expr: `""`, wantType: "string", wantValue: `""`, wantFmt: ""},
		{expr: "true", wantType: "boolean", wantValue: "true", wantFmt: "true"},
		{expr: "false", wantType: "boolean", wantValue: "false", wantFmt: "false"},
		{expr: "null", wantType: "null", wantValue: "null", wantFmt: "null"},
		{expr: "undefined", wantType: "undefined", wantValue: "", wantFmt: "undefined"},
		{expr: "({ a: 1 })", wantType: "object", wantValue: ""},
		{expr: "() => 1", wantType: "function", wantValue: ""},
		{expr: "10n", wantType: "bigint", wantValue: ""},
		{expr: `Symbol("s")`, wantType: "symbol", wantValue: ""},
	}
	for _, tc := range tests {
		t.Run(tc.expr, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(Invocation{
				Argv:   []string{"/tmp/coldmoon", "--json", "-p", tc.expr},
				Cwd:    t.TempDir(),
				Stdout: &stdout,
				Stderr: &stderr,
			})
			if code != 0 || stderr.Len() != 0 {
				t.Fatalf("code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
			}
			env := decodeEnvelope(t, stdout.String())
			if !env.OK || env.Mode != "print" || env.Result == nil {
				t.Fatalf("unexpected envelope: %#v", env)
			}
			if env.Result.Type != tc.wantType {
				t.Fatalf("result.type = %q, want %q", env.Result.Type, tc.wantType)
			}
			if string(env.Result.Value) != tc.wantValue {
				t.Fatalf("result.value = %q, want %q", string(env.Result.Value), tc.wantValue)
			}
			if tc.wantFmt != "" && env.Result.Formatted != tc.wantFmt {
				t.Fatalf("result.formatted = %q, want %q", env.Result.Formatted, tc.wantFmt)
			}
		})
	}
}

func TestJSONEvalCapturesProgramStreamsAndDoesNotEscapeHTML(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "--json", "-e", `console.log("hi <a>"); console.error("bad");`},
		Cwd:    t.TempDir(),
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 {
		t.Fatalf("code = %d, want 0; stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("CLI stderr must stay empty in --json mode, got %q", stderr.String())
	}
	if strings.Contains(stdout.String(), `\u003c`) {
		t.Fatalf("stdout HTML-escaped angle brackets: %q", stdout.String())
	}
	env := decodeEnvelope(t, stdout.String())
	if !env.OK || env.Mode != "eval" || env.Source == nil || env.Source.Name != "<eval>" || env.Source.Kind != "script" || env.Source.Syntax != "js" {
		t.Fatalf("unexpected envelope: %#v", env)
	}
	if env.Stdout == nil || *env.Stdout != "hi <a>\n" {
		t.Fatalf("captured stdout = %v, want %q", env.Stdout, "hi <a>\n")
	}
	if env.Stderr == nil || *env.Stderr != "[error] bad\n" {
		t.Fatalf("captured stderr = %v, want %q", env.Stderr, "[error] bad\n")
	}
}

func TestJSONRunFilesAndStdin(t *testing.T) {
	dir := t.TempDir()
	tsFile := filepath.Join(dir, "app.ts")
	if err := os.WriteFile(tsFile, []byte(`const msg: string = "typed"; console.log(msg);`), 0o600); err != nil {
		t.Fatal(err)
	}
	jsFile := filepath.Join(dir, "app.js")
	if err := os.WriteFile(jsFile, []byte(`console.log("js");`), 0o600); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name       string
		args       []string
		stdin      string
		wantSyntax string
		wantKind   string
		wantOut    string
	}{
		{name: "ts file", args: []string{"--json", tsFile}, wantSyntax: "ts", wantKind: "module", wantOut: "typed\n"},
		{name: "js file", args: []string{"--json", jsFile}, wantSyntax: "js", wantKind: "module", wantOut: "js\n"},
		{name: "piped stdin", args: []string{"--json"}, stdin: `console.log("piped");`, wantSyntax: "js", wantKind: "script", wantOut: "piped\n"},
		{name: "explicit dash stdin", args: []string{"--json", "-", "arg1"}, stdin: `console.log(process.argv[1] + ":" + process.argv[2]);`, wantSyntax: "js", wantKind: "script", wantOut: "-:arg1\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(Invocation{
				Argv:       append([]string{"/tmp/coldmoon"}, tc.args...),
				Cwd:        dir,
				Stdin:      strings.NewReader(tc.stdin),
				Stdout:     &stdout,
				Stderr:     &stderr,
				StdinIsTTY: false,
			})
			if code != 0 || stderr.Len() != 0 {
				t.Fatalf("code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
			}
			env := decodeEnvelope(t, stdout.String())
			if !env.OK || env.Mode != "run" || env.Source == nil {
				t.Fatalf("unexpected envelope: %#v", env)
			}
			if env.Source.Syntax != tc.wantSyntax || env.Source.Kind != tc.wantKind {
				t.Fatalf("source = %#v, want syntax=%s kind=%s", env.Source, tc.wantSyntax, tc.wantKind)
			}
			if env.Stdout == nil || *env.Stdout != tc.wantOut {
				t.Fatalf("stdout = %v, want %q", env.Stdout, tc.wantOut)
			}
		})
	}
}

func TestJSONCheckCollectsMultipleTypeScriptDiagnostics(t *testing.T) {
	dir := t.TempDir()
	goodFile := filepath.Join(dir, "good.ts")
	if err := os.WriteFile(goodFile, []byte(`const ok: number = 1; console.log(ok);`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "--json", "--check", goodFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("good.ts check failed: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	goodEnv := decodeEnvelope(t, stdout.String())
	if !goodEnv.OK || goodEnv.Mode != "check" || len(goodEnv.Diagnostics) != 0 || goodEnv.Stdout != nil {
		t.Fatalf("unexpected good check envelope: %#v", goodEnv)
	}

	badFile := filepath.Join(dir, "bad.ts")
	if err := os.WriteFile(badFile, []byte("console.log(\"no\");\nconst a: number = \"x\";\nconst b: string = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "--json", "--check", badFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || stderr.Len() != 0 {
		t.Fatalf("bad.ts check: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	badEnv := decodeEnvelope(t, stdout.String())
	if badEnv.OK || badEnv.Mode != "check" || len(badEnv.Diagnostics) < 2 {
		t.Fatalf("expected >=2 diagnostics, got %#v", badEnv)
	}
	for i, d := range badEnv.Diagnostics {
		if d.Code != diagCodeType || d.Category != "type" || d.Span == nil || d.Hint == "" {
			t.Fatalf("diagnostics[%d] = %#v", i, d)
		}
	}

	// Text mode --check also emits multiple diagnostics.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "--check", badFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || stdout.Len() != 0 {
		t.Fatalf("text check code=%d stdout=%q", code, stdout.String())
	}
	if count := strings.Count(stderr.String(), "TypeError:"); count < 2 {
		t.Fatalf("expected >=2 TypeError lines in text stderr, got %d: %q", count, stderr.String())
	}
}

func TestJSONFailureCodesAndHints(t *testing.T) {
	dir := t.TempDir()
	missingFile := filepath.Join(dir, "missing.js")
	linkFailFile := filepath.Join(dir, "link.js")
	if err := os.WriteFile(linkFailFile, []byte(`import { x } from "./nope.js";`), 0o600); err != nil {
		t.Fatal(err)
	}

	tests := []struct {
		name     string
		args     []string
		tty      bool
		wantExit int
		wantCode string
		wantHint string
	}{
		{name: "loose equality hint", args: []string{"--json", "-e", "1 == 1;"}, wantExit: 1, wantCode: diagCodeSyntax, wantHint: "==="},
		{name: "var hint", args: []string{"--json", "-e", "var x = 1;"}, wantExit: 1, wantCode: diagCodeSyntax, wantHint: "let"},
		{name: "delete hint", args: []string{"--json", "-e", "delete obj.a;"}, wantExit: 1, wantCode: diagCodeSyntax, wantHint: "Reflect.deleteProperty"},
		{name: "in hint", args: []string{"--json", "-e", `"a" in obj;`}, wantExit: 1, wantCode: diagCodeSyntax, wantHint: "Reflect.has"},
		{name: "ts in js mode hint", args: []string{"--json", "-e", "const x: number = 1;"}, wantExit: 1, wantCode: diagCodeSyntax, wantHint: "--ts"},
		{name: "link error", args: []string{"--json", linkFailFile}, wantExit: 1, wantCode: diagCodeLink, wantHint: "extensions"},
		{name: "runtime throw", args: []string{"--json", "-e", `throw new TypeError("boom");`}, wantExit: 1, wantCode: diagCodeRuntime},
		{name: "missing file io error", args: []string{"--json", missingFile}, wantExit: 1, wantCode: diagCodeIO, wantHint: "path"},
		{name: "unhandled rejection", args: []string{"--json", "-e", `async function f() { throw new Error("async boom"); } f();`}, wantExit: 1, wantCode: diagCodeUnhandledRejection, wantHint: "catch"},
		{name: "unknown option after json", args: []string{"--json", "--bad"}, wantExit: 2, wantCode: diagCodeUsage, wantHint: "--describe"},
		{name: "unknown option before json", args: []string{"--bad", "--json"}, wantExit: 2, wantCode: diagCodeUsage, wantHint: "--describe"},
		{name: "json with interactive", args: []string{"--json", "-i"}, wantExit: 2, wantCode: diagCodeUsage},
		{name: "json on tty with no source", args: []string{"--json"}, tty: true, wantExit: 2, wantCode: diagCodeUsage},
		{name: "json check on tty with no source", args: []string{"--json", "--check"}, tty: true, wantExit: 2, wantCode: diagCodeUsage},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(Invocation{
				Argv:       append([]string{"/tmp/coldmoon"}, tc.args...),
				Cwd:        dir,
				Stdin:      strings.NewReader(""),
				Stdout:     &stdout,
				Stderr:     &stderr,
				StdinIsTTY: tc.tty,
			})
			if code != tc.wantExit {
				t.Fatalf("exitCode = %d, want %d; stdout=%q stderr=%q", code, tc.wantExit, stdout.String(), stderr.String())
			}
			if stderr.Len() != 0 {
				t.Fatalf("stderr must be empty in --json mode, got %q", stderr.String())
			}
			env := decodeEnvelope(t, stdout.String())
			if env.OK || env.ExitCode != tc.wantExit || len(env.Diagnostics) == 0 {
				t.Fatalf("unexpected failure envelope: %#v", env)
			}
			if env.Diagnostics[0].Code != tc.wantCode {
				t.Fatalf("code = %q, want %q (diag=%#v)", env.Diagnostics[0].Code, tc.wantCode, env.Diagnostics[0])
			}
			if tc.wantHint != "" && !strings.Contains(env.Diagnostics[0].Hint, tc.wantHint) {
				t.Fatalf("hint = %q, want substring %q", env.Diagnostics[0].Hint, tc.wantHint)
			}
		})
	}
}

func TestJSONFlagAfterOperandPassesThroughInTextMode(t *testing.T) {
	dir := t.TempDir()
	entry := filepath.Join(dir, "args.js")
	if err := os.WriteFile(entry, []byte(`console.log(process.argv[2]);`), 0o600); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", entry, "--json"},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stdout.String() != "--json\n" || stderr.Len() != 0 {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "-e", `console.log(process.argv[1])`, "--", "--json"},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stdout.String() != "--json\n" || stderr.Len() != 0 {
		t.Fatalf("eval passthrough: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "-e", `console.log("--json")`},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stdout.String() != "--json\n" || stderr.Len() != 0 {
		t.Fatalf("eval code literal: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
}
