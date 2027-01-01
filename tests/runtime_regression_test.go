package tests

import (
	"testing"

	. "github.com/Seeingu/coldmoon/coldmoon"
	cr "github.com/Seeingu/coldmoon/runtime"
)

// This file locks in the P0 crash fixes from docs/code-review-2026-08.md:
// valid JavaScript must never take down the host process with a Go panic or a
// scheduler deadlock.

// TestP0GenericArrayBuiltinsOnPrimitiveReceivers covers generic
// Array.prototype methods called with primitive receivers: they must box the
// receiver with ToObject instead of asserting it to an object.
func TestP0GenericArrayBuiltinsOnPrimitiveReceivers(t *testing.T) {
	testSource(t, `
assertEqual(Array.prototype.push.call(2, 5), 1, "push boxes a primitive receiver");
assertEqual(Array.prototype.join.call("ab"), "a,b", "join boxes a primitive receiver");
assertEqual(Array.prototype.pop.call(2), undefined, "pop boxes a primitive receiver");
assertEqual(Array.prototype.toLocaleString.call(2), "", "toLocaleString boxes a primitive receiver");
`)
}

// TestP0TypedArraySortWithoutComparator covers %TypedArray%.prototype.sort
// (and toSorted) with no comparator, which used to assert a nil compareFn
// into an object.
func TestP0TypedArraySortWithoutComparator(t *testing.T) {
	testSource(t, `
const u8 = new Uint8Array([3, 1, 2]);
u8.sort();
assertEqual(u8.join(","), "1,2,3", "sort without comparator");
const sorted = new Float64Array([2.5, 0.5, -1]).toSorted();
assertEqual(sorted.join(","), "-1,0.5,2.5", "toSorted without comparator");
`)
}

// TestP0TypedArrayFromPrimitiveAndZeroLength covers %TypedArray%.from on a
// primitive source and zero-length typed arrays, both of which used to crash:
// from() asserted the primitive source to an object, and zero-length arrays
// were allocated without an ArrayBuffer.
func TestP0TypedArrayFromPrimitiveAndZeroLength(t *testing.T) {
	testSource(t, `
assertEqual(Uint8Array.from(5)[0], undefined, "from(5) produces an empty array");
assertEqual(Uint8Array.from({})[0], undefined, "from({}) produces an empty array");
const zero = new Uint8Array(0);
assertEqual(zero.join(""), "", "zero-length typed array is usable");
`)
}

// TestP0ObjectIsBigInt covers SameValue/SameValueZero on BigInt values, which
// used to panic by asserting the BigInt through the *NumberValue branch.
func TestP0ObjectIsBigInt(t *testing.T) {
	testSource(t, `
assert(Object.is(1n, 1n), "Object.is same BigInt");
assert(!Object.is(1n, 2n), "Object.is different BigInt");
assert(!Object.is(1n, 1), "Object.is does not cross Number/BigInt");
const set = new Set();
set.add(1n);
assert(set.has(1n), "Set uses SameValueZero for BigInt");
assert(!set.has(2n), "Set distinguishes BigInt values");
`)
}

// TestP0NeverSettlingAwaitDoesNotDeadlock: awaiting a promise that never
// settles used to leave the scheduler waiting on a wake that could never
// arrive, killing the process with "all goroutines are asleep". Await-suspended
// continuations are now dropped from the keepalive count, so the script
// completes normally while the pending promise stays unresolved.
func TestP0NeverSettlingAwaitDoesNotDeadlock(t *testing.T) {
	testSource(t, `
let completed = false;
async function f() { await new Promise(function () {}); }
f();
completed = true;
assert(completed === true, "script finished while a promise stays pending");
`)
}

