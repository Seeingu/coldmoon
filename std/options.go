package std

import (
	"bufio"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// Capabilities controls which host-facing `std:*` modules a Realm may load.
// The 14 pure modules are always enabled regardless of Capabilities.
type Capabilities struct {
	FS      bool
	Env     bool
	IO      bool
	Time    bool
	Process bool
	HTTP    bool
}

// FullCapabilities enables every host-capability `std:*` module.
func FullCapabilities() Capabilities {
	return Capabilities{
		FS:      true,
		Env:     true,
		IO:      true,
		Time:    true,
		Process: true,
		HTTP:    true,
	}
}

// PureCapabilities disables all host-capability `std:*` modules so only the
// 14 pure, sandbox-safe modules can be imported.
func PureCapabilities() Capabilities {
	return Capabilities{}
}

func (c Capabilities) allowed(name string) bool {
	switch name {
	case "fs":
		return c.FS
	case "env":
		return c.Env
	case "io":
		return c.IO
	case "time":
		return c.Time
	case "process":
		return c.Process
	case "http":
		return c.HTTP
	default:
		return false
	}
}

// Options configures host resources and capabilities for one std.ModuleLoader.
type Options struct {
	Stdin        io.Reader
	Stdout       io.Writer
	Stderr       io.Writer
	Argv         []string
	Cwd          string
	Env          map[string]string
	Capabilities Capabilities
	HTTPClient   *http.Client
}

// DefaultOptions returns options wired to the current OS process streams,
// arguments, working directory, environment, and full capabilities.
func DefaultOptions() Options {
	cwd, err := os.Getwd()
	if err != nil {
		cwd = "."
	}
	return Options{
		Stdin:        os.Stdin,
		Stdout:       os.Stdout,
		Stderr:       os.Stderr,
		Argv:         append([]string(nil), os.Args...),
		Cwd:          cwd,
		Capabilities: FullCapabilities(),
	}
}

// Context holds isolated per-loader host state so std:env, std:fs, std:io,
// std:process, and std:time never mutate process-global os.Chdir or os.Setenv.
type Context struct {
	mu             sync.RWMutex
	cwd            string
	useIsolatedEnv bool
	baseEnv        map[string]string
	envSet         map[string]string
	envUnset       map[string]bool

	stdinMu     sync.Mutex
	rawStdin    io.Reader
	stdinReader *bufio.Reader

	stdoutMu sync.Mutex
	stdout   io.Writer
	stderr   io.Writer

	argv       []string
	caps       Capabilities
	httpClient *http.Client
	startTime  time.Time
}

func newContext(opts Options) *Context {
	cwd := opts.Cwd
	if cwd == "" {
		if wd, err := os.Getwd(); err == nil {
			cwd = wd
		} else {
			cwd = "."
		}
	}
	if abs, err := filepath.Abs(cwd); err == nil {
		cwd = abs
	}

	stdout := opts.Stdout
	if stdout == nil {
		stdout = io.Discard
	}
	stderr := opts.Stderr
	if stderr == nil {
		stderr = io.Discard
	}
	stdin := opts.Stdin
	if stdin == nil {
		stdin = strings.NewReader("")
	}

	var baseEnv map[string]string
	useIsolated := opts.Env != nil
	if useIsolated {
		baseEnv = make(map[string]string, len(opts.Env))
		for k, v := range opts.Env {
			baseEnv[k] = v
		}
	}

	client := opts.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}

	return &Context{
		cwd:            cwd,
		useIsolatedEnv: useIsolated,
		baseEnv:        baseEnv,
		envSet:         make(map[string]string),
		envUnset:       make(map[string]bool),
		rawStdin:       stdin,
		stdinReader:    bufio.NewReader(stdin),
		stdout:         stdout,
		stderr:         stderr,
		argv:           append([]string(nil), opts.Argv...),
		caps:           opts.Capabilities,
		httpClient:     client,
		startTime:      time.Now(),
	}
}

// Cwd returns the context's isolated working directory.
func (c *Context) Cwd() string {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.cwd
}

// Chdir updates the context's working directory after verifying it exists and
// is a directory. It never mutates the OS process working directory.
func (c *Context) Chdir(p string) error {
	target := c.ResolvePath(p)
	info, err := os.Stat(target)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("not a directory: %s", target)
	}
	c.mu.Lock()
	c.cwd = target
	c.mu.Unlock()
	return nil
}

// ResolvePath resolves a potentially relative path against the context's Cwd.
func (c *Context) ResolvePath(p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	c.mu.RLock()
	cwd := c.cwd
	c.mu.RUnlock()
	return filepath.Clean(filepath.Join(cwd, p))
}

// LookupEnv reads an environment variable from the context overlay (or OS env
// when Options.Env was nil).
func (c *Context) LookupEnv(key string) (string, bool) {
	c.mu.RLock()
	if c.envUnset[key] {
		c.mu.RUnlock()
		return "", false
	}
	if v, ok := c.envSet[key]; ok {
		c.mu.RUnlock()
		return v, true
	}
	useIsolated := c.useIsolatedEnv
	var val string
	var ok bool
	if useIsolated {
		val, ok = c.baseEnv[key]
	}
	c.mu.RUnlock()
	if useIsolated {
		return val, ok
	}
	return os.LookupEnv(key)
}

// SetEnv sets an environment variable in the context's isolated overlay.
func (c *Context) SetEnv(key, value string) {
	c.mu.Lock()
	delete(c.envUnset, key)
	c.envSet[key] = value
	c.mu.Unlock()
}

// UnsetEnv removes an environment variable in the context's isolated overlay.
func (c *Context) UnsetEnv(key string) {
	c.mu.Lock()
	delete(c.envSet, key)
	c.envUnset[key] = true
	c.mu.Unlock()
}

// AllEnv returns a merged snapshot of the context's environment variables.
func (c *Context) AllEnv() map[string]string {
	c.mu.RLock()
	useIsolated := c.useIsolatedEnv
	out := make(map[string]string)
	if useIsolated {
		for k, v := range c.baseEnv {
			out[k] = v
		}
	}
	unset := make(map[string]bool, len(c.envUnset))
	for k, v := range c.envUnset {
		unset[k] = v
	}
	overrides := make(map[string]string, len(c.envSet))
	for k, v := range c.envSet {
		overrides[k] = v
	}
	c.mu.RUnlock()

	if !useIsolated {
		for _, entry := range os.Environ() {
			if k, v, ok := strings.Cut(entry, "="); ok {
				out[k] = v
			}
		}
	}
	for k := range unset {
		delete(out, k)
	}
	for k, v := range overrides {
		out[k] = v
	}
	return out
}

// EnvSlice returns the context's environment as sorted "KEY=VALUE" entries.
func (c *Context) EnvSlice() []string {
	all := c.AllEnv()
	keys := make([]string, 0, len(all))
	for k := range all {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = k + "=" + all[k]
	}
	return out
}

// WriteStdout writes bytes to the context's stdout writer.
func (c *Context) WriteStdout(data []byte) (int, error) {
	c.stdoutMu.Lock()
	defer c.stdoutMu.Unlock()
	return c.stdout.Write(data)
}

// WriteStderr writes bytes to the context's stderr writer.
func (c *Context) WriteStderr(data []byte) (int, error) {
	c.stdoutMu.Lock()
	defer c.stdoutMu.Unlock()
	return c.stderr.Write(data)
}

// ArgvCopy returns a copy of the configured argv slice.
func (c *Context) ArgvCopy() []string {
	return append([]string(nil), c.argv...)
}
