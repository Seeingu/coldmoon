# Coldmoon Language & Host Reference

Authoritative source of truth: `./bin/coldmoon --describe`, [language-modernization.md](../../../../docs/language-modernization.md), and [typescript.md](../../../../docs/typescript.md).

## Reserved Keywords (26)

`break`, `case`, `class`, `const`, `continue`, `default`, `else`, `export`, `false`, `for`, `function`, `if`, `import`, `instanceof`, `let`, `new`, `null`, `return`, `super`, `switch`, `this`, `throw`, `true`, `try`, `typeof`, `while`

## Contextual Keywords (10)

Usable as ordinary identifiers outside their syntactic positions:
`async`, `static`, `from`, `as`, `of`, `extends`, `catch`, `finally`, `await`, `yield`

`undefined` is a predeclared immutable global constant (`globalThis.undefined`), not a reserved keyword.

## Removed Legacy JS & Replacements

| Avoid | Use in Coldmoon |
| --- | --- |
| `var x = 1` | `let x = 1` or `const x = 1` |
| `a == b` / `a != b` | `a === b` / `a !== b` |
| `delete obj.k` | `Reflect.deleteProperty(obj, k)` (or `Map`/`Set.prototype.delete`) |
| `k in obj` | `Reflect.has(obj, k)` or `Object.hasOwn(obj, k)` |
| `for (const k in obj)` | `for (const k of Object.keys(obj))` |
| `do { ... } while (c)` | `while` or `for` |
| `void expr` | `undefined` |
| `with (obj)` | explicit property access |
| `debugger` | remove |
| `arguments` | rest parameters `(...args)` |
| `eval(...)` | removed (no dynamic eval) |
| Legacy octal escapes / Annex B `__defineGetter__` / `__proto__` literal mutation | removed |

## Runtime Divergences

- Always strict mode (no sloppy mode, no duplicate parameters).
- `typeof null === "object"` (matches standard JS/TS).
- Global `undefined`, `NaN`, and `Infinity` are non-writable and non-configurable.

## TypeScript Profile (Zero-Config Strict)

- No `tsconfig.json`. `.ts` and `.mts` auto-enable `SyntaxTS`; inline/stdin/REPL require `--ts`.
- Strict checks always on (`strictNullChecks`, `noImplicitAny`, `strictFunctionTypes`, excess property checking, `useUnknownInCatchVariables`, definite return analysis).
- `verbatimModuleSyntax` always on: use `import type`, `export type`, or inline `type` modifiers.
- Explicit ESM extensions (`.ts`, `.mts`, `.js`, `.mjs`); importing a missing `.js`/`.mjs` from TS falls back to sibling `.ts`/`.mts`.
- Excluded: runtime `namespace` blocks, CommonJS `import = require()` / `export =`, prefix casts `<Type>expr`, constructor parameter properties `constructor(public x: number)`.

## Terminal Host Globals

- `console`: stateful WHATWG-style (`log`, `info`, `debug`, `warn`, `error`, `assert`, `count`, `countReset`, `group`, `groupCollapsed`, `groupEnd`, `time`, `timeLog`, `timeEnd`, `clear`, `trace`, `dir`, `dirxml`, `table`).
- `process.argv`: mutable JS array (no other Node.js `process` API).
- `setTimeout` / `clearTimeout`: Agent scheduler timers clamped to `[0, 2^31-1]` ms.
- Non-standard helpers: `assert`, `assertEqual`, `print`.
- Unavailable Node/Web globals: `require`, `module`, `exports`, `fetch`, `Buffer`, `setInterval`.
