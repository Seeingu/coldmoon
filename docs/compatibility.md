# Compatibility & Regression Testing Guide

Coldmoon tracks compatibility across four independent, reproducible layers rather than assuming full Node.js or legacy ECMAScript parity.

## Result Categories

| Status | Meaning |
| --- | --- |
| `supported` / `pass` | Runs directly in Coldmoon's modernized strict profile and matches expected output (and live Node output when `COLDMOON_COMPARE_NODE=1`). |
| `pass_migrated` | Runs cleanly in Coldmoon after `coldmoon migrate --strict` and matches unmigrated live Node stdout when `COLDMOON_COMPARE_NODE=1`. |
| `skipped` | Standard ES feature not yet implemented in Coldmoon (or known gap) recorded honestly with a reason so CI surfaces progress without masking real regressions. |
| `intentional_divergence` | Deliberately differs from legacy ECMAScript (for example immutable globals, strict-only execution, strict equality only, `{ __proto__ }` non-mutation). Valid Coldmoon programs remain a strict subset of standard TS (`typeof null === "object"`). |
| `unsupported` | Explicitly outside Coldmoon scope (removed legacy JS syntax, excluded TS forms, CommonJS `require()`, Node native addons `.node`/N-API); must fail cleanly with a typed `*coldmoon.Diagnostic` rather than panicking. |

## Verification Layers

### 1. Migration Fixtures (`tests/testdata/compat/migrate/`)

Tests `internal/migrate` and `coldmoon migrate` on representative legacy JS constructs:

- `01_var_hoisting_and_closures.js` — `var` hoisting, redeclarations, loop scope, function hoisting
- `02_equality_and_typeof_null.js` — `==`/`!=` coercion helper specialization and native `typeof null === "object"` semantics
- `03_operators_and_loops.js` — `delete`, `in`, `for...in`, `do...while`, `void`, `debugger`, `{ __proto__ }`
- `04_arguments_and_rest.js` — `arguments`, `.length`, arrow lexical `arguments`
- `05_unsupported_warnings.js` — non-lowerable `with`, `eval`, unqualified `delete`, dynamic `Function(...)` verified under `coldmoon migrate --check --strict --json`

### 2. Pure-ESM Reference Libraries (`tests/testdata/compat/esm_libs/`)

Four self-contained pure-ESM libraries with zero Node native addon dependencies:

| Library | Style | Pipeline | Coverage |
| --- | --- | --- | --- |
| `semver-mini` | Legacy JS (`var`, `==`, `typeof null`) | `coldmoon migrate` → run | Barrel re-exports, parsing, comparator, sorting |
| `tiny-router` | Modern ESM (`.mjs`) | Run directly | `Map`, path params, wildcards, async middleware, spread |
| `event-emitter` | Legacy JS (`arguments`, `delete`, `in`) | `coldmoon migrate` → run | Prototype-less maps, `once`, async `waitFor`, rest lowering |
| `ini-csv-codec` | Modern ESM (`.mjs`) | Run directly | State-machine parsing, Unicode, `Object.hasOwn`, custom `Error` subclass |

### 3. Real-World Verbatim MIT Pure-ESM Libraries (`tests/testdata/compat/real_esm/`)

Five pinned verbatim MIT-licensed zero-dependency pure-ESM libraries (recorded with upstream URLs, versions, licenses, and SHA-256 checksums in `tests/testdata/compat/real_esm/manifest.json`):

