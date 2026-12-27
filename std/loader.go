package std

import (
	"embed"
	"fmt"
	"sort"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
)

//go:embed dts/*.d.ts
var dtsFS embed.FS

//go:embed ts/*.ts
var tsFS embed.FS

// ModuleInfo describes one built-in `std:*` module exposed by this package.
type ModuleInfo struct {
	Name        string `json:"name"`
	Specifier   string `json:"specifier"`
	Pure        bool   `json:"pure"`
	Capability  string `json:"capability,omitempty"`
	Description string `json:"description"`
}

type moduleEntry struct {
	info        ModuleInfo
	sourcePath  string // e.g. "ts/result.ts" or "dts/path.d.ts"
	embeddedTS  bool
	exportNames []string
	build       func(ctx *Context) coldmoon.SyntheticModuleEvaluateFn
}

var (
	registryOnce syncOnceWrapper
	registry     map[string]*moduleEntry
	catalogList  []ModuleInfo
)

type syncOnceWrapper struct {
	done bool
}

func ensureRegistry() {
	if registryOnce.done {
		return
	}
	entries := []*moduleEntry{
		// 5 pure embedded TypeScript modules
		{
			info: ModuleInfo{
				Name:        "result",
				Specifier:   "std:result",
				Pure:        true,
				Description: "Rust-style Result<T, E> and Option<T> discriminated unions with combinators and safe try/catch wrappers.",
			},
			sourcePath: "ts/result.ts",
			embeddedTS: true,
		},
		{
			info: ModuleInfo{
				Name:        "assert",
				Specifier:   "std:assert",
				Pure:        true,
				Description: "Structured assertion library with deep equality, approximate float comparison, regex, throws, and rejects checks.",
			},
			sourcePath: "ts/assert.ts",
			embeddedTS: true,
		},
		{
			info: ModuleInfo{
				Name:        "testing",
				Specifier:   "std:testing",
				Pure:        true,
				Description: "Lightweight test runner and micro-benchmark helper (test, skip, describe, runTests, bench).",
			},
			sourcePath: "ts/testing.ts",
			embeddedTS: true,
		},
		{
			info: ModuleInfo{
				Name:        "collections",
				Specifier:   "std:collections",
				Pure:        true,
				Description: "Generic data structures (Deque, PriorityQueue, LRUCache, DefaultMap, Counter) and pure collection/set helpers.",
			},
			sourcePath: "ts/collections.ts",
			embeddedTS: true,
		},
		{
			info: ModuleInfo{
				Name:        "iter",
				Specifier:   "std:iter",
				Pure:        true,
				Description: "Lazy Rust/Python-style iterator pipeline (Iter<T>, range, zip, enumerate, chunk, window, unique, fold).",
			},
			sourcePath: "ts/iter.ts",
			embeddedTS: true,
		},

		// 9 pure Go-native modules
		{
			info: ModuleInfo{
				Name:        "path",
				Specifier:   "std:path",
				Pure:        true,
				Description: "OS and POSIX filesystem path manipulation (join, resolve, clean, parse, format, relative, match).",
			},
			sourcePath:  "dts/path.d.ts",
			exportNames: pathExports,
			build:       buildPathModule,
		},
		{
			info: ModuleInfo{
				Name:        "bytes",
				Specifier:   "std:bytes",
				Pure:        true,
				Description: "Byte slice helpers for Uint8Array (concat, equal, compare, indexOf, split, join, trim, clone, copy).",
			},
			sourcePath:  "dts/bytes.d.ts",
			exportNames: bytesExports,
			build:       buildBytesModule,
		},
		{
			info: ModuleInfo{
				Name:        "strings",
				Specifier:   "std:strings",
				Pure:        true,
				Description: "Go/Python-inspired string utilities (lines, words, cut, indent, dedent, wrap, case conversions, HTML/RegExp escaping).",
			},
			sourcePath:  "dts/strings.d.ts",
			exportNames: stringsExports,
			build:       buildStringsModule,
		},
		{
			info: ModuleInfo{
				Name:        "fmt",
				Specifier:   "std:fmt",
				Pure:        true,
				Description: "Go-style printf formatting and cycle-safe value inspection (sprintf, format, inspect).",
			},
			sourcePath:  "dts/fmt.d.ts",
			exportNames: fmtExports,
			build:       buildFmtModule,
		},
		{
			info: ModuleInfo{
				Name:        "encoding",
				Specifier:   "std:encoding",
				Pure:        true,
				Description: "Base64, Base64URL, hex, UTF-8, and JSON encoding/decoding utilities.",
			},
			sourcePath:  "dts/encoding.d.ts",
			exportNames: encodingExports,
			build:       buildEncodingModule,
		},
		{
			info: ModuleInfo{
				Name:        "csv",
				Specifier:   "std:csv",
				Pure:        true,
				Description: "RFC 4180 CSV parsing and serialization backed by Go encoding/csv.",
			},
			sourcePath:  "dts/csv.d.ts",
			exportNames: csvExports,
			build:       buildCSVModule,
		},
		{
			info: ModuleInfo{
				Name:        "url",
				Specifier:   "std:url",
				Pure:        true,
				Description: "URL parsing, formatting, resolution, and query string helpers backed by Go net/url.",
			},
			sourcePath:  "dts/url.d.ts",
			exportNames: urlExports,
			build:       buildURLModule,
		},
		{
			info: ModuleInfo{
				Name:        "crypto",
				Specifier:   "std:crypto",
				Pure:        true,
				Description: "Cryptographic hashes (SHA-256/512/1, MD5), HMAC, PBKDF2-SHA256, timingSafeEqual, random bytes/ints/UUIDs.",
			},
			sourcePath:  "dts/crypto.d.ts",
			exportNames: cryptoExports,
			build:       buildCryptoModule,
		},
		{
			info: ModuleInfo{
				Name:        "math",
				Specifier:   "std:math",
				Pure:        true,
				Description: "Extended math constants, number theory, combinatorics, and descriptive statistics helpers.",
			},
			sourcePath:  "dts/math.d.ts",
			exportNames: mathExports,
			build:       buildMathModule,
		},

		// 6 host-capability Go-native modules
		{
			info: ModuleInfo{
				Name:        "time",
				Specifier:   "std:time",
				Pure:        false,
				Capability:  "time",
				Description: "Duration constants, scheduler-aware clocks/sleep/timeout, monotonic stopwatch, and duration/date formatting.",
			},
			sourcePath:  "dts/time.d.ts",
			exportNames: timeExports,
			build:       buildTimeModule,
		},
		{
			info: ModuleInfo{
				Name:        "env",
				Specifier:   "std:env",
				Pure:        false,
				Capability:  "env",
				Description: "Isolated environment variables, working directory, standard OS directories, args, and platform info.",
			},
			sourcePath:  "dts/env.d.ts",
			exportNames: envExports,
			build:       buildEnvModule,
		},
		{
			info: ModuleInfo{
				Name:        "io",
				Specifier:   "std:io",
				Pure:        false,
				Capability:  "io",
				Description: "Streamed stdout/stderr printing, stdin readers, and in-memory byte Buffer.",
			},
			sourcePath:  "dts/io.d.ts",
			exportNames: ioExports,
			build:       buildIOModule,
		},
		{
			info: ModuleInfo{
				Name:        "fs",
				Specifier:   "std:fs",
				Pure:        false,
				Capability:  "fs",
				Description: "Sync and async filesystem operations, directory walking, recursive glob, temp files, and structured FSError.",
			},
			sourcePath:  "dts/fs.d.ts",
			exportNames: fsExports,
			build:       buildFSModule,
		},
		{
			info: ModuleInfo{
				Name:        "process",
				Specifier:   "std:process",
				Pure:        false,
				Capability:  "process",
				Description: "Process metadata, executable lookup (which), and sync/async subprocess execution (exec, execAsync).",
			},
			sourcePath:  "dts/process.d.ts",
			exportNames: processExports,
			build:       buildProcessModule,
		},
		{
			info: ModuleInfo{
				Name:        "http",
				Specifier:   "std:http",
				Pure:        false,
				Capability:  "http",
				Description: "Async HTTP client (request, get, post, put, patch, del, head) and scheduler-safe HTTP server (serve).",
			},
			sourcePath:  "dts/http.d.ts",
			exportNames: httpExports,
			build:       buildHTTPModule,
		},
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].info.Specifier < entries[j].info.Specifier
	})
	registry = make(map[string]*moduleEntry, len(entries))
	catalogList = make([]ModuleInfo, len(entries))
	for i, e := range entries {
		registry[e.info.Specifier] = e
		catalogList[i] = e.info
	}
	registryOnce.done = true
}

