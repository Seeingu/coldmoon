package tests

import (
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
)

func TestAtomicsIntegerOperationsAndWaitResults(t *testing.T) {
	testSource(t, `
const shared = new SharedArrayBuffer(16);
const values = new Int32Array(shared);

assertEqual(Atomics.store(values, 0, -1), -1, "store result");
assertEqual(Atomics.load(values, 0), -1, "signed load");
assertEqual(Atomics.add(values, 0, 3), -1, "add returns previous");
assertEqual(Atomics.load(values, 0), 2, "add stores result");
assertEqual(Atomics.sub(values, 0, 5), 2, "sub returns previous");
assertEqual(Atomics.load(values, 0), -3, "sub stores result");
assertEqual(Atomics.and(values, 0, 6), -3, "and returns previous");
assertEqual(Atomics.or(values, 0, 8), 4, "or returns previous");
assertEqual(Atomics.xor(values, 0, 3), 12, "xor returns previous");
assertEqual(Atomics.exchange(values, 0, 10), 15, "exchange returns previous");
assertEqual(Atomics.compareExchange(values, 0, 10, 20), 10, "compareExchange match");
assertEqual(Atomics.compareExchange(values, 0, 10, 30), 20, "compareExchange mismatch");
assertEqual(Atomics.load(values, 0), 20, "compareExchange final value");

// The engine runs a single non-blockable agent, so Atomics.wait must throw a
// TypeError instead of blocking forever with nobody able to notify it.
let waitThrew = false;
try {
  Atomics.wait(values, 0, 19, 0);
} catch (error) {
  waitThrew = error instanceof TypeError;
}
assertEqual(waitThrew, true, "main-thread Atomics.wait throws TypeError");
assertEqual(Atomics.notify(values, 0), 0, "empty waiter queue");
assertEqual(Atomics.notify(new Int32Array(1), 0), 0, "non-shared notify");

let rejectedFloatArray = false;
try {
  Atomics.load(new Float32Array(1), 0);
} catch (error) {
  rejectedFloatArray = true;
}
assertEqual(rejectedFloatArray, true, "floating typed arrays rejected");
`)
}

func TestAtomicsBigIntOperations(t *testing.T) {
	testSource(t, `
const shared = new SharedArrayBuffer(16);
const values = new BigInt64Array(shared);

assertEqual(Atomics.store(values, 0, -1n), -1n, "BigInt store result");
assertEqual(Atomics.load(values, 0), -1n, "BigInt signed load");
assertEqual(Atomics.add(values, 0, 3n), -1n, "BigInt add previous");
assertEqual(Atomics.load(values, 0), 2n, "BigInt add result");
assertEqual(Atomics.compareExchange(values, 0, 2n, -4n), 2n, "BigInt compareExchange");
assertEqual(Atomics.load(values, 0), -4n, "BigInt compareExchange result");
let waitThrew = false;
try {
  Atomics.wait(values, 0, -3n, 0);
} catch (error) {
  waitThrew = error instanceof TypeError;
}
assertEqual(waitThrew, true, "main-thread BigInt Atomics.wait throws TypeError");
`)
}

// TestAtomicsBigIntReadModifyWritePreservesAll64Bits covers values that cannot
// be represented exactly as ECMAScript Numbers. The atomic implementation must
// keep the read-modify-write result as raw bits instead of routing it through a
// float64 conversion.
func TestAtomicsBigIntReadModifyWritePreservesAll64Bits(t *testing.T) {
	testSource(t, `
const signed = new BigInt64Array(new SharedArrayBuffer(8));
const aboveSafeInteger = 9007199254740993n;
Atomics.store(signed, 0, aboveSafeInteger);
assertEqual(Atomics.add(signed, 0, 2n), aboveSafeInteger, "signed RMW previous value");
assertEqual(Atomics.load(signed, 0), 9007199254740995n, "signed RMW result above 2^53");

Atomics.store(signed, 0, 9223372036854775807n);
assertEqual(Atomics.sub(signed, 0, 0n), 9223372036854775807n, "MaxInt64 remains exact");

const unsigned = new BigUint64Array(new SharedArrayBuffer(8));
Atomics.store(unsigned, 0, 18446744073709551614n);
assertEqual(Atomics.add(unsigned, 0, 1n), 18446744073709551614n, "unsigned RMW previous value");
assertEqual(Atomics.load(unsigned, 0), 18446744073709551615n, "unsigned RMW result");
`)
}

