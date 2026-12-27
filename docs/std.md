# Coldmoon Standard Library (`std:*`)

Coldmoon ships a batteries-included standard library in the top-level Go package `github.com/Seeingu/coldmoon/std`, exposing 20 ES modules under the `std:` specifier prefix. Its design draws directly from:

- **Go**: explicit, small, composable APIs (`std:path`, `std:bytes`, `std:strings`, `std:fmt`, `std:encoding`, `std:csv`, `std:url`, `std:crypto`, `std:time`, `std:io`, `std:fs`, `std:env`, `std:process`, `std:http`)
- **Python**: batteries-included utilities (`Counter`, `DefaultMap`, `range`/`zip`/`enumerate`, `glob`/`walk`, `csv`, `titleCase`/`dedent`/`wrap`)
- **Rust**: algebraic types and lazy iterators (`Result<T, E>`, `Option<T>`, `Iter<T>`, `Deque<T>`, `PriorityQueue<T>`, `LRUCache<K, V>`)

All modules work seamlessly from both JavaScript (`.js`/`.mjs`) and zero-config strict TypeScript (`.ts`/`.mts` or `--ts`), and have zero external Go dependencies beyond Go's standard library.

## Capability Tiers

Modules are split into two explicit capability tiers controlled by `std.Capabilities`:

### Pure / Sandbox-Safe Modules (14)

Always enabled, even under `std.PureCapabilities()`.

| Module | Implementation | Highlights |
| --- | --- | --- |
| `std:result` | Embedded TS | `Result<T, E>`, `Option<T>`, `ok`, `err`, `some`, `none`, `NONE`, type guards (`isOk`, `isErr`, `isSome`, `isNone`), `unwrap*`, `map*`, `andThen*`, `orElse`, `match*`, `fromNullable`, `toNullable`, `tryCatch`, `tryCatchAsync`, `collectResults`, `collectOptions` |
| `std:assert` | Embedded TS | `AssertionError`, `assert`, `equal`, `notEqual`, `deepEqual`, `notDeepEqual`, `approxEqual`, `match`, `includes`, `throws`, `rejects`, `fail`, `unreachable` |
| `std:testing` | Embedded TS | `test`, `skip`, `describe`, `clearTests`, `runTests`, `bench` |
| `std:collections` | Embedded TS | `Deque`, `PriorityQueue`, `LRUCache`, `DefaultMap`, `Counter`, `deepEqual`, `deepClone`, `groupBy`, `partition`, `chunk`, `zip`, `unzip`, `unique`, `uniqueBy`, `sortBy`, `countBy`, `indexBy`, set ops |
| `std:iter` | Embedded TS | Lazy `Iter<T>` class (`map`, `filter`, `flatMap`, `take`, `skip`, `takeWhile`, `skipWhile`, `stepBy`, `enumerate`, `zip`, `chain`, `chunk`, `window`, `unique`, `inspect`, `collect`, `toSet`, `reduce`, `fold`, `forEach`, `find`, `any`, `all`, `count`, `sum`, `first`, `last`, `nth`) plus standalone factories |
| `std:path` | Go + `.d.ts` | `sep`, `delimiter`, `join`, `resolve`, `clean`, `normalize`, `dirname`, `basename`, `extname`, `stem`, `parse`, `format`, `relative`, `isAbsolute`, `split`, `toPosix`, `fromPosix`, `match`, `posix` |
| `std:bytes` | Go + `.d.ts` | `fromString`, `toString`, `concat`, `equal`, `compare`, `indexOf`, `lastIndexOf`, `contains`, `startsWith`, `endsWith`, `split`, `join`, `clone`, `repeat`, `trim`, `trimSpace`, `fill`, `copy` |
| `std:strings` | Go + `.d.ts` | `lines`, `words`, `trimPrefix`, `trimSuffix`, `cut`, `cutPrefix`, `cutSuffix`, `count`, `indent`, `dedent`, `wrap`, `truncate`, `reverse`, `camelCase`, `snakeCase`, `kebabCase`, `pascalCase`, `titleCase`, `isBlank`, `isASCII`, `escapeRegExp`, `escapeHTML`, `unescapeHTML`, `splitN` |
| `std:fmt` | Go + `.d.ts` | `sprintf` (`%s %d %i %f %x %X %o %b %t %q %v %#v %j %%`, width/precision/flags), `format`, `inspect` |
| `std:encoding` | Go + `.d.ts` | `base64Encode`, `base64Decode`, `base64UrlEncode`, `base64UrlDecode`, `hexEncode`, `hexDecode`, `utf8Encode`, `utf8Decode`, `jsonParse`, `jsonStringify`, `jsonPretty` |
| `std:csv` | Go + `.d.ts` | `parse`, `parseRecords`, `stringify`, `stringifyRecords` |
| `std:url` | Go + `.d.ts` | `parse`, `format`, `resolve`, `joinPath`, `parseQuery`, `formatQuery`, `encodeComponent`, `decodeComponent`, `isValid` |
| `std:crypto` | Go + `.d.ts` | `sha256`, `sha512`, `sha1`, `md5`, `hash`, `hashBytes`, `hmacSha256`, `hmacSha512`, `hmacBytes`, `pbkdf2Sha256`, `timingSafeEqual`, `randomBytes`, `randomInt`, `randomFloat`, `randomHex`, `randomUUID` |
| `std:math` | Go + `.d.ts` | `TAU`, `PHI`, `DEG_TO_RAD`, `RAD_TO_DEG`, `clamp`, `lerp`, `approxEqual`, `gcd`, `lcm`, `factorial`, `combinations`, `permutations`, `isPrime`, `sum`, `mean`, `median`, `mode`, `variance`, `stddev`, `quantile`, `range`, `degToRad`, `radToDeg` |

