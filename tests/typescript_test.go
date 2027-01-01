package tests

import (
	"errors"
	"path"
	"strings"
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/runtime"
)

func evalTS(t *testing.T, source string) coldmoon.Value {
	t.Helper()
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	runtime.RegisterTerminalRuntime(realm)

	val, err := coldmoon.EvaluateSource(coldmoon.Source{
		Text:   source,
		Name:   "test.ts",
		Kind:   coldmoon.SourceScript,
		Syntax: coldmoon.SyntaxTS,
	}, realm)
	if err != nil {
		t.Fatalf("EvaluateSource failed:\n%s\nerr: %v", source, err)
	}
	return val
}

func requireTypeError(t *testing.T, source string, wantSubstring string) {
	t.Helper()
	requireTypeErrorWithKind(t, coldmoon.SourceScript, source, wantSubstring)
}

func requireTypeErrorWithKind(t *testing.T, kind coldmoon.SourceKind, source string, wantSubstring string) {
	t.Helper()
	err := coldmoon.CheckSource(coldmoon.Source{
		Text:   source,
		Name:   "check.ts",
		Kind:   kind,
		Syntax: coldmoon.SyntaxTS,
	}, nil)
	var diag *coldmoon.Diagnostic
	if !errors.As(err, &diag) {
		t.Fatalf("source:\n%s\nexpected *Diagnostic, got %T (%v)", source, err, err)
	}
	if diag.Category != coldmoon.DiagnosticType {
		t.Fatalf("source:\n%s\ncategory = %q, want %q (diag: %v)", source, diag.Category, coldmoon.DiagnosticType, diag)
	}
	if diag.Span == nil || diag.Span.Start.Line < 1 {
		t.Fatalf("source:\n%s\nexpected valid span, got %#v", source, diag.Span)
	}
	if wantSubstring != "" && !strings.Contains(strings.ToLower(diag.Message), strings.ToLower(wantSubstring)) {
		t.Fatalf("source:\n%s\nmessage = %q, want substring %q", source, diag.Message, wantSubstring)
	}
}

func TestTypeScriptEnumsRuntimeAndTypes(t *testing.T) {
	evalTS(t, `
enum Direction {
  Up,
  Down,
  Left,
  Right,
}

assertEqual(Direction.Up, 0);
assertEqual(Direction.Down, 1);
assertEqual(Direction.Left, 2);
assertEqual(Direction.Right, 3);
assertEqual(Direction[0], "Up");
assertEqual(Direction[3], "Right");

enum HttpStatus {
  Ok = 200,
  Created,
  Accepted,
  NotFound = 404,
}
assertEqual(HttpStatus.Ok, 200);
assertEqual(HttpStatus.Created, 201);
assertEqual(HttpStatus.Accepted, 202);
assertEqual(HttpStatus[201], "Created");
assertEqual(HttpStatus.NotFound, 404);

enum Flags {
  None = 0,
  Read = 1 << 0,
  Write = 1 << 1,
  ReadWrite = Read | Write,
  All = Flags.ReadWrite | (1 << 2),
}
assertEqual(Flags.ReadWrite, 3);
assertEqual(Flags.All, 7);

enum Color {
  Red = "RED",
  Green = "GREEN",
  Blue = "BLUE",
}
assertEqual(Color.Red, "RED");
assertEqual(Color.Green, "GREEN");
assertEqual(Object.hasOwn(Color, "RED"), false);

const enum Small {
  A = 10,
  B = 20,
}
assertEqual(Small.A + Small.B, 30);

function describeDir(d: Direction): string {
  switch (d) {
    case Direction.Up:
      return "up";
    case Direction.Down:
      return "down";
    case Direction.Left:
      return "left";
    case Direction.Right:
      return "right";
    default: {
      const exhaustive: never = d;
      return exhaustive;
    }
  }
}
assertEqual(describeDir(Direction.Left), "left");

const exactRed: Color.Red = Color.Red;
assertEqual(exactRed, "RED");
`)

	// Type errors for enums.
	requireTypeError(t, `
enum A { X, Y }
enum B { X, Y }
const v: A = B.X;
`, "not assignable")

	requireTypeError(t, `
enum Color { Red = "RED", Blue = "BLUE" }
const c: Color = "RED";
`, "not assignable")

	requireTypeError(t, `
enum Bad {
  A = "a",
  B,
}
`, "must have initializer")
}

