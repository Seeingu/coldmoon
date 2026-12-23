package migrate

import (
	"fmt"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

type tokKind int

const (
	tokEOF tokKind = iota
	tokIdent
	tokPrivateIdent
	tokNumber
	tokBigInt
	tokString
	tokRegExp
	tokTemplateNoSub
	tokTemplateHead
	tokTemplateMiddle
	tokTemplateTail

	// Punctuators
	tokLBrace        // {
	tokRBrace        // }
	tokLParen        // (
	tokRParen        // )
	tokLBracket      // [
	tokRBracket      // ]
	tokDot           // .
	tokEllipsis      // ...
	tokSemicolon     // ;
	tokComma         // ,
	tokColon         // :
	tokQuestion      // ?
	tokQuestionDot   // ?.
	tokNullish       // ??
	tokNullishAssign // ??=
	tokArrow         // =>
	tokAssign        // =
	tokEq            // ==
	tokNeq           // !=
	tokStrictEq      // ===
	tokStrictNeq     // !==
	tokLt            // <
	tokLte           // <=
	tokGt            // >
	tokGte           // >=
	tokLShift        // <<
	tokRShift        // >>
	tokURShift       // >>>
	tokLShiftAssign  // <<=
	tokRShiftAssign  // >>=
	tokURShiftAssign // >>>=
	tokPlus          // +
	tokPlusPlus      // ++
	tokPlusAssign    // +=
	tokMinus         // -
	tokMinusMinus    // --
	tokMinusAssign   // -=
	tokStar          // *
	tokStarAssign    // *=
	tokExp           // **
	tokExpAssign     // **=
	tokSlash         // /
	tokSlashAssign   // /=
	tokPercent       // %
	tokPercentAssign // %=
	tokAmp           // &
	tokAmpAssign     // &=
	tokAnd           // &&
	tokAndAssign     // &&=
	tokPipe          // |
	tokPipeAssign    // |=
	tokOr            // ||
	tokOrAssign      // ||=
	tokCaret         // ^
	tokCaretAssign   // ^=
	tokBang          // !
	tokTilde         // ~

	// Keywords
	tokBreak
	tokCase
	tokCatch
	tokClass
	tokConst
	tokContinue
	tokDebugger
	tokDefault
	tokDelete
	tokDo
	tokElse
	tokEnum
	tokExport
	tokExtends
	tokFalse
	tokFinally
	tokFor
	tokFunction
	tokIf
	tokImport
	tokIn
	tokInstanceof
	tokNew
	tokNull
	tokReturn
	tokSuper
	tokSwitch
	tokThis
	tokThrow
	tokTrue
	tokTry
	tokTypeof
	tokVar
	tokVoid
	tokWhile
	tokWith
	tokYield
	tokAwait
)

var jsKeywords = map[string]tokKind{
	"break":      tokBreak,
	"case":       tokCase,
	"catch":      tokCatch,
	"class":      tokClass,
	"const":      tokConst,
	"continue":   tokContinue,
	"debugger":   tokDebugger,
	"default":    tokDefault,
	"delete":     tokDelete,
	"do":         tokDo,
	"else":       tokElse,
	"enum":       tokEnum,
	"export":     tokExport,
	"extends":    tokExtends,
	"false":      tokFalse,
	"finally":    tokFinally,
	"for":        tokFor,
	"function":   tokFunction,
	"if":         tokIf,
	"import":     tokImport,
	"in":         tokIn,
	"instanceof": tokInstanceof,
	"new":        tokNew,
	"null":       tokNull,
	"return":     tokReturn,
	"super":      tokSuper,
	"switch":     tokSwitch,
	"this":       tokThis,
	"throw":      tokThrow,
	"true":       tokTrue,
	"try":        tokTry,
	"typeof":     tokTypeof,
	"var":        tokVar,
	"void":       tokVoid,
	"while":      tokWhile,
	"with":       tokWith,
	"yield":      tokYield,
	"await":      tokAwait,
}

func (k tokKind) isKeyword() bool {
	return k >= tokBreak && k <= tokAwait
}

type token struct {
	kind                 tokKind
	start                int
	end                  int
	raw                  string
	normalized           string
	octalEscapeCount     int
	octalLiteral         bool
	lineTerminatorBefore bool
}

type lexState struct {
	pos            int
	templateBraces []int
	tok            token
}

type lexer struct {
	src            string
	sourceName     string
	pos            int
	shebangEnd     int
	templateBraces []int
}

func newLexer(src, sourceName string) *lexer {
	l := &lexer{
		src:        src,
		sourceName: sourceName,
	}
	if strings.HasPrefix(src, "#!") {
		end := strings.IndexAny(src, "\r\n")
		if end < 0 {
			end = len(src)
		} else if src[end] == '\r' && end+1 < len(src) && src[end+1] == '\n' {
			end += 2
		} else {
			end++
		}
		l.pos = end
		l.shebangEnd = end
	}
	return l
}

func (l *lexer) save(cur token) lexState {
	var braces []int
	if len(l.templateBraces) > 0 {
		braces = make([]int, len(l.templateBraces))
		copy(braces, l.templateBraces)
	}
	return lexState{
		pos:            l.pos,
		templateBraces: braces,
		tok:            cur,
	}
}

func (l *lexer) restore(st lexState) {
	l.pos = st.pos
	l.templateBraces = st.templateBraces
}

func (l *lexer) parseErr(start, end int, msg string) *ParseError {
	sp, line := spanForOffsets(l.src, start, end)
	return &ParseError{
		Message:    msg,
		Source:     l.sourceName,
		SourceLine: line,
		Span:       sp,
	}
}

func (l *lexer) skipWhitespaceAndComments() bool {
	sawNewline := false
	src := l.src
	n := len(src)
	for l.pos < n {
		b := src[l.pos]
		switch b {
		case ' ', '\t', '\v', '\f':
			l.pos++
		case '\n':
			sawNewline = true
			l.pos++
		case '\r':
			sawNewline = true
			l.pos++
			if l.pos < n && src[l.pos] == '\n' {
				l.pos++
			}
		case '/':
			if l.pos+1 < n && src[l.pos+1] == '/' {
				l.pos += 2
				for l.pos < n {
					c := src[l.pos]
					if c == '\n' || c == '\r' {
						break
					}
					if c == 0xe2 && l.pos+2 < n && src[l.pos+1] == 0x80 && (src[l.pos+2] == 0xa8 || src[l.pos+2] == 0xa9) {
						break
					}
					l.pos++
				}
				continue
			}
			if l.pos+1 < n && src[l.pos+1] == '*' {
				l.pos += 2
				closed := false
				for l.pos < n {
					c := src[l.pos]
					if c == '*' && l.pos+1 < n && src[l.pos+1] == '/' {
						l.pos += 2
						closed = true
						break
					}
					if c == '\n' || c == '\r' {
						sawNewline = true
					} else if c == 0xe2 && l.pos+2 < n && src[l.pos+1] == 0x80 && (src[l.pos+2] == 0xa8 || src[l.pos+2] == 0xa9) {
						sawNewline = true
						l.pos += 2
					}
					l.pos++
				}
				if !closed {
					return sawNewline
				}
				continue
			}
			return sawNewline
		default:
			if b < 0x80 {
				return sawNewline
			}
			r, size := utf8.DecodeRuneInString(src[l.pos:])
			if r == '\u2028' || r == '\u2029' {
				sawNewline = true
				l.pos += size
				continue
			}
			if unicode.IsSpace(r) || r == '\ufeff' {
				l.pos += size
				continue
			}
			return sawNewline
		}
	}
	return sawNewline
}

func (l *lexer) next() (token, error) {
	nl := l.skipWhitespaceAndComments()
	src := l.src
	n := len(src)
	if l.pos >= n {
		return token{kind: tokEOF, start: n, end: n, lineTerminatorBefore: nl}, nil
	}
	start := l.pos
	b := src[l.pos]

	switch b {
	case '{':
		l.pos++
		if len(l.templateBraces) > 0 {
			l.templateBraces[len(l.templateBraces)-1]++
		}
		return token{kind: tokLBrace, start: start, end: l.pos, raw: "{", lineTerminatorBefore: nl}, nil
	case '}':
		if len(l.templateBraces) > 0 {
			top := len(l.templateBraces) - 1
			if l.templateBraces[top] == 0 {
				return l.scanTemplateCont(start, nl)
			}
			l.templateBraces[top]--
		}
		l.pos++
		return token{kind: tokRBrace, start: start, end: l.pos, raw: "}", lineTerminatorBefore: nl}, nil
	case '(':
		l.pos++
		return token{kind: tokLParen, start: start, end: l.pos, raw: "(", lineTerminatorBefore: nl}, nil
	case ')':
		l.pos++
		return token{kind: tokRParen, start: start, end: l.pos, raw: ")", lineTerminatorBefore: nl}, nil
	case '[':
		l.pos++
		return token{kind: tokLBracket, start: start, end: l.pos, raw: "[", lineTerminatorBefore: nl}, nil
	case ']':
		l.pos++
		return token{kind: tokRBracket, start: start, end: l.pos, raw: "]", lineTerminatorBefore: nl}, nil
	case ';':
		l.pos++
		return token{kind: tokSemicolon, start: start, end: l.pos, raw: ";", lineTerminatorBefore: nl}, nil
	case ',':
		l.pos++
		return token{kind: tokComma, start: start, end: l.pos, raw: ",", lineTerminatorBefore: nl}, nil
	case ':':
		l.pos++
		return token{kind: tokColon, start: start, end: l.pos, raw: ":", lineTerminatorBefore: nl}, nil
	case '~':
		l.pos++
		return token{kind: tokTilde, start: start, end: l.pos, raw: "~", lineTerminatorBefore: nl}, nil
	case '.':
		if l.pos+1 < n && src[l.pos+1] >= '0' && src[l.pos+1] <= '9' {
			return l.scanNumber(start, nl)
		}
		if l.pos+2 < n && src[l.pos+1] == '.' && src[l.pos+2] == '.' {
			l.pos += 3
			return token{kind: tokEllipsis, start: start, end: l.pos, raw: "...", lineTerminatorBefore: nl}, nil
		}
		l.pos++
		return token{kind: tokDot, start: start, end: l.pos, raw: ".", lineTerminatorBefore: nl}, nil
	case '?':
		l.pos++
		if l.pos < n && src[l.pos] == '.' && !(l.pos+1 < n && src[l.pos+1] >= '0' && src[l.pos+1] <= '9') {
			l.pos++
			return token{kind: tokQuestionDot, start: start, end: l.pos, raw: "?.", lineTerminatorBefore: nl}, nil
		}
		if l.pos < n && src[l.pos] == '?' {
			l.pos++
			if l.pos < n && src[l.pos] == '=' {
				l.pos++
				return token{kind: tokNullishAssign, start: start, end: l.pos, raw: "??=", lineTerminatorBefore: nl}, nil
			}
			return token{kind: tokNullish, start: start, end: l.pos, raw: "??", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokQuestion, start: start, end: l.pos, raw: "?", lineTerminatorBefore: nl}, nil
	case '=':
		l.pos++
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			if l.pos < n && src[l.pos] == '=' {
				l.pos++
				return token{kind: tokStrictEq, start: start, end: l.pos, raw: "===", lineTerminatorBefore: nl}, nil
			}
			return token{kind: tokEq, start: start, end: l.pos, raw: "==", lineTerminatorBefore: nl}, nil
		}
		if l.pos < n && src[l.pos] == '>' {
			l.pos++
			return token{kind: tokArrow, start: start, end: l.pos, raw: "=>", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokAssign, start: start, end: l.pos, raw: "=", lineTerminatorBefore: nl}, nil
	case '!':
		l.pos++
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			if l.pos < n && src[l.pos] == '=' {
				l.pos++
				return token{kind: tokStrictNeq, start: start, end: l.pos, raw: "!==", lineTerminatorBefore: nl}, nil
			}
			return token{kind: tokNeq, start: start, end: l.pos, raw: "!=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokBang, start: start, end: l.pos, raw: "!", lineTerminatorBefore: nl}, nil
	case '<':
		l.pos++
		if l.pos < n && src[l.pos] == '<' {
			l.pos++
			if l.pos < n && src[l.pos] == '=' {
				l.pos++
				return token{kind: tokLShiftAssign, start: start, end: l.pos, raw: "<<=", lineTerminatorBefore: nl}, nil
			}
			return token{kind: tokLShift, start: start, end: l.pos, raw: "<<", lineTerminatorBefore: nl}, nil
		}
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			return token{kind: tokLte, start: start, end: l.pos, raw: "<=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokLt, start: start, end: l.pos, raw: "<", lineTerminatorBefore: nl}, nil
	case '>':
		l.pos++
		if l.pos < n && src[l.pos] == '>' {
			l.pos++
			if l.pos < n && src[l.pos] == '>' {
				l.pos++
				if l.pos < n && src[l.pos] == '=' {
					l.pos++
					return token{kind: tokURShiftAssign, start: start, end: l.pos, raw: ">>>=", lineTerminatorBefore: nl}, nil
				}
				return token{kind: tokURShift, start: start, end: l.pos, raw: ">>>", lineTerminatorBefore: nl}, nil
			}
			if l.pos < n && src[l.pos] == '=' {
				l.pos++
				return token{kind: tokRShiftAssign, start: start, end: l.pos, raw: ">>=", lineTerminatorBefore: nl}, nil
			}
			return token{kind: tokRShift, start: start, end: l.pos, raw: ">>", lineTerminatorBefore: nl}, nil
		}
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			return token{kind: tokGte, start: start, end: l.pos, raw: ">=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokGt, start: start, end: l.pos, raw: ">", lineTerminatorBefore: nl}, nil
	case '+':
		l.pos++
		if l.pos < n && src[l.pos] == '+' {
			l.pos++
			return token{kind: tokPlusPlus, start: start, end: l.pos, raw: "++", lineTerminatorBefore: nl}, nil
		}
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			return token{kind: tokPlusAssign, start: start, end: l.pos, raw: "+=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokPlus, start: start, end: l.pos, raw: "+", lineTerminatorBefore: nl}, nil
	case '-':
		l.pos++
		if l.pos < n && src[l.pos] == '-' {
			l.pos++
			return token{kind: tokMinusMinus, start: start, end: l.pos, raw: "--", lineTerminatorBefore: nl}, nil
		}
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			return token{kind: tokMinusAssign, start: start, end: l.pos, raw: "-=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokMinus, start: start, end: l.pos, raw: "-", lineTerminatorBefore: nl}, nil
	case '*':
		l.pos++
		if l.pos < n && src[l.pos] == '*' {
			l.pos++
			if l.pos < n && src[l.pos] == '=' {
				l.pos++
				return token{kind: tokExpAssign, start: start, end: l.pos, raw: "**=", lineTerminatorBefore: nl}, nil
			}
			return token{kind: tokExp, start: start, end: l.pos, raw: "**", lineTerminatorBefore: nl}, nil
		}
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			return token{kind: tokStarAssign, start: start, end: l.pos, raw: "*=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokStar, start: start, end: l.pos, raw: "*", lineTerminatorBefore: nl}, nil
	case '/':
		l.pos++
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			return token{kind: tokSlashAssign, start: start, end: l.pos, raw: "/=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokSlash, start: start, end: l.pos, raw: "/", lineTerminatorBefore: nl}, nil
	case '%':
		l.pos++
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			return token{kind: tokPercentAssign, start: start, end: l.pos, raw: "%=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokPercent, start: start, end: l.pos, raw: "%", lineTerminatorBefore: nl}, nil
	case '&':
		l.pos++
		if l.pos < n && src[l.pos] == '&' {
			l.pos++
			if l.pos < n && src[l.pos] == '=' {
				l.pos++
				return token{kind: tokAndAssign, start: start, end: l.pos, raw: "&&=", lineTerminatorBefore: nl}, nil
			}
			return token{kind: tokAnd, start: start, end: l.pos, raw: "&&", lineTerminatorBefore: nl}, nil
		}
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			return token{kind: tokAmpAssign, start: start, end: l.pos, raw: "&=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokAmp, start: start, end: l.pos, raw: "&", lineTerminatorBefore: nl}, nil
	case '|':
		l.pos++
		if l.pos < n && src[l.pos] == '|' {
			l.pos++
			if l.pos < n && src[l.pos] == '=' {
				l.pos++
				return token{kind: tokOrAssign, start: start, end: l.pos, raw: "||=", lineTerminatorBefore: nl}, nil
			}
			return token{kind: tokOr, start: start, end: l.pos, raw: "||", lineTerminatorBefore: nl}, nil
		}
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			return token{kind: tokPipeAssign, start: start, end: l.pos, raw: "|=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokPipe, start: start, end: l.pos, raw: "|", lineTerminatorBefore: nl}, nil
	case '^':
		l.pos++
		if l.pos < n && src[l.pos] == '=' {
			l.pos++
			return token{kind: tokCaretAssign, start: start, end: l.pos, raw: "^=", lineTerminatorBefore: nl}, nil
		}
		return token{kind: tokCaret, start: start, end: l.pos, raw: "^", lineTerminatorBefore: nl}, nil
	case '\'', '"':
		return l.scanString(start, nl)
	case '`':
		return l.scanTemplateHead(start, nl)
	case '#':
		l.pos++
		if l.pos >= n || !l.isIdentStartAt(l.pos) {
			return token{}, l.parseErr(start, l.pos, "private identifier requires a name")
		}
		l.advanceIdentParts()
		raw := src[start:l.pos]
		return token{kind: tokPrivateIdent, start: start, end: l.pos, raw: raw, lineTerminatorBefore: nl}, nil
	default:
		if b >= '0' && b <= '9' {
			return l.scanNumber(start, nl)
		}
		if l.isIdentStartAt(l.pos) {
			return l.scanIdent(start, nl)
		}
		r, size := utf8.DecodeRuneInString(src[l.pos:])
		return token{}, l.parseErr(start, start+size, fmt.Sprintf("unexpected character %q", r))
	}
}

// readRegExp rescans a '/' or '/=' token starting at tok.start as a regex literal.
func (l *lexer) readRegExp(tok token) (token, error) {
	src := l.src
	n := len(src)
	pos := tok.start + 1
	inClass := false
	closed := false
	for pos < n {
		c := src[pos]
		if c == '\n' || c == '\r' || (c == 0xe2 && pos+2 < n && src[pos+1] == 0x80 && (src[pos+2] == 0xa8 || src[pos+2] == 0xa9)) {
			return token{}, l.parseErr(tok.start, pos, "unterminated regular expression literal")
		}
		if c == '\\' {
			pos++
			if pos >= n {
				return token{}, l.parseErr(tok.start, pos, "unterminated regular expression escape")
			}
			nc := src[pos]
			if nc == '\n' || nc == '\r' {
				return token{}, l.parseErr(tok.start, pos, "unterminated regular expression escape")
			}
			_, size := utf8.DecodeRuneInString(src[pos:])
			pos += size
			continue
		}
		if c == '[' {
			inClass = true
		} else if c == ']' {
			inClass = false
		} else if c == '/' && !inClass {
			pos++
			closed = true
			break
		}
		pos++
	}
	if !closed {
		return token{}, l.parseErr(tok.start, pos, "unterminated regular expression literal")
	}
	for pos < n && isASCIIIdentPart(src[pos]) {
		pos++
	}
	l.pos = pos
	return token{
		kind:                 tokRegExp,
		start:                tok.start,
		end:                  pos,
		raw:                  src[tok.start:pos],
		lineTerminatorBefore: tok.lineTerminatorBefore,
	}, nil
}

func (l *lexer) scanString(start int, nl bool) (token, error) {
	src := l.src
	n := len(src)
	quote := src[start]
	l.pos = start + 1
	var norm strings.Builder
	octalCount := 0
	for l.pos < n {
		c := src[l.pos]
		if c == quote {
			l.pos++
			raw := src[start:l.pos]
			if octalCount > 0 {
				norm.WriteByte(quote)
				return token{
					kind:                 tokString,
					start:                start,
					end:                  l.pos,
					raw:                  raw,
					normalized:           norm.String(),
					octalEscapeCount:     octalCount,
					lineTerminatorBefore: nl,
				}, nil
			}
			return token{kind: tokString, start: start, end: l.pos, raw: raw, lineTerminatorBefore: nl}, nil
		}
		if c == '\n' || c == '\r' {
			return token{}, l.parseErr(start, l.pos, "unterminated string literal")
		}
		if c == '\\' {
			escStart := l.pos
			l.pos++
			if l.pos >= n {
				return token{}, l.parseErr(start, l.pos, "unterminated string escape")
			}
			nc := src[l.pos]
			if nc >= '0' && nc <= '7' {
				isLegacy := nc != '0' || (l.pos+1 < n && src[l.pos+1] >= '0' && src[l.pos+1] <= '9')
				if isLegacy {
					if octalCount == 0 {
						norm.WriteString(src[start:escStart])
					}
					octalCount++
					if nc == '0' && l.pos+1 < n && (src[l.pos+1] == '8' || src[l.pos+1] == '9') {
						norm.WriteString(`\x00`)
						l.pos++
						continue
					}
					val := int(nc - '0')
					l.pos++
					if l.pos < n && src[l.pos] >= '0' && src[l.pos] <= '7' {
						val = val*8 + int(src[l.pos]-'0')
						l.pos++
						if nc <= '3' && l.pos < n && src[l.pos] >= '0' && src[l.pos] <= '7' {
							val = val*8 + int(src[l.pos]-'0')
							l.pos++
						}
					}
					fmt.Fprintf(&norm, `\x%02x`, val)
					continue
				}
			} else if nc == '8' || nc == '9' {
				if octalCount == 0 {
					norm.WriteString(src[start:escStart])
				}
				octalCount++
				norm.WriteByte(nc)
				l.pos++
				continue
			}
			if nc == '\r' {
				l.pos++
				if l.pos < n && src[l.pos] == '\n' {
					l.pos++
				}
				if octalCount > 0 {
					norm.WriteString(src[escStart:l.pos])
				}
				continue
			}
			_, size := utf8.DecodeRuneInString(src[l.pos:])
			l.pos += size
			if octalCount > 0 {
				norm.WriteString(src[escStart:l.pos])
			}
			continue
		}
		if octalCount > 0 {
			norm.WriteByte(c)
		}
		l.pos++
	}
	return token{}, l.parseErr(start, l.pos, "unterminated string literal")
}

func (l *lexer) scanTemplateHead(start int, nl bool) (token, error) {
	l.pos = start + 1
	return l.scanTemplateBody(start, nl, tokTemplateNoSub, tokTemplateHead)
}

func (l *lexer) scanTemplateCont(start int, nl bool) (token, error) {
	l.pos = start + 1
	l.templateBraces = l.templateBraces[:len(l.templateBraces)-1]
	return l.scanTemplateBody(start, nl, tokTemplateTail, tokTemplateMiddle)
}

func (l *lexer) scanTemplateBody(start int, nl bool, endKind, midKind tokKind) (token, error) {
	src := l.src
	n := len(src)
	for l.pos < n {
		c := src[l.pos]
		if c == '\\' {
			l.pos++
			if l.pos >= n {
				return token{}, l.parseErr(start, l.pos, "unterminated template escape")
			}
			if src[l.pos] == '\r' {
				l.pos++
				if l.pos < n && src[l.pos] == '\n' {
					l.pos++
				}
				continue
			}
			_, size := utf8.DecodeRuneInString(src[l.pos:])
			l.pos += size
			continue
		}
		if c == '`' {
			l.pos++
			return token{kind: endKind, start: start, end: l.pos, raw: src[start:l.pos], lineTerminatorBefore: nl}, nil
		}
		if c == '$' && l.pos+1 < n && src[l.pos+1] == '{' {
			l.pos += 2
			l.templateBraces = append(l.templateBraces, 0)
			return token{kind: midKind, start: start, end: l.pos, raw: src[start:l.pos], lineTerminatorBefore: nl}, nil
		}
		l.pos++
	}
	return token{}, l.parseErr(start, l.pos, "unterminated template literal")
}

func (l *lexer) scanNumber(start int, nl bool) (token, error) {
	src := l.src
	n := len(src)
	isBigInt := false
	octalLit := false
	var normalized string

	if src[l.pos] == '0' && l.pos+1 < n {
		next := src[l.pos+1]
		switch next {
		case 'x', 'X':
			l.pos += 2
			for l.pos < n && isHexOrSep(src[l.pos]) {
				l.pos++
			}
			if l.pos < n && src[l.pos] == 'n' {
				isBigInt = true
				l.pos++
			}
		case 'b', 'B':
			l.pos += 2
			for l.pos < n && (src[l.pos] == '0' || src[l.pos] == '1' || src[l.pos] == '_') {
				l.pos++
			}
			if l.pos < n && src[l.pos] == 'n' {
				isBigInt = true
				l.pos++
			}
		case 'o', 'O':
			l.pos += 2
			for l.pos < n && ((src[l.pos] >= '0' && src[l.pos] <= '7') || src[l.pos] == '_') {
				l.pos++
			}
			if l.pos < n && src[l.pos] == 'n' {
				isBigInt = true
				l.pos++
			}
		default:
			if next >= '0' && next <= '9' {
				// Legacy octal literal (if all digits 0-7 and no '.' / 'e' / 'E')
				// or non-octal decimal literal (e.g. 08, 09).
				l.pos++
				allOctal := true
				for l.pos < n && src[l.pos] >= '0' && src[l.pos] <= '9' {
					if src[l.pos] > '7' {
						allOctal = false
					}
					l.pos++
				}
				if l.pos < n && (src[l.pos] == '.' || src[l.pos] == 'e' || src[l.pos] == 'E') {
					allOctal = false
					l.scanFractionAndExp()
				}
				raw := src[start:l.pos]
				octalLit = true
				if allOctal {
					normalized = "0o" + raw[1:]
				} else {
					trimmed := strings.TrimLeft(raw, "0")
					if trimmed == "" || trimmed[0] == '.' {
						trimmed = "0" + trimmed
					}
					normalized = trimmed
				}
			} else {
				l.pos++
				isBigInt = l.scanDecimalTail()
			}
		}
	} else {
		l.scanDecimalDigits()
		isBigInt = l.scanDecimalTail()
	}

	raw := src[start:l.pos]
	kind := tokNumber
	if isBigInt {
		kind = tokBigInt
	}
	return token{
		kind:                 kind,
		start:                start,
		end:                  l.pos,
		raw:                  raw,
		normalized:           normalized,
		octalLiteral:         octalLit,
		lineTerminatorBefore: nl,
	}, nil
}

func (l *lexer) scanDecimalDigits() {
	src := l.src
	n := len(src)
	for l.pos < n && ((src[l.pos] >= '0' && src[l.pos] <= '9') || src[l.pos] == '_') {
		l.pos++
	}
}

func (l *lexer) scanDecimalTail() bool {
	src := l.src
	n := len(src)
	hadDotOrExp := l.scanFractionAndExp()
	if !hadDotOrExp && l.pos < n && src[l.pos] == 'n' {
		l.pos++
		return true
	}
	return false
}

func (l *lexer) scanFractionAndExp() bool {
	src := l.src
	n := len(src)
	had := false
	if l.pos < n && src[l.pos] == '.' {
		had = true
		l.pos++
		l.scanDecimalDigits()
	}
	if l.pos < n && (src[l.pos] == 'e' || src[l.pos] == 'E') {
		had = true
		l.pos++
		if l.pos < n && (src[l.pos] == '+' || src[l.pos] == '-') {
			l.pos++
		}
		l.scanDecimalDigits()
	}
	return had
}

func isHexOrSep(b byte) bool {
	return (b >= '0' && b <= '9') || (b >= 'a' && b <= 'f') || (b >= 'A' && b <= 'F') || b == '_'
}

func (l *lexer) isIdentStartAt(pos int) bool {
	src := l.src
	if pos >= len(src) {
		return false
	}
	b := src[pos]
	if isASCIIIdentStart(b) {
		return true
	}
	if b == '\\' && pos+1 < len(src) && src[pos+1] == 'u' {
		return true
	}
	if b >= 0x80 {
		r, _ := utf8.DecodeRuneInString(src[pos:])
		return unicode.IsLetter(r)
	}
	return false
}

func (l *lexer) advanceIdentParts() {
	src := l.src
	n := len(src)
	for l.pos < n {
		b := src[l.pos]
		if isASCIIIdentPart(b) {
			l.pos++
			continue
		}
		if b == '\\' && l.pos+1 < n && src[l.pos+1] == 'u' {
			l.pos += 2
			if l.pos < n && src[l.pos] == '{' {
				l.pos++
				for l.pos < n && src[l.pos] != '}' {
					l.pos++
				}
				if l.pos < n && src[l.pos] == '}' {
					l.pos++
				}
			} else {
				for range 4 {
					if l.pos < n {
						l.pos++
					}
				}
			}
			continue
		}
		if b >= 0x80 {
			r, size := utf8.DecodeRuneInString(src[l.pos:])
			if unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.Is(unicode.Mn, r) || unicode.Is(unicode.Mc, r) || unicode.Is(unicode.Pc, r) || r == '\u200c' || r == '\u200d' {
				l.pos += size
				continue
			}
		}
		break
	}
}

func (l *lexer) scanIdent(start int, nl bool) (token, error) {
	l.advanceIdentParts()
	raw := l.src[start:l.pos]
	if kw, ok := jsKeywords[raw]; ok {
		return token{kind: kw, start: start, end: l.pos, raw: raw, lineTerminatorBefore: nl}, nil
	}
	return token{kind: tokIdent, start: start, end: l.pos, raw: raw, lineTerminatorBefore: nl}, nil
}

func isValidSimpleIdentName(s string) bool {
	if s == "" || !isASCIIIdentStart(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		if !isASCIIIdentPart(s[i]) {
			return false
		}
	}
	return true
}

func strconvQuotePropName(name string) string {
	return strconv.Quote(name)
}
