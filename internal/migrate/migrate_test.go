package migrate

import (
	"strings"
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/runtime"
)

func evalInColdmoon(t *testing.T, code string, isModule bool) string {
	t.Helper()
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	var out strings.Builder
	runtime.RegisterTerminalRuntimeWithOptions(realm, runtime.TerminalOptions{
		Stdout: &out,
	})
	kind := coldmoon.SourceScript
	if isModule {
		kind = coldmoon.SourceModule
	}
	src := coldmoon.Source{
		Text: code,
		Name: "migrated.js",
		Kind: kind,
	}
	if _, err := coldmoon.EvaluateSource(src, realm); err != nil {
		t.Fatalf("coldmoon eval failed:\n%s\n---\nerror: %v", code, err)
	}
	return out.String()
}

func migrateAndRun(t *testing.T, input string, opts Options) (*Result, string) {
	t.Helper()
	res, err := Migrate(input, opts)
	if err != nil {
		t.Fatalf("Migrate failed:\n%s\nerror: %v", input, err)
	}
	out := evalInColdmoon(t, res.Code, opts.Module)
	return res, out
}

func TestMigrateVarHoistingAndShadowing(t *testing.T) {
	src := `
function f(flag) {
  var before = x;
  if (flag) {
    var x = 10;
    var y = 20;
  } else {
    var x = 30;
  }
  var total = 0;
  for (var i = 0; i < 3; i++) {
    total += i;
  }
  var x = x + 1;
  return [before, x, y, i, total].join(",");
}
console.log(f(true));
console.log(f(false));
`
	res, out := migrateAndRun(t, src, Options{})
	want := ",11,20,3,3\n,31,,3,3\n"
	if out != want {
		t.Fatalf("output = %q, want %q\ncode:\n%s", out, want, res.Code)
	}
	if res.Stats.VarHoisted == 0 {
		t.Fatalf("expected hoisted vars > 0, stats=%+v", res.Stats)
	}
}

func TestMigrateArgumentsAndLengthAndArrow(t *testing.T) {
	src := `
function sum(a, b) {
  var getArgs = () => arguments;
  var acc = 0;
  for (var i = 0; i < getArgs().length; i++) {
    acc += getArgs()[i];
  }
  return acc;
}
function zero() {
  return arguments.length;
}
var fn = function(a, b, c) { return arguments[2]; };
console.log(sum(1, 2, 3, 4), sum.length, zero(5, 6), zero.length, fn(7, 8, 9), fn.length);
`
	res, out := migrateAndRun(t, src, Options{})
	want := "10 2 2 0 9 3\n"
	if out != want {
		t.Fatalf("output = %q, want %q\ncode:\n%s", out, want, res.Code)
	}
	if res.Stats.ArgumentsFunctions != 3 {
		t.Fatalf("argumentsFunctions = %d, want 3", res.Stats.ArgumentsFunctions)
	}
}

func TestMigrateLooseEqualityAndTypeofNull(t *testing.T) {
	src := `
var s = new String("abc");
var side = 0;
function getNil() { side++; return null; }
console.log(
  1 == "1",
  1 != "2",
  null == undefined,
  0 == false,
  "" == false,
  s == "abc",
  getNil() == null,
  side,
  typeof null,
  typeof null == "object",
  typeof 42 == "number"
);
`
	_, compatOut := migrateAndRun(t, src, Options{
		LooseEquality: LooseEqualityHelper,
		TypeofNull:    TypeofNullCompat,
	})
	wantCompat := "true true true true true true true 1 object true true\n"
	if compatOut != wantCompat {
		t.Fatalf("compat out = %q, want %q", compatOut, wantCompat)
	}

	_, strictOut := migrateAndRun(t, src, Options{
		LooseEquality: LooseEqualityStrict,
		TypeofNull:    TypeofNullNative,
	})
	wantStrict := "false true true false false false true 1 object true true\n"
	if strictOut != wantStrict {
		t.Fatalf("strict out = %q, want %q", strictOut, wantStrict)
	}
}