func TestTypeScriptErasureSemantics(t *testing.T) {
	// 1. `this` fake parameter must be stripped from FormalParameters and `fn.length`.
	// 2. `declare` class fields must NOT create own properties at runtime.
	// 3. Function & class method overloads must not cause duplicate declaration errors.
	// 4. Non-null `!` preserves `this` receiver binding on method calls.
	evalTS(t, `
interface Counter {
  count: number;
}
function addTo(this: Counter, delta: number, extra?: number): number {
  this.count += delta + (extra ?? 0);
  return this.count;
}
assertEqual(addTo.length, 2);
const ctr: Counter = { count: 10 };
assertEqual(addTo.call(ctr, 5), 15);
assertEqual(addTo.call(ctr, 2, 3), 20);

class FieldTest {
  declare declaredOnly: string;
  ordinaryField: number | undefined;
  initialized: number = 7;
}
const ft = new FieldTest();
assertEqual(Object.hasOwn(ft, "declaredOnly"), false);
assertEqual(Object.hasOwn(ft, "ordinaryField"), true);
assertEqual(ft.initialized, 7);

function format(x: number): string;
function format(x: string): string;
function format(x: number | string): string {
  if (typeof x === "number") {
    return "#" + x.toFixed(0);
  }
  return x.toUpperCase();
}
assertEqual(format(42), "#42");
assertEqual(format("hi"), "HI");

class Greeter {
  private prefix: string;
  constructor(prefix: string) {
    this.prefix = prefix;
  }
  greet(name: string): string {
    return this.prefix + " " + name;
  }
}
const maybeGreeter: Greeter | null = new Greeter("Hello");
assertEqual(maybeGreeter!.greet("Coldmoon"), "Hello Coldmoon");
`)
}

func TestTypeScriptControlFlowNarrowingAndStandardTypeofNull(t *testing.T) {
	evalTS(t, `
// Coldmoon matches standard ECMAScript/TypeScript: typeof null === "object".
function classify(val: string | number | null | { tag: string }): string {
  if (val === null) {
    const n: null = val;
    return "null:" + String(n);
  }
  if (typeof val === "string") {
    return "str:" + val.toUpperCase();
  }
  if (typeof val === "number") {
    return "num:" + val.toFixed(1);
  }
  return "obj:" + val.tag;
}
assertEqual(classify(null), "null:null");
assertEqual(classify("ab"), "str:AB");
assertEqual(classify(3), "num:3.0");
assertEqual(classify({ tag: "ok" }), "obj:ok");

// Verify typeof x === "object" retains null (standard TS semantics).
function keepNullOrObj(x: string | null | { tag: string }): string {
  if (typeof x === "object") {
    return x === null ? "null" : x.tag;
  }
  return x;
}
assertEqual(keepNullOrObj(null), "null");
assertEqual(keepNullOrObj({ tag: "ok" }), "ok");
assertEqual(keepNullOrObj("s"), "s");

// Discriminated unions + switch exhaustiveness.
type Shape =
  | { kind: "circle"; radius: number }
  | { kind: "rect"; width: number; height: number };

function area(s: Shape): number {
  switch (s.kind) {
    case "circle":
      return Math.PI * s.radius * s.radius;
    case "rect":
      return s.width * s.height;
    default: {
      const unreachable: never = s;
      return unreachable;
    }
  }
}
assertEqual(area({ kind: "rect", width: 3, height: 4 }), 12);

// Early-exit narrowing + user-defined type predicate + assertion function.
function isString(v: unknown): v is string {
  return typeof v === "string";
}
function assertDefined<T>(v: T | undefined | null): asserts v is T {
  if (v === null || v === undefined) {
    throw new Error("missing value");
  }
}
function useHelpers(a: unknown, b: string | null): number {
  if (!isString(a)) {
    return 0;
  }
  assertDefined(b);
  return a.length + b.length;
}
assertEqual(useHelpers("hi", "there"), 7);
assertEqual(useHelpers(123, "there"), 0);

// instanceof narrowing.
class Dog {
  bark(): string { return "woof"; }
}
class Cat {
  meow(): string { return "meow"; }
}
function speak(pet: Dog | Cat): string {
  if (pet instanceof Dog) {
    return pet.bark();
  }
  return pet.meow();
}
assertEqual(speak(new Dog()), "woof");
assertEqual(speak(new Cat()), "meow");

// Array.isArray narrowing.
function firstLen(x: string | string[]): number {
  if (Array.isArray(x)) {
    return x.length;
  }
  return x.length;
}
assertEqual(firstLen(["a", "b"]), 2);
assertEqual(firstLen("abc"), 3);
`)

	// Verify typeof x === "object" includes null in standard TS semantics!
	requireTypeError(t, `
function bad(x: null | { a: number }): { a: number } {
  if (typeof x === "object") {
    return x;
  }
  return { a: 0 };
}
`, "not assignable")

	// Verify accessing nullable property without narrowing fails.
	requireTypeError(t, `
function len(s: string | null): number {
  return s.length;
}
`, "possibly 'null' or 'undefined'")
}

