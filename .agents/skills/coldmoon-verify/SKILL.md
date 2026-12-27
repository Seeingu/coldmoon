---
name: coldmoon-verify
description: >-
  Run Coldmoon's full verification gate, formatting check, live agent-friendly
  CLI checks, and documentation-sync audit before committing, pushing to main,
  or completing a task. Use when verifying changes across the repository.
---

# Coldmoon Verification Gate

Both GitHub Actions (`.github/workflows/build.yml`) and `.githooks/pre-push` (on pushes to `main`) enforce the full verification gate. Run it locally before pushing or closing a task.

## Steps

1. **Format changed Go files**:
   ```bash
   gofmt -w <changed-go-files>
   ```
   (If `gofumpt` is installed, you can run `make fmt` instead.)

2. **Run the full pre-push gate**:
   ```bash
   go vet ./... && make build && make test && make race && make cli-smoke
   ```

3. **Spot-check the live agent-friendly CLI contract**:
   ```bash
   ./bin/coldmoon --describe
   ./bin/coldmoon --json -e 'console.log("ok"); console.error("warn");'
   ./bin/coldmoon --json --check --ts -e 'const a: number = "x"; const b: string = 1;'
   ./bin/coldmoon --json --bad
   ./bin/coldmoon --json --ts --input-type module -e 'import { join } from "std:path"; import { ok, unwrap } from "std:result"; console.log(join("a", unwrap(ok("b"))));'
   printf 'var x = 1; x == null;' | ./bin/coldmoon migrate --json --check --input-type script -
   printf 'var x = 1; eval("x");' | ./bin/coldmoon migrate --json --check --strict --input-type script -
   ./bin/coldmoon check --json tests/testdata/compat/esm_libs/tiny-router
   ./bin/coldmoon nav symbols --json tests/testdata/compat/esm_libs/tiny-router
   ./bin/coldmoon nav def --json --symbol createRouter tests/testdata/compat/esm_libs/tiny-router
   ./bin/coldmoon nav refs --json --symbol createRouter tests/testdata/compat/esm_libs/tiny-router
   ./bin/coldmoon --json --engine jit --jit-stats -p 'function fib(n){ if (n <= 1) return n; return fib(n-1)+fib(n-2); } fib(16)'
   ```
   Expected:
   - `--describe`: exit `0`, valid JSON, empty stderr, 26 sorted `reservedKeywords`, 20 `stdModules`.
   - `--json -e`: exit `0`, `ok: true`, captured `stdout`/`stderr`, empty CLI stderr.
   - `--json --check --ts`: exit `1`, `ok: false`, `>= 2` `ERR_TYPE` diagnostics with spans and hints, empty CLI stderr.
   - `--json --bad`: exit `2`, `ok: false`, `ERR_USAGE` with hint, empty CLI stderr.
   - `std:*` pure TS module check: exit `0`, `ok: true`, `stdout` contains joined path (`a/b` or platform sep), empty CLI stderr.
   - `migrate --json --check`: exit `0`, `ok: true`, `mode: "migrate"`, `migration.verified: true`, empty CLI stderr.
   - `--engine jit --jit-stats`: exit `0`, `ok: true`, `result.value == 987`, `engineStats.jitCompiled >= 1`, `engineStats.jitDeopts == 0`, empty CLI stderr.

4. **Check documentation sync** if any of these changed:
   - CLI options / exit codes / JSON schema → `internal/cli/cli.go` (`helpText`), `internal/cli/agent.go` (`buildDescribeDocument`), `README.md`, `docs/agent-friendly.md`, `internal/cli/AGENTS.md`.
   - Reserved keywords / removed JS / TS rules → `coldmoon/tokenizer.go`, `docs/language-modernization.md`, `docs/typescript.md`, `.agents/skills/coldmoon-cli/references/language-profile.md`.
   - Core public APIs / scheduler / diagnostics → `docs/architecture.md`, `AGENTS.md`.
   - `std:*` modules or capabilities → `docs/std.md`, `docs/SECURITY.md`, `internal/cli/agent.go`, `AGENTS.md`.
   - Experimental VM/JIT engine flags or tiers → `docs/architecture.md`, `README.md`, `internal/cli/AGENTS.md`.
   - Security boundaries or product non-goals → `docs/SECURITY.md`, `docs/PRODUCT.md`.

5. **Run fuzzing and benchmarks when touching sensitive subsystems** (optional for doc-only changes):
   ```bash
   make fuzz-smoke
   make bench
   ```
   Recommended when modifying the parser, TS checker, VM/JIT engine, `internal/migrate`, or pure `std:*` parsers.

6. **Inspect working tree hygiene**:
   ```bash
   git status --short
   ```
   Confirm no untracked temp files, no leftover `testdata/fuzz/` crash files, no edits under `test262/`, and no unintended changes to `a.js` / `b.js` or `/bin/`.
