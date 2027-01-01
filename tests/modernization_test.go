package tests

import (
	"errors"
	"strings"
	"testing"

	. "github.com/Seeingu/coldmoon/coldmoon"
)

func requireSyntaxErrorWithKind(t *testing.T, kind SourceKind, source string, wantSubstring string) {
	t.Helper()
	err := CheckSource(Source{Text: source, Name: "modern.js", Kind: kind}, nil)
	var diagnostic *Diagnostic
	if !errors.As(err, &diagnostic) {
		t.Fatalf("source %q: error = %T (%v), want *Diagnostic", source, err, err)
	}
	if diagnostic.Category != DiagnosticSyntax || diagnostic.ErrorName != "SyntaxError" {
		t.Fatalf("source %q: diagnostic = %#v, want SyntaxError", source, diagnostic)
	}
	if diagnostic.Incomplete {
		t.Fatalf("source %q: diagnostic was unexpectedly classified incomplete: %#v", source, diagnostic)
	}
	if wantSubstring != "" && !strings.Contains(diagnostic.Message, wantSubstring) {
		t.Fatalf("source %q: message = %q, want substring %q", source, diagnostic.Message, wantSubstring)
	}
}

func requireSyntaxError(t *testing.T, source string, wantSubstring string) {
	t.Helper()
	requireSyntaxErrorWithKind(t, SourceScript, source, wantSubstring)
}

