# Coldmoon architecture

Coldmoon separates its modernized strict JavaScript execution semantics and
native zero-config TypeScript parser/type-checker in `coldmoon` from host
bindings in `runtime`. The core package owns language state such as Agents,
Realms, execution contexts, objects, promises, and module records. Host packages
install terminal bindings, timers, filesystem module loading, and optional
Test262 harness helpers without owning language execution.

## CLI orchestration

`internal/cli` is the command-line boundary. Its sole public operation,
`Run(Invocation) int`, receives the complete argument vector, working
directory, stdin, stdout, stderr, TTY state, and version as injected values. It
parses the command contract, owns one Agent and Realm for the invocation, and
returns a stable process status. It never calls `os.Exit`.

The root `main` package is deliberately thin: it resolves operating-system
state, constructs the `Invocation`, and exits with the returned status. This
keeps command parsing and execution testable without mutating global process
state. A file, inline source, stdin batch, and REPL submission all pass through
the same source boundary. `--interactive` reuses the Realm created for the
successful preceding batch operation.

For automation and coding agents, `internal/cli/agent.go` provides two
non-interactive contracts without altering text-mode output: `--describe` emits
machine-readable CLI and language-profile metadata (sourcing reserved keywords
directly from `coldmoon.ReservedKeywords()`), and `--json` captures program
stdout/stderr via `runtime.TerminalOptions` and emits a single
`schemaVersion: "1"` JSON envelope to stdout while keeping CLI stderr empty.
The unified subcommands `coldmoon check`, `coldmoon test`, `coldmoon nav`
(backed by `coldmoon.BuildNavIndex`), and `coldmoon migrate` share the same
exit codes and JSON envelope contract. See
[docs/agent-friendly.md](agent-friendly.md),
[docs/embedding-and-bridge.md](embedding-and-bridge.md), and
[docs/compatibility.md](compatibility.md) for the schema, embedding contract,
and compatibility suites.

## Safe source execution

The `coldmoon` package describes an entry point as `Source`: text, diagnostic
display name, base directory, script-or-module kind, and syntax mode
(`SyntaxJS` or `SyntaxTS`). `Source.Name` never
participates in caching or syntax selection. `EvaluateSource` treats modules as temporary inputs
that are parsed and evaluated independently each time. Embedders opt into a
Realm-local canonical module record with `EvaluateSourceWithModuleIdentity`.
Once published, later inputs with the same Realm and identity reuse that record
without parsing their replacement text.
The identity must match the value returned by the host's module resolver when an
import cycle can resolve back to the entry. `Source.BaseDir` only supplies
relative-import context.

`CheckSourceDiagnostics` parses the entry point and, for `SyntaxTS` sources,
runs Coldmoon's built-in static type checker (resolving imported module types
when a host `ModuleLoader` is configured) without executing user code,
returning all collected diagnostics; `CheckSource` wraps it and returns the
first diagnostic. `SyntaxJS` checks parse only the entry point. `EvaluateSource`
parses, type-checks `SyntaxTS` sources before execution, links when needed,
executes, and drains the Agent scheduler before returning. A synchronous source diagnostic takes
precedence over a later asynchronous language failure, but all remaining work
still drains; invariant panics remain fatal. The older `ParseScript`,
`ParseModule`, `Evaluate`, and `EvaluateModule` entry points remain compatibility
wrappers over the same implementation.

For module evaluation, a file source uses its containing directory as
`Source.BaseDir`; inline and stdin sources use the invocation working directory.
Relative import resolution starts from that base.

Expected failures cross this boundary as a typed `Diagnostic`. A diagnostic
preserves its category, JavaScript error name and message, source name,
optional span and source line, incomplete-input classification, original thrown
value, and cause. Syntax failures and known JavaScript abrupt completions are
converted; internal invariant failures remain Go panics. The CLI can therefore
render stable user diagnostics without hiding engine defects, and the REPL can
request continuation based on `Incomplete` rather than error-message matching.

## Terminal host ownership

