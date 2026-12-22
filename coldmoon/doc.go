// Package coldmoon implements Coldmoon's core language engine: a modernized
// strict JavaScript subset with a minimal 26-keyword core, plus a native
// zero-config TypeScript parser, enum runtime, and built-in static type
// checker.
//
// Host packages and embedders execute code through the safe Source boundary
// (CheckSource, EvaluateSource, and EvaluateSourceWithModuleIdentity), which
// translates expected syntax, type, link, and runtime failures into typed
// Diagnostic values. Execution state, scheduling, and module caching are owned
// per Agent and Realm via Scheduler and ModuleGraph.
package coldmoon