### Host-Capability Modules (6)

Gated by `std.Capabilities` and isolated per `std.Context` (never mutating global `os.Chdir` or `os.Setenv`).

| Module | Capability | Highlights |
| --- | --- | --- |
| `std:time` | `Time` | `MILLISECOND`, `SECOND`, `MINUTE`, `HOUR`, `DAY`, `now`, `nowUnix`, `nowNanos`, `monotonic`, `stopwatch`, `sleep`, `timeout`, `parseDuration`, `formatDuration`, `formatISO`, `parseISO`, `format`, `components` (respects `Agent.Scheduler.Now()` and fake clocks) |
| `std:env` | `Env` | Isolated `get`, `require`, `set`, `unset`, `has`, `all`, `expand`, `cwd`, `chdir`, plus `homeDir`, `tempDir`, `configDir`, `cacheDir`, `executable`, `args`, `os`, `arch`, `pid`, `ppid`, `hostname`, `cpus`, `eol`, `pathSeparator`, `pathListSeparator` |
| `std:io` | `IO` | `print`, `println`, `eprint`, `eprintln`, `printf`, `eprintf`, `readStdinText`, `readStdinBytes`, `readStdinLines`, `readLine`, `Buffer` |
| `std:fs` | `FS` | Sync & async file ops, `readJson`/`writeJson`, `stat`/`lstat`, `realpath`/`readlink`/`symlink`, `mkdir`/`mkdirAll`, `remove`/`removeAll`, `rename`, `copyFile`/`copyDir`, `truncate`, `chmod`, `readDir`, `walk`, recursive `glob` (`**`), `tempDir`/`makeTempDir`/`makeTempFile`, structured `FSError` (`code`, `op`, `path`) |
| `std:process` | `Process` | `argv`, `pid`, `ppid`, `platform`, `arch`, `cwd`, `which`, `exec`, `execAsync` |
| `std:http` | `HTTP` | `STATUS`, `statusText`, async client (`request`, `get`, `post`, `put`, `patch`, `del`, `head`), scheduler-safe server (`serve`) |

## Usage Example (TypeScript)

```ts
import { join } from "std:path";
import { ok, isOk, unwrap, type Result } from "std:result";
import { range } from "std:iter";
import { println } from "std:io";

const nums: number[] = range(1, 6).filter((n) => n % 2 === 1).collect();
const res: Result<number> = ok(nums.reduce((a, b) => a + b, 0));
if (isOk(res)) {
  println(join("out", "sum.txt"), unwrap(res));
}
```

Dynamic imports work as well and resolve static types for literal `std:*` specifiers:

```ts
const crypto = await import("std:crypto");
const digest: string = crypto.sha256("coldmoon");
```

## Embedding in Go

```go
coldmoon.InitializeConstants()
agent := coldmoon.NewAgent()
coldmoon.InitializeHostDefinedRealm(agent, nil)
realm := agent.CurrentRealm()

// Sandbox mode: allow only the 14 pure modules.
std.Register(realm, std.Options{
    Capabilities: std.PureCapabilities(),
})
```

For full terminal hosts, `runtime.RegisterTerminalRuntime` and `runtime.RegisterTerminalRuntimeWithOptions` automatically install `std.NewModuleLoader(runtime.FilesystemModuleLoader{}, stdOpts)` so both `std:*` and filesystem ESM modules work together.

## Async & Scheduler Invariants

All async host operations (`std:fs.*Async`, `std:process.execAsync`, `std:http.*`) run blocking Go I/O inside `Agent.Scheduler.StartTask` and marshal results back to the JS thread via `Agent.Scheduler.EnqueuePromiseJob` — background goroutines never touch `Agent`, `Realm`, or `Value`. `std:http.serve` accepts requests in a tracked task, dispatches handlers onto the Agent thread, handles both synchronous values and returned Promises, converts throws/rejections into HTTP 500, and closes cleanly with `sync.Once`.
