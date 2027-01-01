# internal/cli/AGENTS.md

Scoped rules for Coldmoon's CLI and REPL boundary. Inherits root [AGENTS.md](../../AGENTS.md).

## Architectural Contract

- `Run(Invocation) int` is the sole public entrypoint. Keep it pure with respect to process state: never call `os.Exit` and never read/write `os.Stdin`, `os.Stdout`, `os.Stderr`, or `os.Args` directly.
- All input/output streams, `Cwd`, `Argv`, `Version`, and `StdinIsTTY` come from `Invocation`.

## Exit Codes & Modes

| Code | Meaning |
| --- | --- |
| `0` | Success, `--help`, `--version`, or `--describe` |
| `1` | Syntax, type, I/O, module link, runtime, or unhandled promise rejection failure |
| `2` | Invalid arguments or incompatible option combination |

- **Text mode backward compatibility**: Do not alter existing human-readable stderr formats or exit codes covered by `cli_test.go` (no ANSI escape sequences, no Go stacks for user errors).
- **Operand boundary**: Option parsing stops at the first file operand, `-`, or `--`. Never inspect tokens after an operand as CLI flags (including `--json`).
- **`--json` mode**:
  - Emit exactly one JSON object (`schemaVersion: "1"`) to `invocation.Stdout`; leave `invocation.Stderr` empty.
  - Use `encoder.SetEscapeHTML(false)` so `<eval>`, `<stdin>`, and `=>` stay readable.
  - Capture user program stdout/stderr via `runtime.TerminalOptions` into envelope `stdout`/`stderr` fields.
  - Reject `-i`/`--interactive` and TTY-without-source with exit code `2` and `ERR_USAGE`.
  - Guard `NaN`/`±Inf` and normalize `-0.0` to `0.0` when marshaling `result.value`.
- **Unified subcommands**: `internal/cli/cli.go` dispatches `check` (`internal/cli/check.go`), `test` (`internal/cli/test.go`), `nav` (`internal/cli/nav.go`), and `migrate` (`internal/cli/migrate.go`) when appearing as the first token or immediately after `--json`. All keep `Run(Invocation) int` pure with exit codes `0`, `1`, `2` and `schemaVersion: "1"` JSON envelopes.
- **`migrate` subcommand**: supports `--json` (`mode: "migrate"` with `migration` report retained even on failure), `--check`, `--fail-on-diff` (with `--check`, emits `ERR_MIGRATE_DIFF`, exit `1`), `--strict` (promotes warnings to `ERR_MIGRATE_WARNING`, exit `1`), `-o/--output`, `-w/--write`, `--no-verify`, `--loose-equality`, and `--typeof-null`. Directory walks share `shouldSkipWalkDir` with `check`.
- **`nav` subcommand**: passes a silent terminal/`std:*` Realm to `coldmoon.BuildNavIndex` so `std:*` definitions/signatures and cross-module type diagnostics match `coldmoon check` while keeping `scope.files` strictly limited to user files.
- **`--describe`**: Keep `buildDescribeDocument` in `agent.go` synchronized with `helpText`, `checkHelpText`, `testHelpText`, `navHelpText`, `migrateHelpText`, `options.go`, and `coldmoon.ReservedKeywords()`.
- **Engine flags**: `--engine jit|vm|ast` (default `jit`), `--dump-bytecode`, `--dump-ir`, and `--jit-stats` configure `Agent.SetEngineConfig` cleanly (in `--json` mode, stats go into `engineStats` and dumps write into captured program stderr so CLI stderr stays empty).
- **REPL**: Continue on syntax/runtime/type errors and request continuation only when `Diagnostic.Incomplete` is true.
- **Async rejections**: Drain unhandled promise rejections via `rejectionTracker` before returning from batch modes.

## Verification

```bash
go test ./internal/cli -v
go test -race ./internal/cli
```
