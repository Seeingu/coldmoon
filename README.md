# coldmoon

A modernized strict JavaScript and zero-config TypeScript runtime written in pure Go.

<picture>
    <img alt="Coldmoon"
         src="_assets/banner.png"
         width="100%">
</picture>

Coldmoon pairs a minimal, 26-keyword strict JavaScript core with native, `tsconfig`-free TypeScript execution and a built-in static type checker. It ships both as a standalone CLI/REPL and as a Go-embeddable engine with clean boundaries between language execution and host bindings.

## Highlights

- **Modernized Strict JS Core** — Standard modern JavaScript syntax (`let`/`const`, classes, ES modules, arrow functions, async/await, generators, destructuring, optional chaining, nullish coalescing, private elements) with legacy baggage removed:
  - Always strict mode with a single lexical scope (`var` and `with` removed)
  - Strict equality only (`===`/`!==`; loose `==`/`!=` is rejected at parse time)
  - Standard `typeof null === "object"` (strict subset of standard TS/JS) and immutable global `undefined`, `NaN`, and `Infinity`
  - 26 reserved keywords (down from 45); `void`, `debugger`, `do`, `delete`, `in`/`for...in`, `eval`, magic `arguments`, and Annex B object quirks removed
- **Zero-Config Native TypeScript** — Run and type-check `.ts` and `.mts` files directly (or inline, stdin, and REPL via `--ts`) with no `tsconfig.json` and no external transpiler:
  - Always-strict built-in static type checker that reports errors before any user code executes
  - Runtime `enum` and `const enum` support (including reverse mappings for numeric members)
  - Explicit module type syntax (`verbatimModuleSyntax`) with type-only imports omitted from the runtime module graph
  - Explicit ESM resolution with `.js`/`.mjs` → `.ts`/`.mts` fallback and seamless JS↔TS module interop
  - Zero extra reserved keywords; legacy TS forms (runtime `namespace`, CommonJS `import = require`/`export =`, `<Type>expr`, constructor parameter properties) are intentionally rejected
- **Go-Embeddable Engine & Standalone CLI/REPL** — Separated language core (`coldmoon`), batteries-included standard library (`std`), host bindings (`runtime`), and command boundary (`internal/cli`) with a typed, non-panicking `Diagnostic` seam, an Agent-owned event scheduler, a Realm-local `ModuleGraph`, a stateful WHATWG-style `console`, and a stateful JS/TS REPL.

## Quick Start

Install directly with Go:

```bash
go install github.com/Seeingu/coldmoon@latest
```

Or build from source:

```bash
git clone https://github.com/Seeingu/coldmoon.git
cd coldmoon
make build
```