func TestDateStringMethodsUseECMAScriptShape(t *testing.T) {
	testSource(t, `
const epoch = new Date(0);
assertEqual(epoch.toString(), "Thu Jan 01 1970 00:00:00 GMT+0000");
assertEqual(epoch.toDateString(), "Thu Jan 01 1970");
assertEqual(epoch.toTimeString(), "00:00:00 GMT+0000");
assertEqual(epoch.getTimezoneOffset(), 0);
assertEqual(new Date(NaN).toString(), "Invalid Date");
`)
}

func TestJSONStringifyEscapesControlsAndPreservesNonBMPCharacters(t *testing.T) {
	testSource(t, `
const serialized = JSON.stringify(
  String.fromCharCode(0, 31) + "regular" + String.fromCodePoint(0x1f600)
);

assertEqual(serialized, "\"\\u0000\\u001fregular😀\"");
`)
}

func TestJSONParseAndStringifySpecCompliance(t *testing.T) {
	testSource(t, `
// Prototype and nested structure
const empty = JSON.parse("{}");
assertEqual(Object.getPrototypeOf(empty), Object.prototype);
const parsed = JSON.parse('{"a":1,"b":[2,3]}');
assertEqual(parsed.a, 1);
assertEqual(parsed.b.length, 2);
assertEqual(parsed.b[0], 2);
assertEqual(parsed.b[1], 3);

// Reviver drops __proto__ cleanly
const revived = JSON.parse('{"a":1,"__proto__":{"x":1}}', (k, v) => k === "__proto__" ? undefined : v);
assertEqual(revived.a, 1);
assertEqual(Object.hasOwn(revived, "__proto__"), false);

// Malformed inputs throw SyntaxError without hanging
for (const bad of ["{bad", "[1,", "", "1 2", '{"a":}']) {
  let caught = false;
  try {
    JSON.parse(bad);
  } catch (e) {
    caught = e instanceof SyntaxError;
  }
  assert(caught, "expected SyntaxError for: " + bad);
}

// Compact default stringify
assertEqual(JSON.stringify({ a: 1, b: [2, 3] }), '{"a":1,"b":[2,3]}');
assertEqual(JSON.stringify([1, 2, 3]), '[1,2,3]');
assertEqual(JSON.stringify({}), '{}');
assertEqual(JSON.stringify([]), '[]');

// Numeric and string space formatting
assertEqual(JSON.stringify({ a: 1, b: [2] }, null, 2), '{\n  "a": 1,\n  "b": [\n    2\n  ]\n}');
assertEqual(JSON.stringify({ a: 1 }, null, 0), '{"a":1}');
assertEqual(JSON.stringify({ a: 1 }, null, "\t"), '{\n\t"a": 1\n}');
assertEqual(JSON.stringify({ a: 1 }, null, 20), '{\n          "a": 1\n}');

// Non-finite numbers and top-level unserializable values
assertEqual(JSON.stringify(NaN), "null");
assertEqual(JSON.stringify(Infinity), "null");
assertEqual(JSON.stringify(-Infinity), "null");
assertEqual(JSON.stringify(undefined), undefined);
assertEqual(JSON.stringify(() => 1), undefined);
assertEqual(JSON.stringify(""), '""');

// Circular structures throw TypeError (not Go panic)
const cyc = {};
cyc.self = cyc;
let cycErr = false;
try {
  JSON.stringify(cyc);
} catch (e) {
  cycErr = e instanceof TypeError;
}
assert(cycErr, "expected TypeError for circular object");

const cycArr = [];
cycArr.push(cycArr);
let cycArrErr = false;
try {
  JSON.stringify(cycArr);
} catch (e) {
  cycArrErr = e instanceof TypeError;
}
assert(cycArrErr, "expected TypeError for circular array");
`)
}