| Library | Version | Status | Pipeline | Coverage |
| --- | --- | --- | --- | --- |
| `nanoid` | `5.0.9` | `pass` | Run directly (`check` + run) | Non-secure ID generation, `customAlphabet`, seeded `Math.random` parity |
| `mitt` | `3.0.1` | `pass_migrated` | `migrate --strict` → run | Event emitter pub/sub, wildcard `*` listeners, `var` lowering |
| `klona` | `2.0.6` | `pass_migrated` | `migrate --strict` → run | Deep cloning (`Object`, `Array`, `Date`, `RegExp`, `Map`, `Set`, `Uint8Array`), `for...in`, `typeof null` |
| `destr` | `2.0.5` | `pass_migrated` | `migrate --strict` → run | Safe JSON parsing, `JSON.parse` reviver prototype-pollution guard, `SyntaxError` handling |
| `defu` | `6.1.4` | `pass_migrated` | `migrate --strict` → run | Recursive defaults merge, custom merger, compact `JSON.stringify` |

Node native addons (`.node` / N-API) and CommonJS `require()` packages are explicitly recorded as `unsupported` in `real_esm/manifest.json`.

### 4. Curated Language Scope Manifest (`tests/testdata/compat/language_manifest.json`)

Offline manifest categorizing 108 representative cases across:

- `supported` (78): lexical TDZ/const/block functions/`for (let)`, destructuring/spread/rest, arrow/default/rest/`Function.length`/bind/closures, classes/`extends`/`static`/static blocks/getters/`#private`, `?.`/`??`/logical assignment/`**`/labels/`switch`/`try`/`finally`/tagged templates, iterators/generators/`yield*`/async generators/`for await...of`, `Promise` combinators/`withResolvers`/`AggregateError`/microtask order, `Map`/`Set`/`WeakMap`/`WeakSet`/`WeakRef`/`Symbol`, `Object`, `Proxy`/`Reflect`, `Array` (including `toSorted`), `String` (including `at`, `matchAll`), `Number`/`Math` (including `hypot`)/`BigInt`, `ArrayBuffer`/`SharedArrayBuffer`/`DataView` (big & little endian, signed & float)/`TypedArray` (including `set`, `subarray`), `JSON`, `RegExp` (including `i`/`m`/`s`/`u`/`y`/`d`/named groups/lookbehind/`indices`), `Date`, `Error`, `encodeURIComponent`, and native TypeScript features.
- `skipped` (4): deferred/architectural ES features recorded honestly (`Intl.DateTimeFormat`, `Intl.NumberFormat`, `FinalizationRegistry`, and UTF-16 string surrogate-pair indexing since Coldmoon stores strings as UTF-8 bytes).
- `intentional_divergence` (4): immutable globals, strict-only default, strict equality only, and object literal `__proto__` non-mutation. Valid Coldmoon programs match standard TS (`typeof null === "object"`, strict-mode reserved words rejected as ordinary identifiers).
- `unsupported` (20): removed legacy JS syntax/globals (including legacy octal/leading-zero decimal literals), Annex B `__defineGetter__`, CommonJS `require`, excluded TS forms.

When `COLDMOON_COMPARE_NODE=1` is set, every `supported` JS case is also executed directly in Node.js.

### 5. Module Resolution, Host API & Toolchain Pipeline

`tests/compat_test.go` verifies each layer independently:

- `TestCompatModuleResolution` — explicit `.ts`/`.mts`/`.js`/`.mjs`, TS `.js` → `.ts` fallback, barrel re-exports, `std:*`, and missing-import diagnostics.
- `TestCompatHostAPI` — deterministic timers (`NewAgentWithClock`), `process.argv`, and isolated `std:env` (`std.Context` does not leak to process-global env).
- `TestCompatToolchainPipeline` — end-to-end `coldmoon check --json`, `coldmoon nav symbols|def|refs --json`, and `coldmoon --json` execution.

## Running the Compatibility Suites

```bash
# Default offline regression suite (runs in `make test`)
go test ./tests -run 'TestCompat' -v

# Compare migration fixtures, reference & real-world ESM libraries, and supported manifest cases live against local `node`
COLDMOON_COMPARE_NODE=1 go test ./tests -run 'TestCompat' -v
```

Weekly CI runs live Node.js parity via the `compat-node-parity` job in `.github/workflows/routines.yml`.
