package coldmoon

import "testing"

const benchJSSource = `
class Vec2 {
  #x = 0;
  #y = 0;
  constructor(x, y) {
    this.#x = x;
    this.#y = y;
  }
  add(other) {
    return new Vec2(this.#x + other.#x, this.#y + other.#y);
  }
  lenSq() {
    return this.#x * this.#x + this.#y * this.#y;
  }
}
function compute(items) {
  let total = 0;
  for (const item of items) {
    total += item?.lenSq?.() ?? 0;
  }
  return total;
}
compute([new Vec2(1, 2), new Vec2(3, 4)]);
`

const benchTSSource = `
export interface Point {
  readonly x: number;
  readonly y: number;
}
export type Result<T, E> =
  | { readonly ok: true; readonly value: T }
  | { readonly ok: false; readonly error: E };

export enum Axis {
  X,
  Y,
}

export function mapResult<T, U, E>(r: Result<T, E>, fn: (v: T) => U): Result<U, E> {
  if (r.ok) {
    return { ok: true, value: fn(r.value) };
  }
  return r;
}

export function distanceSq(a: Point, b: Point): number {
  const dx = a.x - b.x;
  const dy = a.y - b.y;
  return dx * dx + dy * dy;
}

export function describe(v: string | number | null): string {
  if (typeof v === "null") return "null";
  if (typeof v === "string") return v.toUpperCase();
  return String(v + 1);
}

const r = mapResult<Point, number, string>({ ok: true, value: { x: 3, y: 4 } }, (p) => distanceSq(p, { x: 0, y: 0 }));
export const out: string = r.ok ? describe(r.value) : describe(r.error);
`

func BenchmarkParseJS(b *testing.B) {
	InitializeConstants()
	src := Source{Text: benchJSSource, Name: "bench.js", Kind: SourceScript, Syntax: SyntaxJS}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if diags := CheckSourceDiagnostics(src, nil); len(diags) != 0 {
			b.Fatalf("unexpected diagnostic: %v", diags[0])
		}
	}
}

func BenchmarkParseTS(b *testing.B) {
	InitializeConstants()
	src := Source{Text: benchTSSource, Name: "bench.ts", Kind: SourceModule, Syntax: SyntaxTS}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, mod := parseSource(src, nil)
		if mod == nil {
			b.Fatal("expected parsed module")
		}
	}
}

func BenchmarkTypeCheckTS(b *testing.B) {
	InitializeConstants()
	src := Source{Text: benchTSSource, Name: "bench.ts", Kind: SourceModule, Syntax: SyntaxTS}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if diags := CheckSourceDiagnostics(src, nil); len(diags) != 0 {
			b.Fatalf("unexpected diagnostic: %v", diags[0])
		}
	}
}

func runEngineBench(b *testing.B, setupSrc, fnName string, args ArgumentsList) {
	InitializeConstants()
	modes := []ExecutionEngine{EngineAST, EngineVM, EngineJIT}
	for _, mode := range modes {
		b.Run(mode.String(), func(b *testing.B) {
			agent := NewAgent()
			agent.SetEngineConfig(EngineConfig{Mode: mode, JITThreshold: 4})
			InitializeHostDefinedRealm(agent, nil)
			realm := agent.CurrentRealm()
			fnVal, err := EvaluateSource(Source{Text: setupSrc + "\n" + fnName + ";", Name: "bench.js", Kind: SourceScript, Syntax: SyntaxJS}, realm)
			if err != nil {
				b.Fatalf("setup failed on %s: %v", mode, err)
			}
			fnObj := fnVal.(*ObjectValue).Object.Ref()
			// Warm up so Tier-1 bytecode and Tier-2 JIT compile before timing steady state.
			for i := 0; i < 8; i++ {
				co := fnObj.Call(UndefinedValue, args)
				if co.IsAbrupt() {
					b.Fatalf("warmup abrupt on %s: %v", mode, co.Data())
				}
			}
			before := agent.EngineStats()
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				co := fnObj.Call(UndefinedValue, args)
				if co.IsAbrupt() {
					b.Fatalf("bench abrupt on %s: %v", mode, co.Data())
				}
			}
			b.StopTimer()
			after := agent.EngineStats()
			if mode != EngineAST {
				deopts := after.JITDeopts - before.JITDeopts
				fallbacks := after.BytecodeFallbacks - before.BytecodeFallbacks
				icHits := after.ICHits - before.ICHits
				icMisses := after.ICMisses - before.ICMisses
				b.ReportMetric(float64(deopts)/float64(b.N), "deopts/op")
				b.ReportMetric(float64(fallbacks)/float64(b.N), "fallbacks/op")
				b.ReportMetric(float64(after.JITCompiled), "jit-compiled")
				if icHits+icMisses > 0 {
					b.ReportMetric(100*float64(icHits)/float64(icHits+icMisses), "ic-hit%")
				}
			}
		})
	}
}

func BenchmarkEngineNumericLoop(b *testing.B) {
	runEngineBench(b, `
function numericLoop(n) {
  let acc = 0;
  for (let i = 0; i < n; i++) {
    acc = (acc + ((i * 3) ^ (i >> 1))) | 0;
  }
  return acc;
}
`, "numericLoop", ArgumentsList{NewNumberValue(1000)})
}

func BenchmarkEngineRecursiveFib(b *testing.B) {
	runEngineBench(b, `
function fib(n) {
  if (n <= 1) return n;
  return fib(n - 1) + fib(n - 2);
}
`, "fib", ArgumentsList{NewNumberValue(16)})
}

func BenchmarkEngineObjectProps(b *testing.B) {
	runEngineBench(b, `
function objLoop(n) {
  const o = { x: 1, y: 2, z: 3 };
  let sum = 0;
  for (let i = 0; i < n; i++) {
    o.x = o.x + o.y;
    o.y = o.z + 1;
    sum = (sum + o.x) | 0;
  }
  return sum;
}
`, "objLoop", ArgumentsList{NewNumberValue(500)})
}

func BenchmarkEngineClosureLoop(b *testing.B) {
	runEngineBench(b, `
function closureLoop(n) {
  let acc = 0;
  const add = (v) => { acc = (acc + v) | 0; };
  for (let i = 0; i < n; i++) {
    add(i);
  }
  return acc;
}
`, "closureLoop", ArgumentsList{NewNumberValue(500)})
}
