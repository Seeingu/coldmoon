package tests

import (
	"testing"

	. "github.com/Seeingu/coldmoon/coldmoon"
)

func TestClassFunctionToStringUsesClassSourceText(t *testing.T) {
	testSource(t, `
class Named {}
assertEqual(Named.toString(), "class Named {}");

const anonymous = class {};
assertEqual(anonymous.toString(), "class {}");

const explicit = class Inner {};
assertEqual(explicit.toString(), "class Inner {}");
`)
}

func TestUnaryBitwiseNotUsesInt32Semantics(t *testing.T) {
	testSource(t, `
assertEqual(~4294967296, -1);
assertEqual(~4294967295, 0);
assertEqual(~1.9, -2);
`)
}

func TestFunctionBodyHoistsAllFunctionDeclarationKinds(t *testing.T) {
	realm := evaluateAsyncSource(t, `
function ordinaryOuter() {
  return ordinaryInner();
  function ordinaryInner() { return 41; }
}
assertEqual(ordinaryOuter(), 41, "ordinary declaration hoisted");

function generatorOuter() {
  return generatorInner();
  function* generatorInner() { yield 42; }
}
const generator = generatorOuter();
assertEqual(generator.next().value, 42, "generator declaration hoisted");

function asyncOuter() {
  return asyncInner();
  async function asyncInner() { return 43; }
}
let asyncValue;
asyncOuter().then(function (value) { asyncValue = value; });

function asyncGeneratorOuter() {
  return asyncGeneratorInner();
  async function* asyncGeneratorInner() { yield 44; }
}
let asyncGeneratorValue;
asyncGeneratorOuter().next().then(function (result) {
  asyncGeneratorValue = result.value;
});
`)
	Evaluate(`
assertEqual(asyncValue, 43, "async function declaration hoisted");
assertEqual(asyncGeneratorValue, 44, "async generator declaration hoisted");
`, realm)
}

func TestBlockDeclarationInstantiationCreatesLexicalScope(t *testing.T) {
	testSource(t, `
let value = 1;
{
  assertEqual(value, 1, "outer value visible before shadow declaration initialization");
}
{
  let value = 2;
  assertEqual(value, 2, "block lexical binding");
  assertEqual(blockFunction(), 3, "block function is initialized before evaluation");
  function blockFunction() { return 3; }
}
assertEqual(value, 1, "block lexical environment restored");
`)
}

func TestDestructuringBindingsAndAssignments(t *testing.T) {
	testSource(t, `
let first, second, tail;
[first, second = 20, ...tail] = [1, undefined, 3, 4];
assertEqual(first, 1, "array assignment first");
assertEqual(second, 20, "array assignment default");
assertEqual(tail.length, 2, "array assignment rest length");
assertEqual(tail[0], 3, "array assignment rest value");

let nested;
[[nested]] = [[7]];
assertEqual(nested, 7, "nested array assignment");

let sourceName, renamed, objectRest;
({ sourceName, renamed: renamed = 5, ...objectRest } = {
  sourceName: 2,
  renamed: undefined,
  kept: 9
});
assertEqual(sourceName, 2, "object assignment shorthand");
assertEqual(renamed, 5, "object assignment renamed default");
assertEqual(objectRest.kept, 9, "object assignment rest");
assertEqual(objectRest.sourceName, undefined, "object rest excludes consumed keys");
`)
}

