package coldmoon

import (
	"fmt"
	"strings"
)

type parseFailure struct {
	message    string
	start      int
	end        int
	incomplete bool
	committed  bool
	sourceName string
	sourceText string
}

func (f *parseFailure) Error() string { return f.message }

// SourceKind selects whether a Source is parsed as a script or an ES module.
type SourceKind uint8

const (
	SourceScript SourceKind = iota
	SourceModule
)

// SyntaxMode selects the language syntax and static type checking profile.
type SyntaxMode uint8

const (
	SyntaxJS SyntaxMode = iota
	SyntaxTS
)

// SyntaxModeForPath derives the recommended SyntaxMode from a file path
// extension. Coldmoon uses a single zero-config TypeScript profile for .ts,
// .mts, and .d.ts files, and modernized JavaScript for all other paths.
func SyntaxModeForPath(path string) SyntaxMode {
	lower := strings.ToLower(path)
	if strings.HasSuffix(lower, ".ts") || strings.HasSuffix(lower, ".mts") {
		return SyntaxTS
	}
	return SyntaxJS
}

// Source is a complete source input together with its host context.
type Source struct {
	Text string
	// Name is the display name used in diagnostics and parser context.
	Name string
	// BaseDir supplies the host context for resolving relative module imports.
	BaseDir string
	Kind    SourceKind
	Syntax  SyntaxMode
}

// DiagnosticCategory classifies failures at the safe execution seam.
type DiagnosticCategory string

const (
	DiagnosticSyntax  DiagnosticCategory = "syntax"
	DiagnosticType    DiagnosticCategory = "type"
	DiagnosticLink    DiagnosticCategory = "link"
	DiagnosticRuntime DiagnosticCategory = "runtime"
)

// Position identifies a Unicode code-point offset and its 1-based line and
// column in a Source.
type Position struct {
	Offset int
	Line   int
	Column int
}

// SourceSpan identifies a half-open range in a Source.
type SourceSpan struct {
	Start Position
	End   Position
}

// Diagnostic is a stable, non-panicking representation of an expected syntax,
// static type, link, or runtime failure.
type Diagnostic struct {
	Category   DiagnosticCategory
	ErrorName  string
	Message    string
	SourceName string
	SourceLine string
	Span       *SourceSpan
	Incomplete bool
	Thrown     Value
	Cause      error
}

func (d *Diagnostic) Error() string {
	if d == nil {
		return ""
	}
	if d.ErrorName == "" {
		return d.Message
	}
	if d.Message == "" {
		return d.ErrorName
	}
	return d.ErrorName + ": " + d.Message
}

func (d *Diagnostic) Unwrap() error {
	if d == nil {
		return nil
	}
	return d.Cause
}

// CheckSource parses source and, for TypeScript sources, runs Coldmoon's
// built-in static type checker without executing user code. For JavaScript
// sources, it parses only the entry point without loading module dependencies.
// It returns the first diagnostic when checking fails.
func CheckSource(source Source, realm *Realm) error {
	diags := CheckSourceDiagnostics(source, realm)
	if len(diags) == 0 {
		return nil
	}
	return diags[0]
}

// CheckSourceDiagnostics parses source and, for TypeScript sources, runs
// Coldmoon's built-in static type checker without executing user code,
// returning all collected diagnostics. Syntax failures return a single
// diagnostic; internal invariant panics continue to surface unchanged.
func CheckSourceDiagnostics(source Source, realm *Realm) (diagnostics []*Diagnostic) {
	defer func() {
		if recovered := recover(); recovered != nil {
			failure, ok := recovered.(*parseFailure)
			if !ok {
				panic(recovered)
			}
			diagnostics = []*Diagnostic{syntaxDiagnostic(source, failure)}
		}
	}()
	script, module := parseSource(source, realm)
	if source.Syntax == SyntaxTS {
		if script != nil {
			diags, _ := checkTypeScriptScriptAll(source, script, realm)
			return diags
		} else if module != nil {
			return checkTypeScriptModuleAll(source, module, realm)
		}
	}
	return nil
}

// EvaluateSource parses and executes a fresh source, translating expected
// language failures into Diagnostic while allowing implementation panics to
// surface. Module sources evaluated here are temporary and are never cached by
// their diagnostic Name.
func EvaluateSource(source Source, realm *Realm) (value Value, err error) {
	return evaluateSource(source, "", realm)
}

