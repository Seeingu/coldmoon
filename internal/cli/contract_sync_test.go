package cli

import (
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"

	"github.com/Seeingu/coldmoon/coldmoon"
	"github.com/Seeingu/coldmoon/std"
)

func TestDescribeMatchesCatalogKeywordsAndHelpText(t *testing.T) {
	doc := buildDescribeDocument("test")

	wantKeywords := coldmoon.ReservedKeywords()
	if len(wantKeywords) != 26 || !reflect.DeepEqual(doc.Language.ReservedKeywords, wantKeywords) {
		t.Fatalf("reservedKeywords mismatch: got %d (%v), want %d (%v)",
			len(doc.Language.ReservedKeywords), doc.Language.ReservedKeywords,
			len(wantKeywords), wantKeywords)
	}

	for _, opt := range doc.Options {
		if opt.Long != "" && !strings.Contains(helpText, opt.Long) {
			t.Errorf("helpText missing long option %q from --describe", opt.Long)
		}
		if opt.Short != "" && !strings.Contains(helpText, opt.Short) {
			t.Errorf("helpText missing short option %q from --describe", opt.Short)
		}
	}

	subcmdHelp := map[string]string{
		"check":   checkHelpText,
		"test":    testHelpText,
		"nav":     navHelpText,
		"migrate": migrateHelpText,
	}
	foundSubcmds := make(map[string]bool)
	for _, sub := range doc.Subcommands {
		foundSubcmds[sub.Name] = true
		help, ok := subcmdHelp[sub.Name]
		if !ok {
			t.Errorf("unexpected subcommand %q in --describe without help mapping", sub.Name)
			continue
		}
		for _, opt := range sub.Options {
			if opt.Long != "" && !strings.Contains(help, opt.Long) {
				t.Errorf("%sHelpText missing long option %q from --describe", sub.Name, opt.Long)
			}
			if opt.Short != "" && !strings.Contains(help, opt.Short) {
				t.Errorf("%sHelpText missing short option %q from --describe", sub.Name, opt.Short)
			}
		}
	}
	for name := range subcmdHelp {
		if !foundSubcmds[name] {
			t.Errorf("--describe missing %s subcommand", name)
		}
	}

	catalog := std.Catalog()
	if len(doc.StdModules) != len(catalog) {
		t.Fatalf("describe stdModules count = %d, want %d (std.Catalog)", len(doc.StdModules), len(catalog))
	}
	for i, info := range catalog {
		got := doc.StdModules[i]
		if got.Specifier != info.Specifier || got.Pure != info.Pure || got.Capability != info.Capability {
			t.Errorf("stdModules[%d] mismatch: got %+v, want specifier=%q pure=%v capability=%q",
				i, got, info.Specifier, info.Pure, info.Capability)
		}
	}
}

var reMarkdownLink = regexp.MustCompile(`\[[^\]]+\]\(([^)]+)\)`)

func TestDocsAndSkillsContractSync(t *testing.T) {
	repoRoot := filepath.Join("..", "..")

	requiredFiles := []string{
		"AGENTS.md",
		"CLAUDE.md",
		"README.md",
		"internal/cli/AGENTS.md",
		"docs/PRODUCT.md",
		"docs/SECURITY.md",
		"docs/architecture.md",
		"docs/std.md",
		"docs/agent-friendly.md",
		"docs/compatibility.md",
		"docs/embedding-and-bridge.md",
		"docs/language-modernization.md",
		"docs/typescript.md",
		".agents/skills/coldmoon-cli/SKILL.md",
		".agents/skills/coldmoon-engine-dev/SKILL.md",
		".agents/skills/coldmoon-typescript-dev/SKILL.md",
		".agents/skills/coldmoon-verify/SKILL.md",
	}
	for _, rel := range requiredFiles {
		full := filepath.Join(repoRoot, filepath.FromSlash(rel))
		if _, err := os.Stat(full); err != nil {
			t.Errorf("required doc/skill missing: %s (%v)", rel, err)
		}
	}

	stdDocBytes, err := os.ReadFile(filepath.Join(repoRoot, "docs", "std.md"))
	if err != nil {
		t.Fatalf("read docs/std.md: %v", err)
	}
	stdDoc := string(stdDocBytes)
	for _, info := range std.Catalog() {
		if !strings.Contains(stdDoc, info.Specifier) {
			t.Errorf("docs/std.md missing specifier %q from std.Catalog()", info.Specifier)
		}
	}

	var linkCheckedDocs []string
	for _, rel := range []string{"AGENTS.md", "CLAUDE.md", "README.md", "internal/cli/AGENTS.md"} {
		linkCheckedDocs = append(linkCheckedDocs, rel)
	}
	for _, dir := range []string{"docs", ".agents/skills"} {
		err := filepath.WalkDir(filepath.Join(repoRoot, filepath.FromSlash(dir)), func(path string, d os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if !d.IsDir() && strings.HasSuffix(path, ".md") {
				rel, err := filepath.Rel(repoRoot, path)
				if err != nil {
					return err
				}
				linkCheckedDocs = append(linkCheckedDocs, filepath.ToSlash(rel))
			}
			return nil
		})
		if err != nil {
			t.Fatalf("walk %s: %v", dir, err)
		}
	}
	forbiddenPhrases := []string{
		`typeof null === "null"`,
		`--typeof-null`,
	}
	for _, rel := range linkCheckedDocs {
		docPath := filepath.Join(repoRoot, filepath.FromSlash(rel))
		content, err := os.ReadFile(docPath)
		if err != nil {
			t.Fatalf("read %s: %v", rel, err)
		}
		text := string(content)
		for _, phrase := range forbiddenPhrases {
			if strings.Contains(text, phrase) {
				t.Errorf("stale phrase %q found in %s", phrase, rel)
			}
		}
		dir := filepath.Dir(docPath)
		for _, match := range reMarkdownLink.FindAllStringSubmatch(text, -1) {
			target := strings.TrimSpace(match[1])
			if target == "" || strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") || strings.HasPrefix(target, "#") {
				continue
			}
			if idx := strings.IndexByte(target, '#'); idx >= 0 {
				target = target[:idx]
			}
			if target == "" {
				continue
			}
			resolved := filepath.Join(dir, filepath.FromSlash(target))
			if _, err := os.Stat(resolved); err != nil {
				t.Errorf("broken relative link in %s: %q -> %s (%v)", rel, match[1], resolved, err)
			}
		}
	}
}
