package std

import (
	"fmt"
	"os"
	goruntime "runtime"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var envExports = []string{
	"get",
	"require",
	"set",
	"unset",
	"has",
	"all",
	"expand",
	"cwd",
	"chdir",
	"homeDir",
	"tempDir",
	"configDir",
	"cacheDir",
	"executable",
	"args",
	"os",
	"arch",
	"pid",
	"ppid",
	"hostname",
	"cpus",
	"eol",
	"pathSeparator",
	"pathListSeparator",
}

func buildEnvModule(ctx *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		eol := "\n"
		if goruntime.GOOS == "windows" {
			eol = "\r\n"
		}
		return map[string]coldmoon.Value{
			"get": fnVal(realm, "get", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				key, errCo, ok := requireString(realm, args, 0, "key")
				if !ok {
					return errCo
				}
				if val, exists := ctx.LookupEnv(key); exists {
					return coldmoon.NewStringValue(val)
				}
				fallback := argAt(args, 1)
				if !isNullish(fallback) {
					return fallback
				}
				return coldmoon.UndefinedValue
			}),
			"require": fnVal(realm, "require", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				key, errCo, ok := requireString(realm, args, 0, "key")
				if !ok {
					return errCo
				}
				if val, exists := ctx.LookupEnv(key); exists {
					return coldmoon.NewStringValue(val)
				}
				return throwError(realm, fmt.Sprintf("missing required environment variable %q", key))
			}),
			"set": fnVal(realm, "set", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				key, errCo, ok := requireString(realm, args, 0, "key")
				if !ok {
					return errCo
				}
				val, errCo, ok := requireString(realm, args, 1, "value")
				if !ok {
					return errCo
				}
				ctx.SetEnv(key, val)
				return coldmoon.UndefinedValue
			}),
			"unset": fnVal(realm, "unset", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				key, errCo, ok := requireString(realm, args, 0, "key")
				if !ok {
					return errCo
				}
				ctx.UnsetEnv(key)
				return coldmoon.UndefinedValue
			}),
			"has": fnVal(realm, "has", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				key, errCo, ok := requireString(realm, args, 0, "key")
				if !ok {
					return errCo
				}
				if _, exists := ctx.LookupEnv(key); exists {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"all": fnVal(realm, "all", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				obj := newPlainObject(realm)
				for k, v := range ctx.AllEnv() {
					setProp(obj, k, coldmoon.NewStringValue(v))
				}
				return obj.ToValue()
			}),
			"expand": fnVal(realm, "expand", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "input")
				if !ok {
					return errCo
				}
				expanded := os.Expand(s, func(k string) string {
					if v, exists := ctx.LookupEnv(k); exists {
						return v
					}
					return ""
				})
				return coldmoon.NewStringValue(expanded)
			}),
			"cwd": fnVal(realm, "cwd", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return coldmoon.NewStringValue(ctx.Cwd())
			}),
			"chdir": fnVal(realm, "chdir", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				p, errCo, ok := requireString(realm, args, 0, "path")
				if !ok {
					return errCo
				}
				if err := ctx.Chdir(p); err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.UndefinedValue
			}),
			"homeDir": fnVal(realm, "homeDir", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				dir, err := os.UserHomeDir()
				if err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewStringValue(dir)
			}),
			"tempDir": fnVal(realm, "tempDir", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return coldmoon.NewStringValue(os.TempDir())
			}),
			"configDir": fnVal(realm, "configDir", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				dir, err := os.UserConfigDir()
				if err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewStringValue(dir)
			}),
			"cacheDir": fnVal(realm, "cacheDir", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				dir, err := os.UserCacheDir()
				if err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewStringValue(dir)
			}),
			"executable": fnVal(realm, "executable", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				exe, err := os.Executable()
				if err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewStringValue(exe)
			}),
			"args": fnVal(realm, "args", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return newStringArray(realm, ctx.ArgvCopy())
			}),
			"os":   coldmoon.NewStringValue(goruntime.GOOS),
			"arch": coldmoon.NewStringValue(goruntime.GOARCH),
			"pid":  coldmoon.NewNumberValue(coldmoon.JSNumber(os.Getpid())),
			"ppid": coldmoon.NewNumberValue(coldmoon.JSNumber(os.Getppid())),
			"hostname": fnVal(realm, "hostname", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				host, err := os.Hostname()
				if err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewStringValue(host)
			}),
			"cpus":              coldmoon.NewNumberValue(coldmoon.JSNumber(goruntime.NumCPU())),
			"eol":               coldmoon.NewStringValue(eol),
			"pathSeparator":     coldmoon.NewStringValue(string(os.PathSeparator)),
			"pathListSeparator": coldmoon.NewStringValue(string(os.PathListSeparator)),
		}, coldmoon.CompletionValue{}
	}
}
