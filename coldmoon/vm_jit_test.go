package coldmoon

import (
	"bytes"
	"strings"
	"testing"
)

func evalWithEngine(t *testing.T, mode ExecutionEngine, src string) (Value, EngineStats, error) {
	t.Helper()
	InitializeConstants()
	agent := NewAgent()
	agent.SetEngineConfig(EngineConfig{Mode: mode})
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	val, err := EvaluateSource(Source{Text: src, Name: "engine-test.js", Kind: SourceScript}, realm)
	return val, agent.EngineStats(), err
}

func TestDifferentialASTVMAndJIT(t *testing.T) {
	cases := []struct {
		name string
		src  string
	}{
		{
			name: "recursive fib",
			src:  `function fib(n) { if (n <= 1) return n; return fib(n - 1) + fib(n - 2); } fib(18);`,
		},
		{
			name: "numeric for loop and bitwise",
			src: `
function mix(n) {
  let acc = 0;
  for (let i = 0; i < n; i++) {
    acc = (acc + ((i * 3) ^ (i >> 1))) | 0;
  }
  return acc;
}
mix(200);`,
		},
		{
			name: "while loop with break and continue",
			src: `
function run() {
  let i = 0;
  let sum = 0;
  while (i < 50) {
    i++;
    if (i % 3 === 0) continue;
    if (i > 40) break;
    sum += i;
  }
  return sum;
}
run();`,
		},
		{
			name: "string concat and template",
			src:  "function greet(name, n) { return `hi ${name}: ` + (n + 1); } greet('cm', 41);",
		},
		{
			name: "closures and for-let per-iteration cells",
			src: `
function make() {
  const fns = [];
  for (let i = 0; i < 5; i++) {
    fns.push(() => i * 2);
  }
  let sum = 0;
  for (let j = 0; j < fns.length; j++) {
    sum += fns[j]();
  }
  return sum;
}
make();`,
		},
		{
			name: "mutable closure counter",
			src: `
function makeCounter(start) {
  let c = start;
  return () => { c += 3; return c; };
}
const next = makeCounter(10);
next() + next() + next();`,
		},
		{
			name: "switch and default",
			src: `
function pick(x) {
  switch (x) {
    case 1: return "one";
    case 2: return "two";
    default: return "other";
  }
}
pick(1) + "," + pick(2) + "," + pick(9);`,
		},
		{
			name: "labeled break and continue",
			src: `
function grid() {
  let c = 0;
  outer: for (let i = 0; i < 5; i++) {
    for (let j = 0; j < 5; j++) {
      if (j === 2) continue outer;
      if (i === 3) break outer;
      c++;
    }
  }
  return c;
}
grid();`,
		},
		{
			name: "for-of iteration",
			src: `
function sumArr(arr) {
  let total = 0;
  for (const x of arr) {
    total += x;
  }
  return total;
}
sumArr([1, 2, 3, 4, 5]);`,
		},
		{
			name: "try-catch handling throw",
			src: `
function safe(x) {
  try {
    if (x < 0) throw new Error("neg");
    return x * 2;
  } catch (e) {
    return e.message;
  }
}
safe(4) + ":" + safe(-1);`,
		},
		{
			name: "typeof null and undeclared",
			src:  `typeof null + ":" + typeof __no_such_var__ + ":" + typeof 42;`,
		},
		{
			name: "optional chaining and nullish coalescing",
			src: `
function read(o) {
  return o?.a?.b ?? "missing";
}
read({ a: { b: "ok" } }) + "|" + read({ a: null }) + "|" + read(undefined);`,
		},
		{
			name: "logical assignment",
			src: `
function f() {
  let a = null;
  a ??= 10;
  let b = 0;
  b ||= 5;
  let c = 3;
  c &&= 7;
  return a + b + c;
}
f();`,
		},
		{
			name: "objects arrays and method call",
			src: `
function objTest() {
  const o = {
    x: 10,
    add(y) { return this.x + y; }
  };
  const arr = [1, 2, 3];
  arr[1] = 20;
  o.x = 5;
  return o.x + arr[0] + arr[1] + arr[2] + arr.length;
}
objTest();`,
		},
		{
			name: "rest parameters",
			src: `
function sum(a, ...rest) {
  let s = a;
  for (let i = 0; i < rest.length; i++) {
    s += rest[i];
  }
  return s;
}
sum(10, 1, 2, 3, 4);`,
		},
		{
			name: "const reassignment throws TypeError",
			src:  `let ok = false; try { function f() { const c = 1; c = 2; } f(); } catch (e) { ok = e instanceof TypeError; } ok;`,
		},
		{
			name: "TDZ throws ReferenceError",
			src:  `let ok = false; try { function f() { const v = x; let x = 1; return v; } f(); } catch (e) { ok = e instanceof ReferenceError; } ok;`,
		},
		{
			name: "new constructor and prototype",
			src: `
function Point(x, y) {
  this.x = x;
  this.y = y;
}
const p = new Point(3, 4);
p.x + p.y;`,
		},
		{
			name: "AST fallback interop with class",
			src: `
class Box {
  constructor(v) { this.v = v; }
  double() { return this.v * 2; }
}
function compute(n) {
  const b = new Box(n);
  return b.double() + 1;
}
compute(20);`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			astVal, _, astErr := evalWithEngine(t, EngineAST, tc.src)
			if astErr != nil {
				t.Fatalf("EngineAST error: %v", astErr)
			}
			for _, mode := range []ExecutionEngine{EngineVM, EngineJIT} {
				gotVal, _, err := evalWithEngine(t, mode, tc.src)
				if err != nil {
					t.Fatalf("%s error: %v", mode, err)
				}
				if !IsStrictlyEqual(astVal, gotVal) {
					t.Fatalf("%s mismatch: got %s (%T), want %s (%T)", mode, gotVal.String(), gotVal, astVal.String(), astVal)
				}
			}
		})
	}
}

