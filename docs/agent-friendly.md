# Agent-Friendly Project Specification

Coldmoon follows a three-layer agent-friendly design so AI coding agents and automation can discover rules, execute tasks reliably, and recover from errors without scraping human prose or blowing up context budgets.

## Layer 1: Hierarchical Context (`AGENTS.md`)

- [AGENTS.md](../AGENTS.md): concise root entrypoint loaded on every session (commands, directory ownership, core invariants/gotchas, verification gate, and skills index).
- [internal/cli/AGENTS.md](../internal/cli/AGENTS.md): scoped rules for the CLI/REPL boundary (`Run(Invocation) int` purity, exit codes, text compatibility, `--json`, and `--describe`).
- [CLAUDE.md](../CLAUDE.md): thin `@AGENTS.md` shim for Claude Code without duplicating instructions.

## Layer 2: Progressive-Disclosure Skills (`.agents/skills/`)

Procedural workflows live outside `AGENTS.md` and are loaded on demand using the Agent Skills `SKILL.md` format:

| Skill | Purpose |
| --- | --- |
| [coldmoon-cli](../.agents/skills/coldmoon-cli/SKILL.md) | Introspecting, checking, and executing JS/TS via `--describe`, `--check`, and `--json` |
| [coldmoon-engine-dev](../.agents/skills/coldmoon-engine-dev/SKILL.md) | Modifying `coldmoon/` and `runtime/` while keeping runtime invariants intact |
| [coldmoon-typescript-dev](../.agents/skills/coldmoon-typescript-dev/SKILL.md) | Extending `coldmoon/ts_*.go` and `runtime/moduleLoader.go` |
| [coldmoon-verify](../.agents/skills/coldmoon-verify/SKILL.md) | Running the pre-push verification gate and doc-sync audit |

## Layer 3: Dual-Use Agent-Friendly CLI

Human text mode stays 100% backward compatible (no ANSI escapes, no Go stacks for user errors). Agents can opt into two machine-readable flags placed **before** the entry operand:

- **`--describe`**: emits a single JSON document describing CLI options/conflicts, exit codes, JS/TS language profile (authoritative 26 sorted reserved keywords from `coldmoon.ReservedKeywords()`, contextual keywords, removed features, replacements, exclusions), host globals, built-in `std:*` modules (`stdModules[]` from `std.Catalog()`), diagnostic categories/codes, and usage tips. Stops parsing immediately and never reads stdin or starts the runtime.
- **`--json`**: emits exactly one JSON envelope (`schemaVersion: "1"`) to `stdout` with HTML escaping disabled (`SetEscapeHTML(false)`), keeping CLI `stderr` empty. Incompatible with `-i`/`--interactive` and TTY-without-source (both return exit code `2` with `ERR_USAGE`).

### Envelope Schema (`schemaVersion: "1"`)

```json
{
  "schemaVersion": "1",
  "ok": true,
  "mode": "run | eval | print | check | test | nav | migrate | version | usage",
  "exitCode": 0,
  "version": "devel+...",
  "source": { "name": "app.ts", "kind": "module", "syntax": "ts" },
  "result": { "type": "number", "formatted": "42", "value": 42 },
  "stdout": "",
  "stderr": "",
  "diagnostics": []
}
```

- `stdout` and `stderr` capture the user program's `console`/`print` output in `run`, `eval`, and `print` modes (omitted in `check`, `version`, and `usage` modes).
- `result` is present only in `print` mode when `ok` is `true`. `result.value` is included for `null`, `boolean`, finite `number` (`-0` normalized to `0`), and `string` without invoking JS getters; `undefined`, `NaN`, `±Inf`, `bigint`, `symbol`, `object`, and `function` carry `type` and `formatted` only.
- `migration` is present in `mode: "migrate"` and reports `files[]`, aggregate `totals` rewrite counts, `warnings[]` (e.g., `WARN_WITH_STATEMENT`, `WARN_EVAL_CALL`, `WARN_DYNAMIC_FUNCTION`, `WARN_UNSUPPORTED_DELETE`), `verified`, `checkOnly`, `changedFiles`, `warningCount`, and `output` (when migrating single file or stdin to stdout). `migrate --strict` promotes non-lowerable warnings to `ERR_MIGRATE_WARNING` diagnostics (exit `1`), and `migrate --check --fail-on-diff` emits `ERR_MIGRATE_DIFF` (exit `1`) when any file requires migration, while keeping the `migration` report intact.
- `check` is present in `coldmoon check --json [path...]` and reports `files[]`, `checkedFiles`, `passedFiles`, and `failedFiles` alongside collected `diagnostics[]`.
- `test` is present in `mode: "test"` and reports `files[]` (with per-case `cases[]`, `stdout`, `stderr`), `total`, `passed`, `failed`, `skipped`, and `durationMs`.
- `nav` is present in `mode: "nav"` and reports `action` (`symbols | def | refs`), `scope` (`files`, `filePaths[]`, `mode`, `filter`, `limit`, `truncated`, `total`), `hasErrors`, and action payload (`symbols[]` or `target`/`definitions[]` or `symbol`/`references[]`) alongside any in-scope `diagnostics[]`. `coldmoon nav` uses the same terminal/`std:*` Realm as `coldmoon check`, so `std:*` definitions/signatures and cross-module type diagnostics stay aligned while keeping `scope.files` strictly scoped to user files.
- `engineStats` is present when `--jit-stats` is passed, reporting `bytecodeCompiled`, `bytecodeFallbacks`, `vmCalls`, `jitCompiled`, `jitUnboxedCompiled`, `jitCalls`, `jitDeopts`, `icHits`, and `icMisses`.
- `--describe` also includes `subcommands[]` documenting `check`, `test`, `nav`, and `migrate` and their options.

### Diagnostic Codes & Recovery Hints

| Exit | Category | Code | Notes |
| --- | --- | --- | --- |
| `2` | `usage` | `ERR_USAGE` | Invalid flags/combinations; points to `--describe` / `--help` |
| `1` | `io` | `ERR_IO` | File or stdin read failure |
| `1` | `syntax` | `ERR_SYNTAX` | Parse/early error; hints for `==`/`!=`, `var`, `delete`, `in`, `do`, `with`, `void`, `debugger`, TS-in-JS, and excluded TS forms |
| `1` | `type` | `ERR_TYPE` | Static TS error; `--check --json` collects **all** diagnostics via `coldmoon.CheckSourceDiagnostics` |
| `1` | `link` | `ERR_LINK` | Module resolution/linking failure; hints at explicit `.ts`/`.mts`/`.js`/`.mjs` extensions |
| `1` | `runtime` | `ERR_RUNTIME` | Sync/async JS throw; hints for removed/unavailable globals (`require`, `fetch`, `Buffer`, `eval`, `arguments`, etc.) |
| `1` | `unhandled_rejection` | `ERR_UNHANDLED_REJECTION` | Promise rejection still unhandled after scheduler drain |
| `1` | `migrate` | `ERR_MIGRATE_WARNING` | Non-lowerable migration warning promoted to failure under `coldmoon migrate --strict` |
| `1` | `migrate` | `ERR_MIGRATE_DIFF` | File requires migration under `coldmoon migrate --check --fail-on-diff` |

### Exit Codes

| Code | Meaning |
| --- | --- |
| `0` | Success, `--help`, `--version`, or `--describe` |
| `1` | Syntax, type, I/O, module link, runtime, or unhandled promise rejection failure |
| `2` | Invalid arguments or incompatible option combination |