func TestDestructuringDeclarationsParametersAndCatch(t *testing.T) {
	t.Run("lexical declarations", func(t *testing.T) {
		testSource(t, `
let { letValue, nested: { deepValue }, ...letRest } = {
  letValue: 1,
  nested: { deepValue: 2 },
  extra: 3
};
assertEqual(letValue, 1, "let object binding");
assertEqual(deepValue, 2, "let nested binding");
assertEqual(letRest.extra, 3, "let rest binding");

const [constantValue = 4, ...constantRest] = [undefined, 5, 6];
assertEqual(constantValue, 4, "lexical default binding");
assertEqual(constantRest.length, 2, "lexical rest binding");
`)
	})

	t.Run("parameters", func(t *testing.T) {
		testSource(t, `
function unpack({ left, right: renamedRight = 8 }, [item = 9], ...remaining) {
  return left + renamedRight + item + remaining.length;
}
assertEqual(unpack({ left: 1 }, [], "a", "b"), 20, "parameter patterns");
`)
	})

	t.Run("catch pattern", func(t *testing.T) {
		testSource(t, `
let caughtCode;
let caughtRest;
try {
  throw { code: 7, detail: 8 };
} catch ({ code, ...remainingError }) {
  caughtCode = code;
  caughtRest = remainingError;
}
assertEqual(caughtCode, 7, "catch pattern");
assertEqual(caughtRest.detail, 8, "catch rest pattern");
`)
	})

	t.Run("optional catch binding", func(t *testing.T) {
		testSource(t, `
let catchWithoutParameter = false;
try {
  throw 1;
} catch {
  catchWithoutParameter = true;
}
assertEqual(catchWithoutParameter, true, "optional catch binding");
`)
	})
}

func TestDestructuringForOfBindings(t *testing.T) {
	testSource(t, `
let lexicalTotal = 0;
for (const [left, right] of [[1, 2], [3, 4]]) {
  lexicalTotal += left + right;
}
assertEqual(lexicalTotal, 10, "lexical for-of pattern");

let letTotal = 0;
for (let { value } of [{ value: 2 }, { value: 5 }]) {
  letTotal += value;
}
assertEqual(letTotal, 7, "let for-of pattern");
`)
}

func TestLabelledBreakAndContinue(t *testing.T) {
	testSource(t, `
let reached = false;
blockLabel: {
  break blockLabel;
  reached = true;
}
assertEqual(reached, false, "labelled block break");

let visits = "";
outer: for (let i = 0; i < 3; i++) {
  for (let j = 0; j < 3; j++) {
    if (j === 1) continue outer;
    visits += "" + i + j;
  }
}
assertEqual(visits, "001020", "continue targets labelled outer loop");

let nestedLabels = 0;
first: second: for (let i = 0; i < 3; i++) {
  nestedLabels++;
  continue first;
}
assertEqual(nestedLabels, 3, "nested labels are passed to the iteration");
`)
}

// TestLogicalAssignmentShortCircuits verifies that RHS evaluation and writes
// occur only when the selected logical operator requires assignment.
func TestLogicalAssignmentShortCircuits(t *testing.T) {
	testSource(t, `
let calls = 0;
function rhs(value) { calls += 1; return value; }

let andValue = 0;
andValue &&= rhs(1);
assertEqual(andValue, 0);
assertEqual(calls, 0);
andValue = 2;
andValue &&= rhs(3);
assertEqual(andValue, 3);
assertEqual(calls, 1);

let orValue = "present";
orValue ||= rhs("replacement");
assertEqual(orValue, "present");
assertEqual(calls, 1);
orValue = "";
orValue ||= rhs("replacement");
assertEqual(orValue, "replacement");
assertEqual(calls, 2);

let nullishValue = false;
nullishValue ??= rhs(true);
assertEqual(nullishValue, false);
assertEqual(calls, 2);
nullishValue = null;
nullishValue ??= rhs("filled");
assertEqual(nullishValue, "filled");
assertEqual(calls, 3);
`)
}

// TestLogicalAssignmentEvaluatesReferenceOnce verifies observable getter/setter
// behavior and inferred names for an identifier assignment.
func TestLogicalAssignmentEvaluatesReferenceOnce(t *testing.T) {
	testSource(t, `
let baseEvaluations = 0;
const holder = { value: 0 };
function target() { baseEvaluations += 1; return holder; }
target().value &&= 1;
assertEqual(baseEvaluations, 1);
assertEqual(holder.value, 0);
target().value ||= 2;
assertEqual(baseEvaluations, 2);
assertEqual(holder.value, 2);

let callback;
callback ??= function() {};
assertEqual(callback.name, "callback");
`)
}

