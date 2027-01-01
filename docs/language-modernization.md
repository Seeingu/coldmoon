# Coldmoon Modernized Language Profile

Coldmoon keeps standard modern JavaScript syntax (without introducing non-JS syntax forms or renaming existing keywords), while dropping legacy JavaScript constructs, redundant operator keywords, and shrinking the reserved keyword set to a minimal Go-inspired core. This modernized strict 26-keyword core also serves as the execution and lexical baseline for Coldmoon's zero-config native TypeScript profile (see [docs/typescript.md](typescript.md)).

## Core Design Rules

1. **Strict TypeScript subset, no new syntax or semantic divergence**: Every valid Coldmoon program uses standard modern JavaScript/TypeScript syntax (`let`/`const`, classes, modules, arrow functions, async/await, generators, destructuring, optional chaining, nullish coalescing, private elements) and matches standard `typeof null === "object"` semantics.
2. **Minimal reserved keyword set (45 → 26)**: Reserved keywords are reduced from 45 to 26 by removing legacy and redundant operator keywords and resolving `undefined` as a predeclared immutable global constant. Standard strict-mode reserved words (`extends`, `catch`, `finally`, `static`, `yield`, `implements`, `interface`, `package`, `private`, `protected`, `public`) remain forbidden as ordinary variable/parameter identifiers so Coldmoon code stays 100% valid standard TS.
3. **Unchanged variable and nullish primitives**:
   - Variable declarations use `let` and `const` (`var` is removed).
   - Both `null` and `undefined` are preserved (`typeof null === "object"`, `typeof undefined === "undefined"`).
4. **Strict equality only**:
   - `===` and `!==` are preserved.
   - Loose equality (`==` and `!=`) is rejected at parse time with a `SyntaxError` directing callers to `===` / `!==`.

## Keyword Set Changes (45 → 26 Reserved Keywords)

### Removed Legacy & Redundant Operator Keywords (8)
- `var` — replaced by block-scoped `let` and `const`
- `with` — removed dynamic object-scope statement and `ObjectEnvironment.IsWithEnvironment`
- `void` — removed legacy unary operator
- `debugger` — removed no-op statement
- `do` — removed `do ... while` loop (use `while` or `for`)
- `enum` — removed from the JS reserved keyword table (in `SyntaxTS` mode, `enum` and `const enum` are supported contextually without adding a reserved keyword; see [docs/typescript.md](typescript.md))
- `delete` — removed unary operator; use `Reflect.deleteProperty(obj, key)` (or `Map.prototype.delete` / `Set.prototype.delete`)
- `in` — removed `for...in` and binary `in` operator; use `Reflect.has(obj, key)` or `Object.hasOwn(obj, key)`

### Predeclared Immutable Global Constant Moved Out of Reserved Table (1)
- `undefined` — resolved through the non-writable, non-configurable `globalThis.undefined` binding (aligned with `NaN`, `Infinity`, and ECMA-262)

### Contextual Keywords Moved Out of Reserved Table (10)
Recognized only in their syntactic positions/scopes and usable as ordinary identifiers elsewhere:
- `async` (async functions, async generators, async arrows, async methods)
- `static` (class static fields, methods, and static blocks)
- `from` (`import ... from "..."`, `export ... from "..."`)
- `as` (`import`/`export` aliases and namespace bindings)
- `of` (`for (... of ...)`, `for await (... of ...)`)
- `extends` (class heritage clauses in `class` declarations and expressions)
- `catch` (`try { ... } catch (...) { ... }`)
- `finally` (`try { ... } [catch ...] finally { ... }`)
- `await` (async functions, async generators, async arrows, async methods, top-level modules, and `for await`)
- `yield` (generator functions, async generators, and generator/async-generator methods)

### Retained Reserved Keywords (26)
`break`, `case`, `class`, `const`, `continue`, `default`, `else`, `export`, `false`, `for`, `function`, `if`, `import`, `instanceof`, `let`, `new`, `null`, `return`, `super`, `switch`, `this`, `throw`, `true`, `try`, `typeof`, `while`

## Removed Legacy JavaScript Semantics

- **Always strict mode**: No sloppy mode, no `ThisModeGlobal` boxing/global fallback, no duplicate function parameters, no legacy octal string escapes (`\1`–`\7`, `\0<digit>`).
- **Single lexical scope model**: No `VariableEnvironment` split, no `var` hoisting, no global `var` pollution on `globalThis`, no `with` scope objects.
- **No loose equality**: `==` and `!=` are disabled at lex/parse time; `IsLooselyEqual` is removed.
- **No `eval`**: Both direct and indirect `eval` are removed.
- **No magic `arguments` object**: Use rest parameters (`...args`) instead; legacy `Function.prototype.caller` / `Function.prototype.arguments` restricted accessors are also removed.
- **No `for...in`, `in`, or `delete` operators**: Use `for...of` (with `Object.keys()` / `Object.entries()`), `Reflect.has()` / `Object.hasOwn()`, and `Reflect.deleteProperty()`.
- **No Annex B object quirks**: Removed `Object.prototype.__defineGetter__`, `__defineSetter__`, `__lookupGetter__`, `__lookupSetter__`, and `{ __proto__: ... }` prototype mutation in object literals.
- **Hardened globals**: Global `Infinity`, `NaN`, and `undefined` are non-writable and non-configurable. `typeof null` returns `"object"`, matching standard ECMAScript/TypeScript.

## Next-Stage Roadmap

With `eval`, `with`, `var` hoisting, sloppy mode, mapped `arguments`, and the `delete`/`in` operator special paths removed, Coldmoon's runtime now has a clean lexical scope foundation (and TypeScript's side-table AST design in `coldmoon/ts_ast.go` keeps these milestones decoupled from type syntax):

1. **AST Flattening**: Consolidate remaining ECMAScript grammar wrapper nodes in `coldmoon/ast.go`.
2. **Static Lexical Slot Resolution & Bytecode VM**: Compile lexical bindings to fixed frame/upvalue slots and migrate execution from the tree-walking interpreter to a bytecode VM (enabling proper tail calls and lighter async/generator state machines).
3. **Modernized Standard Library**: Continue trimming legacy runtime quirks while preserving Go-embeddable ergonomics.
