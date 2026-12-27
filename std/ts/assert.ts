export class AssertionError extends Error {
  actual: unknown;
  expected: unknown;
  operator: string;

  constructor(message: string, actual?: unknown, expected?: unknown, operator?: string) {
    super(message);
    this.name = "AssertionError";
    this.actual = actual;
    this.expected = expected;
    this.operator = operator ?? "assert";
  }
}

function deepEqualInner(a: unknown, b: unknown, seen: Map<object, Set<object>>): boolean {
  if (Object.is(a, b)) {
    return true;
  }
  if (typeof a !== "object" || typeof b !== "object") {
    return false;
  }
  const objA = a as object;
  const objB = b as object;

  const existing = seen.get(objA);
  if (existing !== undefined) {
    if (existing.has(objB)) {
      return true;
    }
    existing.add(objB);
  } else {
    const fresh = new Set<object>();
    fresh.add(objB);
    seen.set(objA, fresh);
  }

  if (objA instanceof Date && objB instanceof Date) {
    return Object.is(objA.getTime(), objB.getTime());
  }
  if (objA instanceof Date || objB instanceof Date) {
    return false;
  }

  if (objA instanceof RegExp && objB instanceof RegExp) {
    return objA.source === objB.source && objA.flags === objB.flags;
  }
  if (objA instanceof RegExp || objB instanceof RegExp) {
    return false;
  }

  if (objA instanceof Uint8Array && objB instanceof Uint8Array) {
    if (objA.length !== objB.length) {
      return false;
    }
    for (let i = 0; i < objA.length; i++) {
      if (objA[i] !== objB[i]) {
        return false;
      }
    }
    return true;
  }
  if (objA instanceof Uint8Array || objB instanceof Uint8Array) {
    return false;
  }

  if (Array.isArray(objA) && Array.isArray(objB)) {
    if (objA.length !== objB.length) {
      return false;
    }
    for (let i = 0; i < objA.length; i++) {
      if (!deepEqualInner(objA[i], objB[i], seen)) {
        return false;
      }
    }
    return true;
  }
  if (Array.isArray(objA) || Array.isArray(objB)) {
    return false;
  }

  if (objA instanceof Set && objB instanceof Set) {
    if (objA.size !== objB.size) {
      return false;
    }
    for (const itemA of objA) {
      let matched = false;
      for (const itemB of objB) {
        if (deepEqualInner(itemA, itemB, seen)) {
          matched = true;
          break;
        }
      }
      if (!matched) {
        return false;
      }
    }
    return true;
  }
  if (objA instanceof Set || objB instanceof Set) {
    return false;
  }

  if (objA instanceof Map && objB instanceof Map) {
    if (objA.size !== objB.size) {
      return false;
    }
    for (const [keyA, valA] of objA.entries()) {
      if (!objB.has(keyA)) {
        let foundKey = false;
        for (const [keyB, valB] of objB.entries()) {
          if (deepEqualInner(keyA, keyB, seen) && deepEqualInner(valA, valB, seen)) {
            foundKey = true;
            break;
          }
        }
        if (!foundKey) {
          return false;
        }
      } else if (!deepEqualInner(valA, objB.get(keyA), seen)) {
        return false;
      }
    }
    return true;
  }
  if (objA instanceof Map || objB instanceof Map) {
    return false;
  }

  const keysA = Object.keys(objA as Record<string, unknown>);
  const keysB = Object.keys(objB as Record<string, unknown>);
  if (keysA.length !== keysB.length) {
    return false;
  }
  const recA = objA as Record<string, unknown>;
  const recB = objB as Record<string, unknown>;
  for (const key of keysA) {
    if (!Object.hasOwn(recB, key)) {
      return false;
    }
    if (!deepEqualInner(recA[key], recB[key], seen)) {
      return false;
    }
  }
  return true;
}

function deepEqualValue(a: unknown, b: unknown): boolean {
  return deepEqualInner(a, b, new Map<object, Set<object>>());
}

export function assert(condition: unknown, message?: string): void {
  if (!condition) {
    throw new AssertionError(message ?? "assertion failed", condition, true, "assert");
  }
}