// TestBindingsInferAnonymousFunctionNames verifies NamedEvaluation for lexical,
// async, generator, arrow, and class initializers.
func TestBindingsInferAnonymousFunctionNames(t *testing.T) {
	testSource(t, `
const ordinary = function() {};
let arrow = () => 1;
const asyncFunction = async function() {};
const generator = function*() {};
const asyncGenerator = async function*() {};
const classValue = class {};

assertEqual(ordinary.name, "ordinary");
assertEqual(arrow.name, "arrow");
assertEqual(asyncFunction.name, "asyncFunction");
assertEqual(generator.name, "generator");
assertEqual(asyncGenerator.name, "asyncGenerator");
assertEqual(classValue.name, "classValue");
`)
}

// TestAssignmentsInferAnonymousFunctionNames verifies that both identifier and
// property references contribute their referenced names.
func TestAssignmentsInferAnonymousFunctionNames(t *testing.T) {
	testSource(t, `
	let assigned;
	assigned = function() {};
	let parenthesized;
	parenthesized = (function() {});
	const holder = {};
	holder.member = () => 1;

	assertEqual(assigned.name, "assigned");
	assertEqual(parenthesized.name, "parenthesized");
	assertEqual(holder.member.name, "");
`)
}

// TestObjectPropertiesInferAnonymousFunctionNames verifies static and computed
// property keys, including symbol descriptions, in object initializers.
func TestObjectPropertiesInferAnonymousFunctionNames(t *testing.T) {
	testSource(t, `
const symbol = Symbol("callback");
const object = {
  ordinary: function() {},
  ["computed"]: async () => 1,
  [symbol]: class {}
};

assertEqual(object.ordinary.name, "ordinary");
assertEqual(object.computed.name, "computed");
assertEqual(object[symbol].name, "[callback]");
`)
}

func TestOptionalChainKeepsFollowingSegmentsInTheChain(t *testing.T) {
	testSource(t, `
const missing = null;
assertEqual(missing?.value.child, undefined, "missing property chain");
assertEqual(missing?.method(), undefined, "missing call chain");

let keyEvaluations = 0;
assertEqual(missing?.[keyEvaluations++].child, undefined, "computed chain");
assertEqual(keyEvaluations, 0, "computed key skipped");

const object = {
    nested: { value: 7 },
    method: function() { return this.nested; }
};
assertEqual(object?.nested.value, 7, "present property chain");
assertEqual(object.method?.().value, 7, "optional method call");

let callable;
assertEqual(callable?.(), undefined, "missing optional call");

let threw = false;
try {
	const result = ({ value: undefined })?.value.child;
} catch (error) {
    threw = true;
}
assertEqual(threw, true, "non-optional tail throws");
`)
}