func TestReducedKeywordSetAndContextualIdentifiers(t *testing.T) {
	// Standard-allowed contextual keywords (from, as, of, async) work as
	// ordinary identifiers. Removed operator names (delete, in) and predeclared
	// global undefined remain valid in their respective forms.
	testSource(t, `
let from = 1;
const as = 2;
let of = [10, 20];
let async = (a, b) => a + b;
let await = 7;

assertEqual(from + as + await, 10);
assertEqual(async(3, 3), 6);
assertEqual(async(await, 1), 8);

let sum = 0;
for (const item of of) {
  sum += item;
}
assertEqual(sum, 30);

const echo = async => async * 2;
const echoAwait = await => await + 1;
assertEqual(echo(5), 10);
assertEqual(echoAwait(await), 8);

// Predeclared global undefined resolves via immutable globalThis.undefined,
// throws on assignment in strict mode, and permits ordinary local shadowing.
assert(undefined === globalThis.undefined);
let assignUndefinedThrew = false;
try {
  undefined = 1;
} catch (error) {
  assignUndefinedThrew = error instanceof TypeError;
}
assert(assignUndefinedThrew);
function shadowUndefined() {
  let undefined = 42;
  const boxed = { undefined };
  return boxed.undefined;
}
assertEqual(shadowUndefined(), 42);
assertEqual((undefined => undefined)(99), 99);

class StaticMembers {
  static value = 11;
  static double() { return StaticMembers.value * 2; }
  static = 7;
}
assertEqual(StaticMembers.value, 11);
assertEqual(StaticMembers.double(), 22);
assertEqual(new StaticMembers().static, 7);

class StaticMethodName {
  static() { return 99; }
}
assertEqual(new StaticMethodName().static(), 99);

// Contextual extends in declarations, named/anonymous expressions, and members.
class Base {
  value() { return 1; }
}
class Child extends Base {
  value() { return super.value() + 1; }
}
assertEqual(new Child().value(), 2);

const AnonExtends = class extends Base {
  value() { return super.value() + 2; }
};
assertEqual(new AnonExtends().value(), 3);

// Contextual catch and finally in try/catch/finally statements.
let finallyRan = false;
let caughtVal = 0;
try {
  throw 13;
} catch (err) {
  caughtVal = err;
} finally {
  finallyRan = true;
}
assertEqual(caughtVal, 13);
assertEqual(finallyRan, true);

let tryOnlyFinally = false;
try {
  tryOnlyFinally = false;
} finally {
  tryOnlyFinally = true;
}
assertEqual(tryOnlyFinally, true);

// Property names may still use strict-mode reserved words.
const reservedProps = { catch: 1, finally: 2, static: 3, extends: 4, yield: 5 };
assertEqual(reservedProps.catch + reservedProps.finally + reservedProps.static + reservedProps.extends + reservedProps.yield, 15);

// Removed delete and in operators can be used as ordinary identifiers while
// Reflect.deleteProperty / Reflect.has / Object.hasOwn replace them.
const delete = (obj, key) => Reflect.deleteProperty(obj, key);
const in = (obj, key) => Reflect.has(obj, key);
const box = { a: 1, b: 2 };
assert(in(box, "a"));
assert(Object.hasOwn(box, "b"));
assert(delete(box, "a"));
assert(!in(box, "a"));
assert(!Object.hasOwn(box, "a"));

let inLoopSum = 0;
for (const in of [3, 4]) {
  inLoopSum += in;
}
assertEqual(inLoopSum, 7);
`)

	// Strict-mode standard TS/ES reserved words remain forbidden as ordinary
	// variable, parameter, or label identifiers.
	for _, reservedSrc := range []string{
		`const extends = 1;`,
		`let catch = 1;`,
		`const finally = 1;`,
		`const static = 1;`,
		`let yield = 1;`,
		`const implements = 1;`,
		`const interface = 1;`,
		`const package = 1;`,
		`const private = 1;`,
		`const protected = 1;`,
		`const public = 1;`,
		`function f(static) { return static; }`,
		`const f = (yield) => yield;`,
		`try {} catch (catch) {}`,
	} {
		requireSyntaxError(t, reservedSrc, "reserved word")
	}
	// In modules, `await` is also forbidden as an identifier.
	requireSyntaxErrorWithKind(t, SourceModule, `const await = 1;`, "await")

	// Incomplete try...finally at EOF still classifies as incomplete for REPL.
	err := CheckSource(Source{Text: `try { 1; } finally`, Name: "repl.js", Kind: SourceScript}, nil)
	var diagnostic *Diagnostic
	if !errors.As(err, &diagnostic) || !diagnostic.Incomplete {
		t.Fatalf("incomplete try...finally diagnostic = %#v, want Incomplete=true", diagnostic)
	}

	// Removed legacy and redundant operator keywords are no longer valid syntax forms.
	for _, removedSource := range []string{
		`var x = 1;`,
		`for (var i = 0; i < 3; i++) {}`,
		`for (var x of [1]) {}`,
		`with ({ a: 1 }) { a; }`,
		`void 0;`,
		`do { break; } while (false);`,
		`enum Color { Red }`,
		`const obj = { a: 1 }; delete obj.a;`,
		`const obj = { a: 1 }; delete obj["a"];`,
		`let x = 1; delete x;`,
		`const obj = { a: 1 }; "a" in obj;`,
		`0 in [1, 2];`,
	} {
		requireSyntaxError(t, removedSource, "")
	}
}

