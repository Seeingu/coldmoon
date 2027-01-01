package tests

import (
	"os"
	"path/filepath"
	"testing"

	. "github.com/Seeingu/coldmoon/coldmoon"
	cr "github.com/Seeingu/coldmoon/runtime"
)

func evalInRealm(t *testing.T, realm *Realm, source string) {
	t.Helper()
	if _, err := EvaluateSource(Source{
		Text: source,
		Name: t.Name() + ".js",
		Kind: SourceScript,
	}, realm); err != nil {
		t.Fatalf("evaluate %s failed: %v", t.Name(), err)
	}
}

func testSource(t *testing.T, source string) {
	t.Helper()
	agent := NewAgent()
	InitializeConstants()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	cr.RegisterTerminalRuntime(realm)
	if _, err := EvaluateSource(Source{
		Text: source,
		Name: t.Name() + ".js",
		Kind: SourceScript,
	}, realm); err != nil {
		t.Fatalf("evaluate %s failed: %v", t.Name(), err)
	}
}

func evaluateAsyncSource(t *testing.T, source string) *Realm {
	t.Helper()
	agent := NewAgent()
	InitializeConstants()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	cr.RegisterTerminalRuntime(realm)
	if _, err := EvaluateSource(Source{
		Text: source,
		Name: t.Name() + ".js",
		Kind: SourceScript,
	}, realm); err != nil {
		t.Fatalf("evaluate %s failed: %v", t.Name(), err)
	}
	return realm
}

func testModule(t *testing.T, f string) {
	t.Helper()
	filePath, err := filepath.Abs(filepath.Join("testdata", "modules", f))
	if err != nil {
		t.Fatalf("resolve module %s: %v", f, err)
	}
	data, err := os.ReadFile(filePath)
	if err != nil {
		t.Fatalf("read module %s: %v", filePath, err)
	}
	agent := NewAgent()
	InitializeConstants()
	InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	cr.RegisterTerminalRuntime(realm)
	src := Source{
		Text:    string(data),
		Name:    filePath,
		BaseDir: filepath.Dir(filePath),
		Kind:    SourceModule,
		Syntax:  SyntaxModeForPath(filePath),
	}
	if _, err := EvaluateSourceWithModuleIdentity(src, filePath, realm); err != nil {
		t.Fatalf("evaluate module %s failed: %v", f, err)
	}
}