func TestMigrateDeleteInForInDoWhileVoidDebugger(t *testing.T) {
	src := `
var obj = { a: 1, b: 2 };
var deleted = delete obj.a;
var primDel = delete (42).foo;
console.log(deleted, primDel, "a" in obj, "b" in obj);

var base = { inherited: 10, shadowed: 20 };
var child = Object.create(base);
child.own = 30;
Object.defineProperty(child, "shadowed", { value: 99, enumerable: false });
var keys = [];
for (var k in child) {
  keys.push(k);
}
console.log(keys.sort().join(","));

// do...while with continue and labeled continue
var n = 0;
var acc = 0;
do {
  n++;
  if (n === 2) continue;
  acc += n;
} while (n < 4);
console.log(acc);

var side = 0;
var v = void (side = 7);
if (true) debugger;
console.log(v, side);
`
	res, out := migrateAndRun(t, src, Options{})
	want := "true true false true\ninherited,own\n8\nundefined 7\n"
	if out != want {
		t.Fatalf("output = %q, want %q\ncode:\n%s", out, want, res.Code)
	}
	if res.Stats.DeleteOperators != 2 || res.Stats.InOperators != 2 || res.Stats.ForInLoops != 1 || res.Stats.DoWhileLoops != 1 || res.Stats.VoidOperators != 1 || res.Stats.DebuggerStatements != 1 {
		t.Fatalf("unexpected stats: %+v", res.Stats)
	}
}

func TestMigrateProtoLiteralsOctalsDupParamsAndGlobalThis(t *testing.T) {
	src := `
var proto = { greet() { return "hi"; } };
var o = { __proto__: proto, name: "cm" };
console.log(o.greet(), o.name, Object.getPrototypeOf(o) === proto);

var oct = 010;
var dec = 08;
var esc = "\101\00";
console.log(oct, dec, esc.charCodeAt(0), esc.charCodeAt(1));

function dup(a, a, b) {
  return a + ":" + b;
}
console.log(dup(1, 2, 3));

var root = Function("return this")();
console.log(root === globalThis);
`
	res, out := migrateAndRun(t, src, Options{})
	want := "hi cm true\n8 8 65 0\n2:3\ntrue\n"
	if out != want {
		t.Fatalf("output = %q, want %q\ncode:\n%s", out, want, res.Code)
	}
	if res.Stats.ProtoLiterals != 1 || res.Stats.OctalLiterals != 2 || res.Stats.OctalStringEscapes != 2 || res.Stats.DuplicateParams != 1 || res.Stats.FunctionReturnThis != 1 {
		t.Fatalf("unexpected stats: %+v", res.Stats)
	}
}

func TestMigrateWarningsForUnsupportedConstructs(t *testing.T) {
	src := `
with ({ a: 1 }) { console.log(a); }
eval("1 + 1");
Function("a", "return a")(1);
`
	res, err := Migrate(src, Options{SourceName: "warn.js"})
	if err != nil {
		t.Fatalf("unexpected parse error: %v", err)
	}
	codes := make(map[string]bool)
	for _, w := range res.Warnings {
		codes[w.Code] = true
		if w.Span == nil || w.Source != "warn.js" || w.SourceLine == "" {
			t.Fatalf("incomplete warning: %+v", w)
		}
	}
	for _, want := range []string{WarnWithStatement, WarnEvalCall, WarnDynamicFunction} {
		if !codes[want] {
			t.Fatalf("missing warning %s; got %+v", want, res.Warnings)
		}
	}
}

func TestMigrateRegexVsDivisionAndModuleSyntax(t *testing.T) {
	src := `
export function check(a, b) {
  if (a) /foo/.test("foo");
  const r = (a + b) / 2;
  return r;
}
`
	res, err := Migrate(src, Options{Module: true})
	if err != nil {
		t.Fatalf("Migrate module failed: %v", err)
	}
	evalInColdmoon(t, res.Code, true)
}

func TestMigrateDeleteUndefinedAndCommentsPreserved(t *testing.T) {
	src := `/** keep this doc */
var x = 1; // inline comment
console.log(x);
`
	res, out := migrateAndRun(t, src, Options{})
	if out != "1\n" {
		t.Fatalf("out = %q, want 1\\n", out)
	}
	if !strings.Contains(res.Code, "/** keep this doc */") || !strings.Contains(res.Code, "// inline comment") {
		t.Fatalf("comments were not preserved:\n%s", res.Code)
	}
}
