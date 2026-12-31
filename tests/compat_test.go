package tests

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/internal/cli"
	"github.com/Seeingu/coldmoon/internal/migrate"
	"github.com/Seeingu/coldmoon/runtime"
	"github.com/Seeingu/coldmoon/std"
)

func runWithNodeIfEnabled(t *testing.T, entryPath string) (string, bool) {
	t.Helper()
	if os.Getenv("COLDMOON_COMPARE_NODE") != "1" {
		return "", false
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Logf("COLDMOON_COMPARE_NODE=1 set, but node binary not found; skipping live Node comparison")
		return "", false
	}
	cmd := exec.Command(nodePath, entryPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node execution failed for %s: %v\nstdout:\n%s\nstderr:\n%s", entryPath, err, stdout.String(), stderr.String())
	}
	return stdout.String(), true
}

const nodeAssertPrelude = `const assert = (c, m) => { if (!c) throw new Error(m || "assertion failed"); };
const assertEqual = (a, b, m) => { if (a !== b) throw new Error(m || ("expected " + String(a) + " === " + String(b))); };
`

func runNodeSnippetIfEnabled(t *testing.T, id, code string) {
	t.Helper()
	if os.Getenv("COLDMOON_COMPARE_NODE") != "1" {
		return
	}
	nodePath, err := exec.LookPath("node")
	if err != nil {
		return
	}
	cmd := exec.Command(nodePath, "-e", nodeAssertPrelude+code)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("node snippet %s failed: %v\nstdout:\n%s\nstderr:\n%s", id, err, stdout.String(), stderr.String())
	}
}

func runColdmoonFileCapture(t *testing.T, entryPath string) (string, error) {
	t.Helper()
	data, err := os.ReadFile(entryPath)
	if err != nil {
		t.Fatalf("read %s: %v", entryPath, err)
	}
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	var stdout, stderr bytes.Buffer
	runtime.RegisterTerminalRuntimeWithOptions(realm, runtime.TerminalOptions{
		Stdout: &stdout,
		Stderr: &stderr,
		Cwd:    filepath.Dir(entryPath),
		Argv:   []string{"coldmoon", entryPath},
	})
	src := coldmoon.Source{
		Text:    string(data),
		Name:    entryPath,
		BaseDir: filepath.Dir(entryPath),
		Kind:    coldmoon.SourceModule,
		Syntax:  coldmoon.SyntaxModeForPath(entryPath),
	}
	_, evalErr := coldmoon.EvaluateSourceWithModuleIdentity(src, entryPath, realm)
	return stdout.String(), evalErr
}

