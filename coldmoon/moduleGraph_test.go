package coldmoon

import (
	"fmt"
	"path"
	"testing"
)

type memoryModuleLoader struct {
	sources   map[string]string
	loadCount map[string]int
}

func (l *memoryModuleLoader) Resolve(
	_ ImportedModuleReferrer,
	specifier string,
	hostDefined HostDefined,
) (ModuleResolution, error) {
	identity := specifier
	if !path.IsAbs(identity) {
		identity = path.Join(hostDefined.BaseDir, identity)
	}
	identity = path.Clean("/" + identity)
	return ModuleResolution{
		Identity: identity,
		HostDefined: HostDefined{
			FileName: path.Base(identity),
			BaseDir:  path.Dir(identity),
		},
	}, nil
}

func (l *memoryModuleLoader) Load(resolution ModuleResolution) (string, error) {
	source, ok := l.sources[resolution.Identity]
	if !ok {
		return "", fmt.Errorf("module not found: %s", resolution.Identity)
	}
	l.loadCount[resolution.Identity]++
	return source, nil
}

func TestModuleGraphCachesCanonicalIdentityAcrossCycle(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	loader := &memoryModuleLoader{
		sources: map[string]string{
			"/root.js": `import { dep } from "./dep.js";
export function root() { return dep(); }`,
			"/dep.js": `import { root } from "./root.js";
export function dep() { return 1; }`,
		},
		loadCount: make(map[string]int),
	}
	agent.HostHooks.HostLoadModule = loader

	rootResult := agent.ModuleGraph.Load(realm.ToReferrer(), "root.js", HostDefined{})
	if rootResult.IsAbrupt() {
		t.Fatalf("load root: %v", rootResult.Error())
	}
	root := rootResult.Data().(*SourceTextModule)
	promise := root.LoadRequestedModules()
	if promise.PromiseState != PromiseStateFulfilled {
		t.Fatalf("load graph promise state = %v, want fulfilled", promise.PromiseState)
	}

	again := agent.ModuleGraph.Load(realm.ToReferrer(), "./root.js", HostDefined{})
	if again.Data() != root {
		t.Fatal("equivalent root specifiers produced different module records")
	}
	if loader.loadCount["/root.js"] != 1 || loader.loadCount["/dep.js"] != 1 {
		t.Fatalf("module load counts = %#v, want each identity once", loader.loadCount)
	}
	if agent.ModuleGraph.Size() != 2 {
		t.Fatalf("module graph size = %d, want 2", agent.ModuleGraph.Size())
	}

	dependency := root.LoadedModules["./dep.js"].(*SourceTextModule)
	if dependency.LoadedModules["./root.js"] != root {
		t.Fatal("cyclic import did not reuse the canonical root record")
	}
}

type nativeTestLoader struct {
	*memoryModuleLoader
	nativeModules map[string]struct {
		exports []string
		eval    SyntheticModuleEvaluateFn
		dts     string
	}
}

func (l *nativeTestLoader) Resolve(
	ref ImportedModuleReferrer,
	specifier string,
	hostDefined HostDefined,
) (ModuleResolution, error) {
	if _, ok := l.nativeModules[specifier]; ok {
		return ModuleResolution{
			Identity: specifier,
			HostDefined: HostDefined{
				FileName: specifier + ".d.ts",
				Syntax:   SyntaxTS,
			},
		}, nil
	}
	return l.memoryModuleLoader.Resolve(ref, specifier, hostDefined)
}

func (l *nativeTestLoader) Load(resolution ModuleResolution) (string, error) {
	if entry, ok := l.nativeModules[resolution.Identity]; ok {
		return entry.dts, nil
	}
	return l.memoryModuleLoader.Load(resolution)
}

func (l *nativeTestLoader) LoadModule(realm *Realm, resolution ModuleResolution) (*SourceTextModule, bool, error) {
	entry, ok := l.nativeModules[resolution.Identity]
	if !ok {
		return nil, false, nil
	}
	return NewSyntheticModule(realm, resolution.Identity, entry.exports, entry.eval), true, nil
}