// EvaluateSourceWithModuleIdentity parses and executes source using the
// host-canonical identity supplied for a module entry. The identity must match
// ModuleLoader.Resolve when an import can cycle back to this entry. A cache hit
// reuses the Realm-local record without parsing source.Text again. Script
// sources and empty identities retain EvaluateSource's temporary semantics.
func EvaluateSourceWithModuleIdentity(source Source, moduleIdentity string, realm *Realm) (value Value, err error) {
	return evaluateSource(source, moduleIdentity, realm)
}

// evaluateSource owns the shared parser, execution, diagnostic, and scheduler
// boundary; moduleIdentity is kept separate so Source.Name remains display-only.
func evaluateSource(source Source, moduleIdentity string, realm *Realm) (value Value, err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			expectedFailure := false
			switch recovered := recovered.(type) {
			case *parseFailure:
				value = nil
				err = syntaxDiagnostic(source, recovered)
				expectedFailure = true
			case Value:
				// A synchronous source failure takes precedence over a later
				// asynchronous failure encountered while draining scheduled work.
				if err == nil {
					value = nil
					err = thrownDiagnostic(DiagnosticRuntime, source, recovered, nil)
				}
				expectedFailure = true
			default:
				panic(recovered)
			}
			if expectedFailure && realm != nil {
				// Expected failures still cross the same scheduler boundary as a
				// normal completion. An invariant panic from the drain remains fatal.
				realm.Agent.Scheduler.drainUntilIdle()
			}
		}
	}()

	if source.Kind == SourceModule {
		if module := realm.Agent.ModuleGraph.cachedSource(realm, moduleIdentity); module != nil {
			return evaluateModuleRecord(source, realm, module)
		}
	}
	script, module := parseSource(source, realm)
	if script != nil {
		var checkedEnv *tsTypeEnv
		if source.Syntax == SyntaxTS {
			var typeDiag *Diagnostic
			typeDiag, checkedEnv = checkTypeScriptScript(source, script, realm)
			if typeDiag != nil {
				if realm != nil {
					realm.Agent.Scheduler.drainUntilIdle()
				}
				return nil, typeDiag
			}
		}
		result := script.evaluateCompletion()
		if result.IsAbrupt() {
			thrown := result.Error()
			if thrown == nil {
				thrown = result.Data()
			}
			value = nil
			err = thrownDiagnostic(DiagnosticRuntime, source, thrown, nil)
		} else {
			value = result.Data()
			if source.Syntax == SyntaxTS && realm != nil && checkedEnv != nil {
				if realm.tsSession == nil {
					realm.tsSession = newTSTypeSession()
				}
				realm.tsSession.env = checkedEnv
			}
		}
		if scheduledFailure := realm.Agent.Scheduler.drainUntilIdle(); err == nil && scheduledFailure != nil {
			value = nil
			err = thrownDiagnostic(DiagnosticRuntime, source, scheduledFailure, nil)
		}
		return value, err
	}

	if source.Syntax == SyntaxTS {
		if typeDiag := checkTypeScriptModule(source, module, realm); typeDiag != nil {
			if realm != nil {
				realm.Agent.Scheduler.drainUntilIdle()
			}
			return nil, typeDiag
		}
	}

	module = realm.Agent.ModuleGraph.cacheSource(realm, moduleIdentity, module)
	return evaluateModuleRecord(source, realm, module)
}