func TestParserRegressionCasesExecute(t *testing.T) {
	t.Run("BigInt literals", func(t *testing.T) {
		testSource(t, `
assertEqual(0x20000000000001n, 9007199254740993n);
assertEqual(0b1010_0001n + 1_000n, 1161n);
`)
	})

	t.Run("line terminators and ASI", func(t *testing.T) {
		testSource(t, `
function returnBeforeLineTerminator() {
  return  41;
}
assertEqual(returnBeforeLineTerminator(), undefined);

let counter = 1;
counter
++counter;
assertEqual(counter, 2);

const increment = value =>
  value + 1;
assertEqual(increment(4), 5);
`)
	})

	t.Run("cases after default", func(t *testing.T) {
		testSource(t, `
let trace = "";
switch (2) {
case 1:
  trace += "one";
  break;
default:
  trace += "default";
case 2:
  trace += "two";
  break;
}
assertEqual(trace, "two");

trace = "";
switch (9) {
default:
  trace += "default";
case 2:
  trace += "two";
  break;
}
assertEqual(trace, "defaulttwo");
`)
	})

	t.Run("anonymous class and cover initialized name", func(t *testing.T) {
		testSource(t, `
const Anonymous = class {};
const instance = new Anonymous();
assertEqual(instance instanceof Anonymous, true);

let cover;
({cover = 7} = {});
assertEqual(cover, 7);
`)
	})

	t.Run("callable source text excludes trailing trivia", func(t *testing.T) {
		testSource(t, `
function ordinary() {} /* trailing declaration comment */
assertEqual(ordinary.toString(), "function ordinary() {}");

function* generator() {} // trailing generator comment
assertEqual(generator.toString(), "function* generator() {}");

async function asynchronous() {} /* trailing async comment */
assertEqual(asynchronous.toString(), "async function asynchronous() {}");

async function* asyncGenerator() {} // trailing async generator comment
assertEqual(asyncGenerator.toString(), "async function* asyncGenerator() {}");

const functionExpression = function named() {}; /* trailing expression comment */
assertEqual(functionExpression.toString(), "function named() {}");

const generatorExpression = function* namedGenerator() {}; // trailing generator expression comment
assertEqual(generatorExpression.toString(), "function* namedGenerator() {}");

const asyncFunctionExpression = async function namedAsync() {}; /* trailing async expression comment */
assertEqual(asyncFunctionExpression.toString(), "async function namedAsync() {}");

const asyncGeneratorExpression = async function* namedAsyncGenerator() {}; // trailing async generator expression comment
assertEqual(asyncGeneratorExpression.toString(), "async function* namedAsyncGenerator() {}");

class ClassDeclaration {} /* trailing class declaration comment */
assertEqual(ClassDeclaration.toString(), "class ClassDeclaration {}");

const classExpression = class NamedClass {}; // trailing class expression comment
assertEqual(classExpression.toString(), "class NamedClass {}");

const arrow = value => value + 1; /* trailing arrow comment */
assertEqual(arrow.toString(), "value => value + 1");

const asyncArrow = async value => value + 1; // trailing async arrow comment
assertEqual(asyncArrow.toString(), "async value => value + 1");
`)
	})

	t.Run("let array binding pattern", func(t *testing.T) {
		testSource(t, `
let [letFirst, letSecond] = [10, 20];
assertEqual(letFirst, 10);
assertEqual(letSecond, 20);
`)
	})

	t.Run("lexical binding pattern", func(t *testing.T) {
		testSource(t, `
const {kept, missing = 5, ...remaining} = {kept: 3, extra: 9};
assertEqual(kept, 3);
assertEqual(missing, 5);
assertEqual(remaining.extra, 9);
`)
	})

	t.Run("parameter binding pattern", func(t *testing.T) {
		testSource(t, `
function unpack({x}, [y, ...rest]) {
  return x + y + rest[0];
}
assertEqual(unpack({x: 1}, [2, 3]), 6);
`)
	})

	t.Run("for-of binding pattern", func(t *testing.T) {
		testSource(t, `
let loopTotal = 0;
for (const [left, right] of [[4, 5]]) {
  loopTotal = left + right;
}
assertEqual(loopTotal, 9);
`)
	})

	t.Run("try catch finally", func(t *testing.T) {
		testSource(t, `
let finalized = false;
try {
  finalized = false;
} finally {
  finalized = true;
}
assertEqual(finalized, true);

let caughtWithoutBinding = false;
try {
  throw 1;
} catch {
  caughtWithoutBinding = true;
}
assertEqual(caughtWithoutBinding, true);

let caughtMessage = "";
try {
  throw {message: "caught"};
} catch ({message}) {
  caughtMessage = message;
}
assertEqual(caughtMessage, "caught");
`)
	})
}

func TestTaggedTemplateEvaluationAndSiteIdentity(t *testing.T) {
	source := `
let firstTemplate;
let callCount = 0;
function tag(strings, value) {
  callCount++;
  assert(Object.isFrozen(strings));
  assert(Object.isFrozen(strings.raw));
  assertEqual(strings[0], "line\n");
  assertEqual(strings.raw[0], "line\\n");
  assertEqual(strings[1], "!");
  if (firstTemplate === undefined) firstTemplate = strings;
  else assert(strings === firstTemplate, "template object is stable per source site");
  return value;
}
function render(value) {
  return tag` + "`line\\n${value}!`" + `;
}
assertEqual(render(41), 41);
assertEqual(render(42), 42);
assertEqual(callCount, 2);

const receiver = {
  value: 7,
  tag(strings) { return this.value; }
};
assertEqual(receiver.tag` + "`receiver`" + `, 7);

let siteOne;
let siteTwo;
function capture(strings) { return strings; }
siteOne = capture` + "`same`" + `;
siteTwo = capture` + "`same`" + `;
assert(siteOne !== siteTwo, "different source sites use different template objects");
`
	testSource(t, source)
}

