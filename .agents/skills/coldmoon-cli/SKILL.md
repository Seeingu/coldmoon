---
name: coldmoon-cli
description: >-
  Inspect, syntax-check, type-check, and run JavaScript or TypeScript code with
  the Coldmoon CLI using --describe, --check, and --json. Use when executing
  scripts, validating generated JS/TS against Coldmoon's strict subset, or
  debugging CLI exit codes and diagnostics.
---

# Coldmoon CLI Workflow

Use Coldmoon's machine-readable flags instead of scraping text output or guessing supported syntax.

## Steps

1. **Ensure the binary exists and introspect the live contract**:
   ```bash
   make build
   ./bin/coldmoon --describe
   ```
   Check `options`, `language.reservedKeywords`, `language.removedFeatures`, `language.replacements`, `hostGlobals`, and `stdModules` before writing code for Coldmoon.

2. **Validate before executing** (collects all static TypeScript errors in one pass without running user code):
   ```bash
   ./bin/coldmoon --json --check path/to/file.ts
   ./bin/coldmoon --json --check --ts -e 'const x: number = 1;'
   ./bin/coldmoon --json --check --input-type module -e 'export const x = 1;'
   ```

3. **Execute with structured output**:
   ```bash
   ./bin/coldmoon --json path/to/file.ts arg1 arg2
   ./bin/coldmoon --json --ts -p 'const x: number = 42; x'
   ./bin/coldmoon --json -e 'console.log("ok")'
   ```
   Always place `--json` (and other CLI options) **before** the script path or `-e`/`-p` operand. Everything after the operand is forwarded to `process.argv`.

4. **Interpret the JSON envelope (`schemaVersion: "1"`) and exit codes**:
   - Exit `0`: success (`ok: true`). Program output is in `stdout` and `stderr`; `-p` value is in `result` (`type`, `formatted`, and JSON `value` when finite primitive).
   - Exit `1`: `ERR_IO`, `ERR_SYNTAX`, `ERR_TYPE`, `ERR_LINK`, `ERR_RUNTIME`, or `ERR_UNHANDLED_REJECTION`. Read `diagnostics[].span`, `diagnostics[].sourceLine`, and `diagnostics[].hint` for targeted fixes.
   - Exit `2`: `ERR_USAGE`. Do not combine `--json` with `-i`/`--interactive`; never invoke `--json` without a source on a TTY.

5. **Use the unified toolchain subcommands** for checking, testing, semantic navigation, and migrating standard JavaScript:
   ```bash
   ./bin/coldmoon check --json path/or/dir
   ./bin/coldmoon test --json path/or/dir --filter pattern
   ./bin/coldmoon nav symbols --json --exported path/or/dir
   ./bin/coldmoon nav def --json --symbol createRouter path/or/dir
   ./bin/coldmoon nav refs --json --symbol createRouter path/or/dir
   ./bin/coldmoon migrate --json --check --strict --fail-on-diff src/
   ./bin/coldmoon migrate --input-type script legacy.js -o legacy.cm.js
   ```
   Use `--loose-equality strict` to skip loose-equality compatibility helpers when you want native strict equality semantics.

6. **Consult the language profile reference** when adapting standard JS/TS code for Coldmoon:
   - [language-profile.md](references/language-profile.md)

## Quick Checks

- Confirm CLI `stderr` is empty in `--json` mode and stdout parses as a single JSON object.
- Confirm `.ts`/`.mts` files use explicit extensions in imports and `import type`/`export type` for type-only bindings.
- For TypeScript inline/stdin input, remember `--ts` (inline input defaults to JS script).