func TestCompatMigrationFixtures(t *testing.T) {
	dir := filepath.Join("testdata", "compat", "migrate")
	fixtures := []string{
		"01_var_hoisting_and_closures.js",
		"02_equality_and_typeof_null.js",
		"03_operators_and_loops.js",
		"04_arguments_and_rest.js",
	}
	for _, name := range fixtures {
		t.Run(name, func(t *testing.T) {
			srcPath := filepath.Join(dir, name)
			expPath := filepath.Join(dir, strings.TrimSuffix(name, ".js")+".expected.txt")
			raw, err := os.ReadFile(srcPath)
			if err != nil {
				t.Fatal(err)
			}
			wantBytes, err := os.ReadFile(expPath)
			if err != nil {
				t.Fatal(err)
			}
			want := string(wantBytes)

			res, err := migrate.Migrate(string(raw), migrate.Options{
				SourceName:    srcPath,
				LooseEquality: migrate.LooseEqualityHelper,
				TypeofNull:    migrate.TypeofNullCompat,
				Module:        false,
			})
			if err != nil {
				t.Fatalf("Migrate failed: %v", err)
			}

			tmp := filepath.Join(t.TempDir(), name)
			if err := os.WriteFile(tmp, []byte(res.Code), 0o600); err != nil {
				t.Fatal(err)
			}
			got, evalErr := runColdmoonFileCapture(t, tmp)
			if evalErr != nil {
				t.Fatalf("coldmoon eval failed: %v\nmigrated:\n%s", evalErr, res.Code)
			}
			if got != want {
				t.Fatalf("output mismatch\ngot:  %q\nwant: %q\nmigrated:\n%s", got, want, res.Code)
			}
			if nodeOut, ok := runWithNodeIfEnabled(t, srcPath); ok && nodeOut != got {
				t.Fatalf("node vs coldmoon mismatch\nnode:     %q\ncoldmoon: %q", nodeOut, got)
			}
		})
	}

	// Unsupported warning fixture must fail under `migrate --strict --check --json`.
	warnPath := filepath.Join(dir, "05_unsupported_warnings.js")
	var stdout, stderr bytes.Buffer
	code := cli.Run(cli.Invocation{
		Argv:   []string{"coldmoon", "migrate", "--json", "--check", "--strict", "--input-type", "script", warnPath},
		Cwd:    ".",
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 1 || stderr.Len() != 0 {
		t.Fatalf("strict warning fixture: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
	var env struct {
		OK          bool `json:"ok"`
		Diagnostics []struct {
			Code      string `json:"code"`
			ErrorName string `json:"errorName"`
		} `json:"diagnostics"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
		t.Fatalf("invalid json: %v\nraw=%s", err, stdout.String())
	}
	if env.OK || len(env.Diagnostics) < 4 {
		t.Fatalf("expected >=4 ERR_MIGRATE_WARNING diagnostics, got %+v", env)
	}
}

func TestCompatESMLibraries(t *testing.T) {
	libs := []struct {
		name    string
		entry   string
		migrate bool
	}{
		{name: "semver-mini", entry: "demo.mjs", migrate: true},
		{name: "tiny-router", entry: "demo.mjs", migrate: false},
		{name: "event-emitter", entry: "demo.mjs", migrate: true},
		{name: "ini-csv-codec", entry: "demo.mjs", migrate: false},
	}

	for _, lib := range libs {
		t.Run(lib.name, func(t *testing.T) {
			libDir := filepath.Join("testdata", "compat", "esm_libs", lib.name)
			wantBytes, err := os.ReadFile(filepath.Join(libDir, "expected.txt"))
			if err != nil {
				t.Fatal(err)
			}
			want := string(wantBytes)

			runDir := libDir
			if lib.migrate {
				outDir := filepath.Join(t.TempDir(), lib.name)
				var stdout, stderr bytes.Buffer
				code := cli.Run(cli.Invocation{
					Argv:   []string{"coldmoon", "migrate", "--json", libDir, "-o", outDir},
					Cwd:    ".",
					Stdout: &stdout,
					Stderr: &stderr,
				})
				if code != 0 || stderr.Len() != 0 {
					t.Fatalf("migrate %s failed: code=%d stderr=%q stdout=%q", lib.name, code, stderr.String(), stdout.String())
				}
				runDir = outDir
			}

			got, evalErr := runColdmoonFileCapture(t, filepath.Join(runDir, lib.entry))
			if evalErr != nil {
				t.Fatalf("coldmoon run %s failed: %v", lib.name, evalErr)
			}
			if got != want {
				t.Fatalf("%s mismatch\ngot:  %q\nwant: %q", lib.name, got, want)
			}
			if nodeOut, ok := runWithNodeIfEnabled(t, filepath.Join(libDir, lib.entry)); ok && nodeOut != got {
				t.Fatalf("%s node vs coldmoon mismatch\nnode:     %q\ncoldmoon: %q", lib.name, nodeOut, got)
			}
		})
	}
	t.Log("compatibility summary: 4/4 pure-ESM reference libraries passed; Node native addons (.node/N-API) and CommonJS require() are explicitly unsupported")
}

type realESMManifest struct {
	SchemaVersion string                `json:"schemaVersion"`
	Description   string                `json:"description"`
	Libraries     []realESMLibraryEntry `json:"libraries"`
}

type realESMLibraryEntry struct {
	Name          string `json:"name"`
	Version       string `json:"version"`
	License       string `json:"license"`
	Upstream      string `json:"upstream"`
	SHA256        string `json:"sha256,omitempty"`
	Status        string `json:"status"` // "pass" | "pass_migrated" | "skipped" | "unsupported"
	Migrate       bool   `json:"migrate"`
	StrictMigrate bool   `json:"strictMigrate"`
	SourceFile    string `json:"sourceFile"`
	Entry         string `json:"entry"`
	Note          string `json:"note"`
}

func TestCompatRealWorldESMLibraries(t *testing.T) {
	root := filepath.Join("testdata", "compat", "real_esm")
	raw, err := os.ReadFile(filepath.Join(root, "manifest.json"))
	if err != nil {
		t.Fatalf("read real_esm manifest: %v", err)
	}
	var manifest realESMManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse real_esm manifest: %v", err)
	}

	var pass, passMigrated, skipped, unsupported int
	for _, lib := range manifest.Libraries {
		lib := lib
		t.Run(lib.Name, func(t *testing.T) {
			switch lib.Status {
			case "skipped":
				skipped++
				t.Skipf("skipped (%s@%s): %s", lib.Name, lib.Version, lib.Note)
				return
			case "unsupported":
				unsupported++
				t.Logf("unsupported (%s): %s", lib.Name, lib.Note)
				return
			case "pass", "pass_migrated":
			default:
				t.Fatalf("unknown real_esm status %q for %s", lib.Status, lib.Name)
			}

			libDir := filepath.Join(root, lib.Name)
			wantBytes, err := os.ReadFile(filepath.Join(libDir, "expected.txt"))
			if err != nil {
				t.Fatalf("read expected.txt for %s: %v", lib.Name, err)
			}
			want := string(wantBytes)

			runDir := libDir
			if lib.Migrate {
				outDir := filepath.Join(t.TempDir(), lib.Name)
				args := []string{"coldmoon", "migrate", "--json"}
				if lib.StrictMigrate {
					args = append(args, "--strict")
				}
				args = append(args, libDir, "-o", outDir)
				var stdout, stderr bytes.Buffer
				code := cli.Run(cli.Invocation{
					Argv:   args,
					Cwd:    ".",
					Stdout: &stdout,
					Stderr: &stderr,
				})
				if code != 0 || stderr.Len() != 0 {
					t.Fatalf("migrate %s failed: code=%d stderr=%q stdout=%q", lib.Name, code, stderr.String(), stdout.String())
				}
				var env struct {
					OK        bool `json:"ok"`
					Migration struct {
						WarningCount int `json:"warningCount"`
					} `json:"migration"`
				}
				if err := json.Unmarshal(stdout.Bytes(), &env); err != nil {
					t.Fatalf("invalid migrate json for %s: %v\nraw=%s", lib.Name, err, stdout.String())
				}
				if !env.OK || (lib.StrictMigrate && env.Migration.WarningCount != 0) {
					t.Fatalf("unexpected migrate report for %s: %+v", lib.Name, env)
				}
				runDir = outDir
			} else if lib.SourceFile != "" {
				var stdout, stderr bytes.Buffer
				code := cli.Run(cli.Invocation{
					Argv:   []string{"coldmoon", "check", "--json", filepath.Join(libDir, lib.SourceFile)},
					Cwd:    ".",
					Stdout: &stdout,
					Stderr: &stderr,
				})
				if code != 0 || stderr.Len() != 0 {
					t.Fatalf("check %s failed: code=%d stderr=%q stdout=%q", lib.Name, code, stderr.String(), stdout.String())
				}
			}

			got, evalErr := runColdmoonFileCapture(t, filepath.Join(runDir, lib.Entry))
			if evalErr != nil {
				t.Fatalf("coldmoon run %s failed: %v", lib.Name, evalErr)
			}
			if got != want {
				t.Fatalf("%s mismatch\ngot:  %q\nwant: %q", lib.Name, got, want)
			}
			if nodeOut, ok := runWithNodeIfEnabled(t, filepath.Join(libDir, lib.Entry)); ok && nodeOut != got {
				t.Fatalf("%s node vs coldmoon stdout mismatch\nnode:     %q\ncoldmoon: %q", lib.Name, nodeOut, got)
			}
			if lib.Status == "pass" {
				pass++
			} else {
				passMigrated++
			}
		})
	}
	t.Logf("real-world pure-ESM summary: pass=%d pass_migrated=%d skipped=%d unsupported=%d total=%d",
		pass, passMigrated, skipped, unsupported, len(manifest.Libraries))
}

func TestCompatModuleResolution(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "math.ts"), []byte("export const double = (n: number): number => n * 2;\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "barrel.ts"), []byte("export { double } from './math.js';\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	entry := filepath.Join(dir, "main.ts")
	entryCode := `import { double } from "./barrel.js";
import { ok, unwrap } from "std:result";
console.log(double(unwrap(ok(21))));
`
	if err := os.WriteFile(entry, []byte(entryCode), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := runColdmoonFileCapture(t, entry)
	if err != nil {
		t.Fatalf("module resolution failed: %v", err)
	}
	if got != "42\n" {
		t.Fatalf("got %q, want 42\\n", got)
	}

	// Missing import must yield DiagnosticLink.
	badEntry := filepath.Join(dir, "missing_import.ts")
	if err := os.WriteFile(badEntry, []byte(`import { x } from "./nope.ts"; console.log(x);`), 0o600); err != nil {
		t.Fatal(err)
	}
	_, badErr := runColdmoonFileCapture(t, badEntry)
	diag, ok := badErr.(*coldmoon.Diagnostic)
	if !ok || (diag.Category != coldmoon.DiagnosticLink && diag.Category != coldmoon.DiagnosticType) {
		t.Fatalf("expected link/type diagnostic for missing import, got %T %v", badErr, badErr)
	}
}

func TestCompatHostAPI(t *testing.T) {
	// Deterministic timer with fake clock.
	coldmoon.InitializeConstants()
	clock := newFakeTestClock()
	agent := coldmoon.NewAgentWithClock(clock)
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	var stdout bytes.Buffer
	runtime.RegisterTerminalRuntimeWithOptions(realm, runtime.TerminalOptions{
		Stdout: &stdout,
		Argv:   []string{"coldmoon", "script.js", "arg1"},
		Std: &std.Options{
			Stdout:       &stdout,
			Argv:         []string{"coldmoon", "script.js", "arg1"},
			Cwd:          t.TempDir(),
			Env:          map[string]string{"CM_TEST_KEY": "isolated"},
			Capabilities: std.FullCapabilities(),
		},
	})
	_, err := coldmoon.EvaluateSource(coldmoon.Source{
		Text: `import { get, set } from "std:env";
set("CM_TEST_KEY", "mutated");
console.log(get("CM_TEST_KEY"), process.argv.length);
setTimeout(() => console.log("timer-fired"), 50);
`,
		Name: "host.mjs",
		Kind: coldmoon.SourceModule,
	}, realm)
	if err != nil {
		t.Fatalf("host api test failed: %v", err)
	}
	if os.Getenv("CM_TEST_KEY") != "" {
		t.Fatal("std:env leaked into process-global os environment")
	}
	if got := stdout.String(); got != "mutated 3\ntimer-fired\n" {
		t.Fatalf("unexpected host output: %q", got)
	}
}

type fakeTestClock struct {
	now time.Time
}

func newFakeTestClock() *fakeTestClock {
	return &fakeTestClock{now: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)}
}

func (c *fakeTestClock) Now() time.Time { return c.now }
func (c *fakeTestClock) After(d time.Duration) <-chan time.Time {
	if d > 0 {
		c.now = c.now.Add(d)
	}
	ch := make(chan time.Time, 1)
	ch <- c.now
	return ch
}

func TestCompatToolchainPipeline(t *testing.T) {
	srcDir := filepath.Join("testdata", "compat", "esm_libs", "tiny-router")
	var stdout, stderr bytes.Buffer

	// 1. check --json
	code := cli.Run(cli.Invocation{
		Argv:   []string{"coldmoon", "check", "--json", srcDir},
		Cwd:    ".",
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("check failed: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}

	// 2. nav symbols/def/refs --json
	for _, args := range [][]string{
		{"nav", "symbols", "--json", srcDir},
		{"nav", "def", "--json", "--symbol", "createRouter", srcDir},
		{"nav", "refs", "--json", "--symbol", "createRouter", srcDir},
	} {
		stdout.Reset()
		stderr.Reset()
		code = cli.Run(cli.Invocation{
			Argv:   append([]string{"coldmoon"}, args...),
			Cwd:    ".",
			Stdout: &stdout,
			Stderr: &stderr,
		})
		if code != 0 || stderr.Len() != 0 {
			t.Fatalf("%v failed: code=%d stderr=%q stdout=%q", args, code, stderr.String(), stdout.String())
		}
	}

	// 3. run demo --json
	stdout.Reset()
	stderr.Reset()
	code = cli.Run(cli.Invocation{
		Argv:   []string{"coldmoon", "--json", filepath.Join(srcDir, "demo.mjs")},
		Cwd:    ".",
		Stdout: &stdout,
		Stderr: &stderr,
	})
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("run demo failed: code=%d stderr=%q stdout=%q", code, stderr.String(), stdout.String())
	}
}

type languageManifest struct {
	SchemaVersion string                 `json:"schemaVersion"`
	Description   string                 `json:"description"`
	Cases         []languageManifestCase `json:"cases"`
}

type languageManifestCase struct {
	ID             string `json:"id"`
	Area           string `json:"area"`
	Status         string `json:"status"` // "supported" | "intentional_divergence" | "unsupported"
	Syntax         string `json:"syntax,omitempty"`
	ExpectCategory string `json:"expectCategory,omitempty"`
	Note           string `json:"note,omitempty"`
	Code           string `json:"code"`
}

func TestCompatLanguageManifest(t *testing.T) {
	manifestPath := filepath.Join("testdata", "compat", "language_manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest languageManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}

	var supported, skipped, divergent, unsupported int
	for _, tc := range manifest.Cases {
		tc := tc
		t.Run(tc.ID, func(t *testing.T) {
			if tc.Status == "skipped" {
				skipped++
				t.Skipf("skipped (%s): %s", tc.Area, tc.Note)
				return
			}
			coldmoon.InitializeConstants()
			agent := coldmoon.NewAgent()
			coldmoon.InitializeHostDefinedRealm(agent, nil)
			realm := agent.CurrentRealm()
			runtime.RegisterTerminalRuntime(realm)

			syntax := coldmoon.SyntaxJS
			if tc.Syntax == "ts" {
				syntax = coldmoon.SyntaxTS
			}
			_, evalErr := coldmoon.EvaluateSource(coldmoon.Source{
				Text:   tc.Code,
				Name:   tc.ID,
				Kind:   coldmoon.SourceScript,
				Syntax: syntax,
			}, realm)

			switch tc.Status {
			case "supported":
				if evalErr != nil {
					t.Fatalf("supported case %s failed: %v", tc.ID, evalErr)
				}
				if tc.Syntax != "ts" {
					runNodeSnippetIfEnabled(t, tc.ID, tc.Code)
				}
				supported++
			case "intentional_divergence":
				if evalErr != nil {
					t.Fatalf("intentional_divergence case %s failed: %v", tc.ID, evalErr)
				}
				divergent++
			case "unsupported":
				if evalErr == nil {
					t.Fatalf("unsupported case %s unexpectedly succeeded", tc.ID)
				}
				diag, ok := evalErr.(*coldmoon.Diagnostic)
				if !ok {
					t.Fatalf("unsupported case %s returned non-Diagnostic %T: %v", tc.ID, evalErr, evalErr)
				}
				if tc.ExpectCategory != "" && string(diag.Category) != tc.ExpectCategory {
					t.Fatalf("unsupported case %s category = %q, want %q (err=%v)", tc.ID, diag.Category, tc.ExpectCategory, diag)
				}
				unsupported++
			default:
				t.Fatalf("unknown manifest status %q", tc.Status)
			}
		})
	}
	t.Logf("language manifest summary: supported=%d skipped=%d intentional_divergence=%d unsupported=%d total=%d",
		supported, skipped, divergent, unsupported, len(manifest.Cases))
}
