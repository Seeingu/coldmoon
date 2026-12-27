package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCheckSubcommandDirJSONAndText(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "node_modules", "ignored"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ok.ts"), []byte("export const add = (a: number, b: number): number => a + b;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "ok.js"), []byte("export const v = 42;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "node_modules", "ignored", "bad.js"), []byte("var ignored = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	// Passing directory check in JSON mode.
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:       []string{"/tmp/coldmoon", "check", "--json", dir},
		Cwd:        dir,
		Stdout:     &stdout,
		Stderr:     &stderr,
		StdinIsTTY: true,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("check ok json: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	env := decodeEnvelope(t, stdout.String())
	if !env.OK || env.Mode != "check" || env.Check == nil || env.Check.CheckedFiles != 2 || env.Check.PassedFiles != 2 || env.Check.FailedFiles != 0 {
		t.Fatalf("unexpected check report: %#v", env)
	}

	// Add a failing TS file and verify multi-diagnostic collection.
	if err := os.WriteFile(filepath.Join(dir, "bad.ts"), []byte("const a: number = 'x';\nconst b: string = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:       []string{"/tmp/coldmoon", "check", "--json", dir},
		Cwd:        dir,
		Stdout:     &stdout,
		Stderr:     &stderr,
		StdinIsTTY: true,
	})
	if code != 1 || stderr.Len() != 0 {
		t.Fatalf("check fail json: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	failEnv := decodeEnvelope(t, stdout.String())
	if failEnv.OK || failEnv.Check == nil || failEnv.Check.FailedFiles != 1 || failEnv.Check.PassedFiles != 2 || len(failEnv.Diagnostics) < 2 {
		t.Fatalf("unexpected failing check report: %#v", failEnv)
	}

	// Text mode summary.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:       []string{"/tmp/coldmoon", "check", dir},
		Cwd:        dir,
		Stdout:     &stdout,
		Stderr:     &stderr,
		StdinIsTTY: true,
	})
	if code != 1 {
		t.Fatalf("check fail text: code=%d", code)
	}
	if !strings.Contains(stdout.String(), "checked 3 file(s): 2 passed, 1 failed") {
		t.Fatalf("unexpected text summary: %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "TypeError") || !strings.Contains(stderr.String(), "^") {
		t.Fatalf("expected caret diagnostic on stderr, got %q", stderr.String())
	}

	// Usage error & missing path.
	for _, tc := range []struct {
		args []string
		want int
	}{
		{[]string{"check", "--bad-flag"}, 2},
		{[]string{"check", filepath.Join(dir, "missing.ts")}, 1},
	} {
		stdout.Reset()
		stderr.Reset()
		got := Run(Invocation{
			Argv:       append([]string{"/tmp/coldmoon"}, tc.args...),
			Cwd:        dir,
			Stdout:     &stdout,
			Stderr:     &stderr,
			StdinIsTTY: true,
		})
		if got != tc.want {
			t.Fatalf("args %v: code=%d want=%d stderr=%q", tc.args, got, tc.want, stderr.String())
		}
	}
}
