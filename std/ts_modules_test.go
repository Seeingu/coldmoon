package std

import "testing"

func TestStdResultAndOption(t *testing.T) {
	_, realm, _ := newTestRealm(t, DefaultOptions())
	evalTSModule(t, realm, `
import {
  ok, err, some, none, NONE,
  isOk, isErr, isSome, isNone,
  unwrap, unwrapOr, unwrapOrElse, expect, unwrapErr,
  mapResult, mapErr, andThen, orElse, matchResult,
  unwrapOption, unwrapOptionOr, mapOption, andThenOption, matchOption,
  fromNullable, toNullable, tryCatch, tryCatchAsync,
  collectResults, collectOptions,
  type Result, type Option,
} from "std:result";
import { assert, equal, deepEqual, throws } from "std:assert";

const r1: Result<number, string> = ok(21);
assert(isOk(r1));
assert(!isErr(r1));
equal(unwrap(r1), 21);
equal(unwrapOr(r1, 0), 21);

const r2 = mapResult(r1, (n) => n * 2);
equal(unwrap(r2), 42);
const r3 = andThen(r2, (n) => n > 10 ? ok(String(n)) : err("small"));
equal(unwrap(r3), "42");

const e1: Result<number, string> = err("boom");
assert(isErr(e1));
equal(unwrapErr(e1), "boom");
equal(unwrapOr(e1, 7), 7);
equal(unwrapOrElse(e1, (s) => s.length), 4);
equal(unwrapErr(mapErr(e1, (s) => s.toUpperCase())), "BOOM");
equal(unwrap(orElse(e1, () => ok(99))), 99);
equal(matchResult(e1, { ok: (v: number) => v, err: (s: string) => s.length }), 4);
throws(() => expect(e1, "failed"), "failed: boom");

const o1: Option<number> = some(5);
assert(isSome(o1));
assert(!isNone(o1));
equal(unwrapOption(o1), 5);
equal(unwrapOption(mapOption(o1, (x) => x + 1)), 6);
equal(unwrapOption(andThenOption(o1, (x) => x > 0 ? some(x * 3) : none())), 15);
equal(toNullable(NONE), null);
assert(isNone(fromNullable(null)));
assert(isNone(fromNullable(undefined)));
equal(unwrapOptionOr(fromNullable("hi"), "x"), "hi");
equal(matchOption(NONE, { some: (v: number) => v, none: () => -1 }), -1);

assert(isOk(tryCatch(() => 123)));
assert(isErr(tryCatch(() => { throw new Error("oops"); })));
const asyncRes = await tryCatchAsync(async () => 456);
equal(unwrap(asyncRes), 456);

deepEqual(unwrap(collectResults([ok(1), ok(2), ok(3)])), [1, 2, 3]);
assert(isErr(collectResults([ok(1), err("bad"), ok(3)])));
deepEqual(unwrapOption(collectOptions([some("a"), some("b")])), ["a", "b"]);
assert(isNone(collectOptions([some("a"), NONE])));
`)
}

func TestStdAssertAndTesting(t *testing.T) {
	_, realm, _ := newTestRealm(t, DefaultOptions())
	evalTSModule(t, realm, `
import {
  AssertionError, assert, equal, notEqual, deepEqual, notDeepEqual,
  approxEqual, match, includes, throws, rejects, fail,
} from "std:assert";
import { test, skip, describe, clearTests, runTests, bench } from "std:testing";

equal(1, 1);
notEqual(1, 2);
deepEqual({ a: [1, 2], b: new Set([3, 4]), c: new Map([["k", 5]]) }, { a: [1, 2], b: new Set([3, 4]), c: new Map([["k", 5]]) });
notDeepEqual({ a: 1 }, { a: 2 });
approxEqual(0.1 + 0.2, 0.3, 1e-12);
match("coldmoon", /^cold/);
includes("hello world", "world");
includes([1, 2, 3], 2);

const thrown = throws(() => fail("nope"), "nope");
assert(thrown instanceof AssertionError);
await rejects(async () => { throw new Error("async fail"); }, /async/);

clearTests();
describe("suite", () => {
  test("passes", () => { equal(2 + 2, 4); });
  test("async passes", async () => { equal(await Promise.resolve(9), 9); });
  skip("skipped", () => { fail("should not run"); });
  test("fails", () => { equal(1, 2); });
});

const summary = await runTests({ silent: true });
equal(summary.total, 4);
equal(summary.passed, 2);
equal(summary.failed, 1);
equal(summary.skipped, 1);
equal(summary.ok, false);

const filtered = await runTests({ filter: "passes", silent: true });
equal(filtered.total, 2);
equal(filtered.ok, true);

const br = bench("add", () => 1 + 2, 50);
equal(br.iterations, 50);
assert(br.totalMs >= 0);
clearTests();
`)
}