// TestP0AwaitResumesFromTimer: removing await-suspended continuations from the
// keepalive count must not break the case where a timer is the only wake
// source. Evaluate drains the scheduler, so the promise must be settled and
// the async function finished by the time it returns.
func TestP0AwaitResumesFromTimer(t *testing.T) {
	agent := NewAgent()
	InitializeConstants()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	cr.RegisterTerminalRuntime(realm)

	evalInRealm(t, realm, `let resolved = false;
async function f() { await new Promise(function (r) { setTimeout(function () { r(1); }, 0); }); resolved = true; }
f();`)

	resolved := ReturnAssertNormal(realm.GlobalEnv.GetBindingValue(agent, "resolved", true))
	if !resolved.ToBoolean() {
		t.Fatal("timer did not wake the awaited continuation before Evaluate returned")
	}
}

// TestP0ModuleFunctionsReadModuleBindings covers strictness propagation into
// nested function bodies inside module code. Without it, reading a module-level
// binding from a nested function hit the ModuleEnvironment's strict assertion
// and panicked the host.
func TestP0ModuleFunctionsReadModuleBindings(t *testing.T) {
	testModule(t, "module_strict_main.js")
}

// TestP0AssertThrowsCatchableError: assert failures used to escape as bare Go
// string panics that crashed the process. They now throw a real Error object
// that JavaScript can observe.
func TestP0AssertThrowsCatchableError(t *testing.T) {
	testSource(t, `
let caught = null;
try {
  assert(false, "boom");
} catch (e) {
  caught = e;
}
assert(caught instanceof Error, "assert throws a catchable Error");
`)
}

// TestP0DataViewConstructor covers the constructor fixes: it must be a
// constructor, honor an explicit byteLength instead of discarding it, apply
// the bounds check unconditionally, and compute the remainder view length for
// resizable buffers.
func TestP0DataViewConstructor(t *testing.T) {
	testSource(t, `
const ab = new ArrayBuffer(8);
const dv = new DataView(ab);
assertEqual(dv.byteLength, 8, "auto byteLength over fixed-length buffer");
assertEqual(dv.byteOffset, 0, "byteOffset");
assert(dv.buffer === ab, "viewed buffer");
const dv2 = new DataView(ab, 2, 4);
assertEqual(dv2.byteLength, 4, "explicit byteLength");
assertEqual(dv2.byteOffset, 2, "explicit byteOffset");
let threw = false;
try { new DataView(ab, 6, 4); } catch (e) { threw = e instanceof RangeError; }
assert(threw === true, "out-of-bounds byteLength throws RangeError");
const rb = new ArrayBuffer(8, { maxByteLength: 16 });
const rdv = new DataView(rb, 2);
assertEqual(rdv.byteLength, 6, "resizable buffer defaults to the remainder");
`)
}

// This file locks in the P1 spec-semantic fixes from docs/code-review-2026-08.md
// (the high-frequency semantic batch).

// TestP1EqualityTrio covers strict equality on NaN/-0 and cross-type values.
func TestP1EqualityTrio(t *testing.T) {
	testSource(t, `
assert(NaN !== NaN, "NaN is not strictly equal to itself");
assert(0 === -0, "-0 equals +0 strictly");
assert(1 !== 1n, "Number is not strictly equal to BigInt");
assert(null !== undefined, "null is not strictly equal to undefined");
assert(null === null, "null equals null strictly");
assert(undefined === undefined, "undefined equals undefined strictly");
`)
}

// TestP1CallEvaluationOrder verifies the callee member expression (including
// its getters) is evaluated before the argument expressions.
func TestP1CallEvaluationOrder(t *testing.T) {
	testSource(t, `
const log = [];
function arg(x) { log.push(x); return x; }
const obj = {};
Object.defineProperty(obj, "m", {
  get: function () { log.push("getter"); return function (a, b) { return a + b; }; }
});
const result = obj.m(arg(1), arg(2));
assert(result === 3, "call result");
assert(log.join(",") === "getter,1,2", "member expression evaluated before arguments");
`)
}

// TestP1ArrayIndexParsing covers canonical array-index detection: strings like
// "1e2", "0.5", and "01" are ordinary properties, not indices.
func TestP1ArrayIndexParsing(t *testing.T) {
	testSource(t, `
const a = [];
a["1e2"] = 1;
assert(a.length === 0, "1e2 is not an array index");
a["0.5"] = 2;
assert(a.length === 0, "0.5 is not an array index");
a["01"] = 3;
assert(a.length === 0, "01 is not an array index");
a[0] = 5;
a["1"] = 6;
assert(a.length === 2 && a[1] === 6, "canonical index still works");
`)
}

