package coldmoon

import (
	"errors"
	"strings"
	"testing"
)

func TestTokenizerRescansGreaterAndRegExpSlash(t *testing.T) {
	// Nested generics >> and >>> and >= must parse without breaking shift expressions.
	for _, src := range []string{
		`type Nested = Map<string, Array<number>>;`,
		`type Triple = Record<string, Map<string, Array<number>>>;`,
		`type WithDefault<T = Array<number>> = T;`,
		`const x: Map<string, Array<number>> = new Map();`,
		`const shift: number = (16 >> 1) + (16 >>> 2);`,
	} {
		if err := CheckSource(Source{Text: src, Name: "generics.ts", Kind: SourceScript, Syntax: SyntaxTS}, nil); err != nil {
			t.Fatalf("CheckSource(%q) failed: %v", src, err)
		}
	}

	// Non-null assertion followed by multiple divisions on one line must not lex `/ b /` as RegExp.
	src := `
function calc(a: number | null, b: number, c: number): number {
  return a! / b / c;
}
calc(100, 5, 2);
`
	InitializeConstants()
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	val, err := EvaluateSource(Source{Text: src, Name: "div.ts", Kind: SourceScript, Syntax: SyntaxTS}, agent.CurrentRealm())
	if err != nil {
		t.Fatalf("EvaluateSource failed: %v", err)
	}
	num, ok := val.(*NumberValue)
	if !ok || num.Data != 10 {
		t.Fatalf("got %#v, want 10", val)
	}
}

func TestTypeScriptParserDisambiguations(t *testing.T) {
	validSources := []string{
		// Pratt precedence 18 vs relational `<` precedence 9:
		`function id<T>(x: T): T { return x; } const v = 1 + id<number>(2);`,
		// Generic `new` expression with nested `>>`:
		`class Box<T> { value: T; constructor(v: T) { this.value = v; } } const b = new Box<Array<number>>([1, 2]);`,
		// TS 4.7 instantiation expression:
		`function id<T>(x: T): T { return x; } const numId = id<number>; const n: number = numId(42);`,
		// Ordinary relational comparisons & chained `<` (no exponential backtrack):
		`const a = 1, b = 2, c = 3, d = 4; const ok: boolean = a < b && c > d;`,
		`const a = 1, b = 2, c = 3, d = 4; const seq = (a < b, c > d);`,
		`const a = 1, b = 2, c = 3, d = 4, e = 5; const chain = (a < b) && (b < c) && (c < d) && (d < e);`,
		// Ternary with parenthesized expr vs arrow return type:
		`const cond = true, a = 1, b = 2; const res: number = cond ? (a) : b;`,
		`const cond = true; const fn = cond ? ((x: number): number => x + 1) : ((x: number): number => x - 1);`,
		// Generic arrow & trailing comma & async generic arrow vs identifier `async < 5`:
		`const f = <T,>(x: T): T => x; const n: number = f(10);`,
		`const af = async <T>(x: T): Promise<T> => x;`,
		`const async = 3; const less: boolean = async < 5;`,
		// Optional call with generic type arguments:
		`const holder: { run?: <T>(x: T) => T } = {}; const out = holder.run?.<number>(7);`,
		// Chained `as`, `as const`, `satisfies`:
		`const raw: string = "123"; const num = raw as unknown as number;`,
		`const pair = [1, "a"] as const;`,
		`const cfg = { host: "localhost", port: 8080 } satisfies Record<string, string | number>;`,
		// Parenthesized `as` on assignment LHS:
		`let x: number | string = 1; (x as number) = 2;`,
		// ASI newline boundaries for contextual TS keywords:
		"let type = 1; let x = 2; type\nx = 3;",
		"let x = true; let y = false; x\n!y;",
		// Contextual `in` and `void` in type positions while remaining normal identifiers in JS:
		`type Flags<T> = { [K in keyof T]: boolean }; function noop(): void {}`,
		`const inVal = 1; const voidVal = 2; const sum: number = inVal + voidVal;`,
	}

	for _, src := range validSources {
		if err := CheckSource(Source{Text: src, Name: "disambig.ts", Kind: SourceScript, Syntax: SyntaxTS}, nil); err != nil {
			t.Fatalf("CheckSource failed for:\n%s\nerr: %v", src, err)
		}
	}
}

