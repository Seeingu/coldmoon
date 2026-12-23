package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func TestCLIEngineModesAndStats(t *testing.T) {
	script := `function fib(n) { if (n <= 1) return n; return fib(n - 1) + fib(n - 2); } fib(12);`

	for _, engine := range []string{"ast", "vm", "jit"} {
		t.Run(engine, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(Invocation{
				Argv:   []string{"/tmp/coldmoon", "--engine", engine, "--jit-stats", "--json", "-p", script},
				Cwd:    t.TempDir(),
				Stdout: &stdout,
				Stderr: &stderr,
			})
			if code != 0 || stderr.Len() != 0 {
				t.Fatalf("engine=%s code=%d stderr=%q stdout=%q", engine, code, stderr.String(), stdout.String())
			}
			env := decodeEnvelope(t, stdout.String())
			if !env.OK || env.Result == nil || env.Result.Formatted != "144" {
				t.Fatalf("unexpected envelope: %#v", env)
			}
			if env.EngineStats == nil {
				t.Fatalf("missing engineStats in --json --jit-stats output")
			}
			if engine == "vm" && env.EngineStats.BytecodeCompiled == 0 {
				t.Fatalf("expected bytecodeCompiled > 0 for vm, got %+v", env.EngineStats)
			}
			if engine == "jit" && env.EngineStats.JITCompiled == 0 {
				t.Fatalf("expected jitCompiled > 0 for jit, got %+v", env.EngineStats)
			}
		})
	}

	// Text mode --jit-stats and --dump-bytecode / --dump-ir.
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "--engine=jit", "--dump-bytecode", "--dump-ir", "--jit-stats", "-p", script},
		Cwd:    t.TempDir(),
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || strings.TrimSpace(stdout.String()) != "144" {
		t.Fatalf("text jit mode: code=%d stdout=%q stderr=%q", code, stdout.String(), stderr.String())
	}
	if !strings.Contains(stderr.String(), "BytecodeFunc fib") || !strings.Contains(stderr.String(), "IRFunction fib") || !strings.Contains(stderr.String(), "[engine=jit]") {
		t.Fatalf("missing dump/stats output in stderr:\n%s", stderr.String())
	}

	// Invalid --engine returns exit 2.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "--engine", "turbo", "-e", "1"},
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 2 {
		t.Fatalf("invalid engine code=%d, want 2", code)
	}

	// --describe lists --engine.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "--describe"},
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 {
		t.Fatalf("describe failed: %d", code)
	}
	var doc describeDocument
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatalf("invalid describe JSON: %v", err)
	}
	found := false
	for _, opt := range doc.Options {
		if opt.Long == "--engine" {
			found = true
		}
	}
	if !found {
		t.Fatalf("--describe missing --engine option")
	}
}
