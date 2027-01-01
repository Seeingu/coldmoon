---
name: coldmoon-verify
description: >-
  Run Coldmoon's full verification gate, formatting check, live agent-friendly
  CLI checks, and documentation-sync audit before committing, pushing to main,
  or completing a task. Use when verifying changes across the repository.
---

# Coldmoon Verification Gate

`.githooks/pre-push` (on pushes to `main`) enforces the full verification gate locally, while GitHub Actions (`.github/workflows/build.yml`) runs only the basic build and CLI smoke check (`make cli-smoke`). Run the full gate locally before pushing or closing a task.

## Steps

1. **Format changed Go files**:
   ```bash
   gofmt -w <changed-go-files>
   ```
   (If `gofumpt` is installed, you can run `make fmt` instead.)

2. **Run the full pre-push gate** (runs `make fmt-check`, `make vet`, `make race`, and `make cli-smoke`):
   ```bash
   make verify
   ```

3. **Targeted live CLI spot-checks** when modifying CLI contracts or the VM/JIT engine (most subcommand/contract checks are already covered by `cli-smoke`, `internal/cli/*_test.go`, and `tests/compat_test.go`):
   ```bash
   ./bin/coldmoon --json --check --ts -e 'const a: number = "x"; const b: string = 1;'
   ./bin/coldmoon --json --bad
   ./bin/coldmoon --json --engine jit --jit-stats -p 'function fib(n){ if (n <= 1) return n; return fib(n-1)+fib(n-2); } fib(16)'
   ```
   Expected:
   - `--json --check --ts`: exit `1`, `ok: false`, `>= 2` `ERR_TYPE` diagnostics with spans and hints, empty CLI stderr.
   - `--json --bad`: exit `2`, `ok: false`, `ERR_USAGE` with hint, empty CLI stderr.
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
   Confirm no untracked temp files, no leftover `testdata/fuzz/` crash files, no scratch files (`a.js` / `b.js`), and nothing under `/bin/` tracked.