// Catalog returns sorted metadata for all 20 built-in `std:*` modules.
func Catalog() []ModuleInfo {
	ensureRegistry()
	out := make([]ModuleInfo, len(catalogList))
	copy(out, catalogList)
	return out
}

// ModuleNames returns sorted `std:*` specifiers for all built-in modules.
func ModuleNames() []string {
	ensureRegistry()
	out := make([]string, len(catalogList))
	for i, info := range catalogList {
		out[i] = info.Specifier
	}
	return out
}

// ModuleLoader resolves and loads `std:*` modules and delegates all other
// specifiers to an optional fallback coldmoon.ModuleLoader.
type ModuleLoader struct {
	fallback coldmoon.ModuleLoader
	ctx      *Context
}

var _ coldmoon.NativeModuleLoader = (*ModuleLoader)(nil)

// NewModuleLoader constructs a ModuleLoader providing Coldmoon's `std:*`
// modules backed by opts, delegating non-`std:` specifiers to fallback.
func NewModuleLoader(fallback coldmoon.ModuleLoader, opts Options) *ModuleLoader {
	ensureRegistry()
	return &ModuleLoader{
		fallback: fallback,
		ctx:      newContext(opts),
	}
}

// Register installs a std.ModuleLoader on realm's Agent, wrapping any existing
// HostLoadModule as the fallback loader.
func Register(realm *coldmoon.Realm, opts Options) *ModuleLoader {
	loader := NewModuleLoader(realm.Agent.HostHooks.HostLoadModule, opts)
	realm.Agent.HostHooks.HostLoadModule = loader
	return loader
}

