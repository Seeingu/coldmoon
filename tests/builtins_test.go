package tests

import "testing"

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