func TestTypeScriptGenericsInferenceAndUtilityTypes(t *testing.T) {
	evalTS(t, `
// Two-pass generic inference with contextual callback parameter typing.
function mapItems<T, U>(items: T[], fn: (item: T) => U): U[] {
  const out: U[] = [];
  for (const item of items) {
    out.push(fn(item));
  }
  return out;
}
const lengths: number[] = mapItems(["a", "bb", "ccc"], s => s.length);
assertEqual(lengths[0], 1);
assertEqual(lengths[2], 3);

// Built-in Array.prototype.map contextual callback typing.
const doubled: number[] = [1, 2, 3].map(n => n * 2);
assertEqual(doubled[1], 4);

// Generic constraints.
function longest<T extends { length: number }>(a: T, b: T): T {
  return a.length >= b.length ? a : b;
}
const win: string = longest("short", "longer");
assertEqual(win, "longer");

// Recursive interfaces.
interface ListNode<T> {
  value: T;
  next: ListNode<T> | null;
}
const list: ListNode<number> = { value: 1, next: { value: 2, next: null } };
assertEqual(list.next!.value, 2);

// Utility types, keyof, T[K], conditional + infer, mapped types, template literals.
interface User {
  id: number;
  name: string;
  email?: string;
}
type UserPatch = Partial<User>;
type UserKeys = keyof User;
type UserId = User["id"];
type UserPreview = Pick<User, "id" | "name">;
type UserWithoutEmail = Omit<User, "email">;
type ReadonlyUser = Readonly<User>;
type Lookup = Record<"a" | "b", number>;
type UnwrapArray<T> = T extends Array<infer U> ? U : T;
type Elem = UnwrapArray<string[]>;
type EventName = `+"`on_${\"click\" | \"hover\"}`"+`;
type GetterMap<T> = { [K in keyof T as `+"`get_${K & string}`"+`]: () => T[K] };
type FnRet = ReturnType<(x: number) => boolean>;

const patch: UserPatch = { name: "Ada" };
const key: UserKeys = "name";
const id: UserId = 42;
const preview: UserPreview = { id: 1, name: "Ada" };
const noEmail: UserWithoutEmail = { id: 2, name: "Grace" };
const ro: ReadonlyUser = { id: 3, name: "Linus" };
const rec: Lookup = { a: 1, b: 2 };
const elem: Elem = "hello";
const ev: EventName = "on_click";
const ret: FnRet = true;
assertEqual(patch.name, "Ada");
assertEqual(key, "name");
assertEqual(id + preview.id + noEmail.id + ro.id + rec.a + rec.b, 51);
assertEqual(elem, "hello");
assertEqual(ev, "on_click");
assertEqual(ret, true);
`)

	// Constraint violation error.
	requireTypeError(t, `
function longest<T extends { length: number }>(a: T, b: T): T {
  return a.length >= b.length ? a : b;
}
longest(1, 2);
`, "does not satisfy constraint")

	// Excess property check error.
	requireTypeError(t, `
interface Point { x: number; y: number }
const p: Point = { x: 1, y: 2, z: 3 };
`, "known properties")

	// Readonly mutation error.
	requireTypeError(t, `
interface Config { readonly port: number }
const c: Config = { port: 8080 };
c.port = 9090;
`, "read-only")

	// Readonly array mutation error (`as const`).
	requireTypeError(t, `
const tuple = [1, 2] as const;
tuple[0] = 3;
`, "readonly")

	// `noImplicitAny` for unannotated function parameters.
	requireTypeError(t, `
function bad(x) { return x; }
`, "implicitly has an 'any' type")

	// Missing return value check.
	requireTypeError(t, `
function mustReturn(flag: boolean): number {
  if (flag) {
    return 1;
  }
}
`, "must return a value")

	// Disjoint `===` comparison error.
	requireTypeError(t, `
const n: number = 1;
const s: string = "1";
const eq = n === s;
`, "no overlap")

	// Disjoint `as` conversion error (must go through `unknown`).
	requireTypeError(t, `
const x: number = "hello" as number;
`, "unknown")

	// `satisfies` catches error while keeping narrower type.
	requireTypeError(t, `
const bad = { a: "nope" } satisfies Record<string, number>;
`, "not assignable")

	// Catch variable defaults to `unknown` (strict).
	requireTypeError(t, `
try {
  throw new Error("x");
} catch (err) {
  const msg: string = err.message;
}
`, "unknown")
}

