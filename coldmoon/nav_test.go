package coldmoon

import (
	"errors"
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

type navTestHostLoader struct {
	modules map[string]string
}

func (l navTestHostLoader) Resolve(_ ImportedModuleReferrer, specifier string, _ HostDefined) (ModuleResolution, error) {
	if _, ok := l.modules[specifier]; ok {
		return ModuleResolution{
			Identity: specifier,
			HostDefined: HostDefined{
				FileName: specifier + ".d.ts",
				Syntax:   SyntaxTS,
			},
		}, nil
	}
	return ModuleResolution{}, errors.New("unknown module: " + specifier)
}

func (l navTestHostLoader) Load(res ModuleResolution) (string, error) {
	text, ok := l.modules[res.Identity]
	if !ok {
		return "", errors.New("not found")
	}
	return text, nil
}

func TestNavIndexExternalHostModuleAndDiagDedup(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	agent.HostHooks.HostLoadModule = navTestHostLoader{
		modules: map[string]string{
			"host:math": `export interface Pair { a: number; b: number; }
export declare function add(a: number, b: number): number;
`,
		},
	}

	appSrc := Source{
		Name:    "/proj/app.ts",
		BaseDir: "/proj",
		Kind:    SourceModule,
		Syntax:  SyntaxTS,
		Text: `import { add, type Pair } from "host:math";
const p: Pair = { a: 1, b: 2 };
const sum = add(p.a, p.b);
`,
	}

	idx := BuildNavIndex([]Source{appSrc}, realm)
	if len(idx.Diagnostics) != 0 {
		t.Fatalf("expected no diagnostics, got %+v", idx.Diagnostics)
	}

	// Symbols remain strictly scoped to user files.
	symRes := idx.Symbols(NavSymbolsQuery{Limit: 50})
	if symRes.Scope.Files != 1 || len(symRes.Scope.FilePaths) != 1 || symRes.Scope.FilePaths[0] != "/proj/app.ts" {
		t.Fatalf("external module leaked into symbol scope: %+v", symRes.Scope)
	}
	for _, s := range symRes.Symbols {
		if s.Source == "host:math" {
			t.Fatalf("external symbol leaked into Symbols(): %+v", s)
		}
	}

	// Definition on `add` resolves to host:math with signature detail.
	defRes := idx.Definition(NavPositionQuery{File: "/proj/app.ts", Line: 3, Column: 14})
	if len(defRes.Definitions) != 1 || defRes.Definitions[0].Source != "host:math" || defRes.Definitions[0].Name != "add" {
		t.Fatalf("expected def -> host:math:add, got %+v", defRes)
	}
	if defRes.Definitions[0].Detail != "(a: number, b: number): number" {
		t.Fatalf("unexpected ambient signature detail: %q", defRes.Definitions[0].Detail)
	}

	// References on cursor over `add` finds import + call sites in user file.
	refRes := idx.References(NavPositionQuery{File: "/proj/app.ts", Line: 3, Column: 14, IncludeDeclaration: true})
	if refRes.Symbol == nil || refRes.Symbol.Source != "host:math" {
		t.Fatalf("unexpected external refs symbol: %+v", refRes.Symbol)
	}
	sawImport := false
	sawCall := false
	for _, r := range refRes.References {
		if r.Source == "/proj/app.ts" && r.Kind == NavRefImport {
			sawImport = true
		}
		if r.Source == "/proj/app.ts" && r.Kind == NavRefCall {
			sawCall = true
		}
	}
	if !sawImport || !sawCall {
		t.Fatalf("expected user import and call refs to host:math:add, got %+v", refRes.References)
	}

	// Dedup test: a.ts imports b.ts, b.ts has 1 TS error; must appear only once.
	bText := `export const bad: number = "oops";
export const ok = 1;
`
	aText := `import { ok } from "./b.ts";
export const v = ok;
`
	agent.HostHooks.HostLoadModule = &navRelTestLoader{
		files: map[string]string{
			"/proj/b.ts": bText,
			"/proj/a.ts": aText,
		},
	}
	dedupIdx := BuildNavIndex([]Source{
		{Name: "/proj/a.ts", BaseDir: "/proj", Kind: SourceModule, Syntax: SyntaxTS, Text: aText},
		{Name: "/proj/b.ts", BaseDir: "/proj", Kind: SourceModule, Syntax: SyntaxTS, Text: bText},
	}, realm)
	if len(dedupIdx.Diagnostics) != 1 {
		t.Fatalf("expected 1 deduplicated diagnostic for b.ts, got %d: %+v", len(dedupIdx.Diagnostics), dedupIdx.Diagnostics)
	}
}

type navRelTestLoader struct {
	files map[string]string
}

func (l *navRelTestLoader) Resolve(_ ImportedModuleReferrer, specifier string, hd HostDefined) (ModuleResolution, error) {
	resolved := normalizeNavPath(hd.BaseDir + "/" + specifier)
	if _, ok := l.files[resolved]; ok {
		return ModuleResolution{
			Identity: resolved,
			HostDefined: HostDefined{
				FileName: resolved,
				BaseDir:  hd.BaseDir,
				Syntax:   SyntaxModeForPath(resolved),
			},
		}, nil
	}
	return ModuleResolution{}, errors.New("missing: " + resolved)
}

func (l *navRelTestLoader) Load(res ModuleResolution) (string, error) {
	text, ok := l.files[res.Identity]
	if !ok {
		return "", errors.New("missing: " + res.Identity)
	}
	return text, nil
}