// TestP1StringEscapes covers \uXXXX, \u{...}, \xXX, and \0 escapes in string
// literals (legacy octal escapes are disallowed).
func TestP1StringEscapes(t *testing.T) {
	testSource(t, `
assert("\u0041" === "A", "unicode escape");
assert("\x42" === "B", "hex escape");
assert("\0".charCodeAt(0) === 0, "null escape");
assert("\u{1F600}" === "😀", "braced code point escape");
assert("pre\u4E2Dpost" === "pre中post", "BMP escape in context");
`)
}

// TestP1ProxyGetOwnPropertyDescriptor covers the reworked [[GetOwnProperty]]
// trap: descriptor conversion, undefined results, and invariant validation.
func TestP1ProxyGetOwnPropertyDescriptor(t *testing.T) {
	testSource(t, `
const proxy = new Proxy({}, {
  getOwnPropertyDescriptor: function (t, k) { return { value: 42, writable: true, enumerable: true, configurable: true }; }
});
const desc = Object.getOwnPropertyDescriptor(proxy, "x");
assert(desc !== undefined && desc.value === 42, "trap descriptor returned");

const undef = new Proxy({}, {
  getOwnPropertyDescriptor: function () { return undefined; }
});
assert(Object.getOwnPropertyDescriptor(undef, "x") === undefined, "undefined trap result");

const frozen = Object.freeze({ x: 1 });
const violating = new Proxy(frozen, {
  getOwnPropertyDescriptor: function () { return { value: 2, writable: true, enumerable: true, configurable: true }; }
});
let threw = false;
try { Object.getOwnPropertyDescriptor(violating, "x"); } catch (e) { threw = e instanceof TypeError; }
assert(threw, "non-configurable invariant enforced");
`)
}

// TestP1ProxyGetPrototypeOfNull covers the null-prototype and invariant paths
// of the getPrototypeOf trap.
func TestP1ProxyGetPrototypeOfNull(t *testing.T) {
	testSource(t, `
const target = Object.create(null);
const proxy = new Proxy(target, {
  getPrototypeOf: function () { return null; }
});
assert(Object.getPrototypeOf(proxy) === null, "null prototype via trap");

const frozen = Object.freeze({});
const invariant = new Proxy(frozen, {
  getPrototypeOf: function () { return {}; }
});
let threw = false;
try { Object.getPrototypeOf(invariant); } catch (e) { threw = e instanceof TypeError; }
assert(threw, "non-extensible invariant enforced");
`)
}

// TestP1ProxyDefinePropertyPlainDescriptor covers defineProperty with a plain
// {value: 1} descriptor, which must not be treated as setting configurable
// false.
func TestP1ProxyDefinePropertyPlainDescriptor(t *testing.T) {
	testSource(t, `
const target = {};
const proxy = new Proxy(target, {
  defineProperty: function (t, k, d) { return Reflect.defineProperty(t, k, d); }
});
Object.defineProperty(proxy, "x", { value: 1 });
assert(proxy.x === 1, "plain descriptor defined");
`)
}

// TestP1ParameterInstantiationAbrupt covers a throwing default parameter
// value: the function body must not run.
func TestP1ParameterInstantiationAbrupt(t *testing.T) {
	testSource(t, `
let bodyRan = false;
function f({x} = (function () { throw new Error("boom"); })()) { bodyRan = true; }
let caught = false;
try { f(); } catch (e) { caught = e instanceof Error; }
assert(caught, "parameter error thrown");
assert(!bodyRan, "body did not run after parameter failure");
`)
}

// TestP1ArrayJoinToString covers join/toLocaleString stringification with
// ToString instead of the Go debug representation.
func TestP1ArrayJoinToString(t *testing.T) {
	testSource(t, `
assert([1, undefined, 3].join() === "1,,3", "undefined element becomes empty");
assert([1, null, 3].join("-") === "1--3", "null element becomes empty");
const sep = { toString: function () { return "|"; } };
assert([1, 2].join(sep) === "1|2", "object separator uses toString");
const elem = { toString: function () { return "X"; } };
assert([elem, 2].join(",") === "X,2", "object element uses toString");
assert([NaN].join() === "NaN", "NaN stringifies");
`)
}

