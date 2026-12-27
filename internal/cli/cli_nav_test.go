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
