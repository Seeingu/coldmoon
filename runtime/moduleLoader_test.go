package runtime

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
)

func TestFilesystemModuleLoaderTypeScriptResolution(t *testing.T) {
	dir := t.TempDir()
	writeFile := func(name, body string) string {
		t.Helper()
		full := filepath.Join(dir, name)
		if err := os.WriteFile(full, []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
		return full
	}

	tsDep := writeFile("dep.ts", "export const x: number = 1;\n")
	mtsDep := writeFile("esm.mts", "export const y: number = 2;\n")
	realJS := writeFile("both.js", "export const src = 'js';\n")
	writeFile("both.ts", "export const src: string = 'ts';\n")

	loader := FilesystemModuleLoader{}
	tsHost := coldmoon.HostDefined{FileName: "main.ts", BaseDir: dir, Syntax: coldmoon.SyntaxTS}
	jsHost := coldmoon.HostDefined{FileName: "main.js", BaseDir: dir, Syntax: coldmoon.SyntaxJS}

	// Explicit .ts and .mts resolution.
	res, err := loader.Resolve(coldmoon.ImportedModuleReferrer{}, "./dep.ts", tsHost)
	if err != nil {
		t.Fatalf("resolve ./dep.ts: %v", err)
	}
	if res.Identity != tsDep || res.HostDefined.Syntax != coldmoon.SyntaxTS {
		t.Fatalf("got (%q, %v), want (%q, SyntaxTS)", res.Identity, res.HostDefined.Syntax, tsDep)
	}

	// TS referrer writing `./dep.js` falls back to `./dep.ts` with identical canonical Identity.
	resFallback, err := loader.Resolve(coldmoon.ImportedModuleReferrer{}, "./dep.js", tsHost)
	if err != nil {
		t.Fatalf("resolve ./dep.js fallback: %v", err)
	}
	if resFallback.Identity != tsDep || resFallback.HostDefined.Syntax != coldmoon.SyntaxTS {
		t.Fatalf("fallback got (%q, %v), want (%q, SyntaxTS)", resFallback.Identity, resFallback.HostDefined.Syntax, tsDep)
	}

	// TS referrer writing `./esm.mjs` falls back to `./esm.mts`.
	resMts, err := loader.Resolve(coldmoon.ImportedModuleReferrer{}, "./esm.mjs", tsHost)
	if err != nil {
		t.Fatalf("resolve ./esm.mjs fallback: %v", err)
	}
	if resMts.Identity != mtsDep || resMts.HostDefined.Syntax != coldmoon.SyntaxTS {
		t.Fatalf("mts fallback got (%q, %v), want (%q, SyntaxTS)", resMts.Identity, resMts.HostDefined.Syntax, mtsDep)
	}

	// When both `both.js` and `both.ts` exist, `./both.js` resolves to the real `.js` file.
	resRealJS, err := loader.Resolve(coldmoon.ImportedModuleReferrer{}, "./both.js", tsHost)
	if err != nil {
		t.Fatalf("resolve ./both.js: %v", err)
	}
	if resRealJS.Identity != realJS || resRealJS.HostDefined.Syntax != coldmoon.SyntaxJS {
		t.Fatalf("both.js got (%q, %v), want (%q, SyntaxJS)", resRealJS.Identity, resRealJS.HostDefined.Syntax, realJS)
	}

	// JS referrer does NOT silently rewrite missing `./dep.js` to `./dep.ts`.
	resJS, err := loader.Resolve(coldmoon.ImportedModuleReferrer{}, "./dep.js", jsHost)
	if err != nil {
		t.Fatalf("resolve ./dep.js from js: %v", err)
	}
	if resJS.Identity == tsDep {
		t.Fatalf("JS referrer unexpectedly rewrote ./dep.js to %q", resJS.Identity)
	}
}
