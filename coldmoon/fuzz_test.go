package coldmoon

import (
	"fmt"
	"math"
	"strings"
	"testing"
)

func FuzzParseAndCheckJS(f *testing.F) {
	InitializeConstants()
	seeds := []string{
		`const x = 1; let y = x + 2; y;`,
		`class Box { #v = 0; constructor(v) { this.#v = v; } get value() { return this.#v; } } new Box(42).value;`,
		`async function load(p) { return (await p)?.data ?? "none"; }`,
		`function* gen(n) { for (let i = 0; i < n; i++) yield i * 2; }`,
		`const { a, b: [c, ...rest] } = { a: 1, b: [2, 3, 4] };`,
		"const s = `hello ${1 + 2} \\n`; const r = /foo[a-z]+/giu;",
		`const u = "\u{1F600}"; const π = 3.14;`,
		`var x = 1;`,
		`1 == "1"; 1 != 2;`,
		`delete o.x; "k" in o; for (let k in o) {}`,
		`do { x++; } while (x < 3); with (o) {} void 0; debugger; eval("1");`,
		`"unclosed string`,
		"`unclosed ${tmpl",
		`/* unclosed comment`,
		`/unclosed[regex`,
		strings.Repeat("(", 32) + "1" + strings.Repeat(")", 32),
		strings.Repeat("{", 24) + strings.Repeat("}", 24),
		`export default function f(a, b = 1, ...c) { return a + b + c.length; }`,
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 2048 {
			return
		}
		_ = CheckSourceDiagnostics(Source{Text: src, Name: "fuzz.js", Kind: SourceScript, Syntax: SyntaxJS}, nil)
		_ = CheckSourceDiagnostics(Source{Text: src, Name: "fuzz.mjs", Kind: SourceModule, Syntax: SyntaxJS}, nil)
	})
}

func FuzzParseAndCheckTS(f *testing.F) {
	InitializeConstants()
	seeds := []string{
		`const n: number = 42; const s: string = "hi";`,
		`type Pair<A, B> = { first: A; second: B }; const p: Pair<number, string> = { first: 1, second: "a" };`,
		`interface Box<T> { value: T; map<U>(fn: (x: T) => U): Box<U>; }`,
		`const m: Map<string, Array<number>> = new Map();`,
		`function div(a: number | null, b: number, c: number): number { return a! / b / c; }`,
		`enum Dir { Up, Down, Left, Right } const d: Dir = Dir.Up; const name = Dir[d];`,
		`const enum Flags { A = 1, B = 2 } const x = Flags.A | Flags.B;`,
		`type Res = { ok: true; val: number } | { ok: false; err: string }; function f(r: Res): number { if (r.ok) return r.val; return r.err.length; }`,
		`function check(x: unknown): string { if (typeof x === "null") return "null"; if (typeof x === "string") return x; return "other"; }`,
		`const cfg = { port: 8080 } satisfies Record<string, number>; const k = "x" as const;`,
		`function isStr(x: unknown): x is string { return typeof x === "string"; }`,
		`import type { Foo } from "./foo.ts"; export type Bar = Foo | null;`,
		`namespace Legacy { export const x = 1; }`,
		`const x = <number>1;`,
		`import fs = require("fs");`,
		`class C { constructor(public x: number) {} }`,
		`type Bad = <T extends`,
		`const a: { [K in "a" | "b"]: number } = { a: 1, b: 2 };`,
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, src string) {
		if len(src) > 2048 {
			return
		}
		_ = CheckSourceDiagnostics(Source{Text: src, Name: "fuzz.ts", Kind: SourceScript, Syntax: SyntaxTS}, nil)
		_ = CheckSourceDiagnostics(Source{Text: src, Name: "fuzz.mts", Kind: SourceModule, Syntax: SyntaxTS}, nil)
	})
}