func TestJITTierUpUnboxedAndDeopt(t *testing.T) {
	InitializeConstants()
	var bcDump, irDump bytes.Buffer
	agent := NewAgent()
	agent.SetEngineConfig(EngineConfig{
		Mode:         EngineJIT,
		JITThreshold: 4,
		MaxDeopts:    2,
		DumpBytecode: &bcDump,
		DumpIR:       &irDump,
	})
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	src := `
function add(a, b) {
  return a + b;
}
let s = 0;
for (let i = 0; i < 10; i++) {
  s += add(i, 1);
}
const mixed = add("hello, ", "jit");
s + ":" + mixed;
`
	val, err := EvaluateSource(Source{Text: src, Name: "deopt.js", Kind: SourceScript}, realm)
	if err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	if val.String() != "55:hello, jit" {
		t.Fatalf("got %q, want %q", val.String(), "55:hello, jit")
	}
	stats := agent.EngineStats()
	if stats.JITCompiled == 0 || stats.JITUnboxedCompiled == 0 {
		t.Fatalf("expected unboxed JIT compilation, stats=%+v", stats)
	}
	if stats.JITDeopts == 0 {
		t.Fatalf("expected deoptimization when calling numeric JIT with strings, stats=%+v", stats)
	}
	if !strings.Contains(bcDump.String(), "BytecodeFunc add") {
		t.Fatalf("missing bytecode dump for add:\n%s", bcDump.String())
	}
	if !strings.Contains(irDump.String(), "add.f64") {
		t.Fatalf("missing specialized IR dump for add:\n%s", irDump.String())
	}
}

type recordingPass struct {
	ran bool
}

func (p *recordingPass) Name() string         { return "recording-pass" }
func (p *recordingPass) Run(*IRFunction) bool { p.ran = true; return false }

type countingBackend struct {
	compiled int
	inner    JITBackend
}

func (b *countingBackend) Name() string { return "counting" }
func (b *countingBackend) Compile(ir *IRFunction, cfg EngineConfig) (CompiledCode, error) {
	b.compiled++
	return b.inner.Compile(ir, cfg)
}

func TestPluggableJITPipelineAndBackend(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	pass := &recordingPass{}
	backend := &countingBackend{inner: NewPortableJITBackend()}
	agent.SetEngineConfig(EngineConfig{Mode: EngineJIT, JITThreshold: 2})
	agent.SetJITPipeline(&IRPipeline{Passes: append([]IRPass{pass}, DefaultIRPipeline().Passes...)})
	agent.SetJITBackend(backend)
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	val, err := EvaluateSource(Source{
		Text: `function sq(x) { return x * x; } sq(2) + sq(3) + sq(4) + sq(5);`,
		Name: "pluggable.js",
		Kind: SourceScript,
	}, realm)
	if err != nil {
		t.Fatalf("eval failed: %v", err)
	}
	if val.String() != "54" {
		t.Fatalf("got %s, want 54", val.String())
	}
	if !pass.ran {
		t.Fatalf("custom IRPass did not run")
	}
	if backend.compiled == 0 {
		t.Fatalf("custom JITBackend was not invoked")
	}
}