The terminal host owns host-visible terminal bindings, not program execution or
process lifetime. `TerminalOptions` supplies stdout, stderr, and argv to
`RegisterTerminalRuntimeWithOptions`; `RegisterTerminalRuntime` remains the
compatibility adapter that uses OS defaults. Console methods, the global
`print`, CLI print mode, and REPL result display share the same JavaScript value
formatting contract.

The only Node-style process surface is `process.argv`, installed as an ordinary
mutable JavaScript Array. The CLI determines its entries from the input form,
while the terminal runtime only publishes the injected values. In the
CLI-facing path, console and global `print` output flows through the writers
owned by the host boundary; expected source failures return diagnostics rather
than writing directly to process output.

## Runtime scheduling

Every `Agent` owns one `Scheduler`. The scheduler is responsible for:

- draining promise jobs in FIFO order and exactly once;
- running timers by deadline and insertion order;
- tracking finite asynchronous tasks before their goroutines start;
- continuing until jobs, timers, and tracked tasks are all idle;
- recording the first language-level callback failure while remaining work
  drains.

`Evaluate` and `EvaluateModule` run the scheduler before returning. Callers do
not separately poll an event loop or wait on a `sync.WaitGroup`.

Time is the scheduler's only replaceable seam. Production Agents use
`RealClock`; tests may construct an Agent with `NewAgentWithClock` to run timers
without wall-clock sleeps.

Host timer bindings validate and convert JavaScript arguments, then submit the
callback to the Agent scheduler. Promise implementations enqueue jobs through
the same scheduler, so callbacks created by timers and callbacks created by
promises share one turn model.

## Scheduler invariants

1. A queued promise job is removed before it runs.
2. Jobs queued by a running job execute later in the same drain.
3. Timers with equal deadlines retain insertion order.
4. A tracked asynchronous task increments the active count before launch.
5. `RunUntilIdle` completes only when no queued, timed, or tracked work remains.
6. A JavaScript throw from a job or timer is reported after draining; any other
   abrupt timer completion is an engine invariant failure.

These invariants are covered by scheduler contract tests in
`coldmoon/scheduler_test.go` and host-level regression tests in
`tests/simple_test.go`.

## Execution contexts and VMs

An execution context is entered through one Agent-owned transition. Ordinary
script, function, builtin, and module execution receives an
`ExecutionContextScope` and defers `Leave`; early returns and panics therefore
cannot silently leak a frame. Generator and async lifecycles use the matching
resume and suspend transitions because their frame lifetime crosses a lexical
call boundary.

The transition creates the context's VM on first entry. `RunNode` reuses that
VM directly under Coldmoon's unconditionally strict lexical scope model. This
gives mutable interpreter state one owner and preserves it across nested
evaluation without allowing it to leak into the next context.

## Builtin invocation and completions

Every builtin call crosses one boundary that owns its execution context,
normalizes an empty Go result to JavaScript `undefined`, and converts
language-level panics into throw completions. Unexpected internal panics remain
panics so implementation defects are not disguised as JavaScript exceptions.

`BuiltinInvocation` describes the receiver, arguments, and optional new target.
Its argument accessor implements the ECMAScript rule that an omitted argument
is `undefined`. Builtin implementations use the same `argumentAt` primitive,
eliminating direct constant-index reads that could leak a Go bounds panic.

Completion conversion preserves the completion type, target, and error while
changing only its generic payload type. This keeps `return`, `break`,
`continue`, and `throw` intact across helper boundaries.

## Iterator consumption boundaries

Iterator acquisition preserves language completions from the iterator method
and `next` lookup. Once a record exists, failures from `next`, `done`, and
`value` are returned directly and mark that record done; consumers do not call
`return` again for them.

Once a consumer has obtained an item, failures introduced while consuming that
item have a different boundary. `Map`, `Set`, and `Object.fromEntries` close the
iterator when entry validation, entry property access, or the collection adder
completes abruptly. The close is observable exactly once. An original throw
takes precedence over a failure from the iterator's `return` getter or method,
but the getter and method still run for their side effects.

