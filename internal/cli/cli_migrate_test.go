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
	if len(doc.Subcommands) != 1 || doc.Subcommands[0].Name != "migrate" {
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