func evaluateModuleRecord(source Source, realm *Realm, module *SourceTextModule) (value Value, err error) {
	var scheduledFailure Value
	drain := func() {
		failure := realm.Agent.Scheduler.drainUntilIdle()
		if scheduledFailure == nil {
			scheduledFailure = failure
		}
	}

	loaded := module.LoadRequestedModules()
	if loaded.PromiseState == PromiseStatePending {
		drain()
	}
	if loaded.PromiseState == PromiseStateRejected {
		err = thrownDiagnostic(DiagnosticLink, source, loaded.PromiseResult, nil)
	}
	if loaded.PromiseState != PromiseStateFulfilled && err == nil {
		panic("module loading did not settle")
	}

	if err == nil {
		if thrown := module.Link(); thrown != nil {
			err = thrownDiagnostic(DiagnosticLink, source, thrown, nil)
		}
	}
	if err == nil {
		evaluated := module.Evaluate()
		drain()
		switch evaluated.PromiseState {
		case PromiseStateFulfilled:
			value = UndefinedValue
		case PromiseStateRejected:
			err = thrownDiagnostic(DiagnosticRuntime, source, evaluated.PromiseResult, nil)
		default:
			panic("module evaluation did not settle")
		}
	}

	// Loading and evaluation may already have drained the scheduler. The final
	// pass is intentionally unconditional so link and early failure paths obey
	// the same return boundary without duplicating cleanup at every branch.
	drain()
	if err == nil && scheduledFailure != nil {
		value = nil
		err = thrownDiagnostic(DiagnosticRuntime, source, scheduledFailure, nil)
	}
	return value, err
}

func parseSource(source Source, realm *Realm) (*ScriptRecord, *SourceTextModule) {
	hostDefined := HostDefined{
		FileName: source.Name,
		BaseDir:  source.BaseDir,
		Syntax:   source.Syntax,
	}
	switch source.Kind {
	case SourceScript:
		return parseScript(source.Text, realm, &hostDefined, ParserContext{
			FileName:    source.Name,
			BaseDir:     source.BaseDir,
			Syntax:      source.Syntax,
			RetainTypes: source.Syntax == SyntaxTS,
		}), nil
	case SourceModule:
		return nil, ParseModule(source.Text, realm, hostDefined)
	default:
		panic(fmt.Sprintf("unknown source kind %d", source.Kind))
	}
}

func syntaxDiagnostic(source Source, failure *parseFailure) *Diagnostic {
	if failure.sourceName != "" {
		source.Name = failure.sourceName
		source.Text = failure.sourceText
	}
	start, end := failure.start, failure.end
	if end < start {
		end = start
	}
	startPosition, sourceLine := sourcePosition(source.Text, start)
	endPosition, _ := sourcePosition(source.Text, end)
	return &Diagnostic{
		Category:   DiagnosticSyntax,
		ErrorName:  "SyntaxError",
		Message:    failure.message,
		SourceName: source.Name,
		SourceLine: sourceLine,
		Span: &SourceSpan{
			Start: startPosition,
			End:   endPosition,
		},
		Incomplete: failure.incomplete,
	}
}

func thrownDiagnostic(category DiagnosticCategory, source Source, thrown Value, cause error) *Diagnostic {
	diagnostic := &Diagnostic{
		Category:   category,
		ErrorName:  "Uncaught",
		SourceName: source.Name,
		Thrown:     thrown,
		Cause:      cause,
	}
	if thrown == nil {
		diagnostic.Message = "unknown exception"
		return diagnostic
	}
	if object, ok := thrown.GetObject(); ok {
		if exception, ok := object.(*ErrorObject); ok {
			if diagnostic.Cause == nil {
				diagnostic.Cause = exception.hostCause
			}
			diagnostic.ErrorName = exception.Name
			if diagnostic.ErrorName == "" {
				diagnostic.ErrorName = "Error"
			}
			diagnostic.Message = exception.Message
			return diagnostic
		}
	}
	diagnostic.Message = thrown.String()
	return diagnostic
}

func sourcePosition(text string, offset int) (Position, string) {
	runes := []rune(text)
	if offset < 0 {
		offset = 0
	}
	if offset > len(runes) {
		offset = len(runes)
	}

	line, column, lineStart := 1, 1, 0
	for index := 0; index < offset; index++ {
		switch runes[index] {
		case '\r':
			line++
			column = 1
			lineStart = index + 1
			if index+1 < offset && runes[index+1] == '\n' {
				index++
				lineStart = index + 1
			}
		case '\n', '\u2028', '\u2029':
			line++
			column = 1
			lineStart = index + 1
		default:
			column++
		}
	}

	lineEnd := lineStart
	for lineEnd < len(runes) && !strings.ContainsRune("\r\n\u2028\u2029", runes[lineEnd]) {
		lineEnd++
	}
	return Position{Offset: offset, Line: line, Column: column}, string(runes[lineStart:lineEnd])
}