export function equal<T>(actual: T, expected: T, message?: string): void {
  if (!Object.is(actual, expected)) {
    throw new AssertionError(
      message ?? `expected ${String(actual)} to strictly equal ${String(expected)}`,
      actual,
      expected,
      "equal",
    );
  }
}

export function notEqual<T>(actual: T, expected: T, message?: string): void {
  if (Object.is(actual, expected)) {
    throw new AssertionError(
      message ?? `expected ${String(actual)} not to strictly equal ${String(expected)}`,
      actual,
      expected,
      "notEqual",
    );
  }
}

export function deepEqual(actual: unknown, expected: unknown, message?: string): void {
  if (!deepEqualValue(actual, expected)) {
    throw new AssertionError(
      message ?? `values are not deeply equal: actual=${String(actual)}, expected=${String(expected)}`,
      actual,
      expected,
      "deepEqual",
    );
  }
}

export function notDeepEqual(actual: unknown, expected: unknown, message?: string): void {
  if (deepEqualValue(actual, expected)) {
    throw new AssertionError(
      message ?? `expected values not to be deeply equal`,
      actual,
      expected,
      "notDeepEqual",
    );
  }
}

export function approxEqual(actual: number, expected: number, epsilon: number = 1e-9, message?: string): void {
  if (Number.isNaN(actual) && Number.isNaN(expected)) {
    return;
  }
  if (Math.abs(actual - expected) > epsilon) {
    throw new AssertionError(
      message ?? `expected ${String(actual)} to be within ${String(epsilon)} of ${String(expected)}`,
      actual,
      expected,
      "approxEqual",
    );
  }
}

export function match(actual: string, pattern: RegExp, message?: string): void {
  if (!pattern.test(actual)) {
    throw new AssertionError(
      message ?? `expected ${JSON.stringify(actual)} to match ${pattern.toString()}`,
      actual,
      pattern,
      "match",
    );
  }
}

export function includes(haystack: string | unknown[], needle: unknown, message?: string): void {
  const found = typeof haystack === "string"
    ? haystack.includes(String(needle))
    : haystack.includes(needle);
  if (!found) {
    throw new AssertionError(
      message ?? `expected collection to include ${String(needle)}`,
      haystack,
      needle,
      "includes",
    );
  }
}

function matchesExpectedError(thrown: unknown, expected?: string | RegExp): boolean {
  if (expected === undefined) {
    return true;
  }
  const msg = thrown instanceof Error ? `${thrown.name}: ${thrown.message}` : String(thrown);
  if (typeof expected === "string") {
    return msg.includes(expected);
  }
  return expected.test(msg);
}

export function throws(fn: () => unknown, expected?: string | RegExp, message?: string): unknown {
  let didThrow = false;
  let caught: unknown = undefined;
  try {
    fn();
  } catch (e) {
    didThrow = true;
    caught = e;
  }
  if (!didThrow) {
    throw new AssertionError(message ?? "expected function to throw", undefined, expected, "throws");
  }
  if (!matchesExpectedError(caught, expected)) {
    throw new AssertionError(
      message ?? `thrown error ${String(caught)} did not match ${String(expected)}`,
      caught,
      expected,
      "throws",
    );
  }
  return caught;
}

export async function rejects(fn: () => Promise<unknown>, expected?: string | RegExp, message?: string): Promise<unknown> {
  let didReject = false;
  let caught: unknown = undefined;
  try {
    await fn();
  } catch (e) {
    didReject = true;
    caught = e;
  }
  if (!didReject) {
    throw new AssertionError(message ?? "expected promise to reject", undefined, expected, "rejects");
  }
  if (!matchesExpectedError(caught, expected)) {
    throw new AssertionError(
      message ?? `rejection ${String(caught)} did not match ${String(expected)}`,
      caught,
      expected,
      "rejects",
    );
  }
  return caught;
}

export function fail(message?: string): never {
  throw new AssertionError(message ?? "explicit failure", undefined, undefined, "fail");
}

export function unreachable(message?: string): never {
  throw new AssertionError(message ?? "unreachable code executed", undefined, undefined, "unreachable");
}
