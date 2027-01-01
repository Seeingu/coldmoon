package tests

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

func repoRoot(t *testing.T) string {
	t.Helper()
	root, err := filepath.Abs("..")
	if err != nil {
		t.Fatalf("resolve repo root: %v", err)
	}
	return root
}

func walkGoFiles(t *testing.T, root string, fn func(relPath string, fset *token.FileSet, file *ast.File)) {
	t.Helper()
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "testdata", "bin":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		parsed, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			t.Fatalf("parse %s: %v", rel, err)
		}
		fn(rel, fset, parsed)
		return nil
	})
	if err != nil {
		t.Fatalf("walk %s: %v", root, err)
	}
}

func TestArchColdmoonNoOSOrFSImports(t *testing.T) {
	forbidden := map[string]bool{
		"os":            true,
		"io/fs":         true,
		"path/filepath": true,
	}
	root := repoRoot(t)
	walkGoFiles(t, filepath.Join(root, "coldmoon"), func(rel string, fset *token.FileSet, file *ast.File) {
		if strings.HasSuffix(rel, "_test.go") {
			return
		}
		for _, imp := range file.Imports {
			path, err := strconv.Unquote(imp.Path.Value)
			if err != nil {
				continue
			}
			if forbidden[path] {
				pos := fset.Position(imp.Pos())
				t.Errorf("coldmoon/%s:%d imports forbidden package %q (core engine must stay filesystem-free)", rel, pos.Line, path)
			}
		}
	})
}

func TestArchNoDebugPrintInCoreOrStd(t *testing.T) {
	root := repoRoot(t)
	for _, pkgDir := range []string{"coldmoon", "std"} {
		walkGoFiles(t, filepath.Join(root, pkgDir), func(rel string, fset *token.FileSet, file *ast.File) {
			if strings.HasSuffix(rel, "_test.go") {
				return
			}
			ast.Inspect(file, func(n ast.Node) bool {
				call, ok := n.(*ast.CallExpr)
				if !ok {
					return true
				}
				switch fn := call.Fun.(type) {
				case *ast.Ident:
					if fn.Name == "print" || fn.Name == "println" {
						pos := fset.Position(call.Pos())
						t.Errorf("%s/%s:%d calls builtin %s (no debug printing in core/std)", pkgDir, rel, pos.Line, fn.Name)
					}
				case *ast.SelectorExpr:
					if pkg, ok := fn.X.(*ast.Ident); ok && pkg.Name == "fmt" {
						if fn.Sel.Name == "Print" || fn.Sel.Name == "Printf" || fn.Sel.Name == "Println" {
							pos := fset.Position(call.Pos())
							t.Errorf("%s/%s:%d calls fmt.%s (no debug printing in core/std)", pkgDir, rel, pos.Line, fn.Sel.Name)
						}
					}
				}
				return true
			})
		})
	}
}

func TestArchRecoverAllowlist(t *testing.T) {
	allowed := map[string]bool{
		"coldmoon/ast.go":             true,
		"coldmoon/builtinFunction.go": true,
		"coldmoon/function.go":        true,
		"coldmoon/jit_backend.go":     true,
		"coldmoon/nav.go":             true,
		"coldmoon/parser.go":          true,
		"coldmoon/scheduler.go":       true,
		"coldmoon/source.go":          true,
		"coldmoon/ts_checker.go":      true,
		"coldmoon/vm_exec.go":         true,
	}
	root := repoRoot(t)
	walkGoFiles(t, root, func(rel string, fset *token.FileSet, file *ast.File) {
		if strings.HasSuffix(rel, "_test.go") || allowed[rel] {
			return
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "recover" && len(call.Args) == 0 {
				pos := fset.Position(call.Pos())
				t.Errorf("%s:%d calls recover() outside the approved diagnostic/control-flow allowlist", rel, pos.Line)
			}
			return true
		})
	})
}

func TestArchNoSleepInTests(t *testing.T) {
	root := repoRoot(t)
	walkGoFiles(t, root, func(rel string, fset *token.FileSet, file *ast.File) {
		if !strings.HasSuffix(rel, "_test.go") || rel == "tests/arch_test.go" {
			return
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if sel, ok := call.Fun.(*ast.SelectorExpr); ok {
				if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "time" && sel.Sel.Name == "Sleep" {
					pos := fset.Position(call.Pos())
					t.Errorf("%s:%d calls time.Sleep (use deterministic clocks or synchronization signals)", rel, pos.Line)
				}
			}
			return true
		})
	})
}

func TestArchNoTrackedScratchFiles(t *testing.T) {
	root := repoRoot(t)
	for _, rel := range []string{"a.js", "b.js", "pkg"} {
		if _, err := os.Stat(filepath.Join(root, rel)); err == nil {
			t.Errorf("forbidden scratch/removed path exists in repository root: %s", rel)
		}
	}
}
