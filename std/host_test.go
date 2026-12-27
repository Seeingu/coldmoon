package std

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

type fakeClock struct {
	mu      sync.Mutex
	now     time.Time
	waiters []fakeWaiter
}

type fakeWaiter struct {
	deadline time.Time
	ch       chan time.Time
}

func newFakeClock(start time.Time) *fakeClock {
	return &fakeClock{now: start}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) After(delay time.Duration) <-chan time.Time {
	ch := make(chan time.Time, 1)
	c.mu.Lock()
	c.now = c.now.Add(delay)
	now := c.now
	c.mu.Unlock()
	ch <- now
	return ch
}

func TestStdTimeWithFakeClock(t *testing.T) {
	start := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	clock := newFakeClock(start)
	_, realm, _ := newTestRealmWithClock(t, clock, DefaultOptions())

	evalTSModule(t, realm, `
import * as time from "std:time";
import { equal, assert } from "std:assert";

const t0 = time.now();
await time.sleep(250);
const t1 = time.now();
equal(t1 - t0, 250);

const fast = await time.timeout(Promise.resolve("ok"), 100);
equal(fast, "ok");

let timedOut = false;
try {
  await time.timeout(time.sleep(500), 50, "too slow");
} catch (e) {
  timedOut = e instanceof Error && (e as { name: string }).name === "TimeoutError";
}
assert(timedOut);

equal(time.parseDuration("1d2h30m"), time.DAY + 2 * time.HOUR + 30 * time.MINUTE);
equal(time.formatDuration(90000), "1m30s");
equal(time.format(time.parseISO("2026-05-06T07:08:09Z"), "%Y-%m-%d %H:%M:%S"), "2026-05-06 07:08:09");
const comps = time.components(time.parseISO("2026-05-06T07:08:09Z"));
equal(comps.year, 2026);
equal(comps.month, 5);
equal(comps.day, 6);
assert(typeof time.nowNanos() === "bigint");
`)
}

func TestStdEnvIsolation(t *testing.T) {
	tmp := t.TempDir()
	sub := filepath.Join(tmp, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	origOSWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}

	opts := DefaultOptions()
	opts.Cwd = tmp
	opts.Env = map[string]string{"FOO": "bar", "KEEP": "yes"}
	opts.Argv = []string{"coldmoon", "script.ts", "arg1"}
	_, realm, _ := newTestRealm(t, opts)

	evalTSModule(t, realm, `
import * as env from "std:env";
import { equal, assert, throws, deepEqual } from "std:assert";

equal(env.get("FOO"), "bar");
equal(env.get("MISSING", "fallback"), "fallback");
equal(env.require("KEEP"), "yes");
throws(() => env.require("MISSING"), "missing required");

env.set("ADDED", "123");
equal(env.get("ADDED"), "123");
assert(env.has("ADDED"));
equal(env.expand("hello $FOO ${ADDED}"), "hello bar 123");

env.unset("FOO");
assert(!env.has("FOO"));
const all = env.all();
equal(all["ADDED"], "123");
equal(all["FOO"], undefined);

deepEqual(env.args(), ["coldmoon", "script.ts", "arg1"]);
env.chdir("sub");
assert(env.cwd().endsWith("sub"));
assert(env.os.length > 0 && env.arch.length > 0 && env.cpus >= 1);
`)

	// Ensure process-global OS env and cwd were NEVER mutated.
	afterWd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if afterWd != origOSWd {
		t.Fatalf("OS cwd mutated from %q to %q", origOSWd, afterWd)
	}
	if _, exists := os.LookupEnv("ADDED"); exists {
		t.Fatal("OS env was mutated with ADDED")
	}
}

