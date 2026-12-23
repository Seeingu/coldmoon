// Package migrate rewrites standard ECMAScript source code into Coldmoon's
// modernized strict 26-keyword JavaScript subset while preserving untouched
// formatting and comments.
package migrate

import (
	"fmt"
	"strings"
)

// LooseEqualityMode controls how loose equality operators (== and !=) are
// rewritten.
type LooseEqualityMode string

const (
	// LooseEqualityHelper lowers general == and != expressions to a small
	// ECMAScript-faithful helper while specializing null/undefined and typeof
	// checks into fast strict comparisons.
	LooseEqualityHelper LooseEqualityMode = "helper"
	// LooseEqualityStrict rewrites general == and != directly to === and !==
	// without injecting a coercion helper (null/undefined checks are still
	// lowered to null || undefined comparisons).
	LooseEqualityStrict LooseEqualityMode = "strict"
)

// TypeofNullMode controls how typeof expressions are rewritten relative to
// Coldmoon's typeof null === "null" divergence.
type TypeofNullMode string

const (
	// TypeofNullCompat preserves standard JavaScript typeof null === "object"
	// semantics using a tiny helper when needed.
	TypeofNullCompat TypeofNullMode = "compat"
	// TypeofNullNative leaves typeof untouched, adopting Coldmoon's native
	// typeof null === "null" semantics.
	TypeofNullNative TypeofNullMode = "native"
)

// Options configures a single Migrate call.
type Options struct {
	SourceName    string
	LooseEquality LooseEqualityMode
	TypeofNull    TypeofNullMode
	Module        bool
}

// Position identifies a byte offset together with 1-based line and Unicode
// code-point column numbers.
type Position struct {
	Offset int `json:"offset"`
	Line   int `json:"line"`
	Column int `json:"column"`
}

// Span identifies a half-open source range.
type Span struct {
	Start Position `json:"start"`
	End   Position `json:"end"`
}

// Warning codes emitted for constructs that cannot be mechanically lowered with
// full semantic equivalence in Coldmoon.
const (
	WarnWithStatement     = "WARN_WITH_STATEMENT"
	WarnEvalCall          = "WARN_EVAL_CALL"
	WarnDynamicFunction   = "WARN_DYNAMIC_FUNCTION"
	WarnUnsupportedDelete = "WARN_UNSUPPORTED_DELETE"
)

// Warning describes a non-fatal migration caveat.
type Warning struct {
	Code       string `json:"code"`
	Message    string `json:"message"`
	Source     string `json:"source,omitempty"`
	SourceLine string `json:"sourceLine,omitempty"`
	Hint       string `json:"hint,omitempty"`
	Span       *Span  `json:"span,omitempty"`
}

// Stats counts the transformations applied to a source file.
type Stats struct {
	VarDeclarations          int      `json:"varDeclarations"`
	VarHoisted               int      `json:"varHoisted"`
	LooseEquality            int      `json:"looseEquality"`
	LooseEqualitySpecialized int      `json:"looseEqualitySpecialized"`
	DeleteOperators          int      `json:"deleteOperators"`
	InOperators              int      `json:"inOperators"`
	ForInLoops               int      `json:"forInLoops"`
	DoWhileLoops             int      `json:"doWhileLoops"`
	VoidOperators            int      `json:"voidOperators"`
	DebuggerStatements       int      `json:"debuggerStatements"`
	ArgumentsFunctions       int      `json:"argumentsFunctions"`
	TypeofCompat             int      `json:"typeofCompat"`
	FunctionReturnThis       int      `json:"functionReturnThis"`
	ProtoLiterals            int      `json:"protoLiterals"`
	OctalLiterals            int      `json:"octalLiterals"`
	OctalStringEscapes       int      `json:"octalStringEscapes"`
	DuplicateParams          int      `json:"duplicateParams"`
	HelpersInjected          []string `json:"helpersInjected,omitempty"`
}

// Add accumulates other's counts into s.
func (s *Stats) Add(other Stats) {
	s.VarDeclarations += other.VarDeclarations
	s.VarHoisted += other.VarHoisted
	s.LooseEquality += other.LooseEquality
	s.LooseEqualitySpecialized += other.LooseEqualitySpecialized
	s.DeleteOperators += other.DeleteOperators
	s.InOperators += other.InOperators
	s.ForInLoops += other.ForInLoops
	s.DoWhileLoops += other.DoWhileLoops
	s.VoidOperators += other.VoidOperators
	s.DebuggerStatements += other.DebuggerStatements
	s.ArgumentsFunctions += other.ArgumentsFunctions
	s.TypeofCompat += other.TypeofCompat
	s.FunctionReturnThis += other.FunctionReturnThis
	s.ProtoLiterals += other.ProtoLiterals
	s.OctalLiterals += other.OctalLiterals
	s.OctalStringEscapes += other.OctalStringEscapes
	s.DuplicateParams += other.DuplicateParams
}

