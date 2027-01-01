//go:build (darwin || linux) && arm64 && !race

package coldmoon

import (
	"testing"
)

func evalWithMode(t *testing.T, mode ExecutionEngine, src string, syntax SyntaxMode) (Value, error, EngineStats) {
	t.Helper()
	InitializeConstants()
	agent := NewAgent()
	agent.SetEngineConfig(EngineConfig{Mode: mode, JITThreshold: 2})
	InitializeHostDefinedRealm(agent, nil)
	val, err := EvaluateSource(Source{
		Text:   src,
		Name:   t.Name() + ".ts",
		Kind:   SourceScript,
		Syntax: syntax,
	}, agent.CurrentRealm())
	return val, err, agent.EngineStats()
}

func TestNativeARM64JITDifferentialAndEdgeCases(t *testing.T) {
	cases := []struct {
		name   string
		src    string
		syntax SyntaxMode
	}{
		{
			name:   "numeric_loop_ts_zero_warmup",
			syntax: SyntaxTS,
			src: `
function numericLoop(n: number): number {
  let acc: number = 0;
  for (let i: number = 0; i < n; i++) {
    acc = (acc + ((i * 3) ^ (i >> 1))) | 0;
  }
  return acc;
}
numericLoop(1000);
`,
		},
		{
			name:   "recursive_fib_ts",
			syntax: SyntaxTS,
			src: `
function fib(n: number): number {
  if (n <= 1) return n;
  return fib(n - 1) + fib(n - 2);
}
fib(18);
`,
		},
		{
			name:   "sroa_object_loop_ts",
			syntax: SyntaxTS,
			src: `
function objLoop(n: number): number {
  const o = { x: 1, y: 2, z: 3 };
  let sum: number = 0;
  for (let i: number = 0; i < n; i++) {
    o.x = o.x + o.y;
    o.y = o.z + 1;
    sum = (sum + o.x) | 0;
  }
  return sum;
}
objLoop(500);
`,
		},
		{
			name:   "nan_and_inf_comparisons",
			syntax: SyntaxJS,
			src: `
function cmpAll(a, b) {
  let mask = 0;
  if (a < b) mask = mask | 1;
  if (a <= b) mask = mask | 2;
  if (a > b) mask = mask | 4;
  if (a >= b) mask = mask | 8;
  if (a === b) mask = mask | 16;
  if (a !== b) mask = mask | 32;
  if (!(a < b)) mask = mask | 64;
  if (!(a <= b)) mask = mask | 128;
  if (!(a > b)) mask = mask | 256;
  if (!(a >= b)) mask = mask | 512;
  return mask;
}
String(cmpAll(1, 2)) + ":" + String(cmpAll(2, 2)) + ":" + String(cmpAll(NaN, 1)) + ":" + String(cmpAll(NaN, NaN)) + ":" + String(cmpAll(Infinity, 1)) + ":" + String(cmpAll(-0, 0));
`,
		},
		{
			name:   "toint32_bitwise_edge_cases",
			syntax: SyntaxJS,
			src: `
function bor(a, b) { return a | b; }
function band(a, b) { return a & b; }
function ushr(a, b) { return a >>> b; }
function shl(a, b) { return a << b; }
String(bor(2147483648, 0)) + ":" + String(bor(-2147483649, 0)) + ":" + String(bor(NaN, 0)) + ":" + String(bor(Infinity, 0)) + ":" + String(bor(-Infinity, 0)) + ":" + String(ushr(-1, 0)) + ":" + String(bor(4294967297, 0)) + ":" + String(shl(1, 33)) + ":" + String(band(2147483647, -1));
`,
		},
		{
			name:   "parallel_arg_swap_recursion",
			syntax: SyntaxJS,
			src: `
function gcd(a, b) {
  if (b === 0) return a;
  return gcd(b, a - ((a / b) | 0) * b);
}
gcd(1071, 462) + gcd(123456, 7890);
`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			astVal, astErr, _ := evalWithMode(t, EngineAST, tc.src, tc.syntax)
			vmVal, vmErr, _ := evalWithMode(t, EngineVM, tc.src, tc.syntax)
			jitVal, jitErr, stats := evalWithMode(t, EngineJIT, tc.src, tc.syntax)
			if astErr != nil || vmErr != nil || jitErr != nil {
				t.Fatalf("unexpected errors: ast=%v vm=%v jit=%v", astErr, vmErr, jitErr)
			}
			if !diffValuesEqual(astVal, vmVal) {
				t.Fatalf("VM mismatch: got %v, want %v", vmVal, astVal)
			}
			if !diffValuesEqual(astVal, jitVal) {
				t.Fatalf("Native ARM64 JIT mismatch: got %v, want %v", jitVal, astVal)
			}
			if tc.syntax == SyntaxTS && stats.JITUnboxedCompiled == 0 {
				t.Fatalf("expected zero-warmup native ARM64 compilation for %s, got stats=%+v", tc.name, stats)
			}
		})
	}
}

func TestNativeARM64JITStackOverflow(t *testing.T) {
	_, err, _ := evalWithMode(t, EngineJIT, `
function inf(n: number): number {
  return inf(n + 1) + 1;
}
inf(0);
`, SyntaxTS)
	if err == nil {
		t.Fatal("expected RangeError on infinite recursion")
	}
	diag, ok := err.(*Diagnostic)
	if !ok || diag.ErrorName != "RangeError" {
		t.Fatalf("expected RangeError Diagnostic, got %T (%v)", err, err)
	}
}
