package cli

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Seeingu/coldmoon/std"
)

func TestDescribeIncludesAllStdModules(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"coldmoon", "--describe"},
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stderr=%q)", code, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", stderr.String())
	}
	var doc describeDocument
	if err := json.Unmarshal(stdout.Bytes(), &doc); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	catalog := std.Catalog()
	if len(doc.StdModules) != len(catalog) {
		t.Fatalf("len(stdModules) = %d, want %d", len(doc.StdModules), len(catalog))
	}
	for i, want := range catalog {
		got := doc.StdModules[i]
		if got.Specifier != want.Specifier || got.Pure != want.Pure || got.Capability != want.Capability {
			t.Fatalf("stdModules[%d] = %+v, want %+v", i, got, want)
		}
	}
}

func TestJSONModeCapturesStdIOAndTypeChecksStd(t *testing.T) {
	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv: []string{
			"coldmoon", "--json", "--ts", "--input-type", "module",
			"-e", `import { join } from "std:path"; import { println, eprintln } from "std:io"; println(join("a", "b")); eprintln("warn");`,
		},
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 (stdout=%s stderr=%s)", code, stdout.String(), stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("CLI stderr must be empty in --json mode, got %q", stderr.String())
	}
	var env jsonEnvelope
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if !env.OK || env.Stdout == nil || !strings.Contains(*env.Stdout, "b") || env.Stderr == nil || *env.Stderr != "warn\n" {
		t.Fatalf("unexpected envelope: %+v", env)
	}

	// Type-check error on wrong arg type to std:path.join.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv: []string{
			"coldmoon", "--json", "--check", "--ts", "--input-type", "module",
			"-e", `import { join } from "std:path"; const n: number = join("a", "b");`,
		},
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 {
		t.Fatalf("check exit code = %d, want 1 (stdout=%s)", code, stdout.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("CLI stderr must be empty in --json mode, got %q", stderr.String())
	}
	var checkEnv jsonEnvelope
	if err := json.Unmarshal(stdout.Bytes(), &checkEnv); err != nil {
		t.Fatalf("invalid check JSON: %v", err)
	}
	if checkEnv.OK || len(checkEnv.Diagnostics) == 0 || checkEnv.Diagnostics[0].Code != diagCodeType {
		t.Fatalf("expected ERR_TYPE diagnostic, got %+v", checkEnv)
	}
}

func TestCLIStdAcrossEngines(t *testing.T) {
	for _, engine := range []string{"ast", "vm", "jit"} {
		t.Run(engine, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			code := Run(Invocation{
				Argv: []string{
					"coldmoon", "--engine", engine, "--ts", "--input-type", "module",
					"-e", `import { ok, unwrap } from "std:result"; import { range } from "std:iter"; import { println } from "std:io"; println(unwrap(ok(range(1, 5).sum())));`,
				},
				Stdout: &stdout,
				Stderr: &stderr,
			})
			if code != 0 {
				t.Fatalf("engine %s exit code = %d, stderr=%q", engine, code, stderr.String())
			}
			if stdout.String() != "10\n" {
				t.Fatalf("engine %s stdout = %q, want %q", engine, stdout.String(), "10\n")
			}
		})
	}
}
