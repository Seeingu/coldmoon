package tests

import (
	"bytes"
	"errors"
	"testing"
	"time"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/runtime"
	"github.com/Seeingu/coldmoon/std"
)

type bridgeDemoLoader struct{}

func (bridgeDemoLoader) Resolve(_ coldmoon.ImportedModuleReferrer, specifier string, hd coldmoon.HostDefined) (coldmoon.ModuleResolution, error) {
	if specifier == "host:math" {
		return coldmoon.ModuleResolution{
			Identity: "host:math",
			HostDefined: coldmoon.HostDefined{
				FileName: "host:math.d.ts",
				Syntax:   coldmoon.SyntaxTS,
			},
		}, nil
	}
	return coldmoon.ModuleResolution{}, errors.New("unknown module: " + specifier)
}

func (bridgeDemoLoader) Load(res coldmoon.ModuleResolution) (string, error) {
	if res.Identity == "host:math" {
		return `export declare function add(a: number, b: number): number;`, nil
	}
	return "", errors.New("not found")
}

func (bridgeDemoLoader) LoadModule(realm *coldmoon.Realm, res coldmoon.ModuleResolution) (*coldmoon.SourceTextModule, bool, error) {
	if res.Identity != "host:math" {
		return nil, false, nil
	}
	mod := coldmoon.NewSyntheticModule(realm, res.Identity, []string{"add"}, func(r *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		addFn := coldmoon.NewBuiltinFunction(r, "add", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			var co coldmoon.CompletionValue
			if len(args) < 2 {
				return co.ThrowTypeError(r.Agent, "add requires two numbers")
			}
			a, okA := args[0].(*coldmoon.NumberValue)
			b, okB := args[1].(*coldmoon.NumberValue)
			if !okA || !okB {
				return co.ThrowTypeError(r.Agent, "add arguments must be numbers")
			}
			return coldmoon.NewNumberValue(a.Data + b.Data)
		}).ToValue()
		return map[string]coldmoon.Value{"add": addFn}, coldmoon.CompletionValue{}
	})
	return mod, true, nil
}

func TestEmbeddingPureSandboxDeniesHostModules(t *testing.T) {
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	std.Register(realm, std.Options{
		Capabilities: std.PureCapabilities(),
	})

	// Pure module succeeds.
	_, err := coldmoon.EvaluateSource(coldmoon.Source{
		Text:   `import { ok, unwrap } from "std:result"; unwrap(ok(42));`,
		Name:   "pure.ts",
		Kind:   coldmoon.SourceModule,
		Syntax: coldmoon.SyntaxTS,
	}, realm)
	if err != nil {
		t.Fatalf("pure std:result should succeed under PureCapabilities: %v", err)
	}

	// Host modules rejected cleanly as Diagnostic (no panic).
	for _, spec := range []string{"std:fs", "std:http", "std:process", "std:env", "std:io", "std:time"} {
		_, hostErr := coldmoon.EvaluateSource(coldmoon.Source{
			Text:   `import * as m from "` + spec + `"; m;`,
			Name:   "deny.mjs",
			Kind:   coldmoon.SourceModule,
			Syntax: coldmoon.SyntaxJS,
		}, realm)
		var diag *coldmoon.Diagnostic
		if !errors.As(hostErr, &diag) || diag.Category != coldmoon.DiagnosticLink {
			t.Fatalf("expected DiagnosticLink for disabled %s, got %T %v", spec, hostErr, hostErr)
		}
	}
}

func TestEmbeddingNativeModuleLoaderAndDTSChecking(t *testing.T) {
	coldmoon.InitializeConstants()
	agent := coldmoon.NewAgent()
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()
	agent.HostHooks.HostLoadModule = bridgeDemoLoader{}

	// Type error caught statically via Load() .d.ts without executing.
	diags := coldmoon.CheckSourceDiagnostics(coldmoon.Source{
		Text:   `import { add } from "host:math"; add("bad", 2);`,
		Name:   "bad.ts",
		Kind:   coldmoon.SourceModule,
		Syntax: coldmoon.SyntaxTS,
	}, realm)
	if len(diags) == 0 || diags[0].Category != coldmoon.DiagnosticType {
		t.Fatalf("expected static DiagnosticType from .d.ts, got %+v", diags)
	}

	// Valid call runs through synthetic module.
	var out bytes.Buffer
	runtime.RegisterTerminalRuntimeWithOptions(realm, runtime.TerminalOptions{Stdout: &out})
	agent.HostHooks.HostLoadModule = bridgeDemoLoader{}
	_, err := coldmoon.EvaluateSource(coldmoon.Source{
		Text:   `import { add } from "host:math"; console.log(add(20, 22));`,
		Name:   "ok.ts",
		Kind:   coldmoon.SourceModule,
		Syntax: coldmoon.SyntaxTS,
	}, realm)
	if err != nil {
		t.Fatalf("synthetic module eval failed: %v", err)
	}
	if out.String() != "42\n" {
		t.Fatalf("got %q, want 42\\n", out.String())
	}
}

func TestEmbeddingCustomBuiltinErrorAndFakeClock(t *testing.T) {
	coldmoon.InitializeConstants()
	clock := &fakeTestClock{now: time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC)}
	agent := coldmoon.NewAgentWithClock(clock)
	coldmoon.InitializeHostDefinedRealm(agent, nil)
	realm := agent.CurrentRealm()

	coldmoon.DefineBuiltinFunction(
		realm,
		coldmoon.CMString("hostFail"),
		realm.GlobalObject,
		func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			var co coldmoon.CompletionValue
			return co.ThrowTypeError(agent, "invalid host input")
		},
		0,
	)

	_, err := coldmoon.EvaluateSource(coldmoon.Source{
		Text: `hostFail();`,
		Name: "fail.js",
		Kind: coldmoon.SourceScript,
	}, realm)
	var diag *coldmoon.Diagnostic
	if !errors.As(err, &diag) || diag.Category != coldmoon.DiagnosticRuntime || diag.ErrorName != "TypeError" {
		t.Fatalf("expected Runtime TypeError Diagnostic, got %T %v", err, err)
	}
}
