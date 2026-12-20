package tests

import (
	"errors"
	"strings"
	"testing"

	. "github.com/Seeingu/coldmoon/coldmoon"
)

func requireSyntaxError(t *testing.T, source string, wantSubstring string) {
	t.Helper()
	err := CheckSource(Source{Text: source, Name: "modern.js", Kind: SourceScript}, nil)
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

func TestReducedKeywordSetAndContextualIdentifiers(t *testing.T) {
	// Contextual keywords (from, as, of, static, async) remain valid in their
	// syntactic positions and are also usable as ordinary identifiers.
	testSource(t, `
let from = 1;
const as = 2;
let of = [10, 20];
const static = 4;
let async = (a, b) => a + b;

assertEqual(from + as + static, 7);
assertEqual(async(3, 3), 6);

let sum = 0;
for (const item of of) {
  sum += item;
}
assertEqual(sum, 30);

const echo = async => async * 2;
assertEqual(echo(5), 10);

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
`)

	// Removed legacy keywords are no longer valid legacy syntax forms.
	for _, legacySource := range []string{
		`var x = 1;`,
		`for (var i = 0; i < 3; i++) {}`,
		`for (var x of [1]) {}`,
		`with ({ a: 1 }) { a; }`,
		`void 0;`,
		`do { break; } while (false);`,
		`enum Color { Red }`,
	} {
		requireSyntaxError(t, legacySource, "")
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
assert(typeof null === "null");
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

	// Deleting unqualified identifiers and using for...in loops are rejected.
	requireSyntaxError(t, `let x = 1; delete x;`, "unqualified identifier")
	requireSyntaxError(t, `let x = 1; delete (x);`, "unqualified identifier")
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
`)
}