func TestScopedContextualAwaitAndYield(t *testing.T) {
	realm := evaluateAsyncSource(t, `
const results = {};

async function asyncFlow() {
  const sum = await Promise.resolve(1) + await Promise.resolve(2);
  const pair = [await Promise.resolve(3), await Promise.resolve(4)];
  const regexMatched = await /abc/.test("abc");
  const propObj = { await: 5 };
  function nestedSync(await = 6) {
    return await;
  }
  const nestedArrow = (await) => await + 1;
  const conciseAsync = async x => await x + 10;
  const conciseResult = await conciseAsync(Promise.resolve(5));

  class AsyncHolder {
    await() { return 7; }
    async compute() { return await Promise.resolve(8); }
    async *stream() {
      yield await Promise.resolve(9);
      yield await Promise.resolve(10);
    }
  }
  const holder = new AsyncHolder();
  const streamed = [];
  for await (const item of holder.stream()) {
    streamed.push(item);
  }

  results.sum = sum;
  results.pair = pair;
  results.regexMatched = regexMatched;
  results.prop = propObj.await;
  results.nestedSync = nestedSync();
  results.nestedArrow = nestedArrow(9);
  results.concise = conciseResult;
  results.methodName = holder.await();
  results.asyncMethod = await holder.compute();
  results.streamed = streamed;
}
asyncFlow();
`)
	evalInRealm(t, realm, `
assertEqual(results.sum, 3);
assertEqual(results.pair[0], 3);
assertEqual(results.pair[1], 4);
assertEqual(results.regexMatched, true);
assertEqual(results.prop, 5);
assertEqual(results.nestedSync, 6);
assertEqual(results.nestedArrow, 10);
assertEqual(results.concise, 15);
assertEqual(results.methodName, 7);
assertEqual(results.asyncMethod, 8);
assertEqual(results.streamed.length, 2);
assertEqual(results.streamed[0], 9);
assertEqual(results.streamed[1], 10);
`)

	testSource(t, `
function* genFlow() {
  yield;
  yield 1;
  yield /foo/.test("foo");
  const obj = { yield: 2 };
  yield obj.yield + 7;
  return yield* [10, 20];
}
const g = genFlow();
assertEqual(g.next().value, undefined);
assertEqual(g.next().value, 1);
assertEqual(g.next().value, true);
assertEqual(g.next().value, 9);
assertEqual(g.next().value, 10);
assertEqual(g.next().value, 20);
assertEqual(g.next().done, true);
`)

	// Invalid await/yield usages outside or inside their respective scopes.
	for _, invalidScript := range []string{
		`await 1;`,
		`function f() { await 1; }`,
		`for await (const x of []) {}`,
		`function f() { for await (const x of []) {} }`,
		`async function f() { let await = 1; }`,
		`async function f(await) {}`,
		`const f = async (await) => 1;`,
		`const f = async await => 1;`,
		`async function f() { return { await }; }`,
		`async function f() { await: for (;;) break await; }`,
		`yield 1;`,
		`function f() { yield 1; }`,
		`function* g() { let yield = 1; }`,
		`function* g(yield) {}`,
		`function* g() { return { yield }; }`,
		`function* g() { yield: for (;;) break yield; }`,
		`function* g() { const f = yield => 1; }`,
		`async function f() { const g = await => 1; }`,
	} {
		requireSyntaxError(t, invalidScript, "")
	}

	// Module top-level has inAsync=true: await cannot be bound locally, while
	// module export/import aliases can still name an exported binding "await".
	requireSyntaxErrorWithKind(t, SourceModule, `let await = 1;`, "await")
	requireSyntaxErrorWithKind(t, SourceModule, `import { await } from "./m.js";`, "await")
	if err := CheckSource(Source{
		Text: `import { await as awaited } from "./m.js"; export { awaited as await };`,
		Name: "mod.js",
		Kind: SourceModule,
	}, nil); err != nil {
		t.Fatalf("module export/import alias named await failed: %v", err)
	}
}

func TestLooseEqualityDisabledAndStrictEqualityRetained(t *testing.T) {
	for _, src := range []string{
		`1 == 1;`,
		`1 == "1";`,
		`null == undefined;`,
		`(1 == 2);`,
		`1 ==`,
	} {
		requireSyntaxError(t, src, "use '===' instead")
	}

	for _, src := range []string{
		`1 != 2;`,
		`1 != "1";`,
		`null != undefined;`,
		`(1 != 2);`,
		`1 !=`,
	} {
		requireSyntaxError(t, src, "use '!==' instead")
	}

	// Strict equality, null/undefined preservation, and == / != inside strings/regexes work.
	testSource(t, `
assert(null === null);
assert(undefined === undefined);
assert(null !== undefined);
assert(1 === 1);
assert(1 !== "1");
assert(0 === -0);
assert(NaN !== NaN);
assert(typeof null === "object");
assert(typeof undefined === "undefined");
assert(!Object.is(null, {}));
assert(!Object.is({}, null));
assert("a == b != c" === "a == b != c");
assert(/a==b/.test("a==b"));
`)
}