func TestTypeScriptClassesAccessControlAbstractImplementsOverride(t *testing.T) {
	evalTS(t, `
interface Printable {
  print(): string;
}

abstract class Animal implements Printable {
  readonly name: string;
  private secret: number = 42;
  protected sound: string;

  constructor(name: string, sound: string) {
    this.name = name;
    this.sound = sound;
  }

  abstract speak(): string;

  protected revealSecret(): number {
    return this.secret;
  }

  print(): string {
    return this.name + ": " + this.speak();
  }
}

class Dog extends Animal {
  constructor(name: string) {
    super(name, "woof");
  }

  override speak(): string {
    return this.sound + " (" + this.revealSecret() + ")";
  }
}

const d = new Dog("Rex");
assertEqual(d.print(), "Rex: woof (42)");
assertEqual(d.name, "Rex");
`)

	// Cannot instantiate abstract class.
	requireTypeError(t, `
abstract class Base { abstract run(): void; }
new Base();
`, "abstract class")

	// Concrete subclass missing abstract member implementation.
	requireTypeError(t, `
abstract class Base { abstract run(): void; }
class Child extends Base {}
`, "does not implement inherited abstract member")

	// `implements` contract violation.
	requireTypeError(t, `
interface Runner { run(): number }
class BadRunner implements Runner {
  run(): string { return "no"; }
}
`, "incorrectly implements")

	// `override` with no base member.
	requireTypeError(t, `
class Base {}
class Child extends Base {
  override missing(): void {}
}
`, "override")

	// `private` access outside class.
	requireTypeError(t, `
class Secret {
  private code: number = 1;
}
const s = new Secret();
const x = s.code;
`, "private")

	// `protected` access outside class hierarchy.
	requireTypeError(t, `
class Base {
  protected val: number = 1;
}
const b = new Base();
const x = b.val;
`, "protected")

	// `readonly` field mutation outside constructor.
	requireTypeError(t, `
class Point {
  readonly x: number;
  constructor(x: number) { this.x = x; }
  mutate(): void { this.x = 2; }
}
`, "read-only")
}

type tsMemoryLoader struct {
	sources   map[string]string
	loadCount map[string]int
}

func (l *tsMemoryLoader) Resolve(_ coldmoon.ImportedModuleReferrer, specifier string, hostDefined coldmoon.HostDefined) (coldmoon.ModuleResolution, error) {
	id := specifier
	if !path.IsAbs(id) {
		id = path.Join(hostDefined.BaseDir, id)
	}
	id = path.Clean("/" + id)
	if _, ok := l.sources[id]; !ok && hostDefined.Syntax == coldmoon.SyntaxTS && strings.HasSuffix(id, ".js") {
		alt := strings.TrimSuffix(id, ".js") + ".ts"
		if _, exists := l.sources[alt]; exists {
			id = alt
		}
	}
	return coldmoon.ModuleResolution{
		Identity: id,
		HostDefined: coldmoon.HostDefined{
			FileName: path.Base(id),
			BaseDir:  path.Dir(id),
			Syntax:   coldmoon.SyntaxModeForPath(id),
		},
	}, nil
}

func (l *tsMemoryLoader) Load(res coldmoon.ModuleResolution) (string, error) {
	src, ok := l.sources[res.Identity]
	if !ok {
		return "", errors.New("module not found: " + res.Identity)
	}
	l.loadCount[res.Identity]++
	return src, nil
}

