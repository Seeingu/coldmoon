package tests

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/runtime"
)

type test262Manifest struct {
	SchemaVersion string                `json:"schemaVersion"`
	Description   string                `json:"description"`
	Cases         []test262ManifestCase `json:"cases"`
}

type test262ManifestCase struct {
	ID             string `json:"id"`
	Area           string `json:"area"`
	Status         string `json:"status"` // "supported" | "intentional_divergence" | "unsupported"
	Syntax         string `json:"syntax,omitempty"`
	ExpectCategory string `json:"expectCategory,omitempty"`
	Note           string `json:"note,omitempty"`
	Code           string `json:"code"`
}

func TestCompatTest262Manifest(t *testing.T) {
	manifestPath := filepath.Join("testdata", "compat", "test262_manifest.json")
	raw, err := os.ReadFile(manifestPath)
	if err != nil {
		t.Fatalf("read manifest: %v", err)
	}
	var manifest test262Manifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		t.Fatalf("parse manifest: %v", err)
	}

	var supported, divergent, unsupported int
	for _, tc := range manifest.Cases {
		tc := tc
		t.Run(tc.ID, func(t *testing.T) {
			coldmoon.InitializeConstants()
			agent := coldmoon.NewAgent()
			coldmoon.InitializeHostDefinedRealm(agent, nil)
			realm := agent.CurrentRealm()
			runtime.RegisterTerminalRuntime(realm)

			syntax := coldmoon.SyntaxJS
			if tc.Syntax == "ts" {
				syntax = coldmoon.SyntaxTS
			}
			_, evalErr := coldmoon.EvaluateSource(coldmoon.Source{
				Text:   tc.Code,
				Name:   tc.ID,
				Kind:   coldmoon.SourceScript,
				Syntax: syntax,
			}, realm)

			switch tc.Status {
			case "supported":
				if evalErr != nil {
					t.Fatalf("supported case %s failed: %v", tc.ID, evalErr)
				}
				supported++
			case "intentional_divergence":
				if evalErr != nil {
					t.Fatalf("intentional_divergence case %s failed: %v", tc.ID, evalErr)
				}
				divergent++
			case "unsupported":
				if evalErr == nil {
					t.Fatalf("unsupported case %s unexpectedly succeeded", tc.ID)
				}
				diag, ok := evalErr.(*coldmoon.Diagnostic)
				if !ok {
					t.Fatalf("unsupported case %s returned non-Diagnostic %T: %v", tc.ID, evalErr, evalErr)
				}
				if tc.ExpectCategory != "" && string(diag.Category) != tc.ExpectCategory {
					t.Fatalf("unsupported case %s category = %q, want %q (err=%v)", tc.ID, diag.Category, tc.ExpectCategory, diag)
				}
				unsupported++
			default:
				t.Fatalf("unknown manifest status %q", tc.Status)
			}
		})
	}
	t.Logf("test262 manifest summary: supported=%d intentional_divergence=%d unsupported=%d total=%d",
		supported, divergent, unsupported, len(manifest.Cases))
}

// TestCompatTest262ExternalSuite is opt-in and runs only when
// COLDMOON_TEST262_ROOT points to an explicit Test262 checkout.
func TestCompatTest262ExternalSuite(t *testing.T) {
	root := os.Getenv("COLDMOON_TEST262_ROOT")
	if root == "" {
		t.Skip("COLDMOON_TEST262_ROOT not set; skipping external Test262 checkout run")
	}
	suite, err := runtime.NewTest262Suite(root)
	if err != nil {
		t.Fatalf("invalid COLDMOON_TEST262_ROOT: %v", err)
	}
	runner := runtime.NewTest262Runner(suite)
	runner.Timeout = 5 * time.Second

	sample := suite.Path("test/built-ins/Object/hasOwn/symbol.js")
	if _, err := os.Stat(sample); err != nil {
		t.Skipf("sample Test262 file not present: %s", sample)
	}
	if err := runner.Run(context.Background(), sample); err != nil {
		t.Fatalf("external Test262 sample failed: %v", err)
	}
}