func TestStdIO(t *testing.T) {
	var stdout, stderr bytes.Buffer
	opts := DefaultOptions()
	opts.Stdin = strings.NewReader("line1\nline2\nline3\n")
	opts.Stdout = &stdout
	opts.Stderr = &stderr
	_, realm, _ := newTestRealm(t, opts)

	evalTSModule(t, realm, `
import { print, println, printf, eprintln, eprintf, readLine, readStdinLines, Buffer } from "std:io";
import { equal, deepEqual } from "std:assert";

print("a");
println("b", 2);
printf("%s:%d\n", "n", 7);
eprintln("warn");
eprintf("e=%d\n", 9);

equal(readLine(), "line1");
deepEqual(readStdinLines(), ["line2", "line3"]);

const buf = new Buffer("hello");
buf.writeString(" ");
buf.write("world");
equal(buf.len(), 11);
equal(buf.toString(), "hello world");
const first = buf.read(5);
equal(first.length, 5);
equal(buf.toString(), " world");
buf.reset();
equal(buf.len(), 0);
`)

	if stdout.String() != "ab 2\nn:7\n" {
		t.Fatalf("stdout = %q, want %q", stdout.String(), "ab 2\nn:7\n")
	}
	if stderr.String() != "warn\ne=9\n" {
		t.Fatalf("stderr = %q, want %q", stderr.String(), "warn\ne=9\n")
	}
}

func TestStdFSSyncAndAsync(t *testing.T) {
	tmp := t.TempDir()
	opts := DefaultOptions()
	opts.Cwd = tmp
	_, realm, _ := newTestRealm(t, opts)

	evalTSModule(t, realm, `
import * as fs from "std:fs";
import * as bytes from "std:bytes";
import { assert, equal, deepEqual } from "std:assert";

fs.mkdirAll("a/b");
fs.writeText("a/hello.txt", "hello");
fs.appendText("a/hello.txt", " world");
equal(fs.readText("a/hello.txt"), "hello world");
assert(fs.exists("a/hello.txt"));
assert(fs.isFile("a/hello.txt"));
assert(fs.isDir("a/b"));

fs.writeBytes("a/b/bin.dat", bytes.fromString("xyz"));
equal(bytes.toString(fs.readBytes("a/b/bin.dat")), "xyz");

fs.writeJson("a/data.json", { ok: true, count: 3 });
deepEqual(fs.readJson("a/data.json"), { ok: true, count: 3 });

const st = fs.stat("a/hello.txt");
equal(st.size, 11);
assert(st.isFile);

const entries = fs.readDir("a");
assert(entries.length >= 3);

const walked = fs.walk("a");
assert(walked.length >= 4);

const matched = fs.glob("**/*.txt", "a");
equal(matched.length, 1);

fs.copyFile("a/hello.txt", "a/b/copy.txt");
equal(fs.readText("a/b/copy.txt"), "hello world");

await fs.writeTextAsync("a/async.txt", "from-async");
equal(await fs.readTextAsync("a/async.txt"), "from-async");
const asyncStat = await fs.statAsync("a/async.txt");
equal(asyncStat.size, 10);
const asyncDir = await fs.readDirAsync("a");
assert(asyncDir.length >= 4);

let gotENOENT = false;
try {
  fs.readText("does-not-exist.txt");
} catch (e) {
  const fe = e as { name: string; code: string; op: string };
  gotENOENT = fe.name === "FSError" && fe.code === "ENOENT" && fe.op === "readText";
}
assert(gotENOENT);

fs.removeAll("a");
assert(!fs.exists("a"));
`)
}

func TestStdProcess(t *testing.T) {
	opts := DefaultOptions()
	opts.Cwd = t.TempDir()
	_, realm, _ := newTestRealm(t, opts)

	evalTSModule(t, realm, `
import * as proc from "std:process";
import { assert, equal } from "std:assert";

const sh = proc.which("sh");
assert(sh !== null);

const res = proc.exec("sh", ["-c", "echo hi && echo err >&2"]);
equal(res.status, 0);
equal(res.ok, true);
equal(res.stdout.trim(), "hi");
equal(res.stderr.trim(), "err");

const ares = await proc.execAsync("sh", ["-c", "cat"], { stdin: "piped-input" });
equal(ares.ok, true);
equal(ares.stdout, "piped-input");

const fail = proc.exec("sh", ["-c", "exit 7"]);
equal(fail.status, 7);
equal(fail.ok, false);
`)
}