func TestTypeScriptModulesImportTypeExportEnumAndJSInterop(t *testing.T) {
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	runtime.RegisterTerminalRuntime(realm)

	loader := &tsMemoryLoader{
		sources: map[string]string{
			"/app/types.ts": `
export interface User {
  id: number;
  name: string;
}
export type UserId = number;
`,
			"/app/math.ts": `
export enum Op {
  Add = "ADD",
  Mul = "MUL",
}
export function compute(op: Op, a: number, b: number): number {
  if (op === Op.Add) {
    return a + b;
  }
  return a * b;
}
`,
			"/app/legacy.js": `
export function legacyTag(s) {
  return "[" + s + "]";
}
`,
		},
		loadCount: make(map[string]int),
	}
	agent.HostHooks.HostLoadModule = loader

	_, err := coldmoon.EvaluateSourceWithModuleIdentity(coldmoon.Source{
		Text: `
import type { User, UserId } from "./types.ts";
import { Op, compute } from "./math.js";
import { legacyTag } from "./legacy.js";

export function greetUser(u: User): string {
  return legacyTag(u.name);
}

const uid: UserId = 7;
const user: User = { id: uid, name: "Ada" };
const total: number = compute(Op.Add, user.id, 35);
const label: string = greetUser(user);
assertEqual(total, 42);
assertEqual(label, "[Ada]");
`,
		Name:    "/app/main.ts",
		BaseDir: "/app",
		Kind:    coldmoon.SourceModule,
		Syntax:  coldmoon.SyntaxTS,
	}, "/app/main.ts", realm)
	if err != nil {
		t.Fatalf("EvaluateSourceWithModuleIdentity failed: %v", err)
	}

	// Verify `types.ts` was ONLY loaded by the type checker (once) and NEVER
	// loaded into the runtime ModuleGraph!
	if agent.ModuleGraph.Size() != 3 { // main.ts, math.ts, legacy.js
		t.Fatalf("ModuleGraph.Size() = %d, want 3 (main.ts, math.ts, legacy.js; types.ts must be erased)", agent.ModuleGraph.Size())
	}

	// Importing a type-only export without `import type` must fail verbatimModuleSyntax check.
	err = coldmoon.CheckSource(coldmoon.Source{
		Text:    `import { User } from "./types.ts"; const u: User = { id: 1, name: "a" };`,
		Name:    "/app/bad.ts",
		BaseDir: "/app",
		Kind:    coldmoon.SourceModule,
		Syntax:  coldmoon.SyntaxTS,
	}, realm)
	var diag *coldmoon.Diagnostic
	if !errors.As(err, &diag) || diag.Category != coldmoon.DiagnosticType || !strings.Contains(diag.Message, "import type") {
		t.Fatalf("expected verbatimModuleSyntax DiagnosticType, got %v", err)
	}

	// Cross-module type mismatch must be caught before execution.
	err = coldmoon.CheckSource(coldmoon.Source{
		Text:    `import { Op, compute } from "./math.ts"; compute(Op.Add, "bad", 2);`,
		Name:    "/app/mismatch.ts",
		BaseDir: "/app",
		Kind:    coldmoon.SourceModule,
		Syntax:  coldmoon.SyntaxTS,
	}, realm)
	if !errors.As(err, &diag) || diag.Category != coldmoon.DiagnosticType {
		t.Fatalf("expected cross-module DiagnosticType, got %v", err)
	}
}

