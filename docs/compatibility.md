# Compatibility & Regression Testing Guide

Coldmoon tracks compatibility across four independent, reproducible layers rather than assuming full Node.js or legacy ECMAScript parity.

## Result Categories

| Status | Meaning |
| --- | --- |
| `supported` / `pass` | Runs in Coldmoon's modernized strict profile and matches expected output (and live Node output when `COLDMOON_COMPARE_NODE=1`). |
| `intentional_divergence` | Deliberately differs from legacy ECMAScript (for example `typeof null === "null"`, immutable globals, strict-only execution, contextual keywords). |
| `skip` | Opt-in external suite not configured in the current environment (for example `COLDMOON_TEST262_ROOT` unset). |
| `unsupported` | Explicitly outside Coldmoon scope (removed legacy JS syntax, excluded TS forms, CommonJS `require()`, Node native addons `.node`/N-API); must fail cleanly with a typed `*coldmoon.Diagnostic` rather than panicking. |

## Verification Layers

### 1. Migration Fixtures (`tests/testdata/compat/migrate/`)

Tests `internal/migrate` and `coldmoon migrate` on representative legacy JS constructs:

- `01_var_hoisting_and_closures.js` — `var` hoisting, redeclarations, loop scope, function hoisting
- `02_equality_and_typeof_null.js` — `==`/`!=` coercion helper specialization and `typeof null` compat mode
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

Node native addons (`.node` / N-API) and CommonJS `require()` are explicitly recorded as `unsupported`.

### 3. Curated Test262 Scope Manifest (`tests/testdata/compat/test262_manifest.json`)

Offline manifest categorizing 33 representative cases across:

- `supported` (14): lexical TDZ, arrow `this`, classes/`#private`, destructuring/spread/rest, `?.`/`??`/logical assignment, `Promise`/`async`/`await`, generators/`yield*`, `Map`/`Set`/`Symbol`, `Proxy`/`Reflect`, `TypedArray`/`DataView`, `BigInt`, `RegExp` named groups, `JSON`/`Object.hasOwn`, `Date` UTC.
- `intentional_divergence` (4): contextual keywords as identifiers, `typeof null === "null"`, immutable globals, strict-only default.
- `unsupported` (15): removed legacy JS syntax/globals, CommonJS `require`, excluded TS forms.

### 4. Module Resolution, Host API & Toolchain Pipeline

`tests/compat_test.go` verifies each layer independently:

- `TestCompatModuleResolution` — explicit `.ts`/`.mts`/`.js`/`.mjs`, TS `.js` → `.ts` fallback, barrel re-exports, `std:*`, and missing-import diagnostics.
- `TestCompatHostAPI` — deterministic timers (`NewAgentWithClock`), `process.argv`, and isolated `std:env` (`std.Context` does not leak to process-global env).
- `TestCompatToolchainPipeline` — end-to-end `coldmoon check --json`, `coldmoon nav symbols|def|refs --json`, and `coldmoon --json` execution.

## Running the Compatibility Suites

```bash
# Default offline regression suite (runs in `make test`)
go test ./tests -run 'TestCompat' -v

# Compare migration fixtures and pure-ESM libraries live against local `node`
COLDMOON_COMPARE_NODE=1 go test ./tests -run 'TestCompat(MigrationFixtures|ESMLibraries)' -v

# Opt-in external Test262 checkout check
COLDMOON_TEST262_ROOT=/path/to/test262 go test ./tests -run TestCompatTest262ExternalSuite -v
```