func TestTypeScriptRejectsUnsupportedLegacySyntax(t *testing.T) {
	cases := []struct {
		name string
		kind SourceKind
		src  string
		want string
	}{
		{
			name: "runtime namespace",
			kind: SourceScript,
			src:  `namespace Foo { export const x = 1; }`,
			want: "namespace",
		},
		{
			name: "commonjs import require",
			kind: SourceModule,
			src:  `import fs = require("fs");`,
			want: "import = require",
		},
		{
			name: "commonjs export equals",
			kind: SourceModule,
			src:  `export = 42;`,
			want: "export =",
		},
		{
			name: "constructor parameter properties",
			kind: SourceScript,
			src:  `class A { constructor(public x: number) {} }`,
			want: "parameter properties",
		},
		{
			name: "angle bracket cast",
			kind: SourceScript,
			src:  `const x = <number>1;`,
			want: "as Type",
		},
		{
			name: "unparenthesized as on assignment LHS",
			kind: SourceScript,
			src:  `let x: unknown = 1; x as number = 2;`,
			want: "invalid assignment target",
		},
		{
			name: "optional parameter with initializer",
			kind: SourceScript,
			src:  `function f(x?: number = 1) {}`,
			want: "both '?' and an initializer",
		},
		{
			name: "constructor return type annotation",
			kind: SourceScript,
			src:  `class A { constructor(): number {} }`,
			want: "constructor",
		},
		{
			name: "loose equality still disabled in TS",
			kind: SourceScript,
			src:  `const eq = 1 == 1;`,
			want: "===",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := CheckSource(Source{Text: tc.src, Name: "bad.ts", Kind: tc.kind, Syntax: SyntaxTS}, nil)
			var diag *Diagnostic
			if !errors.As(err, &diag) {
				t.Fatalf("expected *Diagnostic, got %T (%v)", err, err)
			}
			if diag.Category != DiagnosticSyntax {
				t.Fatalf("category = %q, want %q (%v)", diag.Category, DiagnosticSyntax, diag)
			}
			if diag.Incomplete {
				t.Fatalf("expected complete diagnostic, got Incomplete=true: %#v", diag)
			}
			if !strings.Contains(diag.Message, tc.want) {
				t.Fatalf("message = %q, want substring %q", diag.Message, tc.want)
			}
		})
	}
}

func TestTypeScriptIncompleteClassificationForREPL(t *testing.T) {
	for _, src := range []string{
		`interface User {`,
		`enum Color {`,
		`type Pair =`,
		`function id<T>(`,
		`const x: { a: number`,
	} {
		t.Run(src, func(t *testing.T) {
			err := CheckSource(Source{Text: src, Name: "<repl:1>", Kind: SourceScript, Syntax: SyntaxTS}, nil)
			var diag *Diagnostic
			if !errors.As(err, &diag) || !diag.Incomplete {
				t.Fatalf("source %q: got %#v, want Incomplete=true", src, err)
			}
		})
	}
}

func TestJSModeRemainsStrictAndRejectsTypeScriptSyntax(t *testing.T) {
	for _, src := range []string{
		`const x: number = 1;`,
		`interface Foo { x: number }`,
		`enum Color { Red }`,
		`const y = 1 as number;`,
		`const z = x!;`,
	} {
		err := CheckSource(Source{Text: src, Name: "plain.js", Kind: SourceScript, Syntax: SyntaxJS}, nil)
		var diag *Diagnostic
		if !errors.As(err, &diag) || diag.Category != DiagnosticSyntax {
			t.Fatalf("JS mode accepted TS syntax %q: err=%v", src, err)
		}
	}
}

func TestTSStdRegressionFixes(t *testing.T) {
	cases := []struct {
		name string
		code string
	}{
		{
			name: "generic cache key isolation across distinct type params",
			code: `
interface Ok<T> { readonly ok: true; readonly value: T }
interface Err<E> { readonly ok: false; readonly error: E }
type Result<T, E> = Ok<T> | Err<E>;
function wrap<T>(v: T): Ok<T> { return { ok: true, value: v }; }
function mapR<T, U, E>(r: Result<T, E>, fn: (v: T) => U): Result<U, E> {
  if (r.ok) {
    return wrap(fn(r.value));
  }
  return r;
}
const out = mapR({ ok: true, value: 21 } as Result<number, string>, (n) => n * 2);
if (out.ok) { const x: number = out.value; }`,
		},
		{
			name: "recursive generic class does not overflow checker",
			code: `
class Box<T> {
  value: T;
  constructor(value: T) { this.value = value; }
  pair(): Box<[number, T]> { return new Box<[number, T]>([1, this.value]); }
}
const b: Box<string> = new Box("hi");
const p: Box<[number, string]> = b.pair();`,
		},
		{
			name: "optional constructor parameter allows undefined",
			code: `
class Opt {
  items: number[];
  constructor(items?: Iterable<number>) {
    this.items = [];
    if (items !== undefined) {
      for (const x of items) { this.items.push(x); }
    }
  }
}`,
		},
		{
			name: "Map and Set constructors accept arrays and iterables",
			code: `
const m1 = new Map([["k", 5]]);
const s1 = new Set([1, 2, 3]);
const s2 = new Set(s1);
const m2 = new Map(m1.entries());`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diags := CheckSourceDiagnostics(Source{Text: tc.code, Name: "reg.ts", Kind: SourceScript, Syntax: SyntaxTS}, nil)
			if len(diags) > 0 {
				t.Fatalf("unexpected diagnostics: %v", diags[0])
			}
		})
	}
}
