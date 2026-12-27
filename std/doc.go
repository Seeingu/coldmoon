// Package std implements Coldmoon's standard library of `std:*` ES modules,
// drawing ergonomics from Go's stdlib, Python's batteries-included modules,
// and Rust's Result/Option/Iter/collections primitives.
//
// Modules fall into two tiers:
//   - 14 pure, sandbox-safe modules (always available even under
//     PureCapabilities): std:result, std:assert, std:testing, std:collections,
//     std:iter, std:path, std:bytes, std:strings, std:fmt, std:encoding,
//     std:csv, std:url, std:crypto, and std:math.
//   - 6 host-capability modules (gated by Capabilities and isolated per
//     Context without mutating global os.Chdir or os.Setenv): std:time,
//     std:env, std:io, std:fs, std:process, and std:http.
//
// Embedders call Register(realm, opts) or wrap an existing coldmoon.ModuleLoader
// with NewModuleLoader(fallback, opts). Go-native modules expose self-contained
// TypeScript declarations via Load so Coldmoon's strict type checker validates
// imports without executing user code.
package std