Completion-aware callers use `GetMethodCompletion`,
`GetIteratorFromMethodCompletion`, `IteratorStepValue`, and `IteratorClose`.
The panic-style wrappers remain only for older algorithms that have not yet
migrated to explicit completion propagation.

## Module graph

Each Agent owns one `ModuleGraph`. The host first resolves a referrer and
specifier to an opaque canonical identity; the graph checks its Realm-local
cache; only a cache miss asks the host to load source and invokes the parser.
Host-provided entry modules opt into the same cache through
`EvaluateSourceWithModuleIdentity`. Records enter the cache before dependency
loading, so every edge in a cyclic graph converges on the same record.

The language core knows neither filesystem paths nor file-reading APIs.
`coldmoon.NativeModuleLoader` extends `ModuleLoader` so hosts can supply
Go-backed synthetic ES modules (`coldmoon.NewSyntheticModule`) alongside
TypeScript declaration text (`.d.ts`) returned by `Load` for static checking.
`std.ModuleLoader` serves the 20 built-in `std:*` modules (see [std.md](std.md))
and delegates non-`std:` specifiers to `runtime.FilesystemModuleLoader`, which
uses absolute cleaned paths as identities. It resolves explicit ESM extensions
(`.ts`, `.mts`, `.js`, `.mjs`) and, when a TypeScript module imports a `.js` or
`.mjs` specifier whose exact file does not exist on disk, falls back to the
sibling `.ts` or `.mts` file so both specifiers converge on the real on-disk
canonical identity. Other hosts can supply embedded or network-backed loaders
without changing parsing, linking, or evaluation.

Per-module `LoadedModules` maps retain specifier edges required by ECMAScript
algorithms, while canonical ownership and deduplication live only in
`ModuleGraph`.

## Realm bootstrap

A Realm has two internal states: building and ready. `CreateRealm` constructs
all intrinsics on a private draft, reflects over the completed intrinsic record
to reject any missing field, installs restricted function properties, and only
then marks the Realm ready. Global object/environment publication and default
global bindings reject a building Realm.

Intrinsic construction is split into dependency-checked phases: foundations,
iteration/callables, the standard library, typed arrays, utility namespaces,
and errors. Each phase validates the key products of earlier phases before it
runs, so an unsafe reorder fails at the phase boundary with the missing
intrinsic named explicitly.

Function calls currently use the VM's eager execution path. Proper tail calls
require a continuation trampoline and are intentionally not exposed through a
dormant call-site flag; adding them is an execution-engine change rather than
an expression-evaluator toggle.

Global constructor exposure is a declarative mapping from JavaScript names to
`IntrinsicName`. This keeps global publication on the same lookup path used by
the rest of the runtime instead of maintaining a second set of direct field
references.

## Objects and properties

Object property storage and internal-method tables are package-private
implementation details. Host packages interact through `ObjectType` semantic
operations and cannot mutate the backing map or replace dispatch functions.
Exotic object constructors inside the core may still override the specific
internal methods their ECMAScript semantics require.

`PropertyStorage` records insertion order alongside descriptor lookup.
`OrderedKeys` is the single ordinary-key ordering implementation: array-index
strings sort numerically, other strings retain insertion order, and Symbols
retain insertion order after all strings. Deleting and redefining a string or
Symbol gives it a new insertion position.

## Experimental VM & JIT engine

Alongside the default AST tree-walking interpreter (`EngineAST`), Coldmoon
includes an opt-in, readable 3-tier execution pipeline controlled by
`--engine ast|vm|jit` (CLI) or `Agent.SetExecutionEngine` /
`Agent.SetEngineConfig` (Go API):

```mermaid
flowchart LR
    Src["Source (JS / TS)"] --> Parse["Parser + tsTypeInfo"]
    Parse --> T0["Tier 0: EngineAST (Spec Oracle)"]
    Parse --> T1["Tier 1: Bytecode VM (TypeFeedback + IC)"]
    T1 -- "unsupported construct fallback" --> T0
    T1 -- "hot (calls >= JITThreshold)" --> IR["Tier 2: Micro-IR Passes (Fold / Spec / DCE)"]
    IR --> JIT["PortableJITBackend (unboxed-f64 / register-jit)"]
    JIT -- "guard failure (deopt)" --> T1
```