// Result holds the migrated source text and diagnostics produced by Migrate.
type Result struct {
	Code     string    `json:"code"`
	Changed  bool      `json:"changed"`
	Stats    Stats     `json:"stats"`
	Warnings []Warning `json:"warnings,omitempty"`
}

// ParseError reports a syntax error encountered while parsing standard JS input.
type ParseError struct {
	Message    string
	Source     string
	SourceLine string
	Span       Span
}

func (e *ParseError) Error() string {
	if e.Source != "" {
		return fmt.Sprintf("%s:%d:%d: SyntaxError: %s", e.Source, e.Span.Start.Line, e.Span.Start.Column, e.Message)
	}
	return fmt.Sprintf("%d:%d: SyntaxError: %s", e.Span.Start.Line, e.Span.Start.Column, e.Message)
}

func normalizeOptions(opts Options) Options {
	if opts.LooseEquality == "" {
		opts.LooseEquality = LooseEqualityHelper
	}
	if opts.TypeofNull == "" {
		opts.TypeofNull = TypeofNullCompat
	}
	return opts
}

// Migrate parses and rewrites standard JS source code into Coldmoon's strict
// modernized subset.
func Migrate(source string, opts Options) (*Result, error) {
	opts = normalizeOptions(opts)
	parser := newParser(source, opts.SourceName, opts.Module)
	prog, err := parser.parseProgram()
	if err != nil {
		return nil, err
	}
	an := newAnalyzer(source, opts, parser.hasStrictDirective)
	an.analyze(prog)
	rw := newRewriter(source, opts, an, parser)
	code := rw.rewrite(prog)
	return &Result{
		Code:     code,
		Changed:  code != source,
		Stats:    rw.stats,
		Warnings: an.warnings,
	}, nil
}

func spanForOffsets(source string, start, end int) (Span, string) {
	if start < 0 {
		start = 0
	}
	if start > len(source) {
		start = len(source)
	}
	if end < start {
		end = start
	}
	if end > len(source) {
		end = len(source)
	}
	sPos, line := byteOffsetPosition(source, start)
	ePos, _ := byteOffsetPosition(source, end)
	return Span{Start: sPos, End: ePos}, line
}

func byteOffsetPosition(source string, offset int) (Position, string) {
	line, col, lineStart := 1, 1, 0
	for i := 0; i < offset && i < len(source); {
		b := source[i]
		if b == '\r' {
			line++
			col = 1
			i++
			if i < offset && i < len(source) && source[i] == '\n' {
				i++
			}
			lineStart = i
			continue
		}
		if b == '\n' {
			line++
			col = 1
			i++
			lineStart = i
			continue
		}
		if b == 0xe2 && i+2 < len(source) && source[i+1] == 0x80 && (source[i+2] == 0xa8 || source[i+2] == 0xa9) {
			line++
			col = 1
			i += 3
			lineStart = i
			continue
		}
		if b < 0x80 {
			col++
			i++
		} else {
			// Advance one UTF-8 rune.
			rLen := 1
			for i+rLen < len(source) && (source[i+rLen]&0xc0) == 0x80 {
				rLen++
			}
			col++
			i += rLen
		}
	}
	lineEnd := lineStart
	for lineEnd < len(source) {
		b := source[lineEnd]
		if b == '\r' || b == '\n' {
			break
		}
		if b == 0xe2 && lineEnd+2 < len(source) && source[lineEnd+1] == 0x80 && (source[lineEnd+2] == 0xa8 || source[lineEnd+2] == 0xa9) {
			break
		}
		lineEnd++
	}
	return Position{Offset: offset, Line: line, Column: col}, source[lineStart:lineEnd]
}

func isASCIIIdentStart(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || b == '_' || b == '$'
}

func isASCIIIdentPart(b byte) bool {
	return isASCIIIdentStart(b) || (b >= '0' && b <= '9')
}

func isJSQuote(b byte) bool {
	return b == '\'' || b == '"'
}

func unquoteSimpleString(raw string) (string, bool) {
	if len(raw) < 2 {
		return "", false
	}
	quote := raw[0]
	if !isJSQuote(quote) || raw[len(raw)-1] != quote {
		return "", false
	}
	var out strings.Builder
	for i := 1; i < len(raw)-1; i++ {
		ch := raw[i]
		if ch == '\\' {
			if i+1 >= len(raw)-1 {
				return "", false
			}
			i++
			switch raw[i] {
			case 'n':
				out.WriteByte('\n')
			case 'r':
				out.WriteByte('\r')
			case 't':
				out.WriteByte('\t')
			case '\\', '\'', '"':
				out.WriteByte(raw[i])
			default:
				return "", false
			}
			continue
		}
		out.WriteByte(ch)
	}
	return out.String(), true
}