The executable is written to `bin/coldmoon` (`bin/coldmoon.exe` when Go's `GOEXE` is `.exe`). `make build-all` remains an alias for `make build`.

```bash
# Run a TypeScript or JavaScript module (auto-detected by file extension)
coldmoon app.ts
coldmoon app.js

# Parse and type-check a TypeScript module without executing
coldmoon --check app.ts

# Evaluate inline TypeScript and print its result
coldmoon --ts -p 'enum Dir { Up, Down }; Dir[Dir.Down]'

# Start the interactive REPL (add --ts for TypeScript mode)
coldmoon
coldmoon --ts
```

## CLI

```text
coldmoon - modernized strict JavaScript & zero-config TypeScript runtime

Usage:
  coldmoon [options] [file|-] [arguments...]
  coldmoon -e <code> [arguments...]
  coldmoon -p <code> [arguments...]
  coldmoon check [options] [path...]
  coldmoon test [options] [path...]
  coldmoon nav <symbols|def|refs> [options] [path...]
  coldmoon migrate [options] [path|-]

Subcommands:
  check                         Syntax-check JS and type-check TS files or directories
  test                          Discover and run std:testing test files in isolated Realms
  nav                           Query symbols, definitions, and references in scoped files
  migrate                       Migrate standard JavaScript to Coldmoon strict JavaScript

Options:
  -e, --eval <code>             Evaluate code
  -p, --print <code>            Evaluate code and print its result
  -i, --interactive             Enter the REPL after initial input
      --check                   Parse (and type-check TypeScript) without executing
      --input-type <type>       Treat input as script or module
      --ts                      Enable TypeScript mode for inline, stdin, or REPL input
      --engine <mode>           Execution tier: jit (default), vm, or ast (spec oracle)
      --dump-bytecode           Dump compiled Tier-1 bytecode (with --engine vm|jit)
      --dump-ir                 Dump Tier-2 micro-IR passes (with --engine jit)
      --jit-stats               Print VM/JIT execution statistics
      --json                    Emit structured JSON output to stdout
      --describe                Emit machine-readable CLI and language metadata as JSON
  -h, --help                    Show this help
  -v, --version                 Show version information
      --                        End option parsing
```

The first file operand ends option parsing; every remaining token is passed to the program unchanged. With `-e`/`--eval` or `-p`/`--print`, the first non-option after the code starts the program argument list. Use `--` before a program argument that begins with `-`.

Version output comes from Go build metadata. Local builds are identified as `devel` and include the short revision and dirty state when that information is available.

### Input defaults & syntax mode

| Input source | Default type | `process.argv` |
| --- | --- | --- |
| `file` | module | `[executableAbsolutePath, fileAbsolutePath, ...arguments]` |
| `--eval` / `--print` | script | `[executableAbsolutePath, ...arguments]` |
| explicit `-` stdin | script | `[executableAbsolutePath, "-", ...arguments]` |
| implicit non-TTY stdin | script | `[executableAbsolutePath]` |
| TTY REPL | script | `[executableAbsolutePath]` |

- `--input-type script|module` overrides the type for batch input; the REPL is always a script.
- File inputs select syntax mode by extension: `.ts` and `.mts` (including `.d.ts`) automatically use `SyntaxTS`, while `.js` and `.mjs` use `SyntaxJS`.
- `--ts` enables TypeScript mode (`SyntaxTS`) for inline, stdin, file, or REPL input.
- With no file or inline source, Coldmoon reads all of stdin once when stdin is not a TTY, and opens the REPL when it is a TTY. Piped input never prints prompts.
- Relative imports in a file resolve from that file's directory; relative imports in inline or stdin modules resolve from the invocation working directory.

### Option constraints

- `-e`/`--eval` and `-p`/`--print` are mutually exclusive.
- `--check` cannot be combined with `-p`/`--print` or `-i`/`--interactive`.
- `-p`/`--print` cannot evaluate modules.
- Explicit stdin (`-`) cannot be combined with `-i`/`--interactive`.
- `--json` cannot be combined with `-i`/`--interactive` or invoked with no source on a TTY.
- When `-i`/`--interactive` follows a file, eval, or print operation, the REPL opens in the same Realm only if that operation succeeds (and inherits the file's syntax mode, so `-i app.ts` keeps TypeScript mode active).
- With `--check`, JavaScript (`SyntaxJS`) parses only the entry source without executing or loading imports; TypeScript (`SyntaxTS`) parses and runs the built-in static type checker (resolving imported module types when a host `ModuleLoader` is configured) without executing user code.

### REPL

The REPL uses `> ` for a new submission and `... ` while a block, template, or block comment is incomplete. Submissions share one Realm, successful values are printed, and syntax, type, or runtime errors do not end the session. In TypeScript mode (`coldmoon --ts` or `coldmoon -i app.ts`), the REPL preserves both runtime values and static types across submissions.

`.help` lists the REPL commands and `.exit` exits. Input is not limited to 64 KiB; history, completion, raw-terminal line editing, and colors are intentionally outside the current MVP.

Only a typed incomplete-syntax diagnostic requests another line. Reaching EOF with no buffered source exits successfully; EOF in the middle of an incomplete submission reports the diagnostic and exits with status 1.

### Diagnostics and exit status

Diagnostics are written to stderr without ANSI escape sequences. Source errors include a source name, 1-based Unicode code-point line and column, the source line, and a caret when that location is available. Static type errors (`type` category) are reported before any user code executes for TypeScript sources. JavaScript `Error` values are reported by name and message; throwing another value is reported as `Uncaught <value>`. User source failures do not expose Go stacks.

| Status | Meaning |
| --- | --- |
| `0` | success, help, version, or `--describe` |
| `1` | source, type, I/O, linking, or runtime failure |
| `2` | invalid arguments or an invalid option combination |

### Agent-friendly CLI (`--json` and `--describe`)

- `coldmoon --describe` prints machine-readable JSON describing options, exit codes, the 26 reserved keywords (from `coldmoon.ReservedKeywords()`), contextual keywords, removed JS/TS syntax, preferred replacements, host globals, and diagnostic codes.
- `coldmoon --json` emits a single `schemaVersion: "1"` JSON envelope to `stdout` (with HTML escaping disabled) and leaves CLI `stderr` empty. Program `stdout`/`stderr` are captured in the envelope; `--json --check` reports all collected static TypeScript diagnostics in one pass without executing user code.
- Always place `--json` before the file path or `-e`/`-p` operand; tokens after the operand are forwarded unchanged to `process.argv`.

See [docs/agent-friendly.md](docs/agent-friendly.md) for the full schema and diagnostic codes.

### Migrating Standard JavaScript (`coldmoon migrate`)

Use the built-in zero-dependency migrator to rewrite standard ECMAScript files, directories, or stdin into Coldmoon's strict 26-keyword JavaScript subset while preserving comments and formatting:

```bash
# Rewrite a single file to stdout (or -o <file> / -w in place)
coldmoon migrate app.js -o app.coldmoon.js
coldmoon migrate --input-type script lodash.js -o lodash.cm.js

# Migrate an entire directory (preserving relative paths)
coldmoon migrate src/ -o dist-cm/

# Verify compatibility without writing files, emitting JSON diagnostics & stats
coldmoon migrate --json --check src/

# Adopt Coldmoon's native === / typeof null semantics instead of compat helpers
coldmoon migrate --loose-equality strict --typeof-null native app.js -o app.cm.js
```

| Option | Meaning |
| --- | --- |
| `-o, --output <path>` | Write migrated output to a file or directory (conflicts with `-w`) |
| `-w, --write` | Rewrite file(s) in place (conflicts with `-o` and `-`) |
| `--check` | Migrate and verify without writing files |
| `--fail-on-diff` | With `--check`, fail (exit `1`) with `ERR_MIGRATE_DIFF` when any file needs migration |
| `--strict` | Fail (exit `1`) with `ERR_MIGRATE_WARNING` when non-lowerable migration warnings are emitted |
| `--no-verify` | Skip post-migration `coldmoon.CheckSourceDiagnostics` check |
| `--input-type <script\|module>` | Verify migrated output as script or module |
| `--loose-equality <helper\|strict>` | Lower `==`/`!=` via an ECMAScript helper (default) or directly to `===`/`!==` |
| `--typeof-null <compat\|native>` | Accepted for compatibility (Coldmoon natively uses standard JS `typeof null === "object"`) |
| `--json` | Emit one `schemaVersion: "1"` JSON envelope (`mode: "migrate"`) to stdout |

Handled rewrites include `var` → `let` (with scope-aware hoisting), `==`/`!=` (specializing `null`/`undefined` and `typeof` checks), `typeof null` compat, `arguments` → rest parameters (preserving `.length`), duplicate parameters, `delete`, `in`, `for...in`, `do...while`, `void`, `debugger`, `{ __proto__: ... }`, legacy octal literals/escapes, and `Function('return this')()`. Non-lowerable constructs (`with`, `eval`, unqualified `delete`, dynamic `Function(...)`) emit structured warnings.

### Host globals & terminal runtime

`runtime.RegisterTerminalRuntime` installs the default terminal host bindings:

- **`console`**: stateful WHATWG-style console with logging, assertions, counters, groups, timers, traces, directory output, and tables. Use `runtime.RegisterTerminalRuntimeWithOptions` to inject custom stdout, stderr, and `process.argv`, or `runtime.CreateConsoleWithWriter` to capture/redirect output with isolated counter, group, and timer state.
- **`setTimeout` / `clearTimeout`**: timer bindings backed by the Agent's scheduler.
- **`process.argv`**: a mutable JavaScript Array populated as shown above. No other Node.js `process` API is provided.
- **`print`, `assert`, `assertEqual`**: convenience non-standard globals for terminal scripts and tests.
- **`std:*` Standard Library** — 20 built-in ES modules in package `std` (14 pure/sandbox-safe modules including `std:result`, `std:assert`, `std:testing`, `std:collections`, `std:iter`, `std:path`, `std:bytes`, `std:strings`, `std:fmt`, `std:encoding`, `std:csv`, `std:url`, `std:crypto`, `std:math`, plus 6 capability-gated host modules: `std:time`, `std:env`, `std:io`, `std:fs`, `std:process`, `std:http`). See [docs/std.md](docs/std.md).
- **`FilesystemModuleLoader`** — resolves explicit ESM extensions (`.ts`, `.mts`, `.js`, `.mjs`) and, when a TypeScript module imports a `.js` or `.mjs` specifier whose exact file does not exist on disk, falls back to the sibling `.ts` or `.mts` file so both specifiers share one canonical `ModuleGraph` identity.

## Embedding in Go

```go
package main

import (
	"fmt"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/runtime"
)

func main() {
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	runtime.RegisterTerminalRuntime(realm)

	src := coldmoon.Source{
		Text:   `const add = (a: number, b: number): number => a + b; add(20, 22)`,
		Name:   "example.ts",
		Kind:   coldmoon.SourceScript,
		Syntax: coldmoon.SyntaxModeForPath("example.ts"), // or coldmoon.SyntaxTS
	}

	if err := coldmoon.CheckSource(src, realm); err != nil {
		fmt.Println("check failed:", err)
		return
	}
	value, err := coldmoon.EvaluateSource(src, realm)
	if err != nil {
		fmt.Println("eval failed:", err)
		return
	}
	fmt.Println(runtime.FormatValue(value))
}
```

For Go embedders, `Source.Name` is diagnostic-only: it never participates in module caching or syntax selection. `EvaluateSource` treats module input as temporary; callers that need Realm-local module caching or cycle convergence back to the entry module should use `EvaluateSourceWithModuleIdentity` and pass the same canonical identity returned by their module loader.

## Development & Verification

Run the full verification gate locally with:

```bash
make verify
```

That runs `make vet`, `make race`, and `make cli-smoke`. For quick local iteration without the race detector, run `make test`.

For parser/checker/VM-JIT/std parser/migrate changes, you can also run:

```bash
make fuzz-smoke
make bench
```

Both GitHub Actions (`.github/workflows/build.yml`) and `.githooks/pre-push` (on pushes to `main`) enforce `make verify` (`make vet`, `make race`, and `make cli-smoke`). Weekly read-only fuzzing, benchmark, and deadcode routines run in `.github/workflows/routines.yml`. Enable the local hook with:

```bash
git config core.hooksPath .githooks
```

## Documentation

- [docs/PRODUCT.md](docs/PRODUCT.md) — Positioning, design principles, and explicit non-goals.
- [docs/SECURITY.md](docs/SECURITY.md) — Threat model, trust boundaries, pure sandbox guarantees, and explicit non-goals.
- [docs/language-modernization.md](docs/language-modernization.md) — Modernized strict JavaScript subset (26-keyword core, strict equality only, and removed legacy semantics).
- [docs/typescript.md](docs/typescript.md) — Zero-config native TypeScript profile, `enum` support, module resolution contract, and built-in static type checker.
- [docs/std.md](docs/std.md) — Built-in `std:*` standard library (14 pure + 6 host-capability modules, capability sandboxing, and Go embedding).
- [docs/embedding-and-bridge.md](docs/embedding-and-bridge.md) — Public Go embedding API, host capabilities, error/panic seam, JS/TS divergences, and ecosystem/Python bridge boundaries.
- [docs/compatibility.md](docs/compatibility.md) — Compatibility regression suites (migration fixtures, 4 pure-ESM reference libraries, curated language compatibility manifest, module/host/toolchain checks).
- [docs/architecture.md](docs/architecture.md) — Runtime ownership, safe source execution boundary, scheduler invariants, and deep-module architecture.
- [docs/agent-friendly.md](docs/agent-friendly.md) — Agent-friendly CLI (`--json`, `--describe`), [AGENTS.md](AGENTS.md), and `.agents/skills/`.

## Inspiration

This project is highly inspired by [kiesel](https://codeberg.org/kiesel-js/kiesel).

## License

MIT
