# Product Principles & Non-Goals

## Positioning

Coldmoon is a pure-Go modernized strict JavaScript and zero-config TypeScript runtime designed for clean embedding, deterministic tooling, and AI-agent-friendly automation.

It brings together four pillars with zero external runtime dependencies beyond Go's standard library:

1. **Modernized Strict JS Core** — A 26-keyword strict-only dialect that removes legacy ECMAScript baggage while keeping standard modern syntax and semantics.
2. **Zero-Config Native TypeScript** — Direct `.ts`/`.mts` execution and always-strict built-in static type checking with no `tsconfig.json` and no external transpiler.
3. **Batteries-Included `std:*` Library** — 14 pure, sandbox-safe modules and 6 capability-gated host modules isolated per `std.Context`.
4. **Readable Tiered Engine & Dual-Use CLI** — Default AST spec oracle (`--engine ast`), opt-in bytecode VM (`--engine vm`) and portable pure-Go JIT (`--engine jit`), built-in `coldmoon migrate`, and machine-readable `--describe` / `--json` / `--check` contracts.

## Core Design Principles

- **Strict by default**: Always strict mode, strict equality (`===`/`!==`), fixed `typeof null === "null"`, immutable `undefined`/`NaN`/`Infinity`, and full strict TS checks with `verbatimModuleSyntax`.
- **Zero configuration**: Sensible, single-profile defaults instead of config matrices (`tsconfig.json`, compiler flags, or plugin registries).
- **Minimal dependencies**: Pure Go core, zero mandatory CGo, and small generic helpers.
- **Deep module boundaries**: Keep language semantics (`coldmoon/`), standard library (`std/`), host bindings (`runtime/`), and CLI/REPL (`internal/cli/`) cleanly separated.
- **Verifiable machine-readable contracts**: Keep `--describe`, JSON diagnostics, tests, fuzz targets, and documentation synchronized automatically.

## Explicit Non-Goals

- **No Node.js compatibility layer**: No CommonJS `require`, Node.js built-ins, `Buffer`, `npm` resolution, or full Node `process` API.
- **No `tsconfig.json` or strictness-weakening flags**: Do not add config parsers or options that weaken `strictNullChecks`, `noImplicitAny`, or `verbatimModuleSyntax`.
- **No full Test262 legacy conformance**: Coldmoon intentionally diverges from legacy ECMAScript quirks; see [language-modernization.md](language-modernization.md).
- **No re-introducing removed legacy syntax**: Do not restore `var`, `with`, `void`, `debugger`, `do`, `delete`, `in`, `for...in`, `==`, `!=`, `eval`, magic `arguments`, sloppy mode, legacy octal escapes, runtime `namespace`, CommonJS `import = require()` / `export =`, `<Type>expr` casts, or constructor parameter properties.
- **No mandatory CGo or non-portable assembly JIT**: The default execution and Tier-2 JIT backends remain pure Go and race-safe across platforms.
