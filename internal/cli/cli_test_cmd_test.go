package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTestSubcommandStdTestingAndFilter(t *testing.T) {
	dir := t.TempDir()
	tsTest := `import { describe, test, skip } from "std:testing";
import { equal } from "std:assert";

describe("math", () => {
  test("adds numbers", () => {
    equal(2 + 2, 4);
  });
  test("async resolves", async () => {
    const v: number = await Promise.resolve(7);
    equal(v, 7);
  });
  skip("pending feature", () => {
    throw new Error("should not run");
  });
});
`
	plainAssert := `assertEqual(1 + 1, 2);`
	if err := os.WriteFile(filepath.Join(dir, "math_test.ts"), []byte(tsTest), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "plain.test.js"), []byte(plainAssert), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "helper.ts"), []byte("export const ignored = 1;\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	var stdout, stderr bytes.Buffer
	code := Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "test", "--json", dir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("test ok json: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	env := decodeEnvelope(t, stdout.String())
	if !env.OK || env.Mode != "test" || env.Test == nil {
		t.Fatalf("unexpected test envelope: %#v", env)
	}
	if env.Test.Total != 4 || env.Test.Passed != 3 || env.Test.Failed != 0 || env.Test.Skipped != 1 {
		t.Fatalf("unexpected test counts: %#v", env.Test)
	}

	// Filter with regex.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "test", "--json", "--filter", "/adds/", dir},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("test filter: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	fEnv := decodeEnvelope(t, stdout.String())
	if !fEnv.OK || fEnv.Test == nil || fEnv.Test.Total != 1 || fEnv.Test.Passed != 1 {
		t.Fatalf("unexpected filtered report: %#v", fEnv.Test)
	}

	// Failing test file.
	failing := `import { test } from "std:testing";
import { equal } from "std:assert";
test("boom", () => { equal(1, 2); });
`
	failPath := filepath.Join(dir, "fail_test.ts")
	if err := os.WriteFile(failPath, []byte(failing), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "test", failPath},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 {
		t.Fatalf("failing test: code=%d, want 1", code)
	}
	if !strings.Contains(stdout.String(), "FAIL ") || !strings.Contains(stdout.String(), "1 failed") {
		t.Fatalf("unexpected failing text stdout: %q", stdout.String())
	}

	// Unhandled rejection fails the file.
	rejPath := filepath.Join(dir, "rej_test.js")
	if err := os.WriteFile(rejPath, []byte(`Promise.reject(new Error("unhandled"));`), 0o600); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "test", "--json", rejPath},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || stderr.Len() != 0 {
		t.Fatalf("rejection test: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	rejEnv := decodeEnvelope(t, stdout.String())
	if rejEnv.OK || len(rejEnv.Diagnostics) == 0 || rejEnv.Diagnostics[0].Code != diagCodeUnhandledRejection {
		t.Fatalf("expected ERR_UNHANDLED_REJECTION, got %#v", rejEnv)
	}

	// Usage error.
	stdout.Reset()
	stderr.Reset()
	code = Run(Invocation{
		Argv:   []string{"/tmp/coldmoon", "test", "--unknown"},
		Cwd:    dir,
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 2 {
		t.Fatalf("usage error: code=%d want 2", code)
	}
}