func TestJITUnboxedSelfRecursionAndStackOverflowGuard(t *testing.T) {
	fibSrc := `function fib(n) { if (n <= 1) return n; return fib(n - 1) + fib(n - 2); } fib(20);`
	astVal, _, astErr := evalWithEngine(t, EngineAST, fibSrc)
	if astErr != nil {
		t.Fatalf("EngineAST fib error: %v", astErr)
	}
	jitVal, jitStats, jitErr := evalWithEngine(t, EngineJIT, fibSrc)
	if jitErr != nil {
		t.Fatalf("EngineJIT fib error: %v", jitErr)
	}
	if !IsStrictlyEqual(astVal, jitVal) {
		t.Fatalf("fib(20) mismatch: got %s, want %s", jitVal.String(), astVal.String())
	}
	if jitStats.JITUnboxedCompiled == 0 {
		t.Fatalf("expected fib(20) to compile to unboxed-f64, stats=%+v", jitStats)
	}

	overflowSrc := `
function inf(n) {
  return inf(n + 1);
}
let ok = false;
try {
  inf(0);
} catch (e) {
  ok = e instanceof RangeError;
}
ok;`
	ovVal, _, ovErr := evalWithEngine(t, EngineJIT, overflowSrc)
	if ovErr != nil {
		t.Fatalf("EngineJIT overflow guard error: %v", ovErr)
	}
	if ovVal.String() != "true" {
		t.Fatalf("expected RangeError on unboxed stack overflow, got %s", ovVal.String())
	}
}

func TestJITUnboxedSelfCallRebindDeopt(t *testing.T) {
	src := `
function f(n) {
  if (n <= 0) return 0;
  return f(n - 1) + 1;
}
const a = f(25);
const orig = f;
f = function(n) { return 100 + n; };
const b = orig(5);
a + ":" + b;`
	astVal, _, astErr := evalWithEngine(t, EngineAST, src)
	if astErr != nil {
		t.Fatalf("EngineAST rebind error: %v", astErr)
	}
	jitVal, jitStats, jitErr := evalWithEngine(t, EngineJIT, src)
	if jitErr != nil {
		t.Fatalf("EngineJIT rebind error: %v", jitErr)
	}
	if !IsStrictlyEqual(astVal, jitVal) {
		t.Fatalf("rebind mismatch: got %s, want %s (stats=%+v)", jitVal.String(), astVal.String(), jitStats)
	}
	if jitStats.JITUnboxedCompiled == 0 || jitStats.JITDeopts == 0 {
		t.Fatalf("expected unboxed self-call and deopt after rebind, stats=%+v", jitStats)
	}
}

func TestBitwiseOverflowECMA32Bit(t *testing.T) {
	src := `
function bitwiseLoop(n) {
  let x = 1;
  for (let i = 0; i < n; i++) {
    x = (x * 1664525 + 1013904223) | 0;
  }
  return x;
}
bitwiseLoop(100);`
	astVal, _, astErr := evalWithEngine(t, EngineAST, src)
	if astErr != nil {
		t.Fatalf("EngineAST bitwise error: %v", astErr)
	}
	// Verify the result fits in signed 32-bit integer range.
	if nv, ok := astVal.(*NumberValue); !ok || float64(nv.Data) < -2147483648 || float64(nv.Data) > 2147483647 {
		t.Fatalf("expected signed 32-bit integer from EngineAST, got %s", astVal.String())
	}
	for _, mode := range []ExecutionEngine{EngineVM, EngineJIT} {
		gotVal, _, err := evalWithEngine(t, mode, src)
		if err != nil {
			t.Fatalf("%s bitwise error: %v", mode, err)
		}
		if !IsStrictlyEqual(astVal, gotVal) {
			t.Fatalf("%s bitwise mismatch: got %s, want %s", mode, gotVal.String(), astVal.String())
		}
	}
}

func TestShiftECMA32Bit(t *testing.T) {
	src := `
function shifts(x, y) {
  return [(x >>> y), (x >> y), (x << y), ((-1) >>> 1), (1 << 33)].join(",");
}
shifts(-1, 1) + "|" + shifts(-8, 2) + "|" + shifts(3, 35);`
	astVal, _, astErr := evalWithEngine(t, EngineAST, src)
	if astErr != nil {
		t.Fatalf("EngineAST shift error: %v", astErr)
	}
	want := "2147483647,-1,-2,2147483647,2|1073741822,-2,-32,2147483647,2|0,0,24,2147483647,2"
	if astVal.String() != want {
		t.Fatalf("EngineAST shift got %q, want %q", astVal.String(), want)
	}
	for _, mode := range []ExecutionEngine{EngineVM, EngineJIT} {
		gotVal, _, err := evalWithEngine(t, mode, src)
		if err != nil {
			t.Fatalf("%s shift error: %v", mode, err)
		}
		if !IsStrictlyEqual(astVal, gotVal) {
			t.Fatalf("%s shift mismatch: got %q, want %q", mode, gotVal.String(), astVal.String())
		}
	}
}
