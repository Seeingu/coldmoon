package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCLITypeScriptFileExecutionAndCheck(t *testing.T) {
	dir := t.TempDir()
	writeTemp := func(name, content string) string {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.WriteFile(full, []byte(content), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return full
	}

	writeTemp("types.ts", `
export interface Item {
  label: string;
  count: number;
}
`)
	writeTemp("helper.ts", `
export enum Kind {
  Plus = 1,
  Double = 2,
}
export function apply(kind: Kind, value: number): number {
  return kind === Kind.Plus ? value + 1 : value * 2;
}
`)
	mainFile := writeTemp("main.ts", `
import type { Item } from "./types.ts";
import { Kind, apply } from "./helper.js";

const item: Item = { label: "apples", count: apply(Kind.Double, 21) };
console.log(item.label + ":" + item.count);
`)

	// --check succeeds on valid multi-file TS project.
	var checkOut, checkErr bytes.Buffer
	status := Run(Invocation{
		Argv:   []string{"coldmoon", "--check", mainFile},
		Cwd:    dir,
		Stdout: &checkOut,
		Stderr: &checkErr,
	})
	if status != 0 {
		t.Fatalf("--check status = %d, stderr = %q", status, checkErr.String())
	}

	// Direct execution of .ts file auto-detects TypeScript mode and runs.
	var stdout, stderr bytes.Buffer
	status = Run(Invocation{
		Argv:   []string{"coldmoon", mainFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if status != 0 {
		t.Fatalf("run status = %d, stderr = %q", status, stderr.String())
	}
	if got := strings.TrimSpace(stdout.String()); got != "apples:42" {
		t.Fatalf("stdout = %q, want %q", got, "apples:42")
	}

	// Type error in .ts file fails BEFORE execution (no stdout emitted).
	badFile := writeTemp("bad.ts", `
console.log("should not run");
const n: number = "not a number";
`)
	stdout.Reset()
	stderr.Reset()
	status = Run(Invocation{
		Argv:   []string{"coldmoon", badFile},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if status != 1 {
		t.Fatalf("bad.ts status = %d, want 1", status)
	}
	if stdout.Len() != 0 {
		t.Fatalf("bad.ts executed despite type error, stdout = %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "TypeError:") || !strings.Contains(stderr.String(), "not assignable") {
		t.Fatalf("bad.ts stderr = %q, want formatted TypeError", stderr.String())
	}
}

func TestCLITypeScriptInlineFlagsAndStatefulREPL(t *testing.T) {
	// --ts -p evaluates and prints typed expression.
	var stdout, stderr bytes.Buffer
	status := Run(Invocation{
		Argv:   []string{"coldmoon", "--ts", "-p", `const add = (a: number, b: number): number => a + b; add(20, 22)`},
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if status != 0 || strings.TrimSpace(stdout.String()) != "42" {
		t.Fatalf("--ts -p status=%d stdout=%q stderr=%q", status, stdout.String(), stderr.String())
	}

	// Stateful TS REPL: multi-line interface + enum + persistent types + non-fatal type error recovery.
	replInput := strings.Join([]string{
		"interface Box {",
		"  value: number;",
		"}",
		"const b: Box = { value: 40 };",
		"const bad: string = b.value;",
		"b.value + 2",
		".exit",
	}, "\n") + "\n"

	stdout.Reset()
	stderr.Reset()
	status = Run(Invocation{
		Argv:       []string{"coldmoon", "--ts"},
		Stdin:      strings.NewReader(replInput),
		Stdout:     &stdout,
		Stderr:     &stderr,
		StdinIsTTY: true,
	})
	if status != 0 {
		t.Fatalf("TS REPL status = %d, stderr = %q", status, stderr.String())
	}
	if !strings.Contains(stderr.String(), "TypeError:") {
		t.Fatalf("TS REPL expected TypeError for bad submission, stderr = %q", stderr.String())
	}
	if !strings.Contains(stdout.String(), "42") {
		t.Fatalf("TS REPL expected 42 after continuing session, stdout = %q", stdout.String())
	}
	if !strings.Contains(stdout.String(), "... ") {
		t.Fatalf("TS REPL expected continuation prompt '... ', stdout = %q", stdout.String())
	}

	// `-i file.ts` inherits SyntaxTS into the interactive REPL session.
	dir := t.TempDir()
	entryFile := filepath.Join(dir, "init.ts")
	if err := os.WriteFile(entryFile, []byte("const seed: number = 100;\nconsole.log(seed);\n"), 0o600); err != nil {
		t.Fatalf("write init.ts: %v", err)
	}
	stdout.Reset()
	stderr.Reset()
	status = Run(Invocation{
		Argv:       []string{"coldmoon", "-i", entryFile},
		Cwd:        dir,
		Stdin:      strings.NewReader("const x: number = 7; x * 6\n.exit\n"),
		Stdout:     &stdout,
		Stderr:     &stderr,
		StdinIsTTY: true,
	})
	if status != 0 {
		t.Fatalf("-i init.ts status = %d, stderr = %q", status, stderr.String())
	}
	if !strings.Contains(stdout.String(), "100") || !strings.Contains(stdout.String(), "42") {
		t.Fatalf("-i init.ts stdout = %q, want both 100 and 42", stdout.String())
	}
}
