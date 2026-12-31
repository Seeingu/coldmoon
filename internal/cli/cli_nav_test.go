package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNavSubcommandSymbolsDefRefsAndDiagnostics(t *testing.T) {
	dir := t.TempDir()
	lib := `export function greet(name: string): string {
  return "hi " + name;
}
export const answer: number = 42;
`
	app := `import { greet } from "./lib.ts";
console.log(greet("coldmoon"));
`
	if err := os.WriteFile(filepath.Join(dir, "lib.ts"), []byte(lib), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "app.ts"), []byte(app), 0o600); err != nil {
		t.Fatal(err)
	}

	// symbols --exported --json
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "nav", "symbols", "--exported", "--json", dir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("nav symbols: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	env := decodeEnvelope(t, stdout.String())
	if !env.OK || env.Mode != "nav" || env.Nav == nil || len(env.Nav.Symbols) != 2 {
		t.Fatalf("unexpected nav symbols envelope: %#v", env)
	}

	// def --symbol greet --json
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "nav", "def", "--symbol", "greet", "--json", dir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("nav def: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	defEnv := decodeEnvelope(t, stdout.String())
	if defEnv.Nav == nil || len(defEnv.Nav.Definitions) != 1 || filepath.Base(defEnv.Nav.Definitions[0].Source) != "lib.ts" {
		t.Fatalf("unexpected nav def: %#v", defEnv)
	}

	// refs --symbol greet --json
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "nav", "refs", "--symbol", "greet", "--json", dir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("nav refs: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	refsEnv := decodeEnvelope(t, stdout.String())
	if refsEnv.Nav == nil || len(refsEnv.Nav.References) < 3 {
		t.Fatalf("expected decl + import + call refs, got %#v", refsEnv.Nav)
	}

	// Text mode includes scope summary.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "nav", "symbols", "--limit", "1", dir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || !strings.Contains(stdout.String(), "scope: 2 file(s), showing 1/") {
		t.Fatalf("unexpected nav text output: code=%d stdout=%q", code, stdout.String())
	}

	// Missing action / missing target / missing path.
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"nav"}, 2},
		{[]string{"nav", "def", dir}, 2},
		{[]string{"nav", "symbols", filepath.Join(dir, "nope")}, 1},
	} {
		stdout.Reset()
		stderr.Reset()
		got := Run(Invocation{
			Argv:   append([]string{"/tmp/coldmoon"}, tc.args...),
			Cwd:    dir,
			Stdout: &stdout,
			Stderr: &stderr,
		})
		if got != tc.want {
			t.Fatalf("args %v: code=%d want=%d stderr=%q", tc.args, got, tc.want, stderr.String())
		}
	}
}

func TestNavSubcommandStdResolutionAndTypeDiagnostics(t *testing.T) {
	dir := t.TempDir()
	appPath := filepath.Join(dir, "app.ts")
	appCode := `import { ok, unwrap } from "std:result";
import { readText } from "std:fs";
const val = unwrap(ok(42));
const raw = readText("demo.txt");
console.log(val, raw);
`
	if err := os.WriteFile(appPath, []byte(appCode), 0o600); err != nil {
		t.Fatal(err)
	}

	// symbols stays scoped to user file only (scope.files == 1).
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "nav", "symbols", "--json", appPath},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("nav symbols std: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	symEnv := decodeEnvelope(t, stdout.String())
	if symEnv.Nav == nil || symEnv.Nav.Scope.Files != 1 || symEnv.Nav.HasErrors {
		t.Fatalf("unexpected std nav symbols envelope: %#v", symEnv)
	}

	// def on `unwrap` resolves into std:result with signature detail.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "nav", "def", "--json", "--file", appPath, "--line", "3", "--column", "14", appPath},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("nav def std:result: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	defRes := decodeEnvelope(t, stdout.String())
	if defRes.Nav == nil || len(defRes.Nav.Definitions) != 1 || defRes.Nav.Definitions[0].Source != "std:result" || defRes.Nav.Definitions[0].Name != "unwrap" {
		t.Fatalf("expected def -> std:result:unwrap, got %#v", defRes.Nav)
	}
	if !strings.Contains(defRes.Nav.Definitions[0].Detail, "result") {
		t.Fatalf("expected signature detail on std:result:unwrap, got %q", defRes.Nav.Definitions[0].Detail)
	}

	// def on `readText` resolves into std:fs with ambient signature detail.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "nav", "def", "--json", "--file", appPath, "--line", "4", "--column", "14", appPath},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("nav def std:fs: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	fsDef := decodeEnvelope(t, stdout.String())
	if fsDef.Nav == nil || len(fsDef.Nav.Definitions) != 1 || fsDef.Nav.Definitions[0].Source != "std:fs" || fsDef.Nav.Definitions[0].Name != "readText" {
		t.Fatalf("expected def -> std:fs:readText, got %#v", fsDef.Nav)
	}
	if fsDef.Nav.Definitions[0].Detail != "(path: string): string" {
		t.Fatalf("unexpected std:fs:readText detail: %q", fsDef.Nav.Definitions[0].Detail)
	}

	// Type mismatch against std:result produces ERR_TYPE in nav (matching check).
	badPath := filepath.Join(dir, "bad.ts")
	badCode := `import { ok, unwrap } from "std:result";
const s: string = unwrap(ok(42));
`
	if err := os.WriteFile(badPath, []byte(badCode), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "nav", "symbols", "--json", badPath},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("nav bad.ts: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	badEnv := decodeEnvelope(t, stdout.String())
	if badEnv.Nav == nil || !badEnv.Nav.HasErrors || len(badEnv.Diagnostics) == 0 || badEnv.Diagnostics[0].Code != diagCodeType {
		t.Fatalf("expected hasErrors=true and ERR_TYPE diagnostic for std:result mismatch, got %#v", badEnv)
	}
}