// Context returns the isolated host Context owned by this loader.
func (l *ModuleLoader) Context() *Context {
	return l.ctx
}

// Resolve resolves `std:*` specifiers against the std registry and capability
// policy; other specifiers are delegated to the fallback loader.
func (l *ModuleLoader) Resolve(
	referrer coldmoon.ImportedModuleReferrer,
	specifier string,
	hostDefined coldmoon.HostDefined,
) (coldmoon.ModuleResolution, error) {
	if strings.HasPrefix(specifier, "std:") {
		ensureRegistry()
		entry, ok := registry[specifier]
		if !ok {
			return coldmoon.ModuleResolution{}, fmt.Errorf(
				"unknown standard library module %q; run 'coldmoon --describe' to list available std:* modules",
				specifier,
			)
		}
		if !entry.info.Pure && !l.ctx.caps.allowed(entry.info.Capability) {
			return coldmoon.ModuleResolution{}, fmt.Errorf(
				"standard library module %q is disabled by host capability policy (%s)",
				specifier,
				entry.info.Capability,
			)
		}
		return coldmoon.ModuleResolution{
			Identity: specifier,
			HostDefined: coldmoon.HostDefined{
				FileName: entry.sourcePath,
				Syntax:   coldmoon.SyntaxTS,
			},
		}, nil
	}
	if l.fallback == nil {
		return coldmoon.ModuleResolution{}, fmt.Errorf("cannot resolve module %q: no fallback module loader configured", specifier)
	}
	return l.fallback.Resolve(referrer, specifier, hostDefined)
}

// Load returns TypeScript source text for embedded TS modules and declaration
// source text (`.d.ts`) for Go-native modules. Non-`std:` modules delegate to
// the fallback loader.
func (l *ModuleLoader) Load(resolution coldmoon.ModuleResolution) (string, error) {
	if strings.HasPrefix(resolution.Identity, "std:") {
		ensureRegistry()
		entry, ok := registry[resolution.Identity]
		if !ok {
			return "", fmt.Errorf("unknown standard library module %q", resolution.Identity)
		}
		var data []byte
		var err error
		if entry.embeddedTS {
			data, err = tsFS.ReadFile(entry.sourcePath)
		} else {
			data, err = dtsFS.ReadFile(entry.sourcePath)
		}
		if err != nil {
			return "", fmt.Errorf("load %s (%s): %w", resolution.Identity, entry.sourcePath, err)
		}
		return string(data), nil
	}
	if l.fallback == nil {
		return "", fmt.Errorf("cannot load module %q: no fallback module loader configured", resolution.Identity)
	}
	return l.fallback.Load(resolution)
}

// LoadModule returns a Go-backed synthetic ES module for Go-native `std:*`
// modules, leaving embedded TS modules and non-`std:` modules to source parsing.
func (l *ModuleLoader) LoadModule(realm *coldmoon.Realm, resolution coldmoon.ModuleResolution) (*coldmoon.SourceTextModule, bool, error) {
	if !strings.HasPrefix(resolution.Identity, "std:") {
		if nativeFallback, ok := l.fallback.(coldmoon.NativeModuleLoader); ok {
			return nativeFallback.LoadModule(realm, resolution)
		}
		return nil, false, nil
	}
	ensureRegistry()
	entry, ok := registry[resolution.Identity]
	if !ok || entry.embeddedTS {
		return nil, false, nil
	}
	if !entry.info.Pure && !l.ctx.caps.allowed(entry.info.Capability) {
		return nil, false, fmt.Errorf(
			"standard library module %q is disabled by host capability policy (%s)",
			resolution.Identity,
			entry.info.Capability,
		)
	}
	mod := coldmoon.NewSyntheticModule(realm, resolution.Identity, entry.exportNames, entry.build(l.ctx))
	return mod, true, nil
}
