---
name: coldmoon-engine-dev
description: >-
  Modify Coldmoon's core ECMAScript runtime (coldmoon/) or host bindings
  (runtime/) safely while preserving execution-context, scheduler, completion,
  diagnostic, and module-graph invariants. Use when editing core engine Go files
  or terminal/host runtime packages.
---

# Coldmoon Engine Development

Follow the deep-module boundaries documented in [docs/architecture.md](../../../docs/architecture.md) and the package map in [package-map.md](references/package-map.md).

## Core Invariants

1. **No filesystem in `coldmoon/`**: Core language semantics must never import file-reading APIs. Host module loading goes through `Agent.HostHooks.HostLoadModule` (implemented by `runtime.FilesystemModuleLoader`).
2. **Diagnostic vs invariant panic**:
   - Expected parse, type, link, and JS throw failures cross `CheckSource`, `CheckSourceDiagnostics`, and `EvaluateSource*` as `*coldmoon.Diagnostic`.
   - Internal invariant bugs remain Go panics. Never catch arbitrary panics in `recover()`—only `*parseFailure` or `Value` where explicitly specified.
3. **Execution context lifetime**: Enter ordinary script, function, builtin, and module frames via `ExecutionContextScope` with `defer scope.Leave()`.
4. **Builtins & completions**:
   - Use `argumentAt` to read arguments (omitted arguments become `undefined`). Avoid raw `arguments[i]` indexing that can leak Go bounds panics.
   - Normalize empty Go results to `UndefinedValue`.
   - Use completion-aware iterator helpers (`GetMethodCompletion`, `GetIteratorFromMethodCompletion`, `IteratorStepValue`, `IteratorClose`) when consuming items.
5. **Scheduler**:
   - Enqueue promise jobs and timers on `agent.Scheduler`.
   - `StartTask` increments `activeTasks` before launching goroutines.
   - Write deterministic timer tests with `NewAgentWithClock` rather than `time.Sleep`.
6. **Module identity**: `Source.Name` is diagnostic-only. Use `EvaluateSourceWithModuleIdentity` with the canonical identity from `ModuleLoader.Resolve`.
7. **Object storage**: Keep internal-method tables and property storage package-private; host code interacts through `ObjectType` methods.
8. **Keyword table**: `keywordsMap` in `coldmoon/tokenizer.go` is authoritative (26 reserved keywords); `coldmoon.ReservedKeywords()` exports it. Do not add legacy JS or TS keywords to it.

## Workflow

1. Read the target file and its neighboring tests before editing (`coldmoon/*_test.go`, `runtime/*_test.go`, or `tests/`).
2. Make the smallest change at the proper owner boundary.
3. Add a focused regression test for every behavioral fix (prefer deterministic clocks for async/timer behavior and `CheckSourceDiagnostics` for parse/type checks).
4. Run targeted checks:
   ```bash
   go test ./coldmoon ./runtime ./tests -run <TestName> -v
   go test -race ./coldmoon ./runtime ./tests
   ```
5. Before finishing, run the full gate from [coldmoon-verify](../coldmoon-verify/SKILL.md).
