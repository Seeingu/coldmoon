# Embedding API, Host Capabilities & Bridge Boundaries

This document defines the Go embedding contract, host capability surface, error/panic seam, standard JS/TS divergences, and ecosystem/cross-language bridge boundaries for Coldmoon.

## Public API & Stability Tiers

| Package / Symbol | Tier | Ownership & Contract |
| --- | --- | --- |
| `coldmoon.Source`, `SourceKind`, `SyntaxMode`, `SyntaxModeForPath` | Stable | Entry point description; `Source.Name` is diagnostic-only and never caches modules. |
| `coldmoon.CheckSource`, `CheckSourceDiagnostics` | Stable | Non-executing parse + TS static type check. Returns typed `*Diagnostic` slice (`CheckSource` returns the first). |
| `coldmoon.EvaluateSource`, `EvaluateSourceWithModuleIdentity` | Stable | Executes source and drains `Agent.Scheduler` before returning. Use `EvaluateSourceWithModuleIdentity` with the canonical identity returned by `ModuleLoader.Resolve` for cached/cyclic modules. |
| `coldmoon.Diagnostic`, `DiagnosticCategory`, `Position`, `SourceSpan` | Stable | Non-panicking failure seam (`syntax`, `type`, `link`, `runtime`), preserving `ErrorName`, `Message`, `SourceName`, `SourceLine`, `Span`, `Incomplete`, `Thrown`, and `Cause`/`Unwrap()`. |
| `coldmoon.NewAgent`, `NewAgentWithClock`, `Clock`, `InitializeHostDefinedRealm`, `InitializeConstants` | Stable | Agent, Realm, and deterministic scheduler clock creation. |
| `coldmoon.ModuleLoader`, `NativeModuleLoader`, `ModuleResolution`, `NewSyntheticModule` | Stable | Host-defined module resolution, Go-backed synthetic ES modules, and `.d.ts` declaration text for static checking. |
| `coldmoon.DefineBuiltinFunction`, `NewBuiltinFunction`, `BehaviorFn`, `ExecutionContextScope`, `ReservedKeywords` | Stable | Custom Go builtins, execution-context scoping, and authoritative 26-keyword list. |
| `coldmoon.BuildNavIndex`, `NavIndex`, `NavSymbol`, `NavReference`, `NavScope` | Evolving | Read-only scoped semantic navigation index (`Symbols`, `Definition`, `References`) over explicit `[]Source`. |
| `std.Register`, `std.NewModuleLoader`, `std.Options`, `std.Capabilities`, `std.PureCapabilities`, `std.FullCapabilities`, `std.Catalog` | Stable | Built-in `std:*` module registration and capability sandboxing. |
| `runtime.RegisterTerminalRuntime`, `RegisterTerminalRuntimeWithOptions`, `TerminalOptions`, `FilesystemModuleLoader`, `FormatValue`, `CreateConsoleWithWriter` | Stable | Terminal host bindings (`console`, `process.argv`, timers, `print`, `assert`, `assertEqual`) and filesystem ESM loader. |
| `coldmoon.EngineAST`, `EngineVM`, `EngineJIT`, `EngineConfig`, `Agent.SetEngineConfig`, `Agent.EngineStats` | Evolving | 3-tier execution pipeline (`EngineJIT` is the default, with pure-Go native ARM64 JIT on supported `!race` builds and `PortableJITBackend` fallback; `EngineVM` is Tier-1 bytecode; `EngineAST` is the spec oracle). |
| `internal/cli`, `internal/migrate` | Internal | Repository-internal CLI orchestration and standard-JS migration engine; subject to change without semver guarantees. |

## Host Capabilities & Isolation

All 14 pure `std:*` modules are always enabled. The 6 host-capability modules are gated explicitly by `std.Capabilities` and isolated per `std.Context`:

| Capability Field | Module | Isolation Notes |
| --- | --- | --- |
| `FS` | `std:fs` | OS filesystem access relative to isolated `std.Context` cwd (no chroot jail). |
| `Env` | `std:env` | Isolated `env` and `cwd` map per loader; never mutates process-global `os.Setenv` or `os.Chdir`. |
| `IO` | `std:io` | Wired to injected `Stdin`/`Stdout`/`Stderr` writers in `std.Options`. |
| `Time` | `std:time` | Uses `Agent.Scheduler` clock (deterministic with `NewAgentWithClock`). |
| `Process` | `std:process` | Executes binaries via `os/exec` without shell interpolation using host OS privileges. |
| `HTTP` | `std:http` | Uses injectable `std.Options.HTTPClient` for egress control and mocks. |

Use `std.PureCapabilities()` when embedding untrusted scripts that should not access host OS resources. Disabled host modules fail cleanly at resolution/loading time with a `DiagnosticLink` / capability policy error.

See [docs/std.md](std.md) and [docs/SECURITY.md](SECURITY.md) for full details.

