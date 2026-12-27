package std

import (
	"strings"
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
)

func TestPureCapabilitiesAllowPureAndBlockHostModules(t *testing.T) {
	_, realm, _ := newTestRealm(t, Options{
		Capabilities: PureCapabilities(),
	})

	for _, info := range Catalog() {
		src := coldmoon.Source{
			Text:   `import * as m from "` + info.Specifier + `";`,
			Name:   "cap_" + info.Name + ".ts",
			Kind:   coldmoon.SourceModule,
			Syntax: coldmoon.SyntaxTS,
		}
		_, err := coldmoon.EvaluateSource(src, realm)
		if info.Pure {
			if err != nil {
				t.Fatalf("pure module %q should succeed under PureCapabilities, got: %v", info.Specifier, err)
			}
		} else {
			if err == nil {
				t.Fatalf("host module %q should be blocked under PureCapabilities", info.Specifier)
			}
			if !strings.Contains(err.Error(), "disabled by host capability policy") {
				t.Fatalf("host module %q error = %q, want capability policy message", info.Specifier, err.Error())
			}
		}
	}
}

func TestUnknownStdModuleProducesHelpfulError(t *testing.T) {
	_, realm, _ := newTestRealm(t, DefaultOptions())
	src := coldmoon.Source{
		Text:   `import * as x from "std:nope";`,
		Name:   "bad.js",
		Kind:   coldmoon.SourceModule,
		Syntax: coldmoon.SyntaxJS,
	}
	_, err := coldmoon.EvaluateSource(src, realm)
	if err == nil {
		t.Fatal("expected error for unknown std module")
	}
	if !strings.Contains(err.Error(), "unknown standard library module") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestStdDynamicImportAndEngines(t *testing.T) {
	for _, mode := range []coldmoon.ExecutionEngine{
		coldmoon.EngineAST,
		coldmoon.EngineVM,
		coldmoon.EngineJIT,
	} {
		t.Run(string(mode), func(t *testing.T) {
			agent, realm, _ := newTestRealm(t, DefaultOptions())
			agent.SetExecutionEngine(mode)

			evalTSModule(t, realm, `
const path = await import("std:path");
const math = await import("std:math");
const joined: string = path.posix.join("a", "b");
if (joined !== "a/b") {
  throw new Error("bad join: " + joined);
}
const g: number = math.gcd(24, 18);
if (g !== 6) {
  throw new Error("bad gcd: " + String(g));
}
`)
		})
	}
}
