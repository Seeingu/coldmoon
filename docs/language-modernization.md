# Coldmoon Modernized Language Profile

Coldmoon keeps standard modern JavaScript syntax (without introducing non-JS syntax forms or renaming existing keywords), while dropping legacy JavaScript constructs and shrinking the reserved keyword set.

## Core Design Rules

1. **Standard JS form, no new syntax**: Every valid Coldmoon program uses standard modern JS syntax forms (`let`/`const`, classes, modules, arrow functions, async/await, generators, destructuring, optional chaining, nullish coalescing, private elements).
2. **Reduced keyword count (original spellings preserved)**: Reserved keywords are reduced from 45 to 34 by removing legacy/unused keywords and treating contextual keywords strictly by syntactic position.
3. **Unchanged variable and nullish primitives**:
   - Variable declarations use `let` and `const` (`var` is removed).
   - Both `null` and `undefined` are preserved (`typeof null === "null"`, `typeof undefined === "undefined"`).
4. **Strict equality only**:
   - `===` and `!==` are preserved.
   - Loose equality (`==` and `!=`) is rejected at parse time with a `SyntaxError` directing callers to `===` / `!==`.

## Keyword Set Changes (45 → 34 Reserved Keywords)

### Removed Legacy Keywords (6)
- `var` — replaced by block-scoped `let` and `const`
- `with` — removed dynamic object-scope statement and `ObjectEnvironment.IsWithEnvironment`
- `void` — removed legacy unary operator
- `debugger` — removed no-op statement
- `do` — removed `do ... while` loop (use `while` or `for`)
- `enum` — removed unused reserved word

### Contextual Keywords Moved Out of Reserved Table (5)
Recognized only in their syntactic positions and usable as ordinary identifiers elsewhere:
- `async` (async functions, async generators, async arrows, async methods)
- `static` (class static fields, methods, and static blocks)
- `from` (`import ... from "..."`, `export ... from "..."`)
- `as` (`import`/`export` aliases and namespace bindings)
- `of` (`for (... of ...)`, `for await (... of ...)`)

### Retained Reserved Keywords (34)
`await`, `break`, `case`, `catch`, `class`, `const`, `continue`, `default`, `delete`, `else`, `export`, `extends`, `false`, `finally`, `for`, `function`, `if`, `import`, `in`, `instanceof`, `let`, `new`, `null`, `return`, `super`, `switch`, `this`, `throw`, `true`, `try`, `typeof`, `undefined`, `while`, `yield`

## Removed Legacy JavaScript Semantics

- **Always strict mode**: No sloppy mode, no `ThisModeGlobal` boxing/global fallback, no duplicate function parameters, no legacy octal string escapes (`\1`–`\7`, `\0<digit>`), no unqualified `delete <identifier>`.
- **Single lexical scope model**: No `VariableEnvironment` split, no `var` hoisting, no global `var` pollution on `globalThis`, no `with` scope objects.
- **No loose equality**: `==` and `!=` are disabled at lex/parse time; `IsLooselyEqual` is removed.
- **No `eval`**: Both direct and indirect `eval` are removed.
- **No magic `arguments` object**: Use rest parameters (`...args`) instead; legacy `Function.prototype.caller` / `Function.prototype.arguments` restricted accessors are also removed.
- **No `for...in` loops**: Use `for...of` (e.g., with `Object.keys()` / `Object.entries()`); the binary `in` operator (`"k" in obj`) remains available.
- **No Annex B object quirks**: Removed `Object.prototype.__defineGetter__`, `__defineSetter__`, `__lookupGetter__`, `__lookupSetter__`, and `{ __proto__: ... }` prototype mutation in object literals.
- **Fixed `typeof null` & hardened globals**: `typeof null` returns `"null"` (aligned with `SameValue` type checks), and global `Infinity`, `NaN`, and `undefined` are non-writable and non-configurable.

## Next-Stage Roadmap

With `eval`, `with`, `var` hoisting, sloppy mode, and mapped `arguments` removed, Coldmoon's runtime now has a clean lexical scope foundation for:

1. **AST Flattening**: Consolidate remaining ECMAScript grammar wrapper nodes in `coldmoon/ast.go`.
2. **Static Lexical Slot Resolution & Bytecode VM**: Compile lexical bindings to fixed frame/upvalue slots and migrate execution from the tree-walking interpreter to a bytecode VM (enabling proper tail calls and lighter async/generator state machines).
3. **Modernized Standard Library**: Continue trimming legacy runtime quirks while preserving Go-embeddable ergonomics.