## Go ↔ JS Value & Builtin Contract

1. **Entering execution contexts**: Manage frames via `ExecutionContextScope` with `defer scope.Leave()`.
2. **Reading arguments**: Read optional/variadic builtin parameters safely via `argumentAt` (omitted arguments become `undefined`), never unchecked slice indexing.
3. **Returning values**: Return `coldmoon.CompletionConvertable[coldmoon.Value]` (for example `coldmoon.UndefinedValue`, `coldmoon.NewNumberValue(...)`, `coldmoon.NewStringValue(...)`, or `coldmoon.CreateArrayFromList(...)`).
4. **Exposing Go modules with TypeScript types**: Implement `coldmoon.NativeModuleLoader`:
   - `LoadModule` returns a `coldmoon.NewSyntheticModule(realm, identity, exportNames, evaluateFn)` for runtime execution, where `evaluateFn` has signature `func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue)`.
   - `Load` returns matching `.d.ts` declaration text so `CheckSourceDiagnostics` validates callers statically without executing Go or JS code.
5. **Async & thread-safety**: Background goroutines (e.g., network/disk I/O) must run inside `Agent.Scheduler.StartTask` and marshal results back to the JS thread via `Agent.Scheduler.EnqueuePromiseJob`. Never touch `Agent`, `Realm`, or `Value` from a background goroutine.

## Error & Panic Conventions

- **Expected failures** (syntax errors, static TS type errors, module link/capability errors, JS throws, and custom builtin `Throw*Error` calls) cross `CheckSource`, `CheckSourceDiagnostics`, and `EvaluateSource*` as `*coldmoon.Diagnostic`.
- **Wrapped Go errors**: Underlying host errors (e.g., `ModuleLoader` errors) are preserved via `Diagnostic.Cause` and inspectable with `errors.Is` / `errors.As`.
- **Invariant panics**: Internal engine bugs remain Go panics and are never swallowed by broad `recover()` handlers. Embedders must not treat arbitrary panics as JavaScript exceptions.

## Summary of Standard JS/TS Divergences

| Area | Standard JS / TS | Coldmoon |
| --- | --- | --- |
| Keywords | 45 reserved keywords | 26 reserved keywords (strict-mode reserved words remain forbidden as ordinary identifiers) |
| Variable declarations | `var`, `let`, `const` | `let` and `const` only (`var` rejected at parse time) |
| Equality | `==`, `!=`, `===`, `!==` | `===` and `!==` only (`==`/`!=` rejected at parse time) |
| `typeof null` | `"object"` | `"object"` (matches standard JS/TS) |
| Global `undefined`, `NaN`, `Infinity` | Varies / legacy descriptors | Non-writable, non-configurable |
| Strict mode | Opt-in (`"use strict"`) | Always strict mode; no sloppy mode |
| Removed JS features | `with`, `void`, `debugger`, `do...while`, `delete`, `in`, `for...in`, `eval`, magic `arguments`, legacy octals, Annex B object quirks | Removed (use `Reflect.deleteProperty`, `Reflect.has`/`Object.hasOwn`, `for...of`, `...args`, etc.) |
| TypeScript config | `tsconfig.json` | Zero-config single strict profile; `verbatimModuleSyntax` always on |
| Excluded TS forms | Runtime `namespace`, `import = require`, `export =`, `<Type>expr`, parameter properties | Rejected at parse time with targeted hints |
| Module resolution | Extensionless/CJS/Node `exports` | Explicit `.ts`/`.mts`/`.js`/`.mjs` + TS `.js`/`.mjs` → `.ts`/`.mts` sibling fallback + `std:*` |

See [docs/language-modernization.md](language-modernization.md) and [docs/typescript.md](typescript.md) for the complete language profile.

## Ecosystem & Cross-Language Bridge Boundaries

- **JS output / migration ≠ npm compatibility**: `coldmoon migrate` lowers standard ECMAScript syntax into Coldmoon's strict 26-keyword subset, and `NativeModuleLoader` lets Go embedders expose synthetic ES modules. Neither provides npm package resolution, CommonJS `require()`, Node.js built-ins (`fs`, `path`, `http`, `Buffer`, `child_process`), or Node native addons (`.node` / N-API).
- **Python packages require a separate runtime & bridge**: Coldmoon is a pure-Go JS/TS engine and does not execute CPython bytecode or load Python C extensions. Integrating Python libraries requires running an independent Python runtime process and communicating across an explicit bridge boundary (IPC/JSON-RPC/HTTP or a Go-backed `NativeModuleLoader` wrapper).
- **Independent evaluation of performance & formal verification**: Third-party toolchain claims (such as MoonBit benchmarks or experimental `moon prove` verification features) do not apply to Coldmoon. Evaluate Coldmoon's own runtime characteristics using `make bench`, `make fuzz-smoke`, and the compatibility test suites in [docs/compatibility.md](compatibility.md).
