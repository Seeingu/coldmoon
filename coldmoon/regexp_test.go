package coldmoon

import "testing"

// TestEscapeRegExpPatternProducesLiteralSafeSource verifies empty patterns,
// slashes, and every ECMAScript line terminator.
func TestEscapeRegExpPatternProducesLiteralSafeSource(t *testing.T) {
	tests := []struct {
		name    string
		pattern string
		want    string
	}{
		{name: "empty", pattern: "", want: "(?:)"},
		{name: "slash", pattern: "a/b", want: `a\/b`},
		{name: "line terminators", pattern: "a\nb\rc\u2028d\u2029e", want: `a\nb\rc\u2028d\u2029e`},
		{name: "ordinary", pattern: "[a-z]+", want: "[a-z]+"},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := EscapeRegExpPattern(test.pattern, "u"); got != test.want {
				t.Fatalf("EscapeRegExpPattern(%q) = %q, want %q", test.pattern, got, test.want)
			}
		})
	}
}

// TestCountLeftCapturingParensWithinUsesCompiledMetadata verifies that plain,
// named, and non-capturing groups are distinguished after pattern parsing.
func TestCountLeftCapturingParensWithinUsesCompiledMetadata(t *testing.T) {
	tests := []struct {
		pattern string
		want    int
	}{
		{pattern: "plain", want: 0},
		{pattern: "(a)(b)", want: 2},
		{pattern: "(?:a)(b)", want: 1},
		{pattern: "(?<named>a)(?:b)", want: 1},
	}

	for _, test := range tests {
		t.Run(test.pattern, func(t *testing.T) {
			regexp, err := ParsePattern(test.pattern, false, false)
			if err != nil {
				t.Fatalf("ParsePattern(%q): %v", test.pattern, err)
			}
			if got := CountLeftCapturingParensWithin(regexp); got != test.want {
				t.Fatalf("capturing group count = %d, want %d", got, test.want)
			}
		})
	}
}

func TestGetStringIndexUsesUTF16CodeUnits(t *testing.T) {
	t.Parallel()

	const input = "a😀b"
	tests := []struct {
		codePointIndex JSInt
		want           JSInt
	}{
		{codePointIndex: 0, want: 0},
		{codePointIndex: 1, want: 1},
		{codePointIndex: 2, want: 3},
		{codePointIndex: 3, want: 4},
		{codePointIndex: 4, want: 4},
	}
	for _, test := range tests {
		if got := GetStringIndex(input, test.codePointIndex); got != test.want {
			t.Fatalf("GetStringIndex(%q, %d) = %d, want %d", input, test.codePointIndex, got, test.want)
		}
	}
}

func TestAdvanceStringIndexUsesCodePointWidthInUnicodeMode(t *testing.T) {
	t.Parallel()

	const input = "😀a"
	if got := AdvanceStringIndex(input, 0, false); got != 1 {
		t.Fatalf("non-Unicode advance = %d, want 1", got)
	}
	if got := AdvanceStringIndex(input, 0, true); got != 2 {
		t.Fatalf("Unicode advance over astral code point = %d, want 2", got)
	}
	if got := AdvanceStringIndex(input, 1, true); got != 2 {
		t.Fatalf("Unicode advance from low surrogate = %d, want 2", got)
	}
	if got := AdvanceStringIndex(input, 2, true); got != 3 {
		t.Fatalf("Unicode advance over BMP code point = %d, want 3", got)
	}
}

func TestGetMatchStringSlicesByUTF16CodeUnits(t *testing.T) {
	t.Parallel()

	const input = "a😀b"
	match := &MatchRecord{StartIndex: 1, EndIndex: 3}
	if got := GetMatchString(nil, input, match); got != "😀" {
		t.Fatalf("GetMatchString() = %q, want emoji", got)
	}
}

