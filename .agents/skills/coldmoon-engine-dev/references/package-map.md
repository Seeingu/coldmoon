# Coldmoon Package & File Map

## `coldmoon/` (Core Engine)

| Area | Key Files |
| --- | --- |
| Safe execution & diagnostics | `source.go`, `source_test.go`, `completion.go`, `exception.go`, `containers.go` |
| Lexing & parsing | `tokenizer.go`, `tokenType.go`, `parser.go`, `ast.go`, `staticSemantics.go` |
| Execution & interpreter | `agent.go`, `realm.go`, `executionContext.go`, `interpreter.go`, `runtimeSemantics.go`, `engine.go` |
| Tiered VM & JIT | `shape.go`, `vm_bytecode.go`, `vm_compiler.go`, `vm_exec.go`, `vm_val.go`, `jit_ir.go`, `jit_lower.go`, `jit_passes.go`, `jit_backend.go`, `jit_native_arm64.go`, `jit_asm_arm64.go`, `jit_mem_unix.go`, `jit_mem_other.go` |
| Semantic navigation | `nav.go`, `nav_test.go` |
| Scheduling & async | `scheduler.go`, `scheduler_test.go`, `promise.go`, `asyncFunction.go`, `generator.go`, `asyncGenerator.go` |
| Modules | `module.go`, `moduleGraph.go`, `moduleEnvironment.go`, `moduleNamespace.go`, `sourceTextModuleRecord.go` |
| Environments & objects | `environment.go`, `declarativeEnvironment.go`, `globalEnvironment.go`, `object.go`, `propertyStorage.go`, `internalMethods.go`, `intrinsics.go` |
| Builtins & values | `baseValue.go`, `value.go`, `builtinFunction.go`, `array.go`, `string.go`, `number.go`, `regexp.go`, `date.go`, `map.go`, `set.go`, `typedArray.go`, `reflect.go`, `json.go` |
| Native TypeScript | `ts_ast.go`, `ts_parser.go`, `ts_types.go`, `ts_builtins.go`, `ts_narrowing.go`, `ts_checker.go`, `ts_parser_test.go` |

## `std/` (Standard Library)

14 pure sandbox-safe modules (5 strict TS in `std/ts/`, 9 Go-native `mod_*.go` with `std/dts/*.d.ts`) and 6 capability-gated host modules (`time`, `env`, `io`, `fs`, `process`, `http`) wired through `std/loader.go` and `std/options.go`.

## `runtime/` (Host Bindings)

| File | Responsibility |
| --- | --- |
| `terminal.go` | `RegisterTerminalRuntime` and `RegisterTerminalRuntimeWithOptions` (`console`, `process.argv`, timers, `assert`, `print`, filesystem module loader) |
| `console.go` | Stateful WHATWG-style `console` and shared `FormatValue` |
| `moduleLoader.go` | `FilesystemModuleLoader` with `.js`/`.mjs` → `.ts`/`.mts` fallback for TS referrers |
| `timer.go` | `setTimeout` / `clearTimeout` clamped to `[0, 2^31-1]` ms on `Agent.Scheduler` |
| `assert.go` | Non-standard `assert` / `assertEqual` throwing Error `Value` panics |

## `internal/cli/`, `internal/migrate/` & `main.go`

| File | Responsibility |
| --- | --- |
| `main.go` | Thin OS wrapper constructing `cli.Invocation` and calling `os.Exit` |
| `internal/cli/cli.go` | `Run(Invocation) int`, `helpText`, batch/check/JSON orchestration, text error renderer |
| `internal/cli/options.go` | Argument parsing, validation, and `wantsJSONOutput` option-prefix scan |
| `internal/cli/agent.go` | `--json` envelope schema (`schemaVersion: "1"`), `ioError`, value serializer, Coldmoon diagnostic hints, `--describe` builder |
| `internal/cli/check.go`, `test.go`, `nav.go`, `migrate.go` | Unified toolchain subcommands (`check`, `test`, `nav`, `migrate`) |
| `internal/cli/repl.go` | Stateful script/TS REPL driven by `Diagnostic.Incomplete` |
| `internal/cli/tracker.go` | `rejectionTracker` for unhandled promise rejections |
| `internal/migrate/` | Standard-JS to strict Coldmoon AST parser, analyzer, and rewriter |

## `tests/` (Integration & Regression)

- `tests/arch_test.go`: automated architectural guards (no `os`/`io/fs`/`path/filepath` in `coldmoon/`, no debug printing, `recover()` allowlist, no `time.Sleep` in tests, no scratch files).
- `tests/subset_oracle_test.go`: differential oracle across `EngineAST`, `EngineVM`, `EngineJIT`, and live Node.js.
- `tests/modernization_test.go`: 26-keyword strict JS profile, contextual keywords, disabled `==`/`!=` and legacy syntax.
- `tests/typescript_test.go`: end-to-end TypeScript parsing, enum runtime, narrowing, generics, cyclic module checking.
- `tests/builtins_core_test.go`, `tests/builtins_test.go`, `tests/language_syntax_test.go`, `tests/runtime_regression_test.go`, `tests/async_iterators_test.go`: runtime, syntax, builtin, async, and scheduler regressions.
- `tests/compat_test.go`, `tests/embedding_bridge_test.go`: migration fixtures, pure-ESM reference libraries, curated language compatibility manifest, module/host/toolchain checks, and Go embedding contracts.
