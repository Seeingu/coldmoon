package std

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var fsExports = []string{
	"readText",
	"writeText",
	"appendText",
	"readBytes",
	"writeBytes",
	"appendBytes",
	"readJson",
	"writeJson",
	"exists",
	"isFile",
	"isDir",
	"stat",
	"lstat",
	"realpath",
	"readlink",
	"symlink",
	"mkdir",
	"mkdirAll",
	"remove",
	"removeAll",
	"rename",
	"copyFile",
	"copyDir",
	"truncate",
	"chmod",
	"readDir",
	"walk",
	"glob",
	"tempDir",
	"makeTempDir",
	"makeTempFile",
	"readTextAsync",
	"writeTextAsync",
	"readBytesAsync",
	"writeBytesAsync",
	"statAsync",
	"readDirAsync",
}

func fsErrorCode(err error) string {
	switch {
	case errors.Is(err, os.ErrNotExist), errors.Is(err, syscall.ENOENT):
		return "ENOENT"
	case errors.Is(err, os.ErrExist), errors.Is(err, syscall.EEXIST):
		return "EEXIST"
	case errors.Is(err, os.ErrPermission), errors.Is(err, syscall.EACCES), errors.Is(err, syscall.EPERM):
		return "EACCES"
	case errors.Is(err, syscall.EISDIR):
		return "EISDIR"
	case errors.Is(err, syscall.ENOTDIR):
		return "ENOTDIR"
	case errors.Is(err, syscall.ENOTEMPTY):
		return "ENOTEMPTY"
	case errors.Is(err, os.ErrInvalid), errors.Is(err, syscall.EINVAL):
		return "EINVAL"
	default:
		return "EIO"
	}
}

func newFSError(realm *coldmoon.Realm, op, p string, err error) coldmoon.Value {
	code := fsErrorCode(err)
	return newCodedError(realm, "FSError", code, err.Error(), map[string]coldmoon.Value{
		"op":   coldmoon.NewStringValue(op),
		"path": coldmoon.NewStringValue(p),
	})
}

func throwFSError(realm *coldmoon.Realm, op, p string, err error) coldmoon.CompletionValue {
	return coldmoon.ThrowCompletion(newFSError(realm, op, p, err))
}

func fileInfoToObject(realm *coldmoon.Realm, info fs.FileInfo) coldmoon.Value {
	obj := newPlainObject(realm)
	setProp(obj, "name", coldmoon.NewStringValue(info.Name()))
	setProp(obj, "size", coldmoon.NewNumberValue(coldmoon.JSNumber(info.Size())))
	setProp(obj, "mode", coldmoon.NewNumberValue(coldmoon.JSNumber(info.Mode().Perm())))
	setProp(obj, "mtimeMs", coldmoon.NewNumberValue(coldmoon.JSNumber(float64(info.ModTime().UnixNano())/1e6)))
	if info.IsDir() {
		setProp(obj, "isDir", coldmoon.TrueValue)
	} else {
		setProp(obj, "isDir", coldmoon.FalseValue)
	}
	if info.Mode().IsRegular() {
		setProp(obj, "isFile", coldmoon.TrueValue)
	} else {
		setProp(obj, "isFile", coldmoon.FalseValue)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		setProp(obj, "isSymlink", coldmoon.TrueValue)
	} else {
		setProp(obj, "isSymlink", coldmoon.FalseValue)
	}
	return obj.ToValue()
}

func dirEntriesToArray(realm *coldmoon.Realm, entries []os.DirEntry) coldmoon.Value {
	out := make([]coldmoon.Value, len(entries))
	for i, e := range entries {
		obj := newPlainObject(realm)
		setProp(obj, "name", coldmoon.NewStringValue(e.Name()))
		if e.IsDir() {
			setProp(obj, "isDir", coldmoon.TrueValue)
		} else {
			setProp(obj, "isDir", coldmoon.FalseValue)
		}
		if e.Type().IsRegular() {
			setProp(obj, "isFile", coldmoon.TrueValue)
		} else {
			setProp(obj, "isFile", coldmoon.FalseValue)
		}
		if e.Type()&os.ModeSymlink != 0 {
			setProp(obj, "isSymlink", coldmoon.TrueValue)
		} else {
			setProp(obj, "isSymlink", coldmoon.FalseValue)
		}
		out[i] = obj.ToValue()
	}
	return coldmoon.CreateArrayFromList(realm.Agent, out).ToValue()
}

