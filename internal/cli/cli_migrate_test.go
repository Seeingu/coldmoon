package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrateHelpAndDescribe(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--help"},
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "coldmoon migrate [options] [path|-]") {
		t.Fatalf("unexpected migrate help: %q", stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "--describe"},
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("describe code=%d stderr=%q", code, stderr.String())
	}
	var doc describeDocument
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatalf("invalid describe JSON: %v", err)
	}
	foundMigrate := false
	for _, sub := range doc.Subcommands {
		if sub.Name == "migrate" {
			foundMigrate = true
			break
		}
	}
	if !foundMigrate {
		t.Fatalf("describe missing migrate subcommand: %+v", doc.Subcommands)
	}
}

func TestMigrateFileOutputWriteAndStdin(t *testing.T) {
	dir := t.TempDir()
	srcFile := filepath.Join(dir, "legacy.js")
	legacy := "var x = 1;\nvar y = x == '1';\nconsole.log(y);\n"
	if err := os.WriteFile(srcFile, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}

	// Single file to stdout.
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", srcFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("stdout mode: code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "let x = 1;") || strings.Contains(stdout.String(), "var x") {
		t.Fatalf("unexpected migrated stdout: %q", stdout.String())
	}

	// Single file to -o output.
	outFile := filepath.Join(dir, "out.js")
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--loose-equality", "strict", "--typeof-null", "native", "-o", outFile, srcFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("-o mode: code=%d stderr=%q", code, stderr.String())
	}
	outBytes, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(outBytes), "x === '1'") {
		t.Fatalf("expected strict equality rewrite, got %q", string(outBytes))
	}

	// In-place -w.
	copyFile := filepath.Join(dir, "inplace.js")
	if err := os.WriteFile(copyFile, []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "-w", copyFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("-w mode: code=%d stderr=%q", code, stderr.String())
	}
	rewritten, _ := os.ReadFile(copyFile)
	if strings.Contains(string(rewritten), "var x") {
		t.Fatalf("in-place file still has var: %q", string(rewritten))
	}

	// Stdin with --json (with --no-verify so warnings for un-lowerable `with` are returned).
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--json", "--no-verify", "-"},
		Cwd:    dir,
		Stdin:  strings.NewReader("var a = 1; with ({}) { eval('1'); }"),
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("stdin json: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	env := decodeEnvelope(t, stdout.String())
	if !env.OK || env.Mode != "migrate" || env.Migration == nil || env.Migration.Output == nil {
		t.Fatalf("unexpected migrate json envelope: %#v", env)
	}
	if env.Migration.Verified || env.Migration.Totals.VarDeclarations != 1 || len(env.Migration.Warnings) != 2 {
		t.Fatalf("unexpected migration report: %#v", env.Migration)
	}

	// Without --no-verify, un-lowerable `with` fails verification with ERR_SYNTAX.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--json", "-"},
		Cwd:    dir,
		Stdin:  strings.NewReader("var a = 1; with ({}) { a; }"),
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || stderr.Len() != 0 {
		t.Fatalf("stdin verify failure: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	failEnv := decodeEnvelope(t, stdout.String())
	if failEnv.OK || len(failEnv.Diagnostics) != 1 || failEnv.Diagnostics[0].Code != diagCodeSyntax {
		t.Fatalf("expected ERR_SYNTAX diagnostic, got %#v", failEnv)
	}
	if failEnv.Migration == nil || failEnv.Migration.Totals.VarDeclarations != 1 || len(failEnv.Migration.Warnings) != 1 || failEnv.Migration.WarningCount != 1 {
		t.Fatalf("expected migration report with warnings/stats retained on failure, got %#v", failEnv.Migration)
	}
}

func TestMigrateCheckStrictAndTextHints(t *testing.T) {
	dir := t.TempDir()
	warnFile := filepath.Join(dir, "warn.js")
	src := "var x = 1;\nconst y = eval('x + 1');\nconst f = new Function('a', 'return a');\n"
	if err := os.WriteFile(warnFile, []byte(src), 0o600); err != nil {
		t.Fatal(err)
	}

	// --strict fails with ERR_MIGRATE_WARNING in JSON mode even though eval/Function parse.
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--json", "--check", "--strict", warnFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || stderr.Len() != 0 {
		t.Fatalf("strict json: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	env := decodeEnvelope(t, stdout.String())
	if env.OK || env.Mode != "migrate" || env.Migration == nil || !env.Migration.CheckOnly {
		t.Fatalf("unexpected strict json envelope: %#v", env)
	}
	if env.Migration.WarningCount != 2 || env.Migration.ChangedFiles != 1 || env.Migration.Verified {
		t.Fatalf("unexpected strict migration report: %#v", env.Migration)
	}
	if len(env.Diagnostics) != 2 {
		t.Fatalf("expected 2 ERR_MIGRATE_WARNING diagnostics, got %#v", env.Diagnostics)
	}
	for _, d := range env.Diagnostics {
		if d.Code != diagCodeMigrateWarning || d.Category != "migrate" || d.Span == nil || d.SourceLine == "" || d.Hint == "" {
			t.Fatalf("incomplete strict warning diagnostic: %#v", d)
		}
	}

	// Text mode --strict includes source line, caret, and hint.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--check", "--strict", warnFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 {
		t.Fatalf("strict text: code=%d, want 1", code)
	}
	errText := stderr.String()
	if !strings.Contains(errText, "ERR_MIGRATE_WARNING") && !strings.Contains(errText, "WARN_EVAL_CALL") {
		t.Fatalf("expected warning code in stderr, got %q", errText)
	}
	if !strings.Contains(errText, "^") || !strings.Contains(errText, "hint:") {
		t.Fatalf("expected caret and hint in text diagnostics, got %q", errText)
	}

	// Non-strict text mode prints warnings with caret & hint and returns 0.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--check", dir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 {
		t.Fatalf("dir check non-strict: code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "checked 1 file(s) (1 need migration, 2 warning(s))") {
		t.Fatalf("unexpected dir check summary: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "warning [WARN_EVAL_CALL]") || !strings.Contains(stderr.String(), "^") || !strings.Contains(stderr.String(), "hint:") {
		t.Fatalf("expected warning with caret and hint in stderr, got %q", stderr.String())
	}

	// TS input passed to migrate emits actionable hint on ParseError.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--json", "--check", "-"},
		Cwd:    dir,
		Stdin:  strings.NewReader("interface User { name: string }\n"),
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || stderr.Len() != 0 {
		t.Fatalf("ts migrate error: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	tsEnv := decodeEnvelope(t, stdout.String())
	if len(tsEnv.Diagnostics) != 1 || tsEnv.Diagnostics[0].Code != diagCodeSyntax || !strings.Contains(tsEnv.Diagnostics[0].Hint, "TypeScript") {
		t.Fatalf("expected TS migration hint, got %#v", tsEnv.Diagnostics)
	}
}

func TestMigrateDirectoryAndErrors(t *testing.T) {
	dir := t.TempDir()
	inDir := filepath.Join(dir, "in")
	outDir := filepath.Join(dir, "out")
	if err := os.MkdirAll(filepath.Join(inDir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inDir, "a.js"), []byte("var a = 1; export { a };\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(inDir, "sub", "b.mjs"), []byte("export const b = void 0;\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Directory to stdout must return exit 2.
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", inDir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 2 {
		t.Fatalf("dir without output flag: code=%d, want 2", code)
	}

	// Directory with -o and --json.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--json", inDir, "-o", outDir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("dir migrate: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	env := decodeEnvelope(t, stdout.String())
	if !env.OK || env.Migration == nil || len(env.Migration.Files) != 2 {
		t.Fatalf("unexpected dir report: %#v", env)
	}
	if _, err := os.Stat(filepath.Join(outDir, "sub", "b.mjs")); err != nil {
		t.Fatalf("missing migrated nested file: %v", err)
	}

	// Directory --check.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--check", inDir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 {
		t.Fatalf("dir --check: code=%d stderr=%q", code, stderr.String())
	}

	// Conflicts & missing file & parse error.
	for _, tc := range []struct {
		name     string
		args     []string
		wantCode int
	}{
		{name: "write and output conflict", args: []string{"migrate", "-w", "-o", outDir, inDir}, wantCode: 2},
		{name: "unknown flag", args: []string{"migrate", "--nope", inDir}, wantCode: 2},
		{name: "missing file", args: []string{"migrate", filepath.Join(dir, "missing.js")}, wantCode: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			stdout.Reset()
			stderr.Reset()
			got := Run(Invocation{
				Argv:       append([]string{"/tmp/coldmoon"}, tc.args...),
				Cwd:        dir,
				Stdout:     &stdout,
				Stderr:     &stderr,
				StdinIsTTY: true,
			})
			if got != tc.wantCode {
				t.Fatalf("args %v: code=%d, want %d; stderr=%q", tc.args, got, tc.wantCode, stderr.String())
			}
		})
	}
}

func TestMigrateCheckFailOnDiff(t *testing.T) {
	dir := t.TempDir()
	cleanFile := filepath.Join(dir, "clean.js")
	legacyFile := filepath.Join(dir, "legacy.js")
	ignoredDir := filepath.Join(dir, "node_modules", "pkg")
	if err := os.MkdirAll(ignoredDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(cleanFile, []byte("const x = 1;\nexport { x };\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyFile, []byte("var x = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ignoredDir, "ignored.js"), []byte("var ignored = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Clean file passes with exit 0.
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--json", "--check", "--fail-on-diff", cleanFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("clean --fail-on-diff: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	cleanEnv := decodeEnvelope(t, stdout.String())
	if !cleanEnv.OK || cleanEnv.Migration == nil || cleanEnv.Migration.ChangedFiles != 0 || len(cleanEnv.Diagnostics) != 0 {
		t.Fatalf("unexpected clean envelope: %#v", cleanEnv)
	}

	// Legacy file fails with ERR_MIGRATE_DIFF (exit 1), retaining stats.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--json", "--check", "--fail-on-diff", legacyFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || stderr.Len() != 0 {
		t.Fatalf("legacy --fail-on-diff json: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	legacyEnv := decodeEnvelope(t, stdout.String())
	if legacyEnv.OK || legacyEnv.Migration == nil || legacyEnv.Migration.ChangedFiles != 1 || legacyEnv.Migration.Totals.VarDeclarations != 1 {
		t.Fatalf("unexpected legacy envelope: %#v", legacyEnv)
	}
	if len(legacyEnv.Diagnostics) != 1 || legacyEnv.Diagnostics[0].Code != diagCodeMigrateDiff || legacyEnv.Diagnostics[0].Hint == "" {
		t.Fatalf("expected ERR_MIGRATE_DIFF with hint, got %#v", legacyEnv.Diagnostics)
	}

	// Text mode reports MigrationRequired and hint.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--check", "--fail-on-diff", legacyFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || !strings.Contains(stderr.String(), "MigrationRequired") || !strings.Contains(stderr.String(), "hint:") {
		t.Fatalf("legacy --fail-on-diff text: code=%d stderr=%q", code, stderr.String())
	}

	// Stdin clean vs legacy.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--json", "--check", "--fail-on-diff", "-"},
		Cwd:    dir,
		Stdin:  strings.NewReader("const ok = 1;\n"),
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("stdin clean --fail-on-diff: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--json", "--check", "--fail-on-diff", "-"},
		Cwd:    dir,
		Stdin:  strings.NewReader("var legacy = 1;\n"),
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || stderr.Len() != 0 {
		t.Fatalf("stdin legacy --fail-on-diff: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	stdinEnv := decodeEnvelope(t, stdout.String())
	if len(stdinEnv.Diagnostics) != 1 || stdinEnv.Diagnostics[0].Code != diagCodeMigrateDiff {
		t.Fatalf("expected stdin ERR_MIGRATE_DIFF, got %#v", stdinEnv.Diagnostics)
	}

	// Directory skips node_modules and fails only for legacyFile.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "migrate", "--json", "--check", "--fail-on-diff", dir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || stderr.Len() != 0 {
		t.Fatalf("dir --fail-on-diff: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	dirEnv := decodeEnvelope(t, stdout.String())
	if dirEnv.Migration == nil || len(dirEnv.Migration.Files) != 2 || dirEnv.Migration.ChangedFiles != 1 {
		t.Fatalf("expected 2 files (node_modules skipped) and 1 changed, got %#v", dirEnv.Migration)
	}
	if len(dirEnv.Diagnostics) != 1 || dirEnv.Diagnostics[0].Code != diagCodeMigrateDiff {
		t.Fatalf("expected 1 ERR_MIGRATE_DIFF for dir, got %#v", dirEnv.Diagnostics)
	}

	// Usage conflicts return exit 2.
	for _, args := range [][]string{
		{"migrate", "--fail-on-diff", legacyFile},
		{"migrate", "--check", "--fail-on-diff", "-w", legacyFile},
		{"migrate", "--check", "--fail-on-diff", "-o", filepath.Join(dir, "out.js"), legacyFile},
	} {
		stdout.Reset()
		stderr.Reset()
		got := Run(Invocation{
			Argv:       append([]string{"/tmp/coldmoon"}, args...),
			Cwd:        dir,
			Stdout:     &stdout,
			Stderr:     &stderr,
			StdinIsTTY: true,
		})
		if got != 2 {
			t.Fatalf("args %v: code=%d, want 2; stderr=%q", args, got, stderr.String())
		}
	}
}
