package std

import "testing"

func TestPureGoNativeModules(t *testing.T) {
	_, realm, _ := newTestRealm(t, Options{
		Cwd:          t.TempDir(),
		Capabilities: PureCapabilities(),
	})

	evalTSModule(t, realm, `
import * as path from "std:path";
import * as bytes from "std:bytes";
import * as strings from "std:strings";
import * as fmt from "std:fmt";
import * as enc from "std:encoding";
import * as csv from "std:csv";
import * as url from "std:url";
import * as crypto from "std:crypto";
import * as math from "std:math";
import { assert, equal, deepEqual, approxEqual } from "std:assert";

// std:path
equal(path.posix.join("a", "b", "c.ts"), "a/b/c.ts");
equal(path.posix.clean("/a/b/../c"), "/a/c");
equal(path.posix.dirname("/a/b/c.ts"), "/a/b");
equal(path.posix.basename("/a/b/c.ts", ".ts"), "c");
equal(path.posix.extname("/a/b/c.ts"), ".ts");
equal(path.stem("/a/b/c.ts"), "c");
const parsed = path.parse("/a/b/c.ts");
equal(parsed.name, "c");
equal(parsed.ext, ".ts");
equal(path.format({ dir: "/a/b", name: "c", ext: ".ts" }), path.join("/a/b", "c.ts"));
equal(path.posix.relative("/a/b", "/a/c/d"), "../c/d");
assert(path.posix.isAbsolute("/a"));
assert(path.match("*.ts", "app.ts"));

// std:bytes
const b1 = bytes.fromString("hello");
const b2 = bytes.fromString(" world");
const bAll = bytes.concat(b1, b2);
equal(bytes.toString(bAll), "hello world");
assert(bytes.equal(bAll, bytes.fromString("hello world")));
equal(bytes.compare(b1, b2) > 0, true);
equal(bytes.indexOf(bAll, b2), 5);
assert(bytes.contains(bAll, bytes.fromString("lo wo")));
assert(bytes.startsWith(bAll, b1));
assert(bytes.endsWith(bAll, b2));
equal(bytes.split(bytes.fromString("a,b,c"), bytes.fromString(",")).length, 3);
equal(bytes.toString(bytes.trimSpace(bytes.fromString("  hi  "))), "hi");
equal(bytes.toString(bytes.repeat(bytes.fromString("ab"), 3)), "ababab");
const dst = bytes.fill(4, 65);
equal(bytes.copy(dst, bytes.fromString("xy"), 1), 2);
equal(bytes.toString(dst), "AxyA");

// std:strings
deepEqual(strings.lines("a\nb\r\nc\n"), ["a", "b", "c"]);
deepEqual(strings.words("  one   two\tthree "), ["one", "two", "three"]);
equal(strings.trimPrefix("pre_foo", "pre_"), "foo");
equal(strings.trimSuffix("foo.ts", ".ts"), "foo");
const c = strings.cut("k=v=z", "=");
equal(c.before, "k");
equal(c.after, "v=z");
equal(c.found, true);
equal(strings.cutPrefix("abc", "a"), "bc");
equal(strings.cutPrefix("abc", "z"), undefined);
equal(strings.count("banana", "an"), 2);
equal(strings.dedent("    a\n      b"), "a\n  b");
equal(strings.truncate("hello world", 8, "..."), "hello...");
equal(strings.reverse("你好世界"), "界世好你");
equal(strings.camelCase("hello_world-test"), "helloWorldTest");
equal(strings.snakeCase("HelloWorldTest"), "hello_world_test");
equal(strings.kebabCase("HelloWorld"), "hello-world");
equal(strings.pascalCase("hello-world"), "HelloWorld");
equal(strings.titleCase("hello WORLD"), "Hello World");
assert(strings.isBlank(" \t\n"));
assert(strings.isASCII("abc"));
assert(!strings.isASCII("你好"));
equal(strings.escapeHTML("<b>a</b>"), "&lt;b&gt;a&lt;/b&gt;");
equal(strings.unescapeHTML("&lt;b&gt;a&lt;/b&gt;"), "<b>a</b>");
deepEqual(strings.splitN("a:b:c:d", ":", 2), ["a", "b:c:d"]);

// std:fmt
equal(fmt.sprintf("%s=%d %.2f %04x %t %q", "n", 42, 3.14159, 15, true, "hi"), "n=42 3.14 000f true \"hi\"");
equal(fmt.sprintf("%j", { a: 1 }), "{\"a\":1}");
equal(fmt.format("a", 1, true), "a 1 true");
const cyc: Record<string, unknown> = { a: 1 };
cyc["self"] = cyc;
assert(fmt.inspect(cyc).includes("[Circular]"));

// std:encoding
equal(enc.base64Encode("coldmoon"), "Y29sZG1vb24=");
equal(enc.utf8Decode(enc.base64Decode("Y29sZG1vb24=")), "coldmoon");
const b64u = enc.base64UrlEncode("hi+there/you=");
assert(!b64u.includes("+") && !b64u.includes("/"));
equal(enc.utf8Decode(enc.base64UrlDecode(b64u)), "hi+there/you=");
equal(enc.hexEncode("abc"), "616263");
equal(enc.utf8Decode(enc.hexDecode("616263")), "abc");
equal(enc.jsonStringify({ x: 1, y: "<b>" }), "{\"x\":1,\"y\":\"<b>\"}");
deepEqual(enc.jsonParse("{\"x\":1}"), { x: 1 });

// std:csv
const rows = csv.parse("name,age\nAlice,30\n\"Bob, Jr\",25\n");
deepEqual(rows, [["name", "age"], ["Alice", "30"], ["Bob, Jr", "25"]]);
const recs = csv.parseRecords("name,age\nAlice,30\nBob,25\n");
deepEqual(recs, [{ name: "Alice", age: "30" }, { name: "Bob", age: "25" }]);
equal(csv.stringify([["a", "b"], ["1", "2"]]), "a,b\n1,2\n");
equal(csv.stringifyRecords([{ name: "Alice", age: 30 }], { headers: ["name", "age"] }), "name,age\nAlice,30\n");

// std:url
const u = url.parse("https://user:pass@example.com:8443/a/b?k=1&k2=two#frag");
equal(u.protocol, "https");
equal(u.hostname, "example.com");
equal(u.port, "8443");
equal(u.pathname, "/a/b");
equal(u.hash, "#frag");
equal(u.query["k"], "1");
equal(url.format({ protocol: "https", hostname: "example.com", pathname: "/x", query: { a: 1 } }), "https://example.com/x?a=1");
equal(url.resolve("https://example.com/a/b", "../c"), "https://example.com/c");
equal(url.joinPath("https://example.com/api", "v1", "items"), "https://example.com/api/v1/items");
deepEqual(url.parseQuery("?a=1&a=2&b=x"), { a: ["1", "2"], b: ["x"] });
equal(url.formatQuery({ a: "1", b: ["x", "y"] }), "a=1&b=x&b=y");
equal(url.decodeComponent(url.encodeComponent("a b&c")), "a b&c");
assert(url.isValid("https://example.com"));
assert(!url.isValid("not a url"));

// std:crypto
equal(crypto.sha256("hello"), "2cf24dba5fb0a30e26e83b2ac5b9e29e1b161e5c1fa7425e73043362938b9824");
equal(crypto.hmacSha256("key", "msg").length, 64);
equal(crypto.pbkdf2Sha256("password", "salt", 10, 32).length, 32);
assert(crypto.timingSafeEqual("abc", "abc"));
assert(!crypto.timingSafeEqual("abc", "abd"));
equal(crypto.randomBytes(16).length, 16);
equal(crypto.randomHex(8).length, 16);
const ri = crypto.randomInt(10, 20);
assert(ri >= 10 && ri < 20);
const rf = crypto.randomFloat();
assert(rf >= 0 && rf < 1);
assert(/^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$/.test(crypto.randomUUID()));

// std:math
approxEqual(math.TAU, 2 * Math.PI);
equal(math.clamp(15, 0, 10), 10);
equal(math.lerp(0, 100, 0.25), 25);
equal(math.gcd(48, 18), 6);
equal(math.lcm(4, 6), 12);
equal(math.factorial(5), 120);
equal(math.combinations(5, 2), 10);
equal(math.permutations(5, 2), 20);
assert(math.isPrime(17));
assert(!math.isPrime(15));
equal(math.sum([1, 2, 3, 4]), 10);
equal(math.mean([2, 4, 6]), 4);
equal(math.median([1, 3, 2, 4]), 2.5);
equal(math.mode([1, 2, 2, 3]), 2);
equal(math.variance([2, 4, 4, 4, 5, 5, 7, 9]), 4);
equal(math.stddev([2, 4, 4, 4, 5, 5, 7, 9]), 2);
equal(math.quantile([1, 2, 3, 4, 5], 0.5), 3);
equal(math.range([3, 1, 9]), 8);
approxEqual(math.degToRad(180), Math.PI);
approxEqual(math.radToDeg(Math.PI), 180);
`)
}