// TestP1TypedArrayAccessors covers buffer/byteLength/byteOffset/length being
// accessor properties on %TypedArray%.prototype rather than methods.
func TestP1TypedArrayAccessors(t *testing.T) {
	testSource(t, `
const taProto = Object.getPrototypeOf(Uint8Array.prototype);
assert(typeof Object.getOwnPropertyDescriptor(taProto, "length").get === "function", "length is an accessor");
assert(typeof Object.getOwnPropertyDescriptor(taProto, "buffer").get === "function", "buffer is an accessor");
const t = new Uint8Array(4);
assert(t.length === 4, "length accessor");
assert(t.byteLength === 4, "byteLength accessor");
assert(t.byteOffset === 0, "byteOffset accessor");
assert(t.buffer instanceof ArrayBuffer, "buffer accessor");
`)
}

// TestP1SetSizeAccessorAndDedupe covers Set.prototype.size as an accessor and
// repeated add calls not duplicating iteration entries.
func TestP1SetSizeAccessorAndDedupe(t *testing.T) {
	testSource(t, `
assert(typeof Object.getOwnPropertyDescriptor(Set.prototype, "size").get === "function", "Set size is an accessor");
const s = new Set();
s.add(1); s.add(2); s.add(1); s.add(2);
assert(s.size === 2, "duplicate adds do not grow the set");
assert(Array.from(s).join(",") === "1,2", "iteration has no duplicates");
`)
}

// TestP1ArrayBufferIsView covers ArrayBuffer.isView living on the constructor
// and recognizing typed arrays.
func TestP1ArrayBufferIsView(t *testing.T) {
	testSource(t, `
assert(ArrayBuffer.isView(new Uint8Array(4)), "typed array is a view");
assert(!ArrayBuffer.isView([]), "plain array is not a view");
assert(!ArrayBuffer.isView(5), "primitive is not a view");
assert(typeof ArrayBuffer.prototype.isView === "undefined", "isView is not on the prototype");
`)
}

// TestP1LoopBreakAndContinue covers break/continue propagation out of loop
// bodies, which previously escaped as abrupt completions.
func TestP1LoopBreakAndContinue(t *testing.T) {
	testSource(t, `
let n = 0;
for (;;) { n++; if (n > 2) break; }
assert(n === 3, "for(;;) with break");
let after = false;
while (true) { after = true; break; }
assert(after === true, "while break is absorbed");
const evens = [];
for (let k = 0; k < 6; k++) { if (k % 2) continue; evens.push(k); }
assert(evens.join(",") === "0,2,4", "continue works");
const out = [];
outer: for (let i = 0; i < 3; i++) {
  for (let j = 0; j < 3; j++) {
    if (j === 1) break outer;
    out.push(i + "," + j);
  }
}
assert(out.join(" ") === "0,0", "labeled break");
const rows = [];
outer2: for (let a = 0; a < 3; a++) {
  for (let b = 0; b < 3; b++) {
    if (b === 1) continue outer2;
    rows.push(a + "" + b);
  }
}
assert(rows.join(" ") === "00 10 20", "labeled continue");
`)
}

// TestP1SuperPropertyEvaluation covers super.m(), super["m"](), and super.x
// assignment, including the this binding observed by accessors.
func TestP1SuperPropertyEvaluation(t *testing.T) {
	testSource(t, `
class A { constructor() { this.x = 10; } m() { return this.x; } get v() { return this.x + 100; } }
class B extends A {
  constructor() { super(); }
  m() { return super.m() + 1; }
  bracket() { return super["v"]; }
  assign() { super.x = 99; return this.x; }
}
assert(new B().m() === 11, "super.m()");
assert(new B().bracket() === 110, "super[expr]()");
assert(new B().assign() === 99, "super.x assignment");
`)
}