func copyFileOS(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, info.Mode().Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func copyDirOS(src, dst string) error {
	srcInfo, err := os.Stat(src)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dst, srcInfo.Mode().Perm()); err != nil {
		return err
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		srcPath := filepath.Join(src, entry.Name())
		dstPath := filepath.Join(dst, entry.Name())
		if entry.IsDir() {
			if err := copyDirOS(srcPath, dstPath); err != nil {
				return err
			}
		} else {
			if err := copyFileOS(srcPath, dstPath); err != nil {
				return err
			}
		}
	}
	return nil
}

// matchGlob matches slash-separated relative paths against glob patterns with
// *, ?, [...], and recursive **.
func matchGlob(pattern, candidate string) bool {
	patParts := strings.Split(filepath.ToSlash(pattern), "/")
	candParts := strings.Split(filepath.ToSlash(candidate), "/")
	return matchGlobParts(patParts, candParts)
}

func matchGlobParts(pat, cand []string) bool {
	if len(pat) == 0 {
		return len(cand) == 0
	}
	if pat[0] == "**" {
		// "**" matches zero or more path segments.
		for i := 0; i <= len(cand); i++ {
			if matchGlobParts(pat[1:], cand[i:]) {
				return true
			}
		}
		return false
	}
	if len(cand) == 0 {
		return false
	}
	ok, err := filepath.Match(pat[0], cand[0])
	if err != nil || !ok {
		return false
	}
	return matchGlobParts(pat[1:], cand[1:])
}

