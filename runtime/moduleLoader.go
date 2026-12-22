package runtime

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
)

// FilesystemModuleLoader resolves and reads ECMAScript and TypeScript modules
// from disk. Explicit extensions (.ts, .mts, .js, .mjs) are resolved directly;
// when a TypeScript module imports a .js/.mjs specifier whose exact file does
// not exist on disk, the loader falls back to the sibling .ts/.mts file so the
// canonical ModuleGraph identity always converges on the real source path.
type FilesystemModuleLoader struct{}

// RegisterFilesystemModuleLoader installs the terminal host's filesystem module
// resolver on realm's Agent.
func RegisterFilesystemModuleLoader(realm *coldmoon.Realm) {
	realm.Agent.HostHooks.HostLoadModule = FilesystemModuleLoader{}
}

// Resolve resolves specifier relative to hostDefined.BaseDir and returns an
// absolute, cleaned path as the canonical identity.
func (FilesystemModuleLoader) Resolve(
	_ coldmoon.ImportedModuleReferrer,
	specifier string,
	hostDefined coldmoon.HostDefined,
) (coldmoon.ModuleResolution, error) {
	filePath := specifier
	if !filepath.IsAbs(filePath) {
		filePath = filepath.Join(hostDefined.BaseDir, filePath)
	}
	identity, err := filepath.Abs(filepath.Clean(filePath))
	if err != nil {
		return coldmoon.ModuleResolution{}, err
	}

	if hostDefined.Syntax == coldmoon.SyntaxTS {
		if _, statErr := os.Stat(identity); os.IsNotExist(statErr) {
			if fallback, ok := tsFallbackPath(identity); ok {
				if _, fbErr := os.Stat(fallback); fbErr == nil {
					identity = fallback
				}
			}
		}
	}

	return coldmoon.ModuleResolution{
		Identity: identity,
		HostDefined: coldmoon.HostDefined{
			FileName: filepath.Base(identity),
			BaseDir:  filepath.Dir(identity),
			Syntax:   coldmoon.SyntaxModeForPath(identity),
		},
	}, nil
}

func tsFallbackPath(identity string) (string, bool) {
	lower := strings.ToLower(identity)
	switch {
	case strings.HasSuffix(lower, ".js"):
		return identity[:len(identity)-3] + ".ts", true
	case strings.HasSuffix(lower, ".mjs"):
		return identity[:len(identity)-4] + ".mts", true
	default:
		return "", false
	}
}

// Load reads the source for a previously resolved filesystem identity.
func (FilesystemModuleLoader) Load(resolution coldmoon.ModuleResolution) (string, error) {
	sourceText, err := os.ReadFile(resolution.Identity)
	if err != nil {
		return "", err
	}
	return string(sourceText), nil
}