func generateBoundedJSProgram(data []byte) string {
	next := func(idx int) byte {
		if len(data) == 0 {
			return 0
		}
		return data[idx%len(data)]
	}
	arithOps := []string{"+", "-", "*", "/", "%", "**"}
	bitOps := []string{"|", "&", "^", "<<", ">>", ">>>"}
	cmpOps := []string{"<", "<=", ">", ">=", "===", "!=="}
	logicOps := []string{"&&", "||", "??"}

	a := int(next(0)%17) - 8
	b := int(next(1)%13) - 6
	loopN := int(next(2)%11) + 1
	op1 := arithOps[int(next(3))%len(arithOps)]
	op2 := bitOps[int(next(4))%len(bitOps)]
	cmpOp := cmpOps[int(next(5))%len(cmpOps)]
	logicOp := logicOps[int(next(6))%len(logicOps)]
	variant := int(next(7)) % 5
	useContinue := (next(8) & 1) == 1
	useBreak := (next(8) & 2) == 2
	triggerDeopt := (next(8) & 4) == 4

	var sb strings.Builder
	fmt.Fprintf(&sb, "function work(x, y) {\n")
	switch variant {
	case 0:
		fmt.Fprintf(&sb, "  const t = (x %s y) | 0;\n", op1)
		fmt.Fprintf(&sb, "  return ((t %s 3) + (~y)) | 0;\n", op2)
	case 1:
		fmt.Fprintf(&sb, "  return (x %s y) ? (x %s 2) : (y - 1);\n", cmpOp, op1)
	case 2:
		fmt.Fprintf(&sb, "  const o = { a: x, b: y };\n")
		fmt.Fprintf(&sb, "  o.a = o.a %s 2;\n", op1)
		fmt.Fprintf(&sb, "  return (o.a %s o.b) ?? 0;\n", logicOp)
	case 3:
		fmt.Fprintf(&sb, "  const arr = [x, y, x + y];\n")
		fmt.Fprintf(&sb, "  arr[1] = (arr[0] %s 1) | 0;\n", op2)
		fmt.Fprintf(&sb, "  return arr[0] + arr[1] + arr[2] + arr.length;\n")
	default:
		fmt.Fprintf(&sb, "  let acc = x;\n")
		fmt.Fprintf(&sb, "  const step = (v) => { acc = (acc + v) | 0; return acc; };\n")
		fmt.Fprintf(&sb, "  return step(y) + step(1);\n")
	}
	sb.WriteString("}\n")

	fmt.Fprintf(&sb, "let total = %d;\n", a)
	fmt.Fprintf(&sb, "for (let i = 0; i < %d; i++) {\n", loopN)
	if useContinue {
		sb.WriteString("  if (i % 3 === 0) continue;\n")
	}
	if useBreak {
		sb.WriteString("  if (i > 7) break;\n")
	}
	fmt.Fprintf(&sb, "  const r = work(i + %d, %d);\n", a, b)
	sb.WriteString("  if (typeof r === \"number\" && r === r) { total = (total + r) | 0; }\n")
	sb.WriteString("}\n")
	// Always call work enough times to trigger JIT compilation (JITThreshold: 4).
	sb.WriteString("let jitSum = 0;\n")
	sb.WriteString("for (let k = 0; k < 8; k++) {\n")
	fmt.Fprintf(&sb, "  jitSum = jitSum + (work(k, %d) || 0);\n", b)
	sb.WriteString("}\n")
	if triggerDeopt {
		sb.WriteString("const mixed = work(\"s\", 1);\n")
		sb.WriteString("String(total) + \":\" + String(jitSum) + \":\" + String(mixed) + \":\" + typeof null;\n")
	} else {
		sb.WriteString("String(total) + \":\" + String(jitSum) + \":\" + typeof null;\n")
	}
	return sb.String()
}

func diffValuesEqual(a, b Value) bool {
	if a == nil || b == nil {
		return a == b
	}
	if na, ok := a.(*NumberValue); ok {
		if nb, ok := b.(*NumberValue); ok {
			fa, fb := float64(na.Data), float64(nb.Data)
			if math.IsNaN(fa) && math.IsNaN(fb) {
				return true
			}
			if fa == 0 && fb == 0 {
				return math.Signbit(fa) == math.Signbit(fb)
			}
			return fa == fb
		}
		return false
	}
	return IsStrictlyEqual(a, b)
}

func evalForDiff(mode ExecutionEngine, src string) (Value, error) {
	agent := NewAgent()
	agent.SetEngineConfig(EngineConfig{Mode: mode, JITThreshold: 4})
	InitializeHostDefinedRealm(agent, nil)
	return EvaluateSource(Source{Text: src, Name: "diff.js", Kind: SourceScript, Syntax: SyntaxJS}, agent.CurrentRealm())
}

func FuzzEngineDifferential(f *testing.F) {
	InitializeConstants()
	seeds := [][]byte{
		{0, 1, 2, 3, 4, 5, 6, 0, 0},
		{5, 3, 8, 1, 2, 1, 0, 1, 1},
		{2, 7, 10, 2, 3, 2, 1, 2, 2},
		{9, 4, 6, 3, 4, 3, 2, 3, 3},
		{1, 1, 5, 4, 5, 4, 0, 4, 4},
		{4, 2, 9, 5, 0, 5, 1, 0, 5},
		{8, 0, 7, 0, 1, 0, 2, 1, 6},
		{12, 6, 11, 3, 2, 4, 2, 2, 7},
		{3, 9, 4, 4, 5, 1, 0, 3, 4},
		{6, 5, 12, 2, 0, 3, 1, 4, 3},
		{15, 2, 3, 5, 3, 2, 2, 0, 7},
		{0, 0, 1, 0, 0, 0, 0, 1, 0},
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, data []byte) {
		if len(data) == 0 || len(data) > 128 {
			return
		}
		src := generateBoundedJSProgram(data)
		astVal, astErr := evalForDiff(EngineAST, src)
		for _, mode := range []ExecutionEngine{EngineVM, EngineJIT} {
			gotVal, gotErr := evalForDiff(mode, src)
			if astErr != nil {
				if gotErr == nil {
					t.Fatalf("%s succeeded while EngineAST failed (%v)\nsource:\n%s", mode, astErr, src)
				}
				if astDiag, ok := astErr.(*Diagnostic); ok {
					if gotDiag, ok := gotErr.(*Diagnostic); ok && astDiag.Category != gotDiag.Category {
						t.Fatalf("%s diagnostic category mismatch: got %q (%v), want %q (%v)\nsource:\n%s",
							mode, gotDiag.Category, gotErr, astDiag.Category, astErr, src)
					}
				}
				continue
			}
			if gotErr != nil {
				t.Fatalf("%s failed while EngineAST succeeded (%s): %v\nsource:\n%s", mode, astVal.String(), gotErr, src)
			}
			if !diffValuesEqual(astVal, gotVal) {
				t.Fatalf("%s mismatch: got %s (%T), want %s (%T)\nsource:\n%s",
					mode, gotVal.String(), gotVal, astVal.String(), astVal, src)
			}
		}
	})
}