func TestNativeModuleLoaderAndDynamicImport(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	loader := &nativeTestLoader{
		memoryModuleLoader: &memoryModuleLoader{
			sources: map[string]string{
				"/bad.js": `const = ;`,
			},
			loadCount: make(map[string]int),
		},
		nativeModules: map[string]struct {
			exports []string
			eval    SyntheticModuleEvaluateFn
			dts     string
		}{
			"test:math": {
				exports: []string{"add", "PI"},
				dts: `export declare function add(a: number, b: number): number;
export declare const PI: number;`,
				eval: func(r *Realm) (map[string]Value, CompletionValue) {
					addFn := NewBuiltinFunction(r, "add", 2, func(_ Value, args []Value, _ ObjectType) CompletionConvertable[Value] {
						a := argumentAt(args, 0).ToNumber(r.Agent).Data().Data.ToFloat()
						b := argumentAt(args, 1).ToNumber(r.Agent).Data().Data.ToFloat()
						return NewNumberValue(JSNumber(a + b))
					})
					return map[string]Value{
						"add": addFn.ToValue(),
						"PI":  NewNumberValue(3.14),
					}, CompletionValue{}
				},
			},
		},
	}
	agent.HostHooks.HostLoadModule = loader

	// Static import + TS checking against .d.ts.
	src := Source{
		Text: `import { add, PI } from "test:math";
const total: number = add(40, 2);
if (total !== 42 || PI !== 3.14) { throw new Error("mismatch"); }
const mod = await import("test:math");
const dyn: number = mod.add(10, 5);
if (dyn !== 15) { throw new Error("dynamic mismatch"); }
let caughtSyntax = false;
try {
  await import("/bad.js");
} catch (e) {
  caughtSyntax = e instanceof SyntaxError;
}
if (!caughtSyntax) { throw new Error("expected SyntaxError from dynamic import"); }`,
		Name:   "main.ts",
		Kind:   SourceModule,
		Syntax: SyntaxTS,
	}
	if _, err := EvaluateSource(src, realm); err != nil {
		t.Fatalf("EvaluateSource failed: %v", err)
	}

	// Type error should be caught for wrong argument type on native module.
	badType := Source{
		Text:   `import { add } from "test:math"; add("nope", 2);`,
		Name:   "bad.ts",
		Kind:   SourceModule,
		Syntax: SyntaxTS,
	}
	if err := CheckSource(badType, realm); err == nil {
		t.Fatal("expected static type error for wrong argument type on native module")
	}

	// Dynamic import type error should also be caught.
	badDyn := Source{
		Text:   `const mod = await import("test:math"); const s: string = mod.add(1, 2);`,
		Name:   "bad_dyn.ts",
		Kind:   SourceModule,
		Syntax: SyntaxTS,
	}
	if err := CheckSource(badDyn, realm); err == nil {
		t.Fatal("expected static type error for typed dynamic import")
	}
}

func TestCustomIterableClassTypeChecks(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	src := Source{
		Text: `class Counter implements Iterable<number> {
  items: number[];
  constructor(items: number[]) {
    this.items = items;
  }
  *[Symbol.iterator](): Generator<number> {
    for (const x of this.items) {
      yield x;
    }
  }
}
const c = new Counter([1, 2, 3]);
let sum: number = 0;
for (const n of c) {
  sum += n;
}
const copy: number[] = [...c];
if (sum !== 6 || copy.length !== 3) {
  throw new Error("iterable failed");
}`,
		Name:   "iter.ts",
		Kind:   SourceScript,
		Syntax: SyntaxTS,
	}
	if _, err := EvaluateSource(src, realm); err != nil {
		t.Fatalf("EvaluateSource failed: %v", err)
	}
}

func TestBytesFromValueAndNewUint8ArrayFromBytes(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	ta := NewUint8ArrayFromBytes(realm, []byte{1, 2, 3, 4})
	got, ok := BytesFromValue(ta.ToValue())
	if !ok || len(got) != 4 || got[0] != 1 || got[3] != 4 {
		t.Fatalf("BytesFromValue(Uint8Array) = (%v, %v), want ([1 2 3 4], true)", got, ok)
	}
	// Mutating returned slice must not mutate the underlying Uint8Array.
	got[0] = 99
	got2, ok := BytesFromValue(ta.ToValue())
	if !ok || got2[0] != 1 {
		t.Fatalf("BytesFromValue did not return a copy: %v", got2)
	}
}