func TestCompatFixesAndWeakCollections(t *testing.T) {
	testSource(t, `
// 1. String.prototype.matchAll (global, named groups, empty match progression, non-global TypeError)
const matches = [..."a1b2".matchAll(/(?<ch>[a-z])(?<num>\d)/g)];
assertEqual(matches.length, 2);
assertEqual(matches[0].groups.ch, "a");
assertEqual(matches[1].groups.num, "2");
const emptyMatches = [..."ab".matchAll(/(?:)/g)];
assertEqual(emptyMatches.length, 3);
let nonGlobalThrew = false;
try { "abc".matchAll(/a/); } catch (e) { nonGlobalThrew = e instanceof TypeError; }
assert(nonGlobalThrew, "matchAll without g should throw TypeError");

// 2. TypedArray.prototype.set and subarray (including shared buffer & JS RangeError)
const dst = new Uint8Array(5);
dst.set([10, 20, 30], 1);
assertEqual(dst.join(","), "0,10,20,30,0");
const sub = dst.subarray(1, 4);
assertEqual(sub.length, 3);
sub[1] = 99;
assertEqual(dst[2], 99);
let oobSet = false;
try { dst.set([1, 2, 3], 4); } catch (e) { oobSet = e instanceof RangeError; }
assert(oobSet, "out-of-bounds TypedArray.set should throw RangeError");

// 3. Class static blocks: declaration ordering, private static access, exception propagation
const order = [];
class Ordered {
  static #secret = 10;
  static a = (order.push("a"), 1);
  static {
    order.push("b");
    this.b = this.a + Ordered.#secret;
  }
  static c = (order.push("c"), Ordered.b + 1);
}
assertEqual(order.join(","), "a,b,c");
assertEqual(Ordered.b, 11);
assertEqual(Ordered.c, 12);
let staticThrew = false;
try {
  class Boom { static { throw new RangeError("boom"); } }
  assert(Boom !== undefined);
} catch (e) {
  staticThrew = e instanceof RangeError && e.message === "boom";
}
assert(staticThrew, "throwing static block should propagate JS exception");

// 4. DataView signed/unsigned/float/bigint in big- and little-endian
const dvBuf = new ArrayBuffer(28);
const dv = new DataView(dvBuf);
dv.setInt8(0, -5);
dv.setUint8(1, 250);
dv.setInt16(2, -1234, false);
dv.setInt16(4, -1234, true);
dv.setUint16(6, 0x1234, true);
dv.setInt32(8, -100000, true);
dv.setUint32(12, 0x12345678, false);
dv.setFloat64(16, 3.25, true);
assertEqual(dv.getInt8(0), -5);
assertEqual(dv.getUint8(1), 250);
assertEqual(dv.getInt16(2, false), -1234);
assertEqual(dv.getInt16(4, true), -1234);
assertEqual(dv.getUint16(6, true), 0x1234);
assertEqual(dv.getInt32(8, true), -100000);
assertEqual(dv.getUint32(12, false), 0x12345678);
assertEqual(dv.getFloat64(16, true), 3.25);
const dvU8 = new Uint8Array(dvBuf);
assertEqual(dvU8[6], 0x34);
assertEqual(dvU8[7], 0x12);
let dvOOB = false;
try { dv.getUint32(26, true); } catch (e) { dvOOB = e instanceof RangeError; }
assert(dvOOB, "DataView out-of-bounds should throw RangeError");

// 5. RegExp i, m, s flags combined
assert(/^hello.world$/ims.test("HELLO\nWORLD"));
assert(!/^hello.world$/im.test("HELLO\nWORLD"));

// 6. Function.length with defaults and rest params
assertEqual((function(a, b) {}).length, 2);
assertEqual((function(a, b = 1, c) {}).length, 1);
assertEqual((function(a, ...rest) {}).length, 1);
assertEqual((function({ a } = {}) {}).length, 0);

// 7. String.prototype.at
assertEqual("abc".at(0), "a");
assertEqual("abc".at(-1), "c");
assertEqual("abc".at(-3), "a");
assertEqual("abc".at(-4), undefined);
assertEqual("abc".at(3), undefined);
assertEqual("abc".at(Infinity), undefined);
assertEqual("abc".at(-Infinity), undefined);
assertEqual("abc".at(NaN), "a");

// 8. Math.hypot
assertEqual(Math.hypot(), 0);
assertEqual(Math.hypot(-3, -4), 5);
assertEqual(Math.hypot(3, 4, 12), 13);
assertEqual(Math.hypot(Infinity, NaN), Infinity);
assert(Number.isNaN(Math.hypot(NaN, 1)));
assert(Math.abs(Math.hypot(1e200, 1e200) - Math.SQRT2 * 1e200) < 1e186);

// 9. Promise.withResolvers
const wr1 = Promise.withResolvers();
wr1.promise.then((v) => assertEqual(v, 77));
wr1.resolve(77);
const wr2 = Promise.withResolvers();
wr2.promise.catch((e) => assertEqual(e.message, "fail"));
wr2.reject(new Error("fail"));

// 10. WeakMap, WeakSet, WeakRef (objects + non-registered symbols; primitives & Symbol.for rejected)
const objKey = { id: 1 };
const symKey = Symbol("local");
const regSym = Symbol.for("cm.weak.registered");
const wm = new WeakMap([[objKey, "ok"]]);
wm.set(symKey, "sym");
assertEqual(wm.get(objKey), "ok");
assertEqual(wm.get(symKey), "sym");
assertEqual(wm.get(123), undefined);
assertEqual(wm.has(regSym), false);
assertEqual(wm.delete(objKey), true);
assertEqual(wm.has(objKey), false);
assertEqual(Object.prototype.toString.call(wm), "[object WeakMap]");
for (const bad of [1, "x", null, undefined, regSym]) {
  let threw = false;
  try { wm.set(bad, 1); } catch (e) { threw = e instanceof TypeError; }
  assert(threw, "WeakMap.set must reject invalid key");
}

const ws = new WeakSet([objKey]);
ws.add(symKey);
assert(ws.has(objKey) && ws.has(symKey));
assertEqual(ws.has("str"), false);
assertEqual(ws.delete(objKey), true);
assertEqual(ws.has(objKey), false);
assertEqual(Object.prototype.toString.call(ws), "[object WeakSet]");
let wsThrew = false;
try { ws.add(regSym); } catch (e) { wsThrew = e instanceof TypeError; }
assert(wsThrew, "WeakSet.add must reject registered symbol");

const wrObj = { v: 99 };
const ref = new WeakRef(wrObj);
assertEqual(ref.deref(), wrObj);
const symRef = new WeakRef(symKey);
assertEqual(symRef.deref(), symKey);
assertEqual(Object.prototype.toString.call(ref), "[object WeakRef]");
let wrThrew = false;
try { new WeakRef(regSym); } catch (e) { wrThrew = e instanceof TypeError; }
assert(wrThrew, "new WeakRef must reject registered symbol");
`)

	// Ensure leading-zero decimal/octal literals are rejected at parse time, while 0/0n/0.5/0e3/0o755 remain valid.
	for _, bad := range []string{"0755", "08", "00", "01.5", "0_1", "0123n"} {
		err := coldmoon.CheckSource(coldmoon.Source{Text: bad, Name: bad, Kind: coldmoon.SourceScript}, nil)
		if err == nil {
			t.Fatalf("expected SyntaxError for leading-zero literal %q", bad)
		}
	}
	for _, okSrc := range []string{"0", "0n", "0.5", "0.", "0e3", "0o755"} {
		if err := coldmoon.CheckSource(coldmoon.Source{Text: okSrc, Name: okSrc, Kind: coldmoon.SourceScript}, nil); err != nil {
			t.Fatalf("valid numeric literal %q failed: %v", okSrc, err)
		}
	}

	// Ensure Promise.withResolvers<number>(), WeakMap, WeakSet, WeakRef type-check in TS mode.
	tsSrc := `
const { promise, resolve } = Promise.withResolvers<number>();
resolve(42);
const m = new WeakMap<object, number>();
const k = {};
m.set(k, 1);
const v: number | undefined = m.get(k);
const s = new WeakSet<object>([k]);
const has: boolean = s.has(k);
const r = new WeakRef<object>(k);
const d: object | undefined = r.deref();
`
	if diags := coldmoon.CheckSourceDiagnostics(coldmoon.Source{
		Text:   tsSrc,
		Name:   "weak_and_wr.ts",
		Kind:   coldmoon.SourceScript,
		Syntax: coldmoon.SyntaxTS,
	}, nil); len(diags) > 0 {
		t.Fatalf("unexpected TS diagnostics: %+v", diags)
	}
}

