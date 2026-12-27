// Package runtime provides host bindings for Coldmoon, keeping environment
// concerns separate from the core language engine in package coldmoon.
//
// It includes a stateful WHATWG-style terminal console, setTimeout and
// clearTimeout timers backed by the Agent scheduler, process.argv, convenience
// print/assert globals, FilesystemModuleLoader wrapped with Coldmoon's `std:*`
// standard library loader (with explicit ESM extension resolution and
// TypeScript .js/.mjs fallback to .ts/.mts), and optional Test262 harness
// helpers.
package runtime
