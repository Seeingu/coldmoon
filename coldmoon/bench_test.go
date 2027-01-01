package coldmoon

import (
	"fmt"
	"strings"
	"testing"
)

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
  if (v === null) return "null";
  if (typeof v === "string") return v.toUpperCase();
  return String(v + 1);
}

const r = mapResult<Point, number, string>({ ok: true, value: { x: 3, y: 4 } }, (p) => distanceSq(p, { x: 0, y: 0 }));
export const out: string = r.ok ? describe(r.value) : describe(r.error);
`

const e2eSmallTS = `
function numericLoop(n: number): number {
  let acc: number = 0;
  for (let i: number = 0; i < n; i++) {
    acc = (acc + ((i * 3) ^ (i >> 1))) | 0;
  }
  return acc;
}
numericLoop(1000);
`

func buildMediumTSSource() string {
	var sb strings.Builder
	sb.WriteString(`
export interface Point {
  readonly x: number;
  readonly y: number;
}
export function distSq(a: Point, b: Point): number {
  const dx = a.x - b.x;
  const dy = a.y - b.y;
  return dx * dx + dy * dy;
}
export function sumLoop(n: number): number {
  let acc: number = 0;
  for (let i: number = 0; i < n; i++) {
    acc = (acc + ((i * 3) ^ (i >> 1))) | 0;
  }
  return acc;
}
`)
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&sb, "export function fn_%d(x: number, y: number): number { return (x * %d + y) | 0; }\n", i, i+1)
	}
	sb.WriteString("let total: number = sumLoop(200);\n")
	for i := 0; i < 30; i++ {
		fmt.Fprintf(&sb, "total = (total + fn_%d(total & 15, %d)) | 0;\n", i, i)
	}
	sb.WriteString("total + distSq({ x: 3, y: 4 }, { x: 0, y: 0 });\n")
	return sb.String()
}

func BenchmarkParseJS(b *testing.B) {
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
	src := Source{Text: benchTSSource, Name: "bench.ts", Kind: SourceModule, Syntax: SyntaxTS}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if diags := CheckSourceDiagnostics(src, nil); len(diags) != 0 {
			b.Fatalf("unexpected diagnostic: %v", diags[0])
		}
	}
}

func BenchmarkE2ECompileAndExecTS_Small(b *testing.B) {
	for _, mode := range []ExecutionEngine{EngineAST, EngineVM, EngineJIT} {
		b.Run(mode.String(), func(b *testing.B) {
			src := Source{Text: e2eSmallTS, Name: "small.ts", Kind: SourceScript, Syntax: SyntaxTS}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				agent := NewAgent()
				agent.SetEngineConfig(EngineConfig{Mode: mode, JITThreshold: 4})
				InitializeHostDefinedRealm(agent, nil)
				if _, err := EvaluateSource(src, agent.CurrentRealm()); err != nil {
					b.Fatalf("eval failed: %v", err)
				}
			}
		})
	}
}

func BenchmarkE2ECompileAndExecTS_Medium(b *testing.B) {
	text := buildMediumTSSource()
	for _, mode := range []ExecutionEngine{EngineAST, EngineVM, EngineJIT} {
		b.Run(mode.String(), func(b *testing.B) {
			src := Source{Text: text, Name: "medium.ts", Kind: SourceModule, Syntax: SyntaxTS}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				agent := NewAgent()
				agent.SetEngineConfig(EngineConfig{Mode: mode, JITThreshold: 4})
				InitializeHostDefinedRealm(agent, nil)
				if _, err := EvaluateSource(src, agent.CurrentRealm()); err != nil {
					b.Fatalf("eval failed: %v", err)
				}
			}
		})
	}
}

func runWorkloadBench(b *testing.B, syntax SyntaxMode, setupSrc, fnName string, args ArgumentsList, warmup int) {
	ext := ".js"
	if syntax == SyntaxTS {
		ext = ".ts"
	}
	for _, mode := range []ExecutionEngine{EngineAST, EngineVM, EngineJIT} {
		b.Run(mode.String(), func(b *testing.B) {
			agent := NewAgent()
			agent.SetEngineConfig(EngineConfig{Mode: mode, JITThreshold: 4})
			InitializeHostDefinedRealm(agent, nil)
			realm := agent.CurrentRealm()
			fnVal, err := EvaluateSource(Source{Text: setupSrc + "\n" + fnName + ";", Name: "bench" + ext, Kind: SourceScript, Syntax: syntax}, realm)
			if err != nil {
				b.Fatalf("setup failed on %s: %v", mode, err)
			}
			fnObj := fnVal.(*ObjectValue).Object.Ref()
			for i := 0; i < warmup; i++ {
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
				b.ReportMetric(float64(after.JITUnboxedCompiled), "unboxed")
				if icHits+icMisses > 0 {
					b.ReportMetric(100*float64(icHits)/float64(icHits+icMisses), "ic-hit%")
				}
			}
		})
	}
}

func BenchmarkTSNumericLoop(b *testing.B) {
	runWorkloadBench(b, SyntaxTS, `