// TestRegExpSourceReturnsEscapedPattern verifies the observable source getter
// for empty patterns and slash characters.
func TestRegExpSourceReturnsEscapedPattern(t *testing.T) {
	testSource(t, `
assertEqual(new RegExp("").source, "(?:)");
assertEqual(new RegExp("a/b").source, "a\\/b");
`)
}

// TestRegExpExecUsesUTF16Indices verifies the externally visible index,
// lastIndex, capture, and has-indices values around an astral code point.
func TestRegExpExecUsesUTF16Indices(t *testing.T) {
	testSource(t, `
const match = /(😀)(a)/du.exec("😀a");
assertEqual(match.index, 0);
assertEqual(match[0], "😀a");
assertEqual(match[1], "😀");
assertEqual(match[2], "a");
assertEqual(match.indices[0][0], 0);
assertEqual(match.indices[0][1], 3);
assertEqual(match.indices[1][0], 0);
assertEqual(match.indices[1][1], 2);
assertEqual(match.indices[2][0], 2);
assertEqual(match.indices[2][1], 3);
assertEqual(match.indices.groups, undefined);

const global = /a/gu;
const globalMatch = global.exec("😀a");
assertEqual(globalMatch.index, 2);
assertEqual(global.lastIndex, 3);

const insidePair = /./gu;
insidePair.lastIndex = 1;
const pairMatch = insidePair.exec("😀a");
assertEqual(pairMatch.index, 0);
assertEqual(pairMatch[0], "😀");
assertEqual(insidePair.lastIndex, 2);

const failed = /z/gu;
failed.lastIndex = 1;
assertEqual(failed.exec("😀a"), null);
assertEqual(failed.lastIndex, 0);
`)
}

