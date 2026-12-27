package coldmoon

import (
	"testing"
)

func TestNavIndexSymbolsCrossFileDefAndRefs(t *testing.T) {
	mathSrc := Source{
		Name:    "/proj/math.ts",
		BaseDir: "/proj",
		Kind:    SourceModule,
		Syntax:  SyntaxTS,
		Text: `export interface Point {
  x: number;
  y: number;
}
export function add(a: number, b: number): number {
  return a + b;
}
export class Counter {
  value: number = 0;
  inc(): number {
    this.value += 1;
    return this.value;
  }
}
export enum Dir {
  Up,
  Down,
}
const secret: number = 99;
`,
	}
	appSrc := Source{
		Name:    "/proj/app.ts",
		BaseDir: "/proj",
		Kind:    SourceModule,
		Syntax:  SyntaxTS,
		Text: `import { add as plus, Counter, type Point } from "./math.js";
const p: Point = { x: 1, y: 2 };
const total = plus(p.x, p.y);
const c = new Counter();
c.inc();
`,
	}
	brokenSrc := Source{
		Name:    "/proj/broken.ts",
		BaseDir: "/proj",
		Kind:    SourceModule,
		Syntax:  SyntaxTS,
		Text:    `export function broken( {`,
	}

	idx := BuildNavIndex([]Source{mathSrc, appSrc, brokenSrc}, nil)
	if len(idx.Diagnostics) == 0 {
		t.Fatal("expected syntax diagnostic from broken.ts")
	}

	// Symbols query: exported only.
	expRes := idx.Symbols(NavSymbolsQuery{ExportedOnly: true, Limit: 20})
	if expRes.Scope.Files != 2 || len(expRes.Scope.FilePaths) != 2 {
		t.Fatalf("expected 2 valid indexed files with filePaths, got %+v", expRes.Scope)
	}
	foundAdd := false
	foundPoint := false
	foundSecret := false
	for _, s := range expRes.Symbols {
		if s.Name == "add" && s.Kind == NavSymbolFunction {
			foundAdd = true
		}
		if s.Name == "Point" && s.Kind == NavSymbolInterface && s.IsTypeOnly {
			foundPoint = true
		}
		if s.Name == "secret" {
			foundSecret = true
		}
	}
	if !foundAdd || !foundPoint || foundSecret {
		t.Fatalf("unexpected exported symbols: add=%v point=%v secret=%v all=%+v", foundAdd, foundPoint, foundSecret, expRes.Symbols)
	}

	// Truncation metadata.
	trunc := idx.Symbols(NavSymbolsQuery{Limit: 2})
	if !trunc.Scope.Truncated || len(trunc.Symbols) != 2 || trunc.Scope.Total <= 2 {
		t.Fatalf("expected truncation metadata, got %+v", trunc.Scope)
	}

	// Cross-file definition via .js -> .ts fallback + alias (`plus` -> `add`).
	defRes := idx.Definition(NavPositionQuery{File: "/proj/app.ts", Line: 3, Column: 16})
	if len(defRes.Definitions) != 1 || defRes.Definitions[0].Name != "add" || defRes.Definitions[0].Source != "/proj/math.ts" {
		t.Fatalf("expected def of plus -> /proj/math.ts:add, got %+v", defRes)
	}

	// Cross-file references for `add` include import site and call site.
	refRes := idx.References(NavPositionQuery{Symbol: "add", IncludeDeclaration: true})
	if refRes.Symbol == nil || refRes.Symbol.Source != "/proj/math.ts" {
		t.Fatalf("unexpected refs symbol: %+v", refRes.Symbol)
	}
	sawAppCall := false
	sawAppImport := false
	for _, r := range refRes.References {
		if r.Source == "/proj/app.ts" && r.Kind == NavRefCall {
			sawAppCall = true
		}
		if r.Source == "/proj/app.ts" && r.Kind == NavRefImport {
			sawAppImport = true
		}
	}
	if !sawAppCall || !sawAppImport {
		t.Fatalf("expected cross-file import and call refs, got %+v", refRes.References)
	}
}
