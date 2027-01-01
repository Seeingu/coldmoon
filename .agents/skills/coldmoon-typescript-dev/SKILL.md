---
name: coldmoon-typescript-dev
description: >-
  Extend or fix Coldmoon's native zero-config TypeScript parser, enum runtime,
  built-in static type checker, or module loader fallback (coldmoon/ts_*.go,
  runtime/moduleLoader.go). Use when working on TypeScript syntax, type
  checking, narrowing, generics, TS diagnostics, or stateful TS REPL sessions.
---

# Coldmoon TypeScript Development

Design reference: [docs/typescript.md](../../../docs/typescript.md).

## Architectural Constraints

1. **Zero-config strict profile**: Do not add `tsconfig.json` parsing or flags that weaken strict checking (`strictNullChecks`, `noImplicitAny`, `strictFunctionTypes`, excess property checks, `useUnknownInCatchVariables`, `verbatimModuleSyntax`).
2. **Zero new reserved keywords**: Keep all TS keywords (`type`, `interface`, `enum`, `declare`, `abstract`, `implements`, `override`, `readonly`, `public`, `private`, `protected`, `keyof`, `infer`, `is`, `asserts`, `satisfies`, type-position `in`/`void`) contextual. Never expand `keywordsMap` in `coldmoon/tokenizer.go`.
3. **`tsTypeInfo` side-table separation**: Store type AST nodes, source spans, annotations, and type-only declarations in `tsTypeInfo` (`coldmoon/ts_ast.go`) attached to `ScriptRecord` / `SourceTextModule`. Keep runtime AST nodes in `coldmoon/ast.go` pure JS (except `EnumExpression`).
4. **Lexer rescans**: Use `RescanGreaterToken()` for nested generics (`>>`, `>>>`, `>=`, `>>=`, `>>>=`) and `ReinterpretCurrentRegExpAsSlash()` after postfix `!` (`a! / b / c`) in `coldmoon/tokenizer.go`.
5. **Excluded legacy TS syntax**: Reject runtime `namespace`, CommonJS `import = require()` / `export =`, prefix casts `<Type>expr`, and constructor parameter properties with clear `SyntaxError` diagnostics (matching hints in `internal/cli/agent.go`).
6. **Multi-diagnostic collection**: `checkTypeScriptScriptAll` and `checkTypeScriptModuleAll` return all collected diagnostics (`checker.diagnostics`) with `Category: DiagnosticType` and `ErrorName: "TypeError"`. Keep `CheckSource` returning the first diagnostic and `CheckSourceDiagnostics` returning the full slice.
7. **Nil-Realm safety**: `CheckSource` and `CheckSourceDiagnostics` are called with `realm == nil` in parser tests. Guard `realm` dereferences in `ts_checker.go`.
8. **Module resolution**: `runtime/moduleLoader.go` resolves explicit extensions directly and falls back from missing `.js`/`.mjs` to sibling `.ts`/`.mts` when the referrer has `SyntaxTS`. The canonical `ModuleGraph` identity is always the real on-disk `.ts`/`.mts` path.
9. **Stateful TS REPL**: Only commit `checkedEnv` to `realm.tsSession` after runtime evaluation succeeds so failed submissions do not poison subsequent lines.

## Steps

1. Locate the right owner:
   - Lexer/token disambiguation: `coldmoon/tokenizer.go`
   - Type AST / side-table helpers: `coldmoon/ts_ast.go`
   - Parsing TS declarations/expressions/types: `coldmoon/ts_parser.go` and hooks in `coldmoon/parser.go`
   - Type representations & subtyping: `coldmoon/ts_types.go`
   - Built-in globals & utility types: `coldmoon/ts_builtins.go`
   - Control-flow narrowing (standard `typeof null === "object"`): `coldmoon/ts_narrowing.go`
   - Checking, inference & cyclic modules: `coldmoon/ts_checker.go`
   - Module path fallback: `runtime/moduleLoader.go`
2. Implement the fix while keeping `SyntaxJS` behavior untouched (verify TS syntax still fails cleanly in JS mode).
3. Add tests in `coldmoon/ts_parser_test.go`, `tests/typescript_test.go`, or `internal/cli/cli_ts_test.go`.
4. Verify:
   ```bash
   go test ./coldmoon -run 'Test(TypeScript|TS|CheckSourceDiagnostics)' -v
   go test ./tests -run 'TestTypeScript' -v
   go test ./internal/cli -run 'Test.*TypeScript' -v
   make build && ./bin/coldmoon --json --check --ts -e 'const a: number = "x"; const b: string = 1;'
   ```
   Confirm exit code `1`, multiple `ERR_TYPE` diagnostics in JSON stdout, and empty CLI stderr.
