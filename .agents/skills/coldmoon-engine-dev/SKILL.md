---
name: coldmoon-engine-dev
description: >-
  Modify Coldmoon's core ECMAScript runtime (coldmoon/) or host bindings
  (runtime/) safely while preserving execution-context, scheduler, completion,
  diagnostic, and module-graph invariants. Use when editing core engine Go files
  or terminal/host runtime packages.
---

# Coldmoon Engine Development

Follow the deep-module boundaries in [docs/architecture.md](../../../docs/architecture.md), invariants in [AGENTS.md](../../../AGENTS.md), and the package map in [package-map.md](references/package-map.md). Key boundaries (no `os`/`io/fs`/`path/filepath` in `coldmoon/`, no debug printing, `recover()` allowlist, no `time.Sleep` in tests) are enforced mechanically by `tests/arch_test.go`.

## Workflow

1. Read the target file and its neighboring tests (`coldmoon/*_test.go`, `runtime/*_test.go`, or `tests/`).
2. Make the smallest change at the proper owner boundary; use `argumentAt` for builtin args, `ExecutionContextScope` with `defer scope.Leave()`, and `NewAgentWithClock` for deterministic timer tests.
3. Add a focused regression test for every behavioral fix (prefer `CheckSourceDiagnostics` for parse/type checks).
4. Run targeted checks:
   ```bash
   go test ./coldmoon ./runtime ./tests -run <TestName> -v
   go test -race ./coldmoon ./runtime ./tests
   ```
5. Before finishing, run the full gate from [coldmoon-verify](../coldmoon-verify/SKILL.md).
