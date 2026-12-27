package std

import (
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var pathExports = []string{
	"sep",
	"delimiter",
	"join",
	"resolve",
	"clean",
	"normalize",
	"dirname",
	"basename",
	"extname",
	"stem",
	"parse",
	"format",
	"relative",
	"isAbsolute",
	"split",
	"toPosix",
	"fromPosix",
	"match",
	"posix",
}

func buildPathModule(ctx *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		joinFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			parts := make([]string, len(args))
			for i := range args {
				s, errCo, ok := requireString(realm, args, i, "path segment")
				if !ok {
					return errCo
				}
				parts[i] = s
			}
			return coldmoon.NewStringValue(filepath.Join(parts...))
		}
		resolveFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			resolved := ctx.Cwd()
			for i := range args {
				seg, errCo, ok := requireString(realm, args, i, "path segment")
				if !ok {
					return errCo
				}
				if filepath.IsAbs(seg) {
					resolved = filepath.Clean(seg)
				} else {
					resolved = filepath.Join(resolved, seg)
				}
			}
			if abs, err := filepath.Abs(resolved); err == nil {
				resolved = abs
			}
			return coldmoon.NewStringValue(filepath.Clean(resolved))
		}
		cleanFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			return coldmoon.NewStringValue(filepath.Clean(p))
		}
		dirnameFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			return coldmoon.NewStringValue(filepath.Dir(p))
		}
		basenameFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			suffix, errCo, ok := optString(realm, args, 1, "", "suffix")
			if !ok {
				return errCo
			}
			base := filepath.Base(p)
			if suffix != "" {
				base = strings.TrimSuffix(base, suffix)
			}
			return coldmoon.NewStringValue(base)
		}
		extnameFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			return coldmoon.NewStringValue(filepath.Ext(p))
		}
		stemFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			base := filepath.Base(p)
			ext := filepath.Ext(base)
			if ext == base {
				return coldmoon.NewStringValue(base)
			}
			return coldmoon.NewStringValue(strings.TrimSuffix(base, ext))
		}
		parseFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			root := ""
			if filepath.IsAbs(p) {
				vol := filepath.VolumeName(p)
				root = vol + string(os.PathSeparator)
			} else if vol := filepath.VolumeName(p); vol != "" {
				root = vol
			}
			base := filepath.Base(p)
			ext := filepath.Ext(base)
			name := strings.TrimSuffix(base, ext)
			dir := filepath.Dir(p)
			if p == "" {
				base = ""
				ext = ""
				name = ""
				dir = ""
			}
			obj := newPlainObject(realm)
			setProp(obj, "root", coldmoon.NewStringValue(root))
			setProp(obj, "dir", coldmoon.NewStringValue(dir))
			setProp(obj, "base", coldmoon.NewStringValue(base))
			setProp(obj, "ext", coldmoon.NewStringValue(ext))
			setProp(obj, "name", coldmoon.NewStringValue(name))
			return obj.ToValue()
		}
		formatFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			obj, ok := getOptObj(argAt(args, 0))
			if !ok {
				return throwTypeError(realm, "pathObject must be an object")
			}
			dir, _ := getOptString(obj, "dir")
			root, _ := getOptString(obj, "root")
			base, _ := getOptString(obj, "base")
			name, _ := getOptString(obj, "name")
			ext, _ := getOptString(obj, "ext")
			if base == "" {
				base = name + ext
			}
			if dir != "" {
				return coldmoon.NewStringValue(filepath.Join(dir, base))
			}
			if root != "" {
				return coldmoon.NewStringValue(filepath.Join(root, base))
			}
			return coldmoon.NewStringValue(base)
		}
		relativeFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			from, errCo, ok := requireString(realm, args, 0, "from")
			if !ok {
				return errCo
			}
			to, errCo, ok := requireString(realm, args, 1, "to")
			if !ok {
				return errCo
			}
			rel, err := filepath.Rel(from, to)
			if err != nil {
				return throwError(realm, err.Error())
			}
			return coldmoon.NewStringValue(rel)
		}
		isAbsFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			if filepath.IsAbs(p) {
				return coldmoon.TrueValue
			}
			return coldmoon.FalseValue
		}
		splitFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			dir, file := filepath.Split(p)
			return newStringArray(realm, []string{dir, file})
		}
		toPosixFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			return coldmoon.NewStringValue(filepath.ToSlash(p))
		}
		fromPosixFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			return coldmoon.NewStringValue(filepath.FromSlash(p))
		}
		matchFn := func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			pattern, errCo, ok := requireString(realm, args, 0, "pattern")
			if !ok {
				return errCo
			}
			name, errCo, ok := requireString(realm, args, 1, "name")
			if !ok {
				return errCo
			}
			matched, err := filepath.Match(pattern, name)
			if err != nil {
				return throwError(realm, err.Error())
			}
			if matched {
				return coldmoon.TrueValue
			}
			return coldmoon.FalseValue
		}

		// POSIX sub-object.
		posixObj := newPlainObject(realm)
		setReadonlyProp(posixObj, "sep", coldmoon.NewStringValue("/"))
		setMethod(realm, posixObj, "join", 0, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			parts := make([]string, len(args))
			for i := range args {
				s, errCo, ok := requireString(realm, args, i, "path segment")
				if !ok {
					return errCo
				}
				parts[i] = s
			}
			return coldmoon.NewStringValue(path.Join(parts...))
		})
		setMethod(realm, posixObj, "clean", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			return coldmoon.NewStringValue(path.Clean(p))
		})
		setMethod(realm, posixObj, "dirname", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			return coldmoon.NewStringValue(path.Dir(p))
		})
		setMethod(realm, posixObj, "basename", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			suffix, errCo, ok := optString(realm, args, 1, "", "suffix")
			if !ok {
				return errCo
			}
			base := path.Base(p)
			if suffix != "" {
				base = strings.TrimSuffix(base, suffix)
			}
			return coldmoon.NewStringValue(base)
		})
		setMethod(realm, posixObj, "extname", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			return coldmoon.NewStringValue(path.Ext(p))
		})
		setMethod(realm, posixObj, "relative", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			from, errCo, ok := requireString(realm, args, 0, "from")
			if !ok {
				return errCo
			}
			to, errCo, ok := requireString(realm, args, 1, "to")
			if !ok {
				return errCo
			}
			rel, err := filepath.Rel(filepath.FromSlash(from), filepath.FromSlash(to))
			if err != nil {
				return throwError(realm, err.Error())
			}
			return coldmoon.NewStringValue(filepath.ToSlash(rel))
		})
		setMethod(realm, posixObj, "isAbsolute", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			p, errCo, ok := requireString(realm, args, 0, "path")
			if !ok {
				return errCo
			}
			if path.IsAbs(p) {
				return coldmoon.TrueValue
			}
			return coldmoon.FalseValue
		})

		return map[string]coldmoon.Value{
			"sep":        coldmoon.NewStringValue(string(os.PathSeparator)),
			"delimiter":  coldmoon.NewStringValue(string(os.PathListSeparator)),
			"join":       fnVal(realm, "join", 0, joinFn),
			"resolve":    fnVal(realm, "resolve", 0, resolveFn),
			"clean":      fnVal(realm, "clean", 1, cleanFn),
			"normalize":  fnVal(realm, "normalize", 1, cleanFn),
			"dirname":    fnVal(realm, "dirname", 1, dirnameFn),
			"basename":   fnVal(realm, "basename", 2, basenameFn),
			"extname":    fnVal(realm, "extname", 1, extnameFn),
			"stem":       fnVal(realm, "stem", 1, stemFn),
			"parse":      fnVal(realm, "parse", 1, parseFn),
			"format":     fnVal(realm, "format", 1, formatFn),
			"relative":   fnVal(realm, "relative", 2, relativeFn),
			"isAbsolute": fnVal(realm, "isAbsolute", 1, isAbsFn),
			"split":      fnVal(realm, "split", 1, splitFn),
			"toPosix":    fnVal(realm, "toPosix", 1, toPosixFn),
			"fromPosix":  fnVal(realm, "fromPosix", 1, fromPosixFn),
			"match":      fnVal(realm, "match", 2, matchFn),
			"posix":      posixObj.ToValue(),
		}, coldmoon.CompletionValue{}
	}
}
