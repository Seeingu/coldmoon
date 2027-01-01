package tests

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/runtime"
)

type oracleCase struct {
	name string
	code string
}

var subsetOracleCases = []oracleCase{
	{
		name: "numeric_loop",
		code: `function numericLoop(n: number): number {
  let acc: number = 0;
  for (let i: number = 0; i < n; i++) {
    acc = (acc + ((i * 3) ^ (i >> 1))) | 0;
  }
  return acc;
}
console.log(numericLoop(1000));
`,
	},
	{
		name: "recursive_fib",
		code: `function fib(n: number): number {
  if (n <= 1) return n;
  return fib(n - 1) + fib(n - 2);
}
console.log(fib(16));
`,
	},
	{
		name: "typeof_null_and_narrowing",
		code: `function classify(v: string | number | null | { tag: string }): string {
  if (v === null) return "null";
  if (typeof v === "string") return "s:" + v;
  if (typeof v === "number") return "n:" + String(v);
  if (typeof v === "object") return "o:" + v.tag;
  return "other";
}
console.log(typeof null, classify(null), classify("ok"), classify(7), classify({ tag: "x" }));
`,
	},
	{
		name: "classes_and_interfaces",
		code: `interface Metric {
  score(): number;
}
class Vec2 implements Metric {
  x: number;
  y: number;
  constructor(x: number, y: number) {
    this.x = x;
    this.y = y;
  }
  score(): number {
    return this.x * this.x + this.y * this.y;
  }
}
const v = new Vec2(3, 4);
console.log(v.score());
`,
	},
	{
		name: "closures_and_higher_order",
		code: `function makeAdder(base: number): (n: number) => number {
  let acc = base;
  return (n: number): number => {
    acc = (acc + n) | 0;
    return acc;
  };
}
const add = makeAdder(10);
console.log(add(1), add(2), add(3));
`,
	},
	{
		name: "generics_and_discriminated_union",
		code: `type Result<T, E> =
  | { readonly ok: true; readonly value: T }
  | { readonly ok: false; readonly error: E };

function mapResult<T, U, E>(r: Result<T, E>, fn: (v: T) => U): Result<U, E> {
  if (r.ok) {
    return { ok: true, value: fn(r.value) };
  }
  return r;
}

const r1 = mapResult<number, number, string>({ ok: true, value: 21 }, (x) => x * 2);
const r2 = mapResult<number, number, string>({ ok: false, error: "bad" }, (x) => x * 2);
console.log(r1.ok ? r1.value : r1.error, r2.ok ? r2.value : r2.error);
`,
	},
	{
		name: "arrays_and_objects",
		code: `function sumArray(xs: number[]): number {
  let s = 0;
  for (let i = 0; i < xs.length; i++) {
    s = s + xs[i];
  }
  return s;
}
function objLoop(n: number): number {
  const o = { x: 1, y: 2, z: 3 };
  let sum = 0;
  for (let i = 0; i < n; i++) {
    o.x = o.x + o.y;
    o.y = o.z + 1;
    sum = (sum + o.x) | 0;
  }
  return sum;
}
console.log(sumArray([10, 20, 30, 40]), objLoop(500));
`,
	},
	{
		name: "try_catch_and_finally",
		code: `function safe(x: number): string {
  let tag = "ok";
  try {
    if (x < 0) throw new Error("neg");
    return String(x * 2) + ":" + tag;
  } catch (e) {
    tag = "err";
    return (e instanceof Error ? e.message : "unknown") + ":" + tag;
  }
}
console.log(safe(4), safe(-1));
`,
	},
	{
		name: "promises_and_async",
		code: `async function compute(): Promise<number> {
  const a = await Promise.resolve(19);
  const b = await Promise.resolve(23);
  return a + b;
}
compute().then((v: number) => console.log(v));
`,
	},
	{
		name: "strict_object_and_contextual_idents",
		code: `const from = 1;
const as = 2;
const of = [3, 4];
const async = (x: number): number => x + 1;
let total = from + as + async(5);
for (const item of of) {
  total += item;
}
console.log(total);
`,
	},
	{
		name: "bitwise_toint32_edge_cases",
		code: `console.log(
  (2147483648 | 0),
  (-2147483649 | 0),
  (NaN | 0),
  (Infinity | 0),
  (-Infinity | 0),
  ((-1) >>> 0),
  (4294967297 | 0),
  (1 << 33)
);
`,
	},
}

func runOracleInColdmoon(t *testing.T, mode coldmoon.ExecutionEngine, name, code string) string {
	t.Helper()
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	agent.SetEngineConfig(coldmoon.EngineConfig{Mode: mode, JITThreshold: 2})
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	var stdout, stderr bytes.Buffer
	runtime.RegisterTerminalRuntimeWithOptions(realm, runtime.TerminalOptions{
		Stdout: &stdout,
		Stderr: &stderr,
	})
	_, err := coldmoon.EvaluateSource(coldmoon.Source{
		Text:   code,
		Name:   name + ".ts",
		Kind:   coldmoon.SourceModule,
		Syntax: coldmoon.SyntaxTS,
	}, realm)
	if err != nil {
		t.Fatalf("[%s/%s] unexpected error: %v (stderr=%q)", name, mode, err, stderr.String())
	}
	if stderr.Len() != 0 {
		t.Fatalf("[%s/%s] unexpected stderr: %q", name, mode, stderr.String())
	}
	return stdout.String()
}

// TestSubsetOracle verifies that every pure TypeScript workload produces
// identical output across EngineAST, EngineVM, EngineJIT, and (when available
// on PATH) live Node.js executing the exact same .ts file.
func TestSubsetOracle(t *testing.T) {
	nodePath, nodeErr := exec.LookPath("node")
	tmpDir := t.TempDir()

	for _, tc := range subsetOracleCases {
		t.Run(tc.name, func(t *testing.T) {
			astOut := runOracleInColdmoon(t, coldmoon.EngineAST, tc.name, tc.code)
			vmOut := runOracleInColdmoon(t, coldmoon.EngineVM, tc.name, tc.code)
			jitOut := runOracleInColdmoon(t, coldmoon.EngineJIT, tc.name, tc.code)

			if vmOut != astOut {
				t.Fatalf("VM output %q != AST output %q", vmOut, astOut)
			}
			if jitOut != astOut {
				t.Fatalf("JIT output %q != AST output %q", jitOut, astOut)
			}

			if nodeErr == nil {
				tsPath := filepath.Join(tmpDir, tc.name+".ts")
				if err := os.WriteFile(tsPath, []byte(tc.code), 0o600); err != nil {
					t.Fatal(err)
				}
				cmd := exec.Command(nodePath, tsPath)
				var nodeStdout, nodeStderr bytes.Buffer
				cmd.Stdout = &nodeStdout
				cmd.Stderr = &nodeStderr
				if err := cmd.Run(); err != nil {
					t.Fatalf("node failed on %s: %v (stderr=%q)", tc.name, err, nodeStderr.String())
				}
				if astOut != nodeStdout.String() {
					t.Fatalf("Coldmoon output %q != Node output %q", astOut, nodeStdout.String())
				}
			}
		})
	}
}
