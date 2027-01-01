# Coldmoon TypeScript Profile

Coldmoon includes native TypeScript parsing, execution, and a built-in static type checker layered directly on top of Coldmoon's modernized strict JavaScript subset.

## Zero-Config Philosophy

Coldmoon intentionally **does not support `tsconfig.json` or configuration files**. Every TypeScript file and `--ts` session runs under one opinionated, strict, modern profile:

- **Strict checking always enabled**: `strictNullChecks`, `noImplicitAny` for unannotated parameters without contextual types, `strictFunctionTypes`, excess property checking on fresh object literals, `useUnknownInCatchVariables`, and definite return analysis.
- **Explicit module type syntax (`verbatimModuleSyntax`)**: type-only imports and exports must use `import type`, `export type`, or inline `type` modifiers (`import { type Foo, bar } from "./mod.ts"`). Type-only imports are resolved by the type checker and completely omitted from the runtime module graph.
- **Modernized JS baseline**: inherits Coldmoon's [26-keyword strict core](language-modernization.md) (no `var`, `with`, `debugger`, `do`, `delete`, binary `in`, `==`/`!=`, `eval`, or `arguments`) and standard ECMAScript/TypeScript `typeof null === "object"` runtime and narrowing semantics. Every valid Coldmoon TS program is a strict subset of standard TypeScript.
- **Zero new reserved keywords**: all TypeScript keywords—including `type`, `interface`, `enum`, `declare`, `abstract`, `implements`, `override`, `readonly`, `public`, `private`, `protected`, `keyof`, `infer`, `is`, `asserts`, `satisfies`, and type-position `in` / `void`—are recognized contextually without expanding `keywordsMap`.

## Supported Syntax

- **Type annotations & declarations**: `type`, `interface`, generics (`<T extends U = Default>`), union/intersection types, arrays & readonly arrays, tuples & named tuples, object/function/constructor types, index signatures, `keyof`, `typeof`, indexed access `T[K]`, conditional types with `infer`, mapped types (including `+readonly`/`-readonly`/`?`/`-?` and `as` key remapping), template literal types, import types (`import("./mod.ts").T`), type predicates (`x is T`, `asserts x is T`), and ambient `declare` declarations.
- **Runtime `enum` and `const enum`**: supports numeric auto-increment, negative values, computed/previous-member expressions, string enums, heterogeneous enums, quoted member keys, and `export enum`. Numeric members emit reverse mappings (`Direction[0] === "Up"`); string members do not.
- **Expression-level TS forms**: `expr as Type`, `expr as const`, `expr satisfies Type`, postfix non-null assertion `expr!`, generic calls `fn<T>(x)`, generic `new Foo<T>(x)`, generic optional calls `fn?.<T>(x)`, generic arrow functions `<T>(x: T): T => x`, and TS 4.7 instantiation expressions (`const numId = id<number>`).
- **Classes**: `abstract class`, `implements`, `extends Base<T>`, `public`/`protected`/`private`/`readonly`/`override`/`declare`/`abstract` members, `#private` elements, method/constructor overloads, and index signatures.
- **Built-in utility types**: `Partial`, `Required`, `Readonly`, `Pick`, `Omit`, `Record`, `Exclude`, `Extract`, `NonNullable`, `ReturnType`, `Parameters`, `ConstructorParameters`, `InstanceType`, `Awaited`, `Uppercase`, `Lowercase`, `Capitalize`, and `Uncapitalize`.

### Excluded Legacy Syntax

The following legacy / non-modern TypeScript forms are explicitly rejected with targeted diagnostics:

- Runtime `namespace` blocks (use ES modules; `declare namespace` ambient declarations remain accepted).
- CommonJS `import x = require(...)` and `export = ...` (use ES module `import`/`export`).
- Legacy prefix casts `<Type>expr` (use `expr as Type`).
- Constructor parameter properties `constructor(public x: number)` (declare class fields explicitly).

## Module Resolution

Coldmoon uses explicit ESM file extensions without `tsconfig` path mappings or legacy CommonJS extensionless directory probing:

1. `.ts` and `.mts` files are automatically parsed and type-checked in `SyntaxTS` mode; `.js` and `.mjs` files run in `SyntaxJS` mode.
2. Explicit imports (`./foo.ts`, `./foo.mts`, `./foo.js`, `./foo.mjs`) resolve directly to the named file.
3. When a TypeScript module imports a `.js` or `.mjs` specifier whose exact file does not exist on disk, `runtime.FilesystemModuleLoader` falls back to the sibling `.ts` or `.mts` file. The canonical `ModuleGraph` identity is always the real on-disk `.ts`/`.mts` path so `./foo.ts` and `./foo.js` converge on one module record.
4. TypeScript and JavaScript modules can freely import each other in the same `ModuleGraph`.

## Architecture

- **Side-table separation (`coldmoon/ts_ast.go`)**: TypeScript type nodes, source spans, annotations, and type-only declarations live in a `tsTypeInfo` side-table attached to `ScriptRecord` and `SourceTextModule`. Runtime AST structs in `coldmoon/ast.go` remain pure JavaScript (plus the self-contained `EnumExpression` node for `enum`), keeping `StaticSemantics`, `RuntimeSemantics`, and future AST flattening / bytecode VM work decoupled from type syntax.
- **Lexer rescans (`coldmoon/tokenizer.go`)**: `RescanGreaterToken()` splits nested generic closers (`>>`, `>>>`, `>=`, `>>=`, `>>>=`), and `ReinterpretCurrentRegExpAsSlash()` disambiguates division following postfix `!` (`a! / b / c`).
- **Built-in type checker (`coldmoon/ts_types.go`, `ts_builtins.go`, `ts_narrowing.go`, `ts_checker.go`)**: coinductive structural subtyping with recursive generic memoization, two-pass generic call inference with contextual callback typing, Coldmoon-aware control-flow narrowing, and two-phase cyclic module checking. Type errors surface through the existing `Diagnostic` seam (see [docs/architecture.md](architecture.md)) with `Category: DiagnosticType` (`"type"`) before any user code executes.

## CLI & REPL Usage

```bash
# Run a TypeScript file (auto-detected by .ts / .mts extension)
coldmoon app.ts

# Type-check and syntax-check without executing
coldmoon --check app.ts

# Inline evaluation / printing in TypeScript mode
coldmoon --ts -e 'const x: number = 42; console.log(x);'
coldmoon --ts -p 'enum Dir { Up, Down }; Dir[Dir.Down]'

# Stateful TypeScript REPL (preserves runtime values and static types across lines)
coldmoon --ts
coldmoon -i app.ts
```
