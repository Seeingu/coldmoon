# Security Model & Threat Boundaries

This document defines what Coldmoon commits to defend against and what is explicitly delegated to the Go embedder or operating system. Contributors and AI agents should use these boundaries to avoid both missing real guarantees and over-engineering unrequested defenses.

## Trust Boundaries

1. **Untrusted JS/TS source input** — Source strings and modules parsed, type-checked, migrated, or executed by `coldmoon`, `std`, and `internal/migrate`.
2. **Go embedder boundary** — Host applications configuring an `Agent`, `Realm`, `ModuleLoader`, and `std.Options` (including `std.Capabilities`).
3. **`std:*` capability tiers** — 14 pure, sandbox-safe modules (always available) vs 6 host-capability modules (`std:time`, `std:env`, `std:io`, `std:fs`, `std:process`, `std:http`) gated by `std.Capabilities` and isolated per `std.Context`.
4. **CLI boundary** — `internal/cli.Run(Invocation) int`, which treats arguments, files, and streams as data coming strictly from `Invocation`.

## In-Scope Guarantees (Must Hold)

- **Diagnostic vs Invariant Panic Seam**: Untrusted or malformed JS/TS source passed to `coldmoon.CheckSource`, `coldmoon.CheckSourceDiagnostics`, `coldmoon.EvaluateSource*`, `internal/migrate.Migrate`, or pure `std:*` parsers (`std:csv`, `std:url`, `std:encoding`, `std:fmt`, `std:path`, `std:strings`) must return a typed `*coldmoon.Diagnostic`, JS exception, or Go error — never an unhandled Go panic. Internal invariant bugs remain Go panics and must never be swallowed by broad `recover()`.
- **Pure Sandbox Isolation**: `coldmoon/` imports no filesystem, network, or process APIs. Under `std.PureCapabilities()`, all 6 host-capability modules (`std:time`, `std:env`, `std:io`, `std:fs`, `std:process`, `std:http`) are rejected at module resolution/loading time with a capability policy error.
- **Host State & Thread Isolation**: `std.Context` isolates `cwd` and `env` per loader without mutating process-global `os.Chdir` or `os.Setenv`. Background goroutines for async host operations (`std:fs.*Async`, `std:process.execAsync`, `std:http.*`) never touch `Agent`, `Realm`, or `Value` directly and marshal completions back through `Agent.Scheduler`.
- **Cryptography & Memory Safety**: `std:crypto` relies on Go's `crypto/rand` and constant-time comparison (`timingSafeEqual`). On supported `!race` builds, native machine-code JIT pages enforce strict W^X (`PROT_READ|PROT_WRITE` → `PROT_READ|PROT_EXEC` via `mprotect`, never RWX) with zero CGo; `-race` and unsupported targets use the pure-Go `PortableJITBackend`.
- **CLI Output Hygiene**: User source failures never expose Go stack traces; `--json` mode emits exactly one `schemaVersion: "1"` JSON object on stdout with empty CLI stderr.

## Explicit Non-Goals (Out of Scope)

The following protections are intentionally out of scope for Coldmoon itself and belong to the embedder or OS sandbox:

- **Resource Exhaustion / DoS Quotas**: Coldmoon does not enforce CPU/instruction-count execution timeouts (infinite JS loops), heap memory caps (OOM), ReDoS backtracking budgets, or deep parser recursion limits against adversarial scripts.
- **Sub-module Host Sandboxing**:
  - Enabling `Capabilities.FS` grants normal OS filesystem access (no chroot or path jail).
  - Enabling `Capabilities.HTTP` does not filter SSRF or private IP egress (embedders needing egress policy must inject a custom `std.Options.HTTPClient`).
  - Enabling `Capabilities.Process` executes binaries via `os/exec` without shell interpolation, running with the host process's OS privileges.
- **Hardware Side-Channels**: Coldmoon provides no Spectre or cache-timing mitigations for untrusted multi-tenant JS execution.

## Contributor & Agent Decision Guide

- **Do**:
  - Preserve the `*coldmoon.Diagnostic` boundary and verify new parsers/rewriters/pure `std:*` helpers with fuzz tests (`make fuzz-smoke`).
  - Guard builtin arguments with `argumentAt` / `argAt` instead of raw slice indexing.
  - Keep `coldmoon/` free of filesystem, network, and process imports.
  - Reject disabled host modules before loading or initializing any OS resources.
- **Don't**:
  - Add ad-hoc chroot jails, SSRF blocklists, or global execution watchdogs inside core packages unless explicitly requested.
  - Catch arbitrary panics in `recover()` to hide internal invariant bugs.
  - Mutate process-global `os.Chdir` or `os.Setenv` from `std:*` modules.
