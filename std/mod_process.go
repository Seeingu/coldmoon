package std

import (
	"bytes"
	"context"
	"errors"
	"os"
	"os/exec"
	goruntime "runtime"
	"sort"
	"time"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var processExports = []string{
	"argv",
	"pid",
	"ppid",
	"platform",
	"arch",
	"cwd",
	"which",
	"exec",
	"execAsync",
}

type execSpec struct {
	cmd       string
	args      []string
	cwd       string
	env       []string
	stdin     []byte
	timeoutMs float64
}

type execOutput struct {
	status int
	stdout []byte
	stderr []byte
	err    error
}

func parseExecSpec(realm *coldmoon.Realm, ctx *Context, args []coldmoon.Value) (execSpec, coldmoon.CompletionValue, bool) {
	cmd, errCo, ok := requireString(realm, args, 0, "command")
	if !ok {
		return execSpec{}, errCo, false
	}
	cmdArgs, errCo, ok := toStringSlice(realm, argAt(args, 1), "args")
	if !ok {
		return execSpec{}, errCo, false
	}
	spec := execSpec{
		cmd:  cmd,
		args: cmdArgs,
		cwd:  ctx.Cwd(),
		env:  ctx.EnvSlice(),
	}
	if opts, ok := getOptObj(argAt(args, 2)); ok {
		if cwd, has := getOptString(opts, "cwd"); has && cwd != "" {
			spec.cwd = ctx.ResolvePath(cwd)
		}
		if timeoutMs, has := getOptNumber(opts, "timeoutMs"); has && timeoutMs > 0 {
			spec.timeoutMs = timeoutMs
		}
		stdinPK := coldmoon.NewStringPropertyKey("stdin")
		if opts.HasProperty(stdinPK) && !isNullish(opts.Get(stdinPK)) {
			sv := opts.Get(stdinPK)
			if s, ok := sv.(*coldmoon.StringValue); ok {
				spec.stdin = []byte(s.Data)
			} else if b, ok := coldmoon.BytesFromValue(sv); ok {
				spec.stdin = b
			} else {
				return execSpec{}, throwTypeError(realm, "options.stdin must be a string or Uint8Array"), false
			}
		}
		envPK := coldmoon.NewStringPropertyKey("env")
		if opts.HasProperty(envPK) && !isNullish(opts.Get(envPK)) {
			envObj, ok := getOptObj(opts.Get(envPK))
			if !ok {
				return execSpec{}, throwTypeError(realm, "options.env must be an object"), false
			}
			merged := ctx.AllEnv()
			for _, key := range coldmoon.InternalOwnPropertyKeys(envObj) {
				sk, ok := key.(coldmoon.StringPropertyKey)
				if !ok {
					continue
				}
				desc := coldmoon.OrdinaryGetOwnProperty(envObj, key)
				if desc == nil || !desc.Enumerable {
					continue
				}
				val := envObj.Get(sk)
				if !isNullish(val) {
					merged[sk.Value] = formatValue(val)
				}
			}
			keys := make([]string, 0, len(merged))
			for k := range merged {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			envSlice := make([]string, len(keys))
			for i, k := range keys {
				envSlice[i] = k + "=" + merged[k]
			}
			spec.env = envSlice
		}
	}
	return spec, coldmoon.CompletionValue{}, true
}

func runExec(spec execSpec) execOutput {
	execCtx := context.Background()
	var cancel context.CancelFunc
	if spec.timeoutMs > 0 {
		execCtx, cancel = context.WithTimeout(execCtx, time.Duration(spec.timeoutMs*float64(time.Millisecond)))
		defer cancel()
	}
	c := exec.CommandContext(execCtx, spec.cmd, spec.args...)
	c.Dir = spec.cwd
	c.Env = spec.env
	if spec.stdin != nil {
		c.Stdin = bytes.NewReader(spec.stdin)
	}
	var stdout, stderr bytes.Buffer
	c.Stdout = &stdout
	c.Stderr = &stderr
	err := c.Run()
	status := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			status = exitErr.ExitCode()
			err = nil
		} else if errors.Is(execCtx.Err(), context.DeadlineExceeded) {
			err = errors.New("process timed out")
		}
	}
	return execOutput{
		status: status,
		stdout: stdout.Bytes(),
		stderr: stderr.Bytes(),
		err:    err,
	}
}

func execOutputToValue(realm *coldmoon.Realm, out execOutput) coldmoon.Value {
	obj := newPlainObject(realm)
	setProp(obj, "status", coldmoon.NewNumberValue(coldmoon.JSNumber(out.status)))
	if out.status == 0 {
		setProp(obj, "ok", coldmoon.TrueValue)
	} else {
		setProp(obj, "ok", coldmoon.FalseValue)
	}
	setProp(obj, "stdout", coldmoon.NewStringValue(string(out.stdout)))
	setProp(obj, "stderr", coldmoon.NewStringValue(string(out.stderr)))
	setProp(obj, "stdoutBytes", newUint8Array(realm, out.stdout))
	setProp(obj, "stderrBytes", newUint8Array(realm, out.stderr))
	return obj.ToValue()
}

func buildProcessModule(ctx *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		return map[string]coldmoon.Value{
			"argv":     newStringArray(realm, ctx.ArgvCopy()),
			"pid":      coldmoon.NewNumberValue(coldmoon.JSNumber(os.Getpid())),
			"ppid":     coldmoon.NewNumberValue(coldmoon.JSNumber(os.Getppid())),
			"platform": coldmoon.NewStringValue(goruntime.GOOS),
			"arch":     coldmoon.NewStringValue(goruntime.GOARCH),
			"cwd": fnVal(realm, "cwd", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return coldmoon.NewStringValue(ctx.Cwd())
			}),
			"which": fnVal(realm, "which", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				name, errCo, ok := requireString(realm, args, 0, "name")
				if !ok {
					return errCo
				}
				path, err := exec.LookPath(name)
				if err != nil {
					return coldmoon.NullValue
				}
				return coldmoon.NewStringValue(path)
			}),
			"exec": fnVal(realm, "exec", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				spec, errCo, ok := parseExecSpec(realm, ctx, args)
				if !ok {
					return errCo
				}
				out := runExec(spec)
				if out.err != nil {
					return throwError(realm, out.err.Error())
				}
				return execOutputToValue(realm, out)
			}),
			"execAsync": fnVal(realm, "execAsync", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				spec, errCo, ok := parseExecSpec(realm, ctx, args)
				if !ok {
					return errCo
				}
				return makeAsyncPromise(realm, func() (any, error) {
					out := runExec(spec)
					if out.err != nil {
						return nil, out.err
					}
					return out, nil
				}, func(r *coldmoon.Realm, res any, err error) (coldmoon.Value, coldmoon.Value) {
					if err != nil {
						return nil, newCodedError(r, "ProcessError", "EEXEC", err.Error(), nil)
					}
					return execOutputToValue(r, res.(execOutput)), nil
				})
			}),
		}, coldmoon.CompletionValue{}
	}
}
