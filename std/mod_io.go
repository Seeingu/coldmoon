package std

import (
	"bytes"
	"io"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var ioExports = []string{
	"print",
	"println",
	"eprint",
	"eprintln",
	"printf",
	"eprintf",
	"readStdinText",
	"readStdinBytes",
	"readStdinLines",
	"readLine",
	"Buffer",
}

func joinFormattedArgs(args []coldmoon.Value) string {
	parts := make([]string, len(args))
	for i, a := range args {
		parts[i] = formatValue(a)
	}
	return strings.Join(parts, " ")
}

func buildIOModule(ctx *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		bufferCtor := coldmoon.NewBuiltinConstructor(realm, "Buffer", 1, func(_ coldmoon.Value, args []coldmoon.Value, newTarget coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
			if newTarget == nil {
				return throwTypeError(realm, "Buffer constructor must be called with new")
			}
			var buf bytes.Buffer
			if len(args) > 0 && !isNullish(args[0]) {
				b, errCo, ok := requireBytesOrString(realm, args, 0, "initial")
				if !ok {
					return errCo
				}
				buf.Write(b)
			}
			obj := newPlainObject(realm)
			setMethod(realm, obj, "write", 1, func(_ coldmoon.Value, wArgs []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				b, errCo, ok := requireBytesOrString(realm, wArgs, 0, "data")
				if !ok {
					return errCo
				}
				n, _ := buf.Write(b)
				return coldmoon.NewNumberValue(coldmoon.JSNumber(n))
			})
			setMethod(realm, obj, "writeString", 1, func(_ coldmoon.Value, wArgs []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, wArgs, 0, "text")
				if !ok {
					return errCo
				}
				n, _ := buf.WriteString(s)
				return coldmoon.NewNumberValue(coldmoon.JSNumber(n))
			})
			setMethod(realm, obj, "read", 1, func(_ coldmoon.Value, rArgs []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				n, errCo, ok := requireInt(realm, rArgs, 0, "count")
				if !ok {
					return errCo
				}
				if n <= 0 {
					return newUint8Array(realm, nil)
				}
				tmp := make([]byte, n)
				readN, err := buf.Read(tmp)
				if err == io.EOF || readN == 0 {
					return newUint8Array(realm, nil)
				}
				return newUint8Array(realm, tmp[:readN])
			})
			setMethod(realm, obj, "readAll", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				data := append([]byte(nil), buf.Bytes()...)
				buf.Reset()
				return newUint8Array(realm, data)
			})
			setMethod(realm, obj, "bytes", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return newUint8Array(realm, buf.Bytes())
			})
			setMethod(realm, obj, "toString", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return coldmoon.NewStringValue(buf.String())
			})
			setMethod(realm, obj, "len", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return coldmoon.NewNumberValue(coldmoon.JSNumber(buf.Len()))
			})
			setMethod(realm, obj, "reset", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				buf.Reset()
				return coldmoon.UndefinedValue
			})
			return obj.ToValue()
		})

		return map[string]coldmoon.Value{
			"print": fnVal(realm, "print", 0, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				_, _ = ctx.WriteStdout([]byte(joinFormattedArgs(args)))
				return coldmoon.UndefinedValue
			}),
			"println": fnVal(realm, "println", 0, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				_, _ = ctx.WriteStdout([]byte(joinFormattedArgs(args) + "\n"))
				return coldmoon.UndefinedValue
			}),
			"eprint": fnVal(realm, "eprint", 0, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				_, _ = ctx.WriteStderr([]byte(joinFormattedArgs(args)))
				return coldmoon.UndefinedValue
			}),
			"eprintln": fnVal(realm, "eprintln", 0, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				_, _ = ctx.WriteStderr([]byte(joinFormattedArgs(args) + "\n"))
				return coldmoon.UndefinedValue
			}),
			"printf": fnVal(realm, "printf", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				tmpl, errCo, ok := requireString(realm, args, 0, "format")
				if !ok {
					return errCo
				}
				_, _ = ctx.WriteStdout([]byte(sprintfImpl(realm, tmpl, args[1:])))
				return coldmoon.UndefinedValue
			}),
			"eprintf": fnVal(realm, "eprintf", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				tmpl, errCo, ok := requireString(realm, args, 0, "format")
				if !ok {
					return errCo
				}
				_, _ = ctx.WriteStderr([]byte(sprintfImpl(realm, tmpl, args[1:])))
				return coldmoon.UndefinedValue
			}),
			"readStdinText": fnVal(realm, "readStdinText", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				ctx.stdinMu.Lock()
				data, err := io.ReadAll(ctx.stdinReader)
				ctx.stdinMu.Unlock()
				if err != nil {
					return throwError(realm, err.Error())
				}
				return coldmoon.NewStringValue(string(data))
			}),
			"readStdinBytes": fnVal(realm, "readStdinBytes", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				ctx.stdinMu.Lock()
				data, err := io.ReadAll(ctx.stdinReader)
				ctx.stdinMu.Unlock()
				if err != nil {
					return throwError(realm, err.Error())
				}
				return newUint8Array(realm, data)
			}),
			"readStdinLines": fnVal(realm, "readStdinLines", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				ctx.stdinMu.Lock()
				data, err := io.ReadAll(ctx.stdinReader)
				ctx.stdinMu.Unlock()
				if err != nil {
					return throwError(realm, err.Error())
				}
				s := string(data)
				if s == "" {
					return newStringArray(realm, nil)
				}
				s = strings.ReplaceAll(s, "\r\n", "\n")
				s = strings.ReplaceAll(s, "\r", "\n")
				lines := strings.Split(s, "\n")
				if lines[len(lines)-1] == "" {
					lines = lines[:len(lines)-1]
				}
				return newStringArray(realm, lines)
			}),
			"readLine": fnVal(realm, "readLine", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				ctx.stdinMu.Lock()
				line, err := ctx.stdinReader.ReadString('\n')
				ctx.stdinMu.Unlock()
				if err == io.EOF && line == "" {
					return coldmoon.NullValue
				}
				if err != nil && err != io.EOF {
					return throwError(realm, err.Error())
				}
				line = strings.TrimSuffix(line, "\n")
				line = strings.TrimSuffix(line, "\r")
				return coldmoon.NewStringValue(line)
			}),
			"Buffer": bufferCtor.ToValue(),
		}, coldmoon.CompletionValue{}
	}
}
