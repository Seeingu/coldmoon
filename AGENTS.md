# AGENTS.md

Coldmoon is a Go (Go 1.26) modernized strict JavaScript and zero-config TypeScript runtime and engine (`github.com/Seeingu/coldmoon`).

## Commands

Run exact repository commands instead of inventing flags:

- Full verification gate (`fmt-check` + `vet` + `race` + `cli-smoke`): `make verify`
- Build binary (`bin/coldmoon`): `make build`
- Fast local tests (no `-race`): `make test` (`go test ./...`)
- Race detector: `make race` (`go test -race ./...`)
- Static check: `make vet` (`go vet ./...`)
- CLI smoke checks: `make cli-smoke`
- Benchmarks (with VM/JIT metrics): `make bench`
- Fuzz smoke checks: `make fuzz-smoke`
- Targeted package / test: `go test ./internal/cli -run TestName -v`
- Format Go files: `gofmt -w <files>` (`make fmt` runs `gofumpt -w -l .` when installed)
- Live CLI self-description: `./bin/coldmoon --describe`
- Non-executing check (JSON): `./bin/coldmoon --json --check <file>`

## Directory Map

| Path | Ownership |
| --- | --- |
| `coldmoon/` | Core language engine: tokenizer, parser, AST, static/runtime semantics, VM interpreter, objects, promises, `Scheduler`, `ModuleGraph`, `Source`/`Diagnostic`, and native TypeScript side-table (`ts_*.go`). No filesystem APIs. |
| `std/` | Built-in `std:*` standard library: 14 pure modules (5 embedded strict TS + 9 Go-native with `.d.ts`) and 6 capability-gated host modules (`time`, `env`, `io`, `fs`, `process`, `http`) with isolated `std.Context`. See [docs/std.md](docs/std.md). |
| `runtime/` | Host bindings: WHATWG `console`, `process.argv`, `setTimeout`/`clearTimeout`, `assert`/`assertEqual`, `print`, `FilesystemModuleLoader`. |
| `internal/cli/` | Command-line & REPL boundary (`Run(Invocation) int`). See [internal/cli/AGENTS.md](internal/cli/AGENTS.md). |
| `main.go` | Thin process entrypoint wiring OS streams, TTY state, and Go build version into `internal/cli.Run`. |
| `tests/` | Cross-package integration, regression, differential oracle (`subset_oracle_test.go`), and architecture guard tests (`arch_test.go`). |
| `docs/` | Design docs: [PRODUCT.md](docs/PRODUCT.md), [SECURITY.md](docs/SECURITY.md), [architecture.md](docs/architecture.md), [language-modernization.md](docs/language-modernization.md), [typescript.md](docs/typescript.md), [std.md](docs/std.md), [agent-friendly.md](docs/agent-friendly.md), [embedding-and-bridge.md](docs/embedding-and-bridge.md), [compatibility.md](docs/compatibility.md). |
| `.agents/skills/` | On-demand procedural skills (index below). |

Do not commit `/bin/` or scratch files (`a.js`, `b.js`).

## Critical Invariants & Gotchas

1. **Modernized strict JS (26 reserved keywords)**: `keywordsMap` in `coldmoon/tokenizer.go` is authoritative (exported via `coldmoon.ReservedKeywords()`). Removed: `var`, `with`, `void`, `debugger`, `do`, `enum`, `delete`, `in`, `for...in`, `==`, `!=`, `eval`, `arguments`, sloppy mode, legacy octal escapes, and Annex B object quirks. Contextual keywords (`async`, `static`, `from`, `as`, `of`, `extends`, `catch`, `finally`, `await`, `yield`) work as ordinary identifiers outside their syntactic positions.
2. **Strict TS subset invariant**: Every valid Coldmoon program is a strict subset of standard TypeScript with zero custom language features (`typeof null === "object"`, standard strict-mode reserved words forbidden as ordinary identifiers). Global `undefined`, `NaN`, and `Infinity` are non-writable and non-configurable.
3. **Zero-config strict TypeScript**: No `tsconfig.json`. `.ts`/`.mts` auto-enable `SyntaxTS`; inline/stdin/REPL require `--ts`. `verbatimModuleSyntax` is always on. All TS type nodes live in the `tsTypeInfo` side-table (`coldmoon/ts_ast.go`), keeping runtime AST decoupled. Do not add TS keywords to `keywordsMap`. Excluded: runtime `namespace`, CommonJS `import = require()` / `export =`, `<Type>expr` casts, constructor parameter properties.
4. **Diagnostic vs invariant panic seam**: Expected syntax, type, link, and JS runtime failures cross `coldmoon.CheckSource`, `coldmoon.CheckSourceDiagnostics`, and `coldmoon.EvaluateSource*` as `*coldmoon.Diagnostic`. Internal invariant bugs remain Go panics—never swallow non-language panics in `recover()`.
5. **Module identity**: `Source.Name` is diagnostic-only and never caches modules. Use `EvaluateSourceWithModuleIdentity` with the canonical identity returned by `ModuleLoader.Resolve`.
6. **Scheduler & tests**: Each `Agent` owns one `Scheduler`. `EvaluateSource*` drains before returning. Use `NewAgentWithClock` for deterministic timer tests instead of wall-clock sleeps.
7. **Builtins & contexts**: Enter execution contexts via `ExecutionContextScope` with `defer scope.Leave()`. Read builtin args via `argumentAt` (omitted arguments are `undefined`), never raw slice indexing.
8. **CLI contract**: Exit codes are `0` (success/`--help`/`--version`/`--describe`), `1` (syntax/type/I/O/link/runtime/unhandled rejection), `2` (usage error). Text mode has no ANSI escapes; `--json` emits one `schemaVersion: "1"` JSON envelope on stdout with empty CLI stderr.

## Verification Gate

Before finishing changes (mirrors `.githooks/pre-push`; runs `make fmt-check`, `make vet`, `make race`, and `make cli-smoke`; GitHub Actions `.github/workflows/build.yml` runs only `make cli-smoke`):

```bash
make verify
```

Format modified Go files with `gofmt -w` (or `make fmt` if `gofumpt` is available). Whenever CLI flags, exit codes, keyword tables, or public APIs change, update the matching doc (`README.md`, `docs/*.md`, `internal/cli/agent.go`, and relevant skill).

## Skills

Load these skills on demand when the task matches:

| Skill | Use when |
| --- | --- |
| [coldmoon-cli](.agents/skills/coldmoon-cli/SKILL.md) | Running, checking, or debugging JS/TS code with the `coldmoon` CLI (`--describe`, `--check`, `--json`) |
| [coldmoon-engine-dev](.agents/skills/coldmoon-engine-dev/SKILL.md) | Modifying `coldmoon/` core semantics, parser, interpreter, scheduler, builtins, or `runtime/` host bindings |
| [coldmoon-typescript-dev](.agents/skills/coldmoon-typescript-dev/SKILL.md) | Extending or fixing `coldmoon/ts_*.go`, lexer rescans, `tsTypeInfo`, or `.js`→`.ts` module resolution |
| [coldmoon-verify](.agents/skills/coldmoon-verify/SKILL.md) | Running full pre-push verification, formatting checks, live CLI checks, and doc-sync audits |