func TestTaggedTemplateEscapeSemantics(t *testing.T) {
	source := "function capture(strings) { return strings; }\n" +
		"const escaped = capture`\\${value}\\``;\n" +
		"assertEqual(escaped[0], \"${value}`\");\n" +
		"assertEqual(escaped.raw[0], \"\\\\${value}\\\\`\");\n" +
		"const invalid = capture`\\xZ1`;\n" +
		"assertEqual(invalid[0], undefined);\n" +
		"assertEqual(invalid.raw[0], \"\\\\xZ1\");\n"
	testSource(t, source)
}

func TestPrivateMethodsAccessorsFieldsAndOptionalAccess(t *testing.T) {
	testSource(t, `
class Secret {
    #value;

    constructor(value) {
        this.#value = value;
    }

    #double() {
        return this.#value * 2;
    }

    get #current() {
        return this.#value;
    }

    set #current(value) {
        this.#value = value;
    }

    read() {
        return this.#double();
    }

    update(value) {
        this.#current = value;
        return this.#current;
    }

    inspect(other) {
        return other?.#value;
    }
}

const secret = new Secret(6);
assertEqual(secret.read(), 12, "private method");
assertEqual(secret.update(9), 9, "private accessor pair");
assertEqual(secret.inspect(secret), 9, "optional private access");
assertEqual(secret.inspect(null), undefined, "optional private short circuit");

let brandCheckThrew = false;
try {
    secret.inspect({});
} catch (error) {
    brandCheckThrew = true;
}
assertEqual(brandCheckThrew, true, "private brand check");
`)
}

func TestStaticPrivateMethod(t *testing.T) {
	testSource(t, `
class Answer {
    static #value() { return 42; }
    static read() { return this.#value(); }
}
assertEqual(Answer.read(), 42);
`)
}

func TestPublicGetterAndSetterDefinitionsRemainPaired(t *testing.T) {
	testSource(t, `
const object = {
    get value() { return this.stored; },
    set value(next) { this.stored = next; }
};
object.value = 17;
assertEqual(object.value, 17);

class Box {
    get value() { return this.stored; }
    set value(next) { this.stored = next; }
}
const box = new Box();
box.value = 23;
assertEqual(box.value, 23);
`)
}

func TestArrayAndArgumentSpread(t *testing.T) {
	testSource(t, `
const array = [0, ...[1, 2], 3];
assertEqual(array.length, 4);
assertEqual(array[0], 0);
assertEqual(array[1], 1);
assertEqual(array[2], 2);
assertEqual(array[3], 3);

function digits(a, b, c, d) {
    return a * 1000 + b * 100 + c * 10 + d;
}
assertEqual(digits(1, ...[2, 3], 4), 1234);

const receiver = {
    base: 10,
    add: function(a, b) { return this.base + a + b; }
};
assertEqual(receiver.add(...[2, 3]), 15);

const constructed = new Array(...[2]);
assertEqual(constructed.length, 2);
`)
}

func TestSwitchCasesAfterDefaultPreserveSourceOrder(t *testing.T) {
	testSource(t, `
let matchedBefore = "";
switch (1) {
case 1: matchedBefore += "a";
default: matchedBefore += "d";
case 2: matchedBefore += "b";
case 3: matchedBefore += "c";
}
assertEqual(matchedBefore, "adbc");

let matchedAfter = "";
switch (2) {
case 1: matchedAfter += "a";
default: matchedAfter += "d";
case 2: matchedAfter += "b";
case 3: matchedAfter += "c";
}
assertEqual(matchedAfter, "bc");

let matchedDefault = "";
switch (9) {
case 1: matchedDefault += "a";
default: matchedDefault += "d";
case 2: matchedDefault += "b";
case 3: matchedDefault += "c";
}
assertEqual(matchedDefault, "dbc");

let stopped = "";
switch (2) {
default: stopped += "d";
case 2: stopped += "b"; break;
case 3: stopped += "c";
}
assertEqual(stopped, "b");
`)
}
