package std

import (
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
)

func newTestRealm(t *testing.T, opts Options) (*coldmoon.Agent, *coldmoon.Realm, *ModuleLoader) {
	t.Helper()
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	loader := Register(realm, opts)
	return agent, realm, loader
}

func newTestRealmWithClock(t *testing.T, clock coldmoon.Clock, opts Options) (*coldmoon.Agent, *coldmoon.Realm, *ModuleLoader) {
	t.Helper()
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgentWithClock(clock)
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	loader := Register(realm, opts)
	return agent, realm, loader
}

func evalTSModule(t *testing.T, realm *coldmoon.Realm, code string) {
	t.Helper()
	src := coldmoon.Source{
		Text:   code,
		Name:   "test.ts",
		Kind:   coldmoon.SourceModule,
		Syntax: coldmoon.SyntaxTS,
	}
	if _, err := coldmoon.EvaluateSource(src, realm); err != nil {
		t.Fatalf("EvaluateSource(TS) failed: %v\nsource:\n%s", err, code)
	}
}

func evalJSModule(t *testing.T, realm *coldmoon.Realm, code string) {
	t.Helper()
	src := coldmoon.Source{
		Text:   code,
		Name:   "test.js",
		Kind:   coldmoon.SourceModule,
		Syntax: coldmoon.SyntaxJS,
	}
	if _, err := coldmoon.EvaluateSource(src, realm); err != nil {
		t.Fatalf("EvaluateSource(JS) failed: %v\nsource:\n%s", err, code)
	}
}

var reDeclaredValueExport = regexp.MustCompile(`(?m)^export\s+declare\s+(?:const|let|function|class)\s+([A-Za-z_$][A-Za-z0-9_$]*)`)

func TestCatalogAndDeclarationsMatchRuntimeExports(t *testing.T) {
	_, realm, loader := newTestRealm(t, DefaultOptions())
	catalog := Catalog()
	if len(catalog) != 20 {
		t.Fatalf("len(Catalog()) = %d, want 20", len(catalog))
	}

	pureCount := 0
	hostCount := 0
	for _, info := range catalog {
		if info.Pure {
			pureCount++
		} else {
			hostCount++
		}
		res, err := loader.Resolve(realm.ToReferrer(), info.Specifier, coldmoon.HostDefined{Syntax: coldmoon.SyntaxTS})
		if err != nil {
			t.Fatalf("Resolve(%q) failed: %v", info.Specifier, err)
		}
		srcText, err := loader.Load(res)
		if err != nil {
			t.Fatalf("Load(%q) failed: %v", info.Specifier, err)
		}
		// Every .ts and .d.ts file must parse & type-check cleanly with 0 diagnostics.
		diags := coldmoon.CheckSourceDiagnostics(coldmoon.Source{
			Text:   srcText,
			Name:   res.HostDefined.FileName,
			Kind:   coldmoon.SourceModule,
			Syntax: coldmoon.SyntaxTS,
		}, realm)
		if len(diags) > 0 {
			t.Fatalf("CheckSourceDiagnostics(%q) returned %d diagnostics; first: %v", info.Specifier, len(diags), diags[0])
		}

		// For Go-native modules, verify 1-to-1 export match between .d.ts and LoadModule().
		entry := registry[info.Specifier]
		if !entry.embeddedTS {
			mod, handled, err := loader.LoadModule(realm, res)
			if err != nil || !handled || mod == nil {
				t.Fatalf("LoadModule(%q) = (%v, %v, %v), want handled module", info.Specifier, mod, handled, err)
			}
			runtimeNames := make([]string, len(mod.LocalExportEntries))
			for i, e := range mod.LocalExportEntries {
				runtimeNames[i] = e.ExportName
			}
			sort.Strings(runtimeNames)

			seen := make(map[string]bool)
			var declNames []string
			for _, m := range reDeclaredValueExport.FindAllStringSubmatch(srcText, -1) {
				name := m[1]
				if !seen[name] {
					seen[name] = true
					declNames = append(declNames, name)
				}
			}
			sort.Strings(declNames)

			if strings.Join(runtimeNames, ",") != strings.Join(declNames, ",") {
				t.Fatalf("export mismatch for %q:\nruntime: %v\ndeclared: %v", info.Specifier, runtimeNames, declNames)
			}
		}
	}

	if pureCount != 14 || hostCount != 6 {
		t.Fatalf("pure=%d host=%d, want 14 pure and 6 host modules", pureCount, hostCount)
	}
}