func TestRegExpConstructorPreservesFlags(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	src := `
const rx = /abc/gi;
const cloned = new RegExp(rx);
if (cloned.source !== "abc" || cloned.flags !== "gi") {
  throw new Error("cloned flags mismatch: " + cloned.source + "/" + cloned.flags);
}
const overridden = new RegExp(rx, "m");
if (overridden.source !== "abc" || overridden.flags !== "m") {
  throw new Error("overridden flags mismatch: " + overridden.source + "/" + overridden.flags);
}
if (RegExp(rx) !== rx) {
  throw new Error("RegExp(rx) without new should return the same object");
}
true;
`
	if _, err := EvaluateSource(Source{Text: src, Name: "regexp-flags.js", Kind: SourceScript}, realm); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestRegExpSymbolReplaceAndSplit(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	src := `
function assertEq(actual, expected, label) {
  if (actual !== expected) {
    throw new Error(label + ": got " + JSON.stringify(actual) + ", want " + JSON.stringify(expected));
  }
}

// Non-global and global replace with string substitution.
assertEq("foo bar foo".replace(/foo/, "baz"), "baz bar foo", "single replace");
assertEq("foo bar foo".replace(/foo/g, "baz"), "baz bar baz", "global replace");
assertEq("a-b-c".replace(/-/g, "$$"), "a$b$c", "escaped dollar");
assertEq("abc".replace(/b/, "[$&|" + "$" + "\x60|$']"), "a[b|a|c]c", "special tokens");
assertEq("john smith".replace(/(\w+)\s+(\w+)/, "$2, $1"), "smith, john", "capture swaps");

// Two-digit capture group ($10) with fallback to $1.
const re10 = /(a)(b)(c)(d)(e)(f)(g)(h)(i)(j)/;
assertEq("abcdefghij".replace(re10, "$10-$1-$99"), "j-a-i9", "two-digit capture");

// Named capture substitution.
assertEq("2026-12-23".replace(/(?<y>\d{4})-(?<m>\d{2})-(?<d>\d{2})/, "$<d>/$<m>/$<y>"), "23/12/2026", "named capture");

// Functional replacer with captures, offset, and source string.
const fnOut = "a1b2".replace(/([a-z])(\d)/g, (m, ch, num, off, s) => {
  return ch.toUpperCase() + ":" + num + "@" + off + "/" + s.length;
});
assertEq(fnOut, "A:1@0/4B:2@2/4", "functional replace");

// Zero-length match with global replace.
assertEq("abc".replace(/(?=.)/g, "-"), "-a-b-c", "zero-length replace");

// Lodash's reIsNative pattern replacement.
const reRegExpChar = /[\\^$.*+?()[\]{}|]/g;
const hasOwnSrc = Function.prototype.toString.call(Object.prototype.hasOwnProperty);
const nativePat = hasOwnSrc
  .replace(reRegExpChar, "\\$&")
  .replace(/hasOwnProperty|(function).*?(?=\\\()| for .+?(?=\\\])/g, "$1.*?");
assertEq(new RegExp("^" + nativePat + "$").test(hasOwnSrc), true, "lodash reIsNative");

// Lodash's rePropName match replacement.
const rePropName = /[^.[\]]+|\[(?:(-?\d+(?:\.\d+)?)|(["'])((?:(?!\2)[^\\]|\\.)*?)\2)\]|(?=(?:\.|\[\])(?:\.|\[\]|$))/g;
const parts = [];
"a[0].b['c.d']".replace(rePropName, (match, num, quote, sub) => {
  parts.push(quote ? sub : (num || match));
});
assertEq(parts.join("|"), "a|0|b|c.d", "lodash rePropName");

// RegExp.prototype[Symbol.split]
assertEq("a,b;c".split(/[,;]/).join("|"), "a|b|c", "basic regex split");
assertEq("a,b;c".split(/[,;]/, 2).join("|"), "a|b", "regex split limit");
assertEq("a1b2c".split(/(\d)/).join("|"), "a|1|b|2|c", "regex split captures");
const optCap = "ab".split(/(x)?/);
assertEq(optCap.length, 3, "optional capture split length");
assertEq(optCap[0] + "," + String(optCap[1]) + "," + optCap[2], "a,undefined,b", "optional capture undefined");
assertEq("fooBarBaz".split(/(?=[A-Z])/).join("-"), "foo-Bar-Baz", "zero-length split");
assertEq("abc".split(/z/).join("|"), "abc", "no-match split");
assertEq("".split(/a/).length, 1, "empty string no-match split");
assertEq("".split(/(?:)/).length, 0, "empty string match split");
true;
`
	if _, err := EvaluateSource(Source{Text: src, Name: "regexp-methods.js", Kind: SourceScript}, realm); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestDynamicFunctionUsesJSToStringForArgs(t *testing.T) {
	InitializeConstants()
	agent := NewAgent()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	val, err := EvaluateSource(Source{
		Text: `const f = Function(["a", "b"], "return a + b;"); f(20, 22);`,
		Name: "dyn-fn.js",
		Kind: SourceScript,
	}, realm)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	num, ok := val.(*NumberValue)
	if !ok || num.Data != 42 {
		t.Fatalf("got %v, want 42", val)
	}

	caughtVal, err := EvaluateSource(Source{
		Text: `let ok = false; try { Function("var x = 1;"); } catch (e) { ok = e instanceof SyntaxError; } ok;`,
		Name: "dyn-fn-syntax-err.js",
		Kind: SourceScript,
	}, realm)
	if err != nil {
		t.Fatalf("unexpected error catching dynamic Function SyntaxError: %v", err)
	}
	if b, ok := caughtVal.(*BooleanValue); !ok || !b.Data {
		t.Fatalf("expected SyntaxError from Function(\"var x = 1;\") to be catchable, got %v", caughtVal)
	}
}