// TestP1ArrayBoundMethods covers at() out-of-range, with() RangeError, and
// toSpliced length growth.
func TestP1ArrayBoundMethods(t *testing.T) {
	testSource(t, `
assert([1, 2, 3].at(-1) === 3, "at negative index");
assert([1, 2, 3].at(5) === undefined, "at out of range");
let withThrew = false;
try { [1, 2, 3].with(5, 9); } catch (e) { withThrew = e instanceof RangeError; }
assert(withThrew, "with out of range throws");
assert([1, 2, 3, 4].toSpliced(1, 2, 8, 9).join(",") === "1,8,9,4", "toSpliced works");
`)
}

// TestP1ImportForms covers default+named, namespace, and default+namespace
// import clauses, which previously panicked the parser.
func TestP1ImportForms(t *testing.T) {
	testModule(t, "module_import_forms_main.js")
}

func TestForLetCreatesDistinctPerIterationBindings(t *testing.T) {
	testSource(t, `
const callbacks = [];
for (let index = 0; index < 3; index++) {
  callbacks.push(() => index);
}
assertEqual(callbacks[0](), 0);
assertEqual(callbacks[1](), 1);
assertEqual(callbacks[2](), 2);
`)
}

func TestForOfRestoresLexicalEnvironmentAfterAbruptHead(t *testing.T) {
	testSource(t, `
let value = "outer";
let caught = false;
try {
  for (let value of (() => { throw "boom"; })()) {}
} catch (error) {
  caught = error === "boom";
}
assertEqual(caught, true);
assertEqual(value, "outer");
`)
}

func TestForOfClosesIteratorOnBreakAndThrow(t *testing.T) {
	testSource(t, `
let breakCloseCount = 0;
const breakIterator = {
  [Symbol.iterator]: function () { return this; },
  next: function () { return { value: 1, done: false }; },
  return: function () {
    breakCloseCount += 1;
    return { value: undefined, done: true };
  }
};
for (const value of breakIterator) {
  break;
}
assertEqual(breakCloseCount, 1, "for-of break closes the iterator");

let throwCloseCount = 0;
const thrown = {};
let caught;
const throwIterator = {
  [Symbol.iterator]: function () { return this; },
  next: function () { return { value: 1, done: false }; },
  return: function () {
    throwCloseCount += 1;
    return { value: undefined, done: true };
  }
};
try {
  for (const value of throwIterator) {
    throw thrown;
  }
} catch (error) {
  caught = error;
}
assertEqual(throwCloseCount, 1, "for-of throw closes the iterator");
assertEqual(caught, thrown, "iterator close preserves the body throw");
`)
}

func TestForAwaitOfClosesAsyncIteratorOnBreakAndThrow(t *testing.T) {
	realm := evaluateAsyncSource(t, `
let asyncBreakCloseCount = 0;
let asyncThrowCloseCount = 0;
let asyncBreakCompleted = false;
let asyncCaught;
const asyncThrown = {};

const asyncBreakIterator = {
  [Symbol.asyncIterator]: function () { return this; },
  next: function () { return Promise.resolve({ value: 1, done: false }); },
  return: function () {
    asyncBreakCloseCount += 1;
    return Promise.resolve({ value: undefined, done: true });
  }
};

const asyncThrowIterator = {
  [Symbol.asyncIterator]: function () { return this; },
  next: function () { return Promise.resolve({ value: 1, done: false }); },
  return: function () {
    asyncThrowCloseCount += 1;
    return Promise.resolve({ value: undefined, done: true });
  }
};

async function runCloseChecks() {
  for await (const value of asyncBreakIterator) {
    break;
  }
  asyncBreakCompleted = true;

  try {
    for await (const value of asyncThrowIterator) {
      throw asyncThrown;
    }
  } catch (error) {
    asyncCaught = error;
  }
}
runCloseChecks();
`)

	evalInRealm(t, realm, `
assertEqual(asyncBreakCloseCount, 1, "for-await break closes the iterator");
assertEqual(asyncBreakCompleted, true, "for-await resumes after async close");
assertEqual(asyncThrowCloseCount, 1, "for-await throw closes the iterator");
assertEqual(asyncCaught, asyncThrown, "async iterator close preserves the body throw");
`)
}