1. **Tier 0 (`EngineAST`)**: unchanged tree-walking spec oracle and transparent
   per-function fallback for constructs not yet lowered (classes, generators,
   async/await, `try...finally`, destructuring, spread calls).
2. **Tier 1 (`EngineVM`)** — `coldmoon/vm_bytecode.go`,
   `coldmoon/vm_compiler.go`, `coldmoon/vm_exec.go`:
   - Lazily compiles ordinary functions and scripts to flat stack bytecode with
     static local slot resolution, `*Binding`-backed closure cells (sharing
     Coldmoon's own binding struct for AST↔VM interop), and `Disassemble()`.
   - Executes synchronous calls directly without allocating full
     `ExecutionContext` channels or mutexes, collecting runtime `TypeFeedback`
     and monomorphic `BindingIC`/own-property fast paths.
3. **Tier 2 (`EngineJIT`)** — `coldmoon/jit_ir.go`, `coldmoon/jit_lower.go`,
   `coldmoon/jit_passes.go`, `coldmoon/jit_backend.go`:
   - Triggers when a hot `BytecodeFunc` reaches `JITThreshold` (default `16`).
   - Lifts bytecode to basic-block 3-address typed register micro-IR with
     `IRFunction.Dump()`.
   - Runs a pluggable `IRPipeline` (`IRPass` interface): constant folding,
     feedback-driven type specialization with `IRGuardNum` deoptimization guards
     and compare+branch fusion, and dead-code elimination.
   - Compiles through a pluggable `JITBackend` interface. The default
     `PortableJITBackend` provides a zero-allocation `unboxed-f64` kernel for
     pure numeric functions/self-recursion and a dual-representation
     `register-jit` backend for general JS functions. Failed guards bail out
     cleanly back to Tier 1.

## Syntax semantics

`StaticSemantics` owns parse-time whole-program queries. Scripts cache
declaration snapshots, functions analyze parameters and declarations through
the same owner, and modules compute requests/imports/exports once when parsed.
Runtime instantiation consumes those records instead of rediscovering facts
through scattered AST assertions.

`RuntimeSemantics` owns Evaluation for the current execution context and its VM.
`RunNode` delegates directly to that owner. Concrete AST structs explicitly
implement their runtime methods; they no longer anonymously embed `ASTNode`
merely to satisfy the interface through nil method promotion.

## Test262 harness helpers

`runtime` retains `Test262Suite`, `Test262Runtime`, and `Test262Runner` as
bounded, opt-in harness utilities. `Test262Suite` requires an explicit,
validated checkout root. A `Test262Runtime` owns the harness set for one Realm,
so its lifetime is ordinary Go ownership rather than a global Realm-keyed map
with manual release.

`Test262Runner` creates an isolated Agent/Realm per case and returns through a
buffered result channel with a per-file context deadline. Its cache keys include
the runner version, portable suite-relative path, and test contents. Coldmoon no
longer tracks full Test262 conformance because its modernized language profile
intentionally drops legacy ECMAScript constructs and quirks; see
[docs/language-modernization.md](language-modernization.md).

## Verification policy

Each deep module has focused contract tests and participates in the ordinary
package regression and race checks (`make test`, `make race`, and
`make cli-smoke`). Both GitHub Actions (`.github/workflows/build.yml`) and
`.githooks/pre-push` (on pushes to `main`) enforce `go vet ./...`,
`make build`, `make test`, `make race`, and `make cli-smoke`. Scheduled
read-only maintenance checks (fuzzing, benchmarks, and advisory deadcode
analysis) live in `.github/workflows/routines.yml`.

Each module should expose a small interface, keep implementation details local,
and add an adapter seam only when at least two real implementations exist.
