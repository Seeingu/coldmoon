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
- **`--describe`**: Keep `buildDescribeDocument` in `agent.go` synchronized with `helpText`, `options.go`, `migrate.go`, and `coldmoon.ReservedKeywords()`.
- **Experimental engine flags**: `--engine ast|vm|jit`, `--dump-bytecode`, `--dump-ir`, and `--jit-stats` configure `Agent.SetEngineConfig` cleanly (in `--json` mode, stats go into `engineStats` and dumps write into captured program stderr so CLI stderr stays empty).
- **`migrate` subcommand**: `internal/cli/migrate.go` handles `coldmoon migrate [options] [path|-]` (dispatched from `Run` when the first token is `migrate`, or `--json migrate`), supports `--json` (`mode: "migrate"` with `migration` report), `--check`, `-o/--output`, `-w/--write`, `--no-verify`, `--loose-equality`, and `--typeof-null`. Keep it pure wrt `Invocation` streams and exit codes (`0`, `1`, `2`).
- **REPL**: Continue on syntax/runtime/type errors and request continuation only when `Diagnostic.Incomplete` is true.
- **Async rejections**: Drain unhandled promise rejections via `rejectionTracker` before returning from batch modes.

## Verification

```bash
go test ./internal/cli -v
go test -race ./internal/cli
```