func TestReflectDeletePropertyHandlesNonConfigurableAndAbruptTrap(t *testing.T) {
	testSource(t, `
const target = {};
Object.defineProperty(target, "fixed", {
  value: 1,
  configurable: false
});
assertEqual(Reflect.deleteProperty(target, "fixed"), false, "non-configurable property returns false");
assertEqual(target.fixed, 1, "non-configurable property remains intact");

let caughtDeleteError = false;
const proxy = new Proxy(target, {
  deleteProperty() {
    throw new TypeError("blocked delete");
  }
});
try {
  Reflect.deleteProperty(proxy, "fixed");
} catch (error) {
  caughtDeleteError = error instanceof TypeError;
}
assertEqual(caughtDeleteError, true, "abrupt deleteProperty trap reports a catchable TypeError completion");
`)
}

// TestMathSQRT1_2 verifies the standard constant is initialized without Go's
// integer-division truncation.
func TestMathSQRT1_2(t *testing.T) {
	testSource(t, `assertEqual(Math.SQRT1_2, Math.SQRT2 / 2);`)
}

// TestMathRandom verifies the default Realm owns an initialized random source
// whose results have the ECMAScript-required numeric range.
func TestMathRandom(t *testing.T) {
	testSource(t, `
for (let i = 0; i < 16; i++) {
  const value = Math.random();
  assert(typeof value === "number");
  assert(value >= 0 && value < 1);
}
`)
}

// TestRelationalOperatorsPreserveDirectionAndNaN verifies that evaluation order
// does not accidentally swap the operands used by abstract relational comparison.
func TestRelationalOperatorsPreserveDirectionAndNaN(t *testing.T) {
	testSource(t, `
assert(1 > 0);
assert(1 >= 0);
assert(0 < 1);
assert(0 <= 1);
assert(!(0 > 1));
assert(!(0 >= 1));
assert(!(1 < 0));
assert(!(1 <= 0));
assert("a" < "b");
assert("b" >= "a");
assert("𐀀" < "");
assert(!("" < "𐀀"));
assert(1n < 2n);
assert(1n < 2);
assert(1 < 2n);
assert(1.5 < 2n);
assert(2n > 1.5);
assert(1n < "2");
assert(!(1n < "not-a-bigint"));
assert(!(1n >= "not-a-bigint"));
assert(!(NaN < 0));
assert(!(NaN > 0));
assert(!(NaN <= 0));
assert(!(NaN >= 0));
assert(!(Infinity < Infinity));
assert(!(Infinity > Infinity));
assert(Infinity <= Infinity);
assert(Infinity >= Infinity);
assert(!(-Infinity < -Infinity));
assert(!(-Infinity > -Infinity));
assert(-Infinity <= -Infinity);
assert(-Infinity >= -Infinity);

let coercionOrder = "";
const left = { valueOf: function () { coercionOrder += "L"; return 2; } };
const right = { valueOf: function () { coercionOrder += "R"; return 1; } };
left < right;
assertEqual(coercionOrder, "LR");
coercionOrder = "";
assert(left > right);
assertEqual(coercionOrder, "LR");
coercionOrder = "";
left <= right;
assertEqual(coercionOrder, "LR");
coercionOrder = "";
left >= right;
assertEqual(coercionOrder, "LR");

let equalityAbrupt = false;
try {
  1 === missingEqualityOperand;
} catch (error) {
  equalityAbrupt = true;
}
assert(equalityAbrupt);
`)
}