function numericLoop(n: number): number {
  let acc: number = 0;
  for (let i: number = 0; i < n; i++) {
    acc = (acc + ((i * 3) ^ (i >> 1))) | 0;
  }
  return acc;
}
`, "numericLoop", ArgumentsList{NewNumberValue(1000)}, 8)
}

func BenchmarkTSNumericLoop_Cold(b *testing.B) {
	runWorkloadBench(b, SyntaxTS, `
function numericLoop(n: number): number {
  let acc: number = 0;
  for (let i: number = 0; i < n; i++) {
    acc = (acc + ((i * 3) ^ (i >> 1))) | 0;
  }
  return acc;
}
`, "numericLoop", ArgumentsList{NewNumberValue(1000)}, 0)
}

func BenchmarkTSRecursiveFib(b *testing.B) {
	runWorkloadBench(b, SyntaxTS, `
function fib(n: number): number {
  if (n <= 1) return n;
  return fib(n - 1) + fib(n - 2);
}
`, "fib", ArgumentsList{NewNumberValue(16)}, 8)
}

func BenchmarkTSObjectProps(b *testing.B) {
	runWorkloadBench(b, SyntaxTS, `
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
`, "objLoop", ArgumentsList{NewNumberValue(500)}, 8)
}

func BenchmarkTSArraySum(b *testing.B) {
	runWorkloadBench(b, SyntaxTS, `
const data: number[] = [];
for (let k = 0; k < 500; k++) {
  data.push(k * 1.5);
}
function arraySum(n: number): number {
  let total: number = 0;
  for (let r = 0; r < n; r++) {
    for (let i = 0; i < data.length; i++) {
      total = total + data[i];
    }
  }
  return total;
}
`, "arraySum", ArgumentsList{NewNumberValue(10)}, 8)
}

func BenchmarkTSClassDistance(b *testing.B) {
	runWorkloadBench(b, SyntaxTS, `
class Point {
  x: number;
  y: number;
  constructor(x: number, y: number) {
    this.x = x;
    this.y = y;
  }
  distSq(other: Point): number {
    const dx = this.x - other.x;
    const dy = this.y - other.y;
    return dx * dx + dy * dy;
  }
}
const p1 = new Point(1, 2);
const p2 = new Point(4, 6);
function computeDist(n: number): number {
  let s = 0;
  for (let i = 0; i < n; i++) {
    s = s + p1.distSq(p2);
  }
  return s;
}
`, "computeDist", ArgumentsList{NewNumberValue(200)}, 8)
}

func BenchmarkTSClosureLoop(b *testing.B) {
	runWorkloadBench(b, SyntaxTS, `
function closureLoop(n: number): number {
  let acc: number = 0;
  const add = (v: number): void => { acc = (acc + v) | 0; };
  for (let i: number = 0; i < n; i++) {
    add(i);
  }
  return acc;
}
`, "closureLoop", ArgumentsList{NewNumberValue(500)}, 8)
}
