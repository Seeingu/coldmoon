export interface TestCase {
  readonly name: string;
  readonly fn: () => unknown | Promise<unknown>;
  readonly skip: boolean;
}

export interface TestResult {
  readonly name: string;
  readonly status: "passed" | "failed" | "skipped";
  readonly durationMs: number;
  readonly error?: unknown;
}

export interface TestSummary {
  readonly total: number;
  readonly passed: number;
  readonly failed: number;
  readonly skipped: number;
  readonly durationMs: number;
  readonly ok: boolean;
  readonly results: TestResult[];
}

export interface RunTestsOptions {
  filter?: string | RegExp;
  silent?: boolean;
}

export interface BenchResult {
  readonly name: string;
  readonly iterations: number;
  readonly totalMs: number;
  readonly avgMs: number;
  readonly opsPerSec: number;
}

const registeredTests: TestCase[] = [];
const suiteStack: string[] = [];

function formatTestName(name: string): string {
  if (suiteStack.length === 0) {
    return name;
  }
  return `${suiteStack.join(" > ")} > ${name}`;
}

export function test(name: string, fn: () => unknown | Promise<unknown>): void {
  registeredTests.push({ name: formatTestName(name), fn, skip: false });
}

export function skip(name: string, fn: () => unknown | Promise<unknown>): void {
  registeredTests.push({ name: formatTestName(name), fn, skip: true });
}

export function describe(name: string, fn: () => void): void {
  suiteStack.push(name);
  try {
    fn();
  } finally {
    suiteStack.pop();
  }
}

export function clearTests(): void {
  registeredTests.length = 0;
  suiteStack.length = 0;
}

function matchesFilter(name: string, filter?: string | RegExp): boolean {
  if (filter === undefined) {
    return true;
  }
  if (typeof filter === "string") {
    return name.includes(filter);
  }
  return filter.test(name);
}

export async function runTests(options?: RunTestsOptions): Promise<TestSummary> {
  const filter = options?.filter;
  const silent = options?.silent ?? false;
  const results: TestResult[] = [];
  let passed = 0;
  let failed = 0;
  let skipped = 0;
  const suiteStart = Date.now();

  const snapshot = registeredTests.slice();
  for (const tc of snapshot) {
    if (!matchesFilter(tc.name, filter)) {
      continue;
    }
    if (tc.skip) {
      skipped++;
      results.push({ name: tc.name, status: "skipped", durationMs: 0 });
      if (!silent) {
        console.log(`SKIP ${tc.name}`);
      }
      continue;
    }
    const start = Date.now();
    try {
      await tc.fn();
      const durationMs = Date.now() - start;
      passed++;
      results.push({ name: tc.name, status: "passed", durationMs });
      if (!silent) {
        console.log(`PASS ${tc.name} (${durationMs}ms)`);
      }
    } catch (e) {
      const durationMs = Date.now() - start;
      failed++;
      results.push({ name: tc.name, status: "failed", durationMs, error: e });
      if (!silent) {
        console.error(`FAIL ${tc.name} (${durationMs}ms): ${String(e)}`);
      }
    }
  }

  const totalDuration = Date.now() - suiteStart;
  return {
    total: passed + failed + skipped,
    passed,
    failed,
    skipped,
    durationMs: totalDuration,
    ok: failed === 0,
    results,
  };
}

export function bench(name: string, fn: () => unknown, iterations: number = 1000): BenchResult {
  const count = iterations > 0 ? Math.floor(iterations) : 1;
  const start = Date.now();
  for (let i = 0; i < count; i++) {
    fn();
  }
  const totalMs = Date.now() - start;
  const avgMs = totalMs / count;
  const opsPerSec = totalMs > 0 ? (count / totalMs) * 1000 : Infinity;
  return { name, iterations: count, totalMs, avgMs, opsPerSec };
}