// TestRegExpNamedCaptureIndices verifies that only named captures create the
// null-prototype groups objects and that their ranges remain UTF-16 based.
func TestRegExpNamedCaptureIndices(t *testing.T) {
	testSource(t, `
const match = /(?<face>😀)(?<tail>a)/du.exec("😀a");
assertEqual(match.groups.face, "😀");
assertEqual(match.groups.tail, "a");
assertEqual(match.indices.groups.face[0], 0);
assertEqual(match.indices.groups.face[1], 2);
assertEqual(match.indices.groups.tail[0], 2);
assertEqual(match.indices.groups.tail[1], 3);

const unmatched = /(a)?b/d.exec("b");
assertEqual(unmatched[1], undefined);
assertEqual(unmatched.indices[1], undefined);

const flags = new RegExp("a", "dgimsuy");
assertEqual(flags.flags, "dgimsuy");
assertEqual(flags.toString(), "/a/dgimsuy");
assertEqual(new RegExp("a/b").toString(), "/a\\/b/");
`)
}

// TestTypedArrayToLocaleStringFormatsElements verifies the typed-array-specific
// locale join operation for number and BigInt element types.
func TestTypedArrayToLocaleStringFormatsElements(t *testing.T) {
	testSource(t, `
const numbers = new Uint8Array(2);
const bigints = new BigInt64Array(2);
assertEqual(numbers.toLocaleString(), "0,0");
assertEqual(bigints.toLocaleString(), "0,0");
`)
}

// TestTypedArrayToLocaleStringPropagatesElementFailure verifies that element
// localization is observable and abrupt completions are not swallowed.
func TestTypedArrayToLocaleStringPropagatesElementFailure(t *testing.T) {
	testSource(t, `
const original = {};
Number.prototype.toLocaleString = function() { throw original; };
const values = new Uint8Array(1);
let caught;
try {
  values.toLocaleString();
} catch (error) {
  caught = error;
}
assert(caught === original);
`)
}

// TestTypedArrayToStringTagIsGetter verifies the descriptor shape and the
// specification-visible name returned for concrete typed arrays.
func TestTypedArrayToStringTagIsGetter(t *testing.T) {
	testSource(t, `
const descriptor = Object.getOwnPropertyDescriptor(Object.getPrototypeOf(Uint8Array.prototype), Symbol.toStringTag);
assert(typeof descriptor.get === "function");
assert(descriptor.set === undefined);
assertEqual(Object.prototype.toString.call(new Uint8Array()), "[object Uint8Array]");
`)
}