func TestStdCollections(t *testing.T) {
	_, realm, _ := newTestRealm(t, DefaultOptions())
	evalTSModule(t, realm, `
import {
  Deque, PriorityQueue, LRUCache, DefaultMap, Counter,
  deepEqual as colDeepEqual, deepClone,
  groupBy, partition, chunk, zip, unzip, unique, uniqueBy,
  sortBy, countBy, indexBy,
  setUnion, setIntersection, setDifference, setSymmetricDifference,
  isSubset, isSuperset,
} from "std:collections";
import { assert, equal, deepEqual } from "std:assert";

const dq = new Deque<number>([2, 3]);
dq.pushFront(1);
dq.pushBack(4);
equal(dq.size, 4);
equal(dq.peekFront(), 1);
equal(dq.peekBack(), 4);
equal(dq.at(-1), 4);
deepEqual([...dq], [1, 2, 3, 4]);
equal(dq.popFront(), 1);
equal(dq.popBack(), 4);
deepEqual(dq.toArray(), [2, 3]);

const pq = new PriorityQueue<number>(undefined, [5, 1, 4, 2, 3]);
deepEqual(pq.drain(), [1, 2, 3, 4, 5]);
assert(pq.isEmpty);

const lru = new LRUCache<string, number>(2);
lru.set("a", 1);
lru.set("b", 2);
equal(lru.get("a"), 1); // refreshes "a"
lru.set("c", 3); // evicts "b"
equal(lru.has("b"), false);
equal(lru.get("a"), 1);
equal(lru.get("c"), 3);

const dm = new DefaultMap<string, number[]>((_k) => []);
dm.get("x").push(1);
dm.get("x").push(2);
deepEqual(dm.get("x"), [1, 2]);

const counter = new Counter<string>(["a", "b", "a", "c", "a", "b"]);
equal(counter.count("a"), 3);
equal(counter.total(), 6);
deepEqual(counter.mostCommon(2), [["a", 3], ["b", 2]]);

const orig = { a: 1, nested: [2, 3] };
const cloned = deepClone(orig);
assert(colDeepEqual(orig, cloned));
cloned.nested.push(4);
equal(orig.nested.length, 2);

const grouped = groupBy([1, 2, 3, 4], (n) => n % 2);
deepEqual(grouped.get(0), [2, 4]);
deepEqual(grouped.get(1), [1, 3]);

const [evens, odds] = partition([1, 2, 3, 4, 5], (n) => n % 2 === 0);
deepEqual(evens, [2, 4]);
deepEqual(odds, [1, 3, 5]);

deepEqual(chunk([1, 2, 3, 4, 5], 2), [[1, 2], [3, 4], [5]]);
const zipped = zip([1, 2], ["a", "b", "c"]);
deepEqual(zipped, [[1, "a"], [2, "b"]]);
deepEqual(unzip(zipped), [[1, 2], ["a", "b"]]);
deepEqual(unique([1, 2, 1, 3, 2]), [1, 2, 3]);
deepEqual(uniqueBy([{ id: 1 }, { id: 2 }, { id: 1 }], (x) => x.id).length, 2);
deepEqual(sortBy([3, 1, 2], (x) => x), [1, 2, 3]);
equal(countBy(["a", "b", "a"], (x) => x).get("a"), 2);
equal(indexBy([{ id: "k", v: 9 }], (x) => x.id).get("k")?.v, 9);

const s1 = new Set([1, 2, 3]);
const s2 = new Set([2, 3, 4]);
deepEqual(Array.from(setUnion(s1, s2)).sort(), [1, 2, 3, 4]);
deepEqual(Array.from(setIntersection(s1, s2)).sort(), [2, 3]);
deepEqual(Array.from(setDifference(s1, s2)), [1]);
deepEqual(Array.from(setSymmetricDifference(s1, s2)).sort(), [1, 4]);
assert(isSubset(new Set([2, 3]), s1));
assert(isSuperset(s1, new Set([1, 3])));
`)
}

func TestStdIter(t *testing.T) {
	_, realm, _ := newTestRealm(t, DefaultOptions())
	evalTSModule(t, realm, `
import {
  iter, range, repeat, count, cycle, chain, zip, enumerate,
  map, filter, take, skip, chunk, window, unique, sum, any, all, find, collect, countItems,
} from "std:iter";
import { assert, equal, deepEqual } from "std:assert";

const vals = range(1, 10)
  .filter((n) => n % 2 === 1)
  .map((n) => n * n)
  .take(3)
  .collect();
deepEqual(vals, [1, 9, 25]);

deepEqual(range(5).collect(), [0, 1, 2, 3, 4]);
deepEqual(range(5, 0, -2).collect(), [5, 3, 1]);
deepEqual(repeat("x", 3).collect(), ["x", "x", "x"]);
deepEqual(count(10, 5).take(3).collect(), [10, 15, 20]);
deepEqual(cycle([1, 2]).take(5).collect(), [1, 2, 1, 2, 1]);
deepEqual(chain([1, 2], [3, 4]).collect(), [1, 2, 3, 4]);
deepEqual(zip([1, 2], ["a", "b"]).collect(), [[1, "a"], [2, "b"]]);
deepEqual(enumerate(["a", "b"]).collect(), [[0, "a"], [1, "b"]]);
deepEqual(collect(chunk([1, 2, 3, 4, 5], 2)), [[1, 2], [3, 4], [5]]);
deepEqual(collect(window([1, 2, 3, 4], 3)), [[1, 2, 3], [2, 3, 4]]);
deepEqual(collect(unique([1, 2, 2, 3, 1])), [1, 2, 3]);
deepEqual(collect(skip(take(count(), 5), 2)), [2, 3, 4]);
deepEqual(collect(map(filter([1, 2, 3, 4], (x) => x > 2), (x) => x * 10)), [30, 40]);

equal(sum(range(1, 6)), 15);
equal(countItems(range(1, 6)), 5);
assert(any([1, 2, 3], (x) => x === 2));
assert(all([2, 4, 6], (x) => x % 2 === 0));
equal(find([1, 2, 3], (x) => x > 1), 2);
equal(iter([10, 20, 30]).first(), 10);
equal(iter([10, 20, 30]).last(), 30);
equal(iter([10, 20, 30]).nth(1), 20);
equal(iter([1, 2, 3, 4]).fold(0, (a, b) => a + b), 10);
deepEqual(iter([1, 2, 3, 4, 5]).stepBy(2).collect(), [1, 3, 5]);
deepEqual(iter([1, 2, 3, 4]).takeWhile((x) => x < 3).collect(), [1, 2]);
deepEqual(iter([1, 2, 3, 4]).skipWhile((x) => x < 3).collect(), [3, 4]);
`)
}
