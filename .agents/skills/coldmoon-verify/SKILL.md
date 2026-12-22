---
name: coldmoon-verify
description: >-
  Run Coldmoon's full verification gate, formatting check, live agent-friendly
  CLI checks, and documentation-sync audit before committing, pushing to main,
  or completing a task. Use when verifying changes across the repository.
---

# Coldmoon Verification Gate

GitHub Actions (`.github/workflows/build.yml`) only runs `make build` and `make cli-smoke`. The full gate lives in `.githooks/pre-push` and must be run locally before pushing to `main` or closing a task.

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
   ```
   Expected:
   - `--describe`: exit `0`, valid JSON, empty stderr, 26 sorted `reservedKeywords`.
   - `--json -e`: exit `0`, `ok: true`, captured `stdout`/`stderr`, empty CLI stderr.
   - `--json --check --ts`: exit `1`, `ok: false`, `>= 2` `ERR_TYPE` diagnostics with spans and hints, empty CLI stderr.
   - `--json --bad`: exit `2`, `ok: false`, `ERR_USAGE` with hint, empty CLI stderr.

4. **Check documentation sync** if any of these changed:
   - CLI options / exit codes / JSON schema → `internal/cli/cli.go` (`helpText`), `internal/cli/agent.go` (`buildDescribeDocument`), `README.md`, `docs/agent-friendly.md`, `internal/cli/AGENTS.md`.
   - Reserved keywords / removed JS / TS rules → `coldmoon/tokenizer.go`, `docs/language-modernization.md`, `docs/typescript.md`, `.agents/skills/coldmoon-cli/references/language-profile.md`.
   - Core public APIs / scheduler / diagnostics → `docs/architecture.md`, `AGENTS.md`.

5. **Inspect working tree hygiene**:
   ```bash
   git status --short
   ```
   Confirm no untracked temp files, no edits under `test262/`, and no unintended changes to `a.js` / `b.js` or `/bin/`.