// TestFloatingTypedArrayStoresIEEE754Bits verifies that floating typed arrays
// encode Number values as IEEE-754 payloads, including the sign bit of zero,
// instead of applying the integer typed-array conversion.
func TestFloatingTypedArrayStoresIEEE754Bits(t *testing.T) {
	testSource(t, `
const float32 = new Float32Array(4);
float32[0] = 1.5;
float32[1] = -0;
float32[2] = Infinity;
float32[3] = NaN;
assertEqual(float32[0], 1.5, "Float32 finite value");
assert(1 / float32[1] === -Infinity, "Float32 negative zero");
assertEqual(float32[2], Infinity, "Float32 infinity");
assert(Number.isNaN(float32[3]), "Float32 NaN");

const float64 = new Float64Array(4);
float64[0] = -13.25;
float64[1] = -0;
float64[2] = Infinity;
float64[3] = NaN;
assertEqual(float64[0], -13.25, "Float64 finite value");
assert(1 / float64[1] === -Infinity, "Float64 negative zero");
assertEqual(float64[2], Infinity, "Float64 infinity");
assert(Number.isNaN(float64[3]), "Float64 NaN");

const copied = new Float64Array(4);
copied.set(float64, 0);
assertEqual(copied[0], -13.25, "Float64 set preserves raw payload");
assert(1 / copied[1] === -Infinity, "Float64 set preserves negative zero");

const sliced = float64.slice(0, 2);
assertEqual(sliced[0], -13.25, "Float64 slice preserves raw payload");
assert(1 / sliced[1] === -Infinity, "Float64 slice preserves negative zero");

const converted = new Float64Array(new Float32Array([1.5]));
assertEqual(converted[0], 1.5, "floating typed-array conversion uses numeric value");
`)
}

func TestPromiseResolveIdentityVsAsyncReturn(t *testing.T) {
	testSource(t, `
const p = new Promise((res) => {
    res(1);
});

async function asyncReturn() {
    return p;
}

function basicReturn() {
    return Promise.resolve(p);
}

assertEqual(p === basicReturn(), true);
assertEqual(p === asyncReturn(), false);
`)
}

func TestSymbolToStringTagAndToPrimitive(t *testing.T) {
	testSource(t, `
class ValidatorClass {
  get [Symbol.toStringTag]() {
    return "Validator";
  }
}
const v = new ValidatorClass();
assertEqual(Object.prototype.toString.call(v), "[object Validator]");

const object1 = {
  [Symbol.toPrimitive](hint) {
    if (hint === "number") {
      return 42;
    }
    return null;
  },
};
assertEqual(+object1, 42);
`)
}

func TestDateUTCAndToPrimitiveBoundaries(t *testing.T) {
	testSource(t, `
const utcDate1 = new Date(Date.UTC(96, 1, 2, 3, 4, 5));
const utcDate2 = new Date(Date.UTC(0, 0, 0, 0, 0, 0));
assertEqual(utcDate1.toUTCString(), "Fri, 02 Feb 1996 03:04:05 UTC");
assertEqual(utcDate2.toUTCString(), "Sun, 31 Dec 1899 00:00:00 UTC");
assertEqual(new Date(8.64e15 + 1).toString(), "Invalid Date");

const date = new Date("December 17, 1995 03:24:00");
assertEqual(date[Symbol.toPrimitive]("number"), 819170640000);
`)
}

func TestBigIntRadixStringParsing(t *testing.T) {
	testSource(t, `
const maxSafe = 9007199254740991n;
assertEqual(BigInt(9007199254740991).toString(), "9007199254740991");
assertEqual(BigInt("9007199254740991").toString(), "9007199254740991");
assertEqual(BigInt("0x1fffffffffffff").toString(), "9007199254740991");
assertEqual(BigInt("0o377777777777777777").toString(), "9007199254740991");
assertEqual(BigInt("0b11111111111111111111111111111111111111111111111111111").toString(), "9007199254740991");
assertEqual(maxSafe.toString(), "9007199254740991");
assertEqual(typeof 1n, "bigint");
assertEqual(typeof BigInt("1"), "bigint");
`)
}