func buildFSModule(ctx *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		return map[string]coldmoon.Value{
			"readText": fnVal(realm, "readText", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				data, err := os.ReadFile(p)
				if err != nil {
					return throwFSError(realm, "readText", p, err)
				}
				return coldmoon.NewStringValue(string(data))
			}),
			"writeText": fnVal(realm, "writeText", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				text, errCo, ok := requireString(realm, args, 1, "content")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
					return throwFSError(realm, "writeText", p, err)
				}
				return coldmoon.UndefinedValue
			}),
			"appendText": fnVal(realm, "appendText", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				text, errCo, ok := requireString(realm, args, 1, "content")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
				if err != nil {
					return throwFSError(realm, "appendText", p, err)
				}
				_, wErr := f.WriteString(text)
				cErr := f.Close()
				if wErr != nil {
					return throwFSError(realm, "appendText", p, wErr)
				}
				if cErr != nil {
					return throwFSError(realm, "appendText", p, cErr)
				}
				return coldmoon.UndefinedValue
			}),
			"readBytes": fnVal(realm, "readBytes", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				data, err := os.ReadFile(p)
				if err != nil {
					return throwFSError(realm, "readBytes", p, err)
				}
				return newUint8Array(realm, data)
			}),
			"writeBytes": fnVal(realm, "writeBytes", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				data, errCo, ok := requireBytes(realm, args, 1, "data")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				if err := os.WriteFile(p, data, 0o644); err != nil {
					return throwFSError(realm, "writeBytes", p, err)
				}
				return coldmoon.UndefinedValue
			}),
			"appendBytes": fnVal(realm, "appendBytes", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				data, errCo, ok := requireBytes(realm, args, 1, "data")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				f, err := os.OpenFile(p, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
				if err != nil {
					return throwFSError(realm, "appendBytes", p, err)
				}
				_, wErr := f.Write(data)
				cErr := f.Close()
				if wErr != nil {
					return throwFSError(realm, "appendBytes", p, wErr)
				}
				if cErr != nil {
					return throwFSError(realm, "appendBytes", p, cErr)
				}
				return coldmoon.UndefinedValue
			}),
			"readJson": fnVal(realm, "readJson", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				data, err := os.ReadFile(p)
				if err != nil {
					return throwFSError(realm, "readJson", p, err)
				}
				var parsed any
				if err := json.Unmarshal(data, &parsed); err != nil {
					return throwFSError(realm, "readJson", p, fmt.Errorf("invalid JSON: %w", err))
				}
				return goJSONToValue(realm, parsed)
			}),
			"writeJson": fnVal(realm, "writeJson", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				gv, ok := valueToGoJSON(realm, argAt(args, 1))
				if !ok {
					return throwTypeError(realm, "value is not JSON serializable")
				}
				indent, errCo, ok := optString(realm, args, 2, "  ", "indent")
				if !ok {
					return errCo
				}
				var buf bytes.Buffer
				enc := json.NewEncoder(&buf)
				enc.SetEscapeHTML(false)
				if indent != "" {
					enc.SetIndent("", indent)
				}
				if err := enc.Encode(gv); err != nil {
					return throwError(realm, err.Error())
				}
				p := ctx.ResolvePath(rawPath)
				if err := os.WriteFile(p, buf.Bytes(), 0o644); err != nil {
					return throwFSError(realm, "writeJson", p, err)
				}
				return coldmoon.UndefinedValue
			}),
			"exists": fnVal(realm, "exists", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				_, err := os.Stat(ctx.ResolvePath(rawPath))
				if err == nil {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"isFile": fnVal(realm, "isFile", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				info, err := os.Stat(ctx.ResolvePath(rawPath))
				if err == nil && info.Mode().IsRegular() {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"isDir": fnVal(realm, "isDir", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				info, err := os.Stat(ctx.ResolvePath(rawPath))
				if err == nil && info.IsDir() {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"stat": fnVal(realm, "stat", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				info, err := os.Stat(p)
				if err != nil {
					return throwFSError(realm, "stat", p, err)
				}
				return fileInfoToObject(realm, info)
			}),
			"lstat": fnVal(realm, "lstat", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				info, err := os.Lstat(p)
				if err != nil {
					return throwFSError(realm, "lstat", p, err)
				}
				return fileInfoToObject(realm, info)
			}),
			"realpath": fnVal(realm, "realpath", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				resolved, err := filepath.EvalSymlinks(p)
				if err != nil {
					return throwFSError(realm, "realpath", p, err)
				}
				return coldmoon.NewStringValue(resolved)
			}),
			"readlink": fnVal(realm, "readlink", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				target, err := os.Readlink(p)
				if err != nil {
					return throwFSError(realm, "readlink", p, err)
				}
				return coldmoon.NewStringValue(target)
			}),
			"symlink": fnVal(realm, "symlink", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				target, errCo, ok := requireString(realm, args, 0, "target")
				if !ok {
					return errCo
				}
				linkPath, errCo, ok := requireString(realm, args, 1, "linkPath")
				if !ok {
					return errCo
				}
				resolvedLink := ctx.ResolvePath(linkPath)
				if err := os.Symlink(target, resolvedLink); err != nil {
					return throwFSError(realm, "symlink", resolvedLink, err)
				}
				return coldmoon.UndefinedValue
			}),
			"mkdir": fnVal(realm, "mkdir", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				mode, errCo, ok := optInt(realm, args, 1, 0o755, "mode")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				if err := os.Mkdir(p, fs.FileMode(mode)); err != nil {
					return throwFSError(realm, "mkdir", p, err)
				}
				return coldmoon.UndefinedValue
			}),
			"mkdirAll": fnVal(realm, "mkdirAll", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				mode, errCo, ok := optInt(realm, args, 1, 0o755, "mode")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				if err := os.MkdirAll(p, fs.FileMode(mode)); err != nil {
					return throwFSError(realm, "mkdirAll", p, err)
				}
				return coldmoon.UndefinedValue
			}),
			"remove": fnVal(realm, "remove", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				if err := os.Remove(p); err != nil {
					return throwFSError(realm, "remove", p, err)
				}
				return coldmoon.UndefinedValue
			}),
			"removeAll": fnVal(realm, "removeAll", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				if err := os.RemoveAll(p); err != nil {
					return throwFSError(realm, "removeAll", p, err)
				}
				return coldmoon.UndefinedValue
			}),
			"rename": fnVal(realm, "rename", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				oldRaw, errCo, ok := requireString(realm, args, 0, "oldPath")
				if !ok {
					return errCo
				}
				newRaw, errCo, ok := requireString(realm, args, 1, "newPath")
				if !ok {
					return errCo
				}
				oldP := ctx.ResolvePath(oldRaw)
				newP := ctx.ResolvePath(newRaw)
				if err := os.Rename(oldP, newP); err != nil {
					return throwFSError(realm, "rename", oldP, err)
				}
				return coldmoon.UndefinedValue
			}),
			"copyFile": fnVal(realm, "copyFile", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				srcRaw, errCo, ok := requireString(realm, args, 0, "src")
				if !ok {
					return errCo
				}
				dstRaw, errCo, ok := requireString(realm, args, 1, "dst")
				if !ok {
					return errCo
				}
				src := ctx.ResolvePath(srcRaw)
				dst := ctx.ResolvePath(dstRaw)
				if err := copyFileOS(src, dst); err != nil {
					return throwFSError(realm, "copyFile", src, err)
				}
				return coldmoon.UndefinedValue
			}),
			"copyDir": fnVal(realm, "copyDir", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				srcRaw, errCo, ok := requireString(realm, args, 0, "src")
				if !ok {
					return errCo
				}
				dstRaw, errCo, ok := requireString(realm, args, 1, "dst")
				if !ok {
					return errCo
				}
				src := ctx.ResolvePath(srcRaw)
				dst := ctx.ResolvePath(dstRaw)
				if err := copyDirOS(src, dst); err != nil {
					return throwFSError(realm, "copyDir", src, err)
				}
				return coldmoon.UndefinedValue
			}),
			"truncate": fnVal(realm, "truncate", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				size, errCo, ok := requireInt(realm, args, 1, "size")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				if err := os.Truncate(p, int64(size)); err != nil {
					return throwFSError(realm, "truncate", p, err)
				}
				return coldmoon.UndefinedValue
			}),
			"chmod": fnVal(realm, "chmod", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				mode, errCo, ok := requireInt(realm, args, 1, "mode")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				if err := os.Chmod(p, fs.FileMode(mode)); err != nil {
					return throwFSError(realm, "chmod", p, err)
				}
				return coldmoon.UndefinedValue
			}),
			"readDir": fnVal(realm, "readDir", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				entries, err := os.ReadDir(p)
				if err != nil {
					return throwFSError(realm, "readDir", p, err)
				}
				return dirEntriesToArray(realm, entries)
			}),
			"walk": fnVal(realm, "walk", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawRoot, errCo, ok := requireString(realm, args, 0, "root")
				if !ok {
					return errCo
				}
				root := ctx.ResolvePath(rawRoot)
				var items []coldmoon.Value
				err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
					if err != nil {
						return err
					}
					rel, _ := filepath.Rel(root, p)
					obj := newPlainObject(realm)
					setProp(obj, "path", coldmoon.NewStringValue(p))
					setProp(obj, "relPath", coldmoon.NewStringValue(filepath.ToSlash(rel)))
					setProp(obj, "name", coldmoon.NewStringValue(d.Name()))
					if d.IsDir() {
						setProp(obj, "isDir", coldmoon.TrueValue)
					} else {
						setProp(obj, "isDir", coldmoon.FalseValue)
					}
					if d.Type().IsRegular() {
						setProp(obj, "isFile", coldmoon.TrueValue)
					} else {
						setProp(obj, "isFile", coldmoon.FalseValue)
					}
					items = append(items, obj.ToValue())
					return nil
				})
				if err != nil {
					return throwFSError(realm, "walk", root, err)
				}
				return coldmoon.CreateArrayFromList(realm.Agent, items).ToValue()
			}),
			"glob": fnVal(realm, "glob", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				pattern, errCo, ok := requireString(realm, args, 0, "pattern")
				if !ok {
					return errCo
				}
				baseRaw, errCo, ok := optString(realm, args, 1, ctx.Cwd(), "baseDir")
				if !ok {
					return errCo
				}
				baseDir := ctx.ResolvePath(baseRaw)
				var matches []string
				err := filepath.WalkDir(baseDir, func(p string, d fs.DirEntry, err error) error {
					if err != nil {
						return err
					}
					rel, err := filepath.Rel(baseDir, p)
					if err != nil || rel == "." {
						return nil
					}
					if matchGlob(pattern, rel) {
						matches = append(matches, p)
					}
					return nil
				})
				if err != nil {
					return throwFSError(realm, "glob", baseDir, err)
				}
				sort.Strings(matches)
				return newStringArray(realm, matches)
			}),
			"tempDir": fnVal(realm, "tempDir", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return coldmoon.NewStringValue(os.TempDir())
			}),
			"makeTempDir": fnVal(realm, "makeTempDir", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				prefix, errCo, ok := optString(realm, args, 0, "coldmoon-*", "prefix")
				if !ok {
					return errCo
				}
				dir, err := os.MkdirTemp("", prefix)
				if err != nil {
					return throwFSError(realm, "makeTempDir", "", err)
				}
				return coldmoon.NewStringValue(dir)
			}),
			"makeTempFile": fnVal(realm, "makeTempFile", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				prefix, errCo, ok := optString(realm, args, 0, "coldmoon-*", "prefix")
				if !ok {
					return errCo
				}
				f, err := os.CreateTemp("", prefix)
				if err != nil {
					return throwFSError(realm, "makeTempFile", "", err)
				}
				name := f.Name()
				_ = f.Close()
				return coldmoon.NewStringValue(name)
			}),

			// Async operations backed by Scheduler.StartTask + EnqueuePromiseJob.
			"readTextAsync": fnVal(realm, "readTextAsync", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				return makeAsyncPromise(realm, func() (any, error) {
					return os.ReadFile(p)
				}, func(r *coldmoon.Realm, res any, err error) (coldmoon.Value, coldmoon.Value) {
					if err != nil {
						return nil, newFSError(r, "readTextAsync", p, err)
					}
					return coldmoon.NewStringValue(string(res.([]byte))), nil
				})
			}),
			"writeTextAsync": fnVal(realm, "writeTextAsync", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				text, errCo, ok := requireString(realm, args, 1, "content")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				data := []byte(text)
				return makeAsyncPromise(realm, func() (any, error) {
					return nil, os.WriteFile(p, data, 0o644)
				}, func(r *coldmoon.Realm, _ any, err error) (coldmoon.Value, coldmoon.Value) {
					if err != nil {
						return nil, newFSError(r, "writeTextAsync", p, err)
					}
					return coldmoon.UndefinedValue, nil
				})
			}),
			"readBytesAsync": fnVal(realm, "readBytesAsync", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				return makeAsyncPromise(realm, func() (any, error) {
					return os.ReadFile(p)
				}, func(r *coldmoon.Realm, res any, err error) (coldmoon.Value, coldmoon.Value) {
					if err != nil {
						return nil, newFSError(r, "readBytesAsync", p, err)
					}
					return newUint8Array(r, res.([]byte)), nil
				})
			}),
			"writeBytesAsync": fnVal(realm, "writeBytesAsync", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				data, errCo, ok := requireBytes(realm, args, 1, "data")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				return makeAsyncPromise(realm, func() (any, error) {
					return nil, os.WriteFile(p, data, 0o644)
				}, func(r *coldmoon.Realm, _ any, err error) (coldmoon.Value, coldmoon.Value) {
					if err != nil {
						return nil, newFSError(r, "writeBytesAsync", p, err)
					}
					return coldmoon.UndefinedValue, nil
				})
			}),
			"statAsync": fnVal(realm, "statAsync", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				return makeAsyncPromise(realm, func() (any, error) {
					return os.Stat(p)
				}, func(r *coldmoon.Realm, res any, err error) (coldmoon.Value, coldmoon.Value) {
					if err != nil {
						return nil, newFSError(r, "statAsync", p, err)
					}
					return fileInfoToObject(r, res.(fs.FileInfo)), nil
				})
			}),
			"readDirAsync": fnVal(realm, "readDirAsync", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				rawPath, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				p := ctx.ResolvePath(rawPath)
				return makeAsyncPromise(realm, func() (any, error) {
					return os.ReadDir(p)
				}, func(r *coldmoon.Realm, res any, err error) (coldmoon.Value, coldmoon.Value) {
					if err != nil {
						return nil, newFSError(r, "readDirAsync", p, err)
					}
					return dirEntriesToArray(r, res.([]os.DirEntry)), nil
				})
			}),
		}, coldmoon.CompletionValue{}
	}
}