// TestClassHeritageFailuresAreCatchable verifies that expected class-definition
// failures remain JavaScript abrupt completions instead of escaping as Go panics.
func TestClassHeritageFailuresAreCatchable(t *testing.T) {
	testSource(t, `
let nonConstructorCaught = false;
try {
  class Invalid extends 1 {}
} catch (error) {
  nonConstructorCaught = error instanceof TypeError;
}
assert(nonConstructorCaught);

let missingHeritageCaught = false;
try {
  class MissingHeritage extends missingHeritageValue {}
} catch (error) {
  missingHeritageCaught = error instanceof ReferenceError;
}
assert(missingHeritageCaught);

const prototypeMarker = {};
const ProxiedBase = new Proxy(function () {}, {
  get: function (target, key) {
    if (key === "prototype") throw prototypeMarker;
    return target[key];
  }
});
let prototypeGetCaught = false;
try {
  class ProxyDerived extends ProxiedBase {}
} catch (error) {
  prototypeGetCaught = error === prototypeMarker;
}
assert(prototypeGetCaught);

function Base() {}
Base.prototype = 1;
let invalidPrototypeCaught = false;
try {
  class InvalidPrototype extends Base {}
} catch (error) {
  invalidPrototypeCaught = error instanceof TypeError;
}
assert(invalidPrototypeCaught);

class NullBase extends null {}
assert(Object.getPrototypeOf(NullBase.prototype) === null);
assert(Object.getPrototypeOf(NullBase) === Function.prototype);

class BaseWithField { baseField; }
const baseWithField = new BaseWithField();
assert(Object.hasOwn(baseWithField, "baseField"));

class DerivedWithField extends BaseWithField { derivedField; }
const derivedWithField = new DerivedWithField();
assert(Object.hasOwn(derivedWithField, "baseField"));
assert(Object.hasOwn(derivedWithField, "derivedField"));

const constructMarker = {};
class ThrowingBase { constructor() { throw constructMarker; } }
class ImplicitThrowingDerived extends ThrowingBase {}
let implicitConstructCaught = false;
try {
  new ImplicitThrowingDerived();
} catch (error) {
  implicitConstructCaught = error === constructMarker;
}
assert(implicitConstructCaught);

class ExplicitThrowingDerived extends ThrowingBase { constructor() { super(); } }
let explicitConstructCaught = false;
try {
  new ExplicitThrowingDerived();
} catch (error) {
  explicitConstructCaught = error === constructMarker;
}
assert(explicitConstructCaught);

class BaseClass {}
class DerivedClass extends BaseClass {}
Object.setPrototypeOf(DerivedClass, null);
let missingConstructorCaught = false;
try {
  new DerivedClass();
} catch (error) {
  missingConstructorCaught = error instanceof TypeError;
}
assert(missingConstructorCaught);
`)
}

func TestSchedulerRunsTimerBeforeEvaluateReturns(t *testing.T) {
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	cr.RegisterTerminalRuntime(realm)

	evalInRealm(t, realm, `let timerRan = false;
setTimeout(function () { timerRan = true; }, 0);`)

	timerRan := ReturnAssertNormal(realm.GlobalEnv.GetBindingValue(agent, "timerRan", true))
	if !timerRan.ToBoolean() {
		t.Fatal("timer callback did not run before EvaluateSource returned")
	}
}

func TestSchedulerDoesNotReplayPromiseJobsAcrossEvaluations(t *testing.T) {
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	cr.RegisterTerminalRuntime(realm)

	evalInRealm(t, realm, `let promiseRuns = 0;
Promise.resolve(1).then(function () { promiseRuns += 1; });`)
	evalInRealm(t, realm, `0;`)

	promiseRuns := ReturnAssertNormal(realm.GlobalEnv.GetBindingValue(agent, "promiseRuns", true))
	if promiseRuns.String() != "1" {
		t.Fatalf("promise job ran %s times, want 1", promiseRuns.String())
	}
}

func TestClassCallErrorRestoresExecutionContext(t *testing.T) {
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	caller := agent.RunningExecutionContext()

	evalInRealm(t, realm, `class Example { constructor() {} }`)
	class := ReturnAssertNormal(realm.GlobalEnv.GetBindingValue(agent, "Example", false))
	result := class.Call(agent, UndefinedValue, nil)

	if !result.IsAbrupt() {
		t.Fatal("calling a class constructor without new did not throw")
	}
	if agent.RunningExecutionContext() != caller {
		t.Fatal("class constructor early return leaked its execution context")
	}
}