func TestAlwaysStrictAndLegacySemanticsRemoved(t *testing.T) {
	// Duplicate parameters are rejected across all function forms.
	for _, src := range []string{
		`function f(a, a) { return a; }`,
		`const f = function(a, a) { return a; };`,
		`const f = (a, a) => a;`,
		`const f = async (a, a) => a;`,
		`async function f(a, a) { return a; }`,
		`function* g(a, a) { yield a; }`,
		`class C { m(a, a) { return a; } }`,
		`const o = { m(a, a) { return a; } };`,
	} {
		requireSyntaxError(t, src, "Duplicate parameter name")
	}

	// Legacy octal string escapes are rejected.
	for _, src := range []string{
		`"\1";`,
		`"\101";`,
		`"\07";`,
		`"\8";`,
	} {
		requireSyntaxError(t, src, "legacy octal escape")
	}

	// Using for...in loops is rejected with a targeted diagnostic.
	requireSyntaxError(t, `for (const k in { a: 1 }) {}`, "for...in")
	requireSyntaxError(t, `for (let k in { a: 1 }) {}`, "for...in")

	// Runtime semantics: always strict, no eval, no arguments object, no legacy
	// Object.prototype accessors or __proto__ literal mutation, immutable global constants.
	testSource(t, `
// Parenthesized sequence expression (a, a) still parses cleanly.
const a = 7;
assertEqual((a, a), 7);

// Plain function calls do not bind this to globalThis or box primitives.
function inspectThis() { return this; }
assert(inspectThis() === undefined);
assert(inspectThis.call(42) === 42);
assert(inspectThis.call(null) === null);

// Undeclared assignment throws ReferenceError even at top level.
let undeclaredThrew = false;
try {
  undeclaredTarget = 1;
} catch (error) {
  undeclaredThrew = error instanceof ReferenceError;
}
assert(undeclaredThrew);

// eval is removed.
assert(typeof eval === "undefined");
let evalThrew = false;
try {
  eval("1 + 1");
} catch (error) {
  evalThrew = error instanceof ReferenceError;
}
assert(evalThrew);

// Legacy arguments object is removed; use rest parameters instead.
let argsThrew = false;
function noMagicArguments() {
  try {
    return arguments.length;
  } catch (error) {
    argsThrew = error instanceof ReferenceError;
    return -1;
  }
}
assertEqual(noMagicArguments(1, 2), -1);
assert(argsThrew);

function withRest(...args) { return args.length; }
assertEqual(withRest(1, 2, 3), 3);

// Legacy Function.prototype.caller / arguments restricted accessors are removed.
assert(Object.getOwnPropertyDescriptor(Function.prototype, "caller") === undefined);
assert(Object.getOwnPropertyDescriptor(Function.prototype, "arguments") === undefined);

// Annex B legacy Object.prototype accessor helpers and __proto__ literal mutation are removed.
assert(Object.prototype.__defineGetter__ === undefined);
assert(Object.prototype.__defineSetter__ === undefined);
assert(Object.prototype.__lookupGetter__ === undefined);
assert(Object.prototype.__lookupSetter__ === undefined);

const proto = { inherited: 123 };
const plain = { __proto__: proto };
assert(Object.getPrototypeOf(plain) === Object.prototype);
assert(Object.hasOwn(plain, "__proto__"));
assert(plain.__proto__ === proto);
assert(plain.inherited === undefined);

// Global constants are non-writable and non-configurable.
for (const name of ["Infinity", "NaN", "undefined"]) {
  const desc = Object.getOwnPropertyDescriptor(globalThis, name);
  assertEqual(desc.writable, false);
  assertEqual(desc.configurable, false);
}

// parseInt handles empty/whitespace/sign-only inputs safely without panicking.
assert(Number.isNaN(parseInt("")));
assert(Number.isNaN(parseInt("   ")));
assert(Number.isNaN(parseInt("-")));
assert(Number.isNaN(parseInt("+")));
assertEqual(parseInt("42"), 42);
assertEqual(parseInt("42", undefined), 42);
assertEqual(parseInt("42", NaN), 42);
assertEqual(parseInt("42", 10), 42);
assertEqual(parseInt("0x2a"), 42);
assertEqual(parseInt("0x2a", 16), 42);
`)
}
