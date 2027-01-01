# Product Principles & Non-Goals

## Positioning

Coldmoon is an experimental pure-Go, **minimal-keyword strict JS/TS runtime** engineered for **maximum compile + execute speed** under one strict invariant: **no custom language features — every valid Coldmoon program is a strict subset of standard TypeScript and runs with identical semantics under standard TS/JS runtimes.**

It brings together four pillars with zero external runtime dependencies beyond Go's standard library:

1. **Minimal-Keyword Strict TS/JS Subset** — A 26-keyword strict-only dialect with standard `typeof null === "object"` and strict-mode reserved identifier guards, removing legacy ECMAScript baggage without inventing new syntax or diverging from standard TypeScript semantics.
2. **Zero-Config Native TypeScript** — Direct `.ts`/`.mts` execution and always-strict built-in static type checking with no `tsconfig.json` and no external transpiler.
3. **Type-Directed Zero-Warmup Tiered Engine** — Byte-oriented frontend, low-allocation bytecode VM, type-directed IR with object shapes, SROA, packed numeric arrays, and a zero-CGo pure-Go native ARM64/AMD64 JIT backend (with portable pure-Go fallback).
4. **Batteries-Included `std:*` Library & Agent-Friendly CLI** — 14 pure, sandbox-safe modules, 6 capability-gated host modules isolated per `std.Context`, built-in `coldmoon migrate`, and machine-readable `--describe` / `--json` / `--check` contracts.

## Core Design Principles

- **Strict TS subset invariant**: Never add custom language features or alter standard TS semantics. Coldmoon removes legacy/dynamic constructs only; valid Coldmoon code must run identically on standard TS.
- **Fastest compile + execute**: Leverage the statically closed, type-checked subset for zero-warmup type-directed compilation instead of slow multi-tier profile warmup.
- **Strict by default**: Always strict mode, strict equality (`===`/`!==`), immutable `undefined`/`NaN`/`Infinity`, and full strict TS checks with `verbatimModuleSyntax`.
- **Zero configuration**: Sensible, single-profile defaults instead of config matrices (`tsconfig.json`, compiler flags, or plugin registries).
- **Minimal dependencies**: Pure Go core, zero CGo, and small generic helpers.
- **Deep module boundaries**: Keep language semantics (`coldmoon/`), standard library (`std/`), host bindings (`runtime/`), and CLI/REPL (`internal/cli/`) cleanly separated.
- **Verifiable machine-readable contracts**: Keep `--describe`, JSON diagnostics, tests, fuzz targets, and documentation synchronized automatically.

## Explicit Non-Goals

- **No Node.js compatibility layer**: No CommonJS `require`, Node.js built-ins, `Buffer`, `npm` resolution, or full Node `process` API.
- **No `tsconfig.json` or strictness-weakening flags**: Do not add config parsers or options that weaken `strictNullChecks`, `noImplicitAny`, or `verbatimModuleSyntax`.
- **No full Test262 legacy conformance**: Coldmoon intentionally rejects legacy ECMAScript quirks; see [language-modernization.md](language-modernization.md).
- **No custom language syntax or re-introducing removed legacy syntax**: Do not invent new JS/TS syntax or restore `var`, `with`, `void`, `debugger`, `do`, `delete`, `in`, `for...in`, `==`, `!=`, `eval`, magic `arguments`, sloppy mode, legacy octal escapes, runtime `namespace`, CommonJS `import = require()` / `export =`, `<Type>expr` casts, or constructor parameter properties.
- **No CGo**: Native machine-code JIT backends are implemented in pure Go with a portable Go fallback (`PortableJITBackend`) for unsupported architectures and `-race` builds.