func TestTypeScriptAdvancedFeaturesAsyncGenericClassesDestructuringCycles(t *testing.T) {
	// Recursive generic classes, private #fields, destructuring, Map/Set, typeof,
	// optional chaining, negative/quoted enums, async/await Promise<T>.
	evalTS(t, `
class TreeNode<T> {
  value: T;
  next: TreeNode<T> | null = null;
  constructor(v: T) {
    this.value = v;
  }
  get(): T {
    return this.value;
  }
}
class NumberNode extends TreeNode<number> {
  #bonus: number = 10;
  total(): number {
    return this.get() + this.#bonus;
  }
}
const root = new TreeNode<number>(1);
root.next = new TreeNode<number>(2);
assertEqual(root.next!.get(), 2);
const nn = new NumberNode(32);
assertEqual(nn.total(), 42);

// Destructuring annotations + defaults + tuple rest.
function sumPoint({ x, y = 5 }: { x: number; y?: number }): number {
  return x + y;
}
assertEqual(sumPoint({ x: 10 }), 15);
const [head, ...tail]: [string, ...number[]] = ["tag", 1, 2, 3];
assertEqual(head, "tag");
assertEqual(tail.length, 3);

// Map / Set / typeof query / optional chaining.
const scores = new Map<string, number>();
scores.set("alice", 99);
const aliceScore: number = scores.get("alice") ?? 0;
assertEqual(aliceScore, 99);

const tags = new Set<string>(["ts", "js"]);
assertEqual(tags.has("ts"), true);

const defaults = { host: "localhost", port: 8080 } as const;
type Defaults = typeof defaults;
const portVal: Defaults["port"] = 8080;
assertEqual(portVal, 8080);

interface Profile { user?: { name: string } }
const p1: Profile = {};
const nameOrFallback: string = p1.user?.name ?? "anon";
assertEqual(nameOrFallback, "anon");

// Negative and quoted enum keys.
enum Neg {
  Start = -2,
  Next,
}
assertEqual(Neg.Start, -2);
assertEqual(Neg.Next, -1);
assertEqual(Neg[-1], "Next");

enum Quoted {
  "kebab-key" = "ok",
}
assertEqual(Quoted["kebab-key"], "ok");

// Ambient declare statements are erased at runtime and typed at check time.
declare const neverUsedAmbient: number;
declare enum AmbientOnly { X = 1 }
type AmbientRef = AmbientOnly;
type AmbientMember = AmbientOnly.X;
const typedAmbientCheck = (v: AmbientRef): number => v + neverUsedAmbient;
assertEqual(typeof typedAmbientCheck, "function");
`)

	// Async/await Promise<T> end-to-end execution + type checking.
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	runtime.RegisterTerminalRuntime(realm)
	_, err := coldmoon.EvaluateSource(coldmoon.Source{
		Text: `
async function doubleAsync(n: number): Promise<number> {
  const base: number = await Promise.resolve(n);
  return base * 2;
}
const result: number = await doubleAsync(21);
assertEqual(result, 42);
`,
		Name:   "async_mod.ts",
		Kind:   coldmoon.SourceModule,
		Syntax: coldmoon.SyntaxTS,
	}, realm)
	if err != nil {
		t.Fatalf("async module failed: %v", err)
	}

	// Async function with non-Promise return annotation must fail type check.
	requireTypeError(t, `
async function badAsync(): number {
  return 1;
}
`, "Promise<T>")

	// Optional chaining result includes `undefined` and cannot assign directly to `string`.
	requireTypeError(t, `
interface Profile { user?: { name: string } }
const p: Profile = {};
const s: string = p.user?.name;
`, "not assignable")

	// Cyclic TS modules with inline `type` imports and `export type` re-exports.
	coldmoon.InitializeConstants()
	cycleAgent := coldmoon.NewAgent()
	coldmoon.InitializeHostDefinedRealm(cycleAgent, nil)
	cycleRealm := cycleAgent.CurrentRealm()
	runtime.RegisterTerminalRuntime(cycleRealm)
	cycleLoader := &tsMemoryLoader{
		sources: map[string]string{
			"/cycle/a.ts": `
import { bVal } from "./b.ts";
export type AType = { a: number };
export function getA(): number { return 10 + bVal(); }
`,
			"/cycle/b.ts": `
import { type AType } from "./a.ts";
export type { AType };
export function bVal(): number {
  const x: AType = { a: 32 };
  return x.a;
}
`,
		},
		loadCount: make(map[string]int),
	}
	cycleAgent.HostHooks.HostLoadModule = cycleLoader
	_, err = coldmoon.EvaluateSourceWithModuleIdentity(coldmoon.Source{
		Text: `
import { getA } from "./a.ts";
import type { AType } from "./b.ts";
const check: AType = { a: getA() };
assertEqual(check.a, 42);
`,
		Name:    "/cycle/entry.ts",
		BaseDir: "/cycle",
		Kind:    coldmoon.SourceModule,
		Syntax:  coldmoon.SyntaxTS,
	}, "/cycle/entry.ts", cycleRealm)
	if err != nil {
		t.Fatalf("cyclic TS module failed: %v", err)
	}
}
