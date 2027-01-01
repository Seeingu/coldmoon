package coldmoon

import (
	"math/big"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// ASCII character class bitmask for O(1) byte-level lexing without slice scans.
const (
	ccWS         uint8 = 1 << 0
	ccNL         uint8 = 1 << 1
	ccDigit      uint8 = 1 << 2
	ccHex        uint8 = 1 << 3
	ccIdentStart uint8 = 1 << 4
	ccIdentPart  uint8 = 1 << 5
)

var asciiTable = func() [256]uint8 {
	var t [256]uint8
	for _, b := range []byte{' ', '\t', '\v', '\f'} {
		t[b] |= ccWS
	}
	t['\n'] |= ccNL
	t['\r'] |= ccNL
	for b := byte('0'); b <= '9'; b++ {
		t[b] |= ccDigit | ccHex | ccIdentPart
	}
	for b := byte('a'); b <= 'f'; b++ {
		t[b] |= ccHex
	}
	for b := byte('A'); b <= 'F'; b++ {
		t[b] |= ccHex
	}
	for b := byte('a'); b <= 'z'; b++ {
		t[b] |= ccIdentStart | ccIdentPart
	}
	for b := byte('A'); b <= 'Z'; b++ {
		t[b] |= ccIdentStart | ccIdentPart
	}
	t['_'] |= ccIdentStart | ccIdentPart
	t['$'] |= ccIdentStart | ccIdentPart
	return t
}()

func isIdentStartRune(r rune) bool {
	if r < 128 {
		return asciiTable[r]&ccIdentStart != 0
	}
	return unicode.IsLetter(r)
}

func isIdentPartRune(r rune) bool {
	if r < 128 {
		return asciiTable[r]&ccIdentPart != 0
	}
	return unicode.IsLetter(r) || unicode.IsDigit(r)
}

func isLineTerminatorRune(r rune) bool {
	return r == '\n' || r == '\r' || r == '\u2028' || r == '\u2029'
}

func isWhitespaceRune(r rune) bool {
	if r < 128 {
		return asciiTable[r]&ccWS != 0
	}
	switch r {
	case '\u00A0', '\uFEFF', '\u1680', '\u180E',
		'\u2000', '\u2001', '\u2002', '\u2003', '\u2004', '\u2005',
		'\u2006', '\u2007', '\u2008', '\u2009', '\u200A',
		'\u202F', '\u205F', '\u3000', '\u200B', '\u200C', '\u200D', '\u2060':
		return true
	}
	return false
}

type Token struct {
	Type       TokenType
	Value      string
	Line       int
	StartIndex int // 1-based? No: 0-based Unicode code-point offset (matches tsSpan & sourcePosition)
	EndIndex   int // 0-based exclusive Unicode code-point offset
	startByte  int
	endByte    int
}

type cachedState struct {
	byteIdx       int
	runeIdx       int
	line          int
	previousToken Token
	currentToken  Token
	nextToken     Token
	isTemplate    bool
}

type Tokenizer struct {
	src           string
	byteLen       int
	byteIdx       int
	runeIdx       int
	line          int
	PreviousToken Token
	CurrentToken  Token
	NextToken     Token
	cachedStates  stack[*cachedState]
	isTemplate    bool
	sourceName    string
	isASCII       bool
}

func (t *Tokenizer) parseFailure(message string) *parseFailure {
	start := t.runeIdx
	end := start
	incomplete := t.atEnd()
	if !incomplete {
		end++
	}
	return &parseFailure{
		message:    message,
		start:      start,
		end:        end,
		incomplete: incomplete,
		sourceName: t.sourceName,
		sourceText: t.src,
	}
}

func (t *Tokenizer) currentParseFailure(message string) *parseFailure {
	token := t.CurrentToken
	return &parseFailure{
		message:    message,
		start:      token.StartIndex,
		end:        token.EndIndex,
		incomplete: token.Type == TEOF,
		sourceName: t.sourceName,
		sourceText: t.src,
	}
}

func NewTokenizer(sourceText string) *Tokenizer {
	return newTokenizer(sourceText, "")
}

func newTokenizer(sourceText string, sourceName string) *Tokenizer {
	ascii := true
	for i := 0; i < len(sourceText); i++ {
		if sourceText[i] >= utf8.RuneSelf {
			ascii = false
			break
		}
	}
	tokenizer := &Tokenizer{
		src:        sourceText,
		byteLen:    len(sourceText),
		byteIdx:    0,
		runeIdx:    0,
		line:       1,
		sourceName: sourceName,
		isASCII:    ascii,
	}
	tokenizer.Peek()
	tokenizer.Peek()
	return tokenizer
}

func (t *Tokenizer) CurrentStartIndex() int {
	if t.CurrentToken.Type == TEOF {
		return t.runeIdx
	}
	return t.CurrentToken.StartIndex
}

func (t *Tokenizer) CurrentEndIndex() int {
	return t.CurrentToken.EndIndex
}

func (t *Tokenizer) hasLineTerminatorBetween(prev, next Token) bool {
	if prev.endByte < 0 || next.startByte < prev.endByte || next.startByte > t.byteLen {
		return false
	}
	s := t.src[prev.endByte:next.startByte]
	if t.isASCII {
		return strings.ContainsAny(s, "\n\r")
	}
	for _, r := range s {
		if isLineTerminatorRune(r) {
			return true
		}
	}
	return false
}

func (t *Tokenizer) store() {
	t.cachedStates.Push(&cachedState{
		byteIdx:       t.byteIdx,
		runeIdx:       t.runeIdx,
		line:          t.line,
		previousToken: t.PreviousToken,
		currentToken:  t.CurrentToken,
		nextToken:     t.NextToken,
		isTemplate:    t.isTemplate,
	})
}

func (t *Tokenizer) popCachedState() {
	t.cachedStates.Pop()
}

func (t *Tokenizer) restore() {
	if t.cachedStates.IsEmpty() {
		panic("no cached state")
	}
	cs := t.cachedStates.Pop()
	t.byteIdx = cs.byteIdx
	t.runeIdx = cs.runeIdx
	t.line = cs.line
	t.PreviousToken = cs.previousToken
	t.CurrentToken = cs.currentToken
	t.NextToken = cs.nextToken
	t.isTemplate = cs.isTemplate
}

func (t *Tokenizer) newToken(tokenType TokenType, value string) Token {
	rLen := len(value)
	if !t.isASCII {
		rLen = utf8.RuneCountInString(value)
	}
	return Token{
		Type:       tokenType,
		Line:       t.line,
		StartIndex: t.runeIdx - rLen,
		EndIndex:   t.runeIdx,
		startByte:  t.byteIdx - len(value),
		endByte:    t.byteIdx,
		Value:      value,
	}
}

func (t *Tokenizer) newTokenAt(startRune, startByte int, tokenType TokenType, value string) Token {
	return Token{
		Type:       tokenType,
		Line:       t.line,
		StartIndex: startRune,
		EndIndex:   t.runeIdx,
		startByte:  startByte,
		endByte:    t.byteIdx,
		Value:      value,
	}
}

func (t *Tokenizer) peek() Token {
	t.skipWhiteSpace()
	if t.byteIdx >= t.byteLen {
		return Token{
			Type:       TEOF,
			Line:       t.line,
			StartIndex: t.runeIdx,
			EndIndex:   t.runeIdx,
			startByte:  t.byteIdx,
			endByte:    t.byteIdx,
		}
	}

	b := t.src[t.byteIdx]
	switch b {
	case '^':
		t.stepASCII()
		if t.matchASCII('=') {
			return t.newToken(TCaretEquals, "^=")
		}
		return t.newToken(TCaret, "^")
	case ':':
		t.stepASCII()
		return t.newToken(TColon, ":")
	case '{':
		t.stepASCII()
		return t.newToken(TLeftBrace, "{")
	case '}':
		if t.isTemplate {
			return t.templateMiddleOrTail()
		}
		t.stepASCII()
		return t.newToken(TRightBrace, "}")
	case '[':
		t.stepASCII()
		return t.newToken(TLeftBracket, "[")
	case ']':
		t.stepASCII()
		return t.newToken(TRightBracket, "]")
	case '(':
		t.stepASCII()
		return t.newToken(TLeftParen, "(")
	case ')':
		t.stepASCII()
		return t.newToken(TRightParen, ")")
	case '&':
		t.stepASCII()
		if t.matchASCII('&') {
			if t.matchASCII('=') {
				return t.newToken(TAmpersandAmpersandEquals, "&&=")
			}
			return t.newToken(TAmpersandAmpersand, "&&")
		}
		if t.matchASCII('=') {
			return t.newToken(TAmpersandEquals, "&=")
		}
		return t.newToken(TAmpersand, "&")
	case '%':
		t.stepASCII()
		if t.matchASCII('=') {
			return t.newToken(TPercentEquals, "%=")
		}
		return t.newToken(TPercent, "%")
	case '/':
		t.stepASCII()
		if t.matchASCII('=') {
			return t.newToken(TDivideEquals, "/=")
		}
		if t.matchASCII('/') {
			t.comment("//")
			return t.peek()
		}
		if t.matchASCII('*') {
			t.comment("/*")
			return t.peek()
		}
		if token, ok := t.tryToMatchRegularExpression(); ok {
			return token
		}
		return t.newToken(TSlash, "/")
	case '`':
		return t.templateHead()
	case '*':
		t.stepASCII()
		if t.matchASCII('=') {
			return t.newToken(TStarEquals, "*=")
		}
		if t.matchASCII('*') {
			if t.matchASCII('=') {
				return t.newToken(TStarStarEquals, "**=")
			}
			return t.newToken(TStarStar, "**")
		}
		return t.newToken(TStar, "*")
	case '.':
		if t.byteIdx+1 < t.byteLen && asciiTable[t.src[t.byteIdx+1]]&ccDigit != 0 {
			return t.number()
		}
		t.stepASCII()
		if t.byteIdx+1 < t.byteLen && t.src[t.byteIdx] == '.' && t.src[t.byteIdx+1] == '.' {
			t.stepASCII()
			t.stepASCII()
			return t.newToken(TDotDotDot, "...")
		}
		return t.newToken(TDot, ".")
	case ';':
		t.stepASCII()
		return t.newToken(TSemicolon, ";")
	case ',':
		t.stepASCII()
		return t.newToken(TComma, ",")
	case '<':
		t.stepASCII()
		if t.matchASCII('=') {
			return t.newToken(TLessThanEquals, "<=")
		}
		if t.matchASCII('<') {
			if t.matchASCII('=') {
				return t.newToken(TLeftShiftEquals, "<<=")
			}
			return t.newToken(TLeftShift, "<<")
		}
		return t.newToken(TLessThan, "<")
	case '+':
		t.stepASCII()
		if t.matchASCII('+') {
			return t.newToken(TPlusPlus, "++")
		}
		if t.matchASCII('=') {
			return t.newToken(TPlusEquals, "+=")
		}
		return t.newToken(TPlus, "+")
	case '-':
		t.stepASCII()
		if t.matchASCII('-') {
			return t.newToken(TMinusMinus, "--")
		}
		if t.matchASCII('=') {
			return t.newToken(TMinusEquals, "-=")
		}
		return t.newToken(TMinus, "-")
	case '>':
		t.stepASCII()
		if t.matchASCII('=') {
			return t.newToken(TGreaterThanEquals, ">=")
		}
		if t.matchASCII('>') {
			if t.matchASCII('=') {
				return t.newToken(TRightShiftEquals, ">>=")
			}
			if t.matchASCII('>') {
				if t.matchASCII('=') {
					return t.newToken(TUnsignedRightShiftEquals, ">>>=")
				}
				return t.newToken(TUnsignedRightShift, ">>>")
			}
			return t.newToken(TRightShift, ">>")
		}
		return t.newToken(TGreaterThan, ">")
	case '=':
		startRune := t.runeIdx
		t.stepASCII()
		if t.matchASCII('=') {
			if t.matchASCII('=') {
				return t.newToken(TStrictEquals, "===")
			}
			panic(&parseFailure{
				message:    "loose equality operator '==' is disabled; use '===' instead",
				start:      startRune,
				end:        t.runeIdx,
				incomplete: false,
				committed:  true,
				sourceName: t.sourceName,
				sourceText: t.src,
			})
		}
		if t.matchASCII('>') {
			return t.newToken(TArrow, "=>")
		}
		return t.newToken(TEquals, "=")
	case '|':
		t.stepASCII()
		if t.matchASCII('=') {
			return t.newToken(TPipeEquals, "|=")
		}
		if t.matchASCII('|') {
			if t.matchASCII('=') {
				return t.newToken(TPipePipeEquals, "||=")
			}
			return t.newToken(TPipePipe, "||")
		}
		return t.newToken(TPipe, "|")
	case '!':
		startRune := t.runeIdx
		t.stepASCII()
		if t.matchASCII('=') {
			if t.matchASCII('=') {
				return t.newToken(TStrictNotEquals, "!==")
			}
			panic(&parseFailure{
				message:    "loose inequality operator '!=' is disabled; use '!==' instead",
				start:      startRune,
				end:        t.runeIdx,
				incomplete: false,
				committed:  true,
				sourceName: t.sourceName,
				sourceText: t.src,
			})
		}
		return t.newToken(TNot, "!")
	case '?':
		t.stepASCII()
		if t.matchASCII('.') {
			return t.newToken(TQuestionDot, "?.")
		}
		if t.matchASCII('?') {
			if t.matchASCII('=') {
				return t.newToken(TQuestionQuestionEquals, "??=")
			}
			return t.newToken(TQuestionQuestion, "??")
		}
		return t.newToken(TQuestion, "?")
	case '~':
		t.stepASCII()
		return t.newToken(TTilde, "~")
	case '#':
		return t.privateIdentifier()
	case '\'', '"':
		return t.string()
	default:
		if b < utf8.RuneSelf {
			if asciiTable[b]&ccDigit != 0 {
				return t.number()
			}
			if asciiTable[b]&ccIdentStart != 0 {
				return t.identifierOrKeyword()
			}
			panic(t.parseFailure("unhandled token: " + t.src[t.byteIdx:t.byteIdx+1]))
		}
		r, _ := utf8.DecodeRuneInString(t.src[t.byteIdx:])
		if isIdentStartRune(r) {
			return t.identifierOrKeyword()
		}
		panic(t.parseFailure("unhandled token: " + string(r)))
	}
}

func (t *Tokenizer) privateIdentifier() Token {
	startRune, startByte := t.runeIdx, t.byteIdx
	t.stepASCII()
	if t.atEnd() || !t.peekIdentStart() {
		panic(t.parseFailure("private identifier requires an identifier name"))
	}
	for !t.atEnd() && t.peekIdentPart() {
		t.step()
	}
	return t.newTokenAt(startRune, startByte, TPrivateIdentifier, t.src[startByte:t.byteIdx])
}

func (t *Tokenizer) templateMiddleOrTail() Token {
	startRune, startByte := t.runeIdx, t.byteIdx
	t.stepASCII() // '}'
	for !t.atEnd() {
		b := t.src[t.byteIdx]
		if b == '\\' {
			t.skipTemplateEscape()
			continue
		}
		if b == '`' {
			endByte := t.byteIdx
			t.stepASCII()
			t.isTemplate = false
			return t.newTokenAt(startRune, startByte, TTemplateTail, t.src[startByte:endByte])
		}
		if b == '$' {
			t.stepASCII()
			if t.matchASCII('{') {
				t.isTemplate = true
				return t.newTokenAt(startRune, startByte, TTemplateMiddle, t.src[startByte:t.byteIdx-2])
			}
			continue
		}
		t.step()
	}
	panic(t.parseFailure("unterminated template"))
}

func (t *Tokenizer) templateHead() Token {
	startRune, startByte := t.runeIdx, t.byteIdx
	t.stepASCII() // '`'
	for !t.atEnd() {
		b := t.src[t.byteIdx]
		if b == '\\' {
			t.skipTemplateEscape()
			continue
		}
		if b == '`' {
			t.stepASCII()
			return t.newTokenAt(startRune, startByte, TNoSubstitutionTemplate, t.src[startByte:t.byteIdx])
		}
		if b == '$' {
			t.stepASCII()
			if t.matchASCII('{') {
				t.isTemplate = true
				return t.newTokenAt(startRune, startByte, TTemplateHead, t.src[startByte:t.byteIdx-2])
			}
			continue
		}
		t.step()
	}
	panic(t.parseFailure("unterminated template"))
}

func (t *Tokenizer) skipTemplateEscape() {
	t.stepASCII() // '\'
	if t.atEnd() {
		panic(t.parseFailure("unterminated template escape"))
	}
	if t.src[t.byteIdx] == '\r' {
		t.stepASCII()
		if !t.atEnd() && t.src[t.byteIdx] == '\n' {
			t.stepASCII()
		}
		return
	}
	t.step()
}

func (t *Tokenizer) comment(commentType string) string {
	startByte := t.byteIdx
	if commentType == "//" {
		if t.isASCII {
			for t.byteIdx < t.byteLen {
				b := t.src[t.byteIdx]
				if b == '\n' || b == '\r' {
					t.stepASCII()
					return t.src[startByte:t.byteIdx]
				}
				t.byteIdx++
				t.runeIdx++
			}
			return ""
		}
		for !t.atEnd() {
			r, size := utf8.DecodeRuneInString(t.src[t.byteIdx:])
			if isLineTerminatorRune(r) {
				t.step()
				return t.src[startByte:t.byteIdx]
			}
			t.byteIdx += size
			t.runeIdx++
		}
		return ""
	}
	if commentType == "/*" {
		for !t.atEnd() {
			if t.src[t.byteIdx] == '*' && t.byteIdx+1 < t.byteLen && t.src[t.byteIdx+1] == '/' {
				endByte := t.byteIdx
				t.stepASCII()
				t.stepASCII()
				return t.src[startByte:endByte]
			}
			t.step()
		}
		panic(t.parseFailure("unterminated block comment"))
	}
	return ""
}

func (t *Tokenizer) string() Token {
	startRune, startByte := t.runeIdx, t.byteIdx
	quote := t.src[t.byteIdx]
	t.stepASCII()
	plainStart := t.byteIdx
	var value strings.Builder
	hasEscape := false

	for !t.atEnd() {
		b := t.src[t.byteIdx]
		if b == quote {
			if !hasEscape {
				raw := t.src[plainStart:t.byteIdx]
				t.stepASCII()
				return t.newTokenAt(startRune, startByte, TString, raw)
			}
			value.WriteString(t.src[plainStart:t.byteIdx])
			t.stepASCII()
			return t.newTokenAt(startRune, startByte, TString, value.String())
		}
		if b < utf8.RuneSelf {
			if b == '\n' || b == '\r' {
				panic(t.parseFailure("unterminated string"))
			}
			if b != '\\' {
				t.byteIdx++
				t.runeIdx++
				continue
			}
		} else {
			r, size := utf8.DecodeRuneInString(t.src[t.byteIdx:])
			if isLineTerminatorRune(r) {
				panic(t.parseFailure("unterminated string"))
			}
			t.byteIdx += size
			t.runeIdx++
			continue
		}

		// Escape sequence encountered: flush literal prefix into Builder.
		if !hasEscape {
			hasEscape = true
		}
		value.WriteString(t.src[plainStart:t.byteIdx])
		t.stepASCII() // '\'
		if t.atEnd() {
			panic(t.parseFailure("unterminated string escape"))
		}
		escaped, _ := utf8.DecodeRuneInString(t.src[t.byteIdx:])
		t.step()
		switch escaped {
		case 'b':
			value.WriteByte('\b')
		case 'f':
			value.WriteByte('\f')
		case 'n':
			value.WriteByte('\n')
		case 'r':
			value.WriteByte('\r')
		case 't':
			value.WriteByte('\t')
		case 'v':
			value.WriteByte('\v')
		case '\n', '\u2028', '\u2029':
			// Line continuation contributes no character.
		case '\r':
			t.matchASCII('\n')
		case '0':
			if !t.atEnd() && t.src[t.byteIdx] >= '0' && t.src[t.byteIdx] <= '9' {
				panic(&parseFailure{
					message:    "legacy octal escape sequences are not allowed",
					start:      t.runeIdx - 2,
					end:        t.runeIdx + 1,
					incomplete: false,
					committed:  true,
					sourceName: t.sourceName,
					sourceText: t.src,
				})
			}
			value.WriteByte(0)
		case '1', '2', '3', '4', '5', '6', '7', '8', '9':
			panic(&parseFailure{
				message:    "legacy octal escape sequences are not allowed",
				start:      t.runeIdx - 2,
				end:        t.runeIdx,
				incomplete: false,
				committed:  true,
				sourceName: t.sourceName,
				sourceText: t.src,
			})
		case 'x':
			code, ok := t.parseHexDigits(2)
			if !ok {
				panic(t.parseFailure("invalid hex escape sequence"))
			}
			value.WriteRune(code)
		case 'u':
			code, ok := t.parseUnicodeEscape()
			if !ok {
				panic(t.parseFailure("invalid unicode escape sequence"))
			}
			value.WriteRune(code)
		default:
			value.WriteRune(escaped)
		}
		plainStart = t.byteIdx
	}
	panic(t.parseFailure("unterminated string"))
}

func (t *Tokenizer) parseHexDigits(n int) (rune, bool) {
	if t.byteIdx+n > t.byteLen {
		return 0, false
	}
	slice := t.src[t.byteIdx : t.byteIdx+n]
	code, err := strconv.ParseUint(slice, 16, 32)
	if err != nil {
		return 0, false
	}
	t.byteIdx += n
	t.runeIdx += n
	return rune(code), true
}

func (t *Tokenizer) parseUnicodeEscape() (rune, bool) {
	if !t.atEnd() && t.src[t.byteIdx] == '{' {
		t.stepASCII()
		start := t.byteIdx
		for !t.atEnd() && t.src[t.byteIdx] != '}' {
			t.step()
		}
		if t.atEnd() || t.byteIdx == start {
			return 0, false
		}
		code, err := strconv.ParseUint(t.src[start:t.byteIdx], 16, 32)
		t.stepASCII() // '}'
		if err != nil || code > 0x10FFFF {
			return 0, false
		}
		return rune(code), true
	}
	return t.parseHexDigits(4)
}

func (t *Tokenizer) number() Token {
	startRune, startByte := t.runeIdx, t.byteIdx
	base := 10
	isDecimalInteger := false
	var value string

	switch {
	case t.matchPrefix("0x", "0X"):
		base = 16
		value = t.parseDigitsBase(16, true)
	case t.matchPrefix("0b", "0B"):
		base = 2
		value = t.parseDigitsBase(2, true)
	case t.matchPrefix("0o", "0O"):
		base = 8
		value = t.parseDigitsBase(8, true)
	default:
		value, isDecimalInteger = t.parseDecimalNumber()
	}

	isBigInt := false
	if base != 10 || isDecimalInteger {
		isBigInt = t.matchASCII('n')
	}
	t.ensureNumericLiteralBoundary()

	if base != 10 {
		integer, ok := new(big.Int).SetString(value, base)
		if !ok {
			panic(t.parseFailure("invalid numeric literal"))
		}
		value = integer.Text(10)
	}

	if isBigInt {
		if base == 10 && len(value) > 1 && value[0] == '0' {
			panic(t.parseFailure("invalid decimal BigInt literal with a leading zero"))
		}
		return t.newTokenAt(startRune, startByte, TBigInt, value)
	}

	return t.newTokenAt(startRune, startByte, TNumber, value)
}

func isDigitForBase(b byte, base int) bool {
	switch base {
	case 10:
		return b >= '0' && b <= '9'
	case 16:
		return asciiTable[b]&ccHex != 0
	case 8:
		return b >= '0' && b <= '7'
	case 2:
		return b == '0' || b == '1'
	}
	return false
}

func (t *Tokenizer) parseDigitsBase(base int, required bool) string {
	startByte := t.byteIdx
	hasSep := false
	digitCount := 0
	for t.byteIdx < t.byteLen {
		b := t.src[t.byteIdx]
		if isDigitForBase(b, base) {
			digitCount++
			t.byteIdx++
			t.runeIdx++
			continue
		}
		if b != '_' {
			break
		}
		if digitCount == 0 || t.byteIdx+1 >= t.byteLen || !isDigitForBase(t.src[t.byteIdx+1], base) {
			panic(t.parseFailure("invalid numeric separator"))
		}
		hasSep = true
		t.byteIdx++
		t.runeIdx++
	}
	if required && digitCount == 0 {
		panic(t.parseFailure("numeric literal requires at least one digit"))
	}
	raw := t.src[startByte:t.byteIdx]
	if !hasSep {
		return raw
	}
	return strings.ReplaceAll(raw, "_", "")
}

func (t *Tokenizer) parseDecimalNumber() (value string, isInteger bool) {
	startByte := t.byteIdx
	integerDigits := ""
	if t.src[t.byteIdx] == '.' {
		t.stepASCII()
		t.parseDigitsBase(10, true)
	} else {
		integerDigits = t.parseDigitsBase(10, true)
		intEnd := t.byteIdx
		if t.src[startByte] == '0' && intEnd-startByte > 1 {
			panic(t.parseFailure("legacy octal and leading-zero decimal literals are not allowed"))
		}
		isInteger = true
		if t.matchASCII('.') {
			isInteger = false
			t.parseDigitsBase(10, false)
		}
	}
	if t.matchASCII('e') || t.matchASCII('E') {
		isInteger = false
		if !t.matchASCII('-') {
			t.matchASCII('+')
		}
		t.parseDigitsBase(10, true)
	}
	if isInteger {
		return integerDigits, true
	}
	raw := t.src[startByte:t.byteIdx]
	if strings.IndexByte(raw, '_') >= 0 {
		return strings.ReplaceAll(raw, "_", ""), false
	}
	return raw, false
}

func (t *Tokenizer) ensureNumericLiteralBoundary() {
	if t.atEnd() {
		return
	}
	if t.peekIdentPart() {
		panic(t.parseFailure("identifier cannot immediately follow a numeric literal"))
	}
}

func (t *Tokenizer) identifierOrKeyword() Token {
	startRune, startByte := t.runeIdx, t.byteIdx
	if t.isASCII {
		for t.byteIdx < t.byteLen && asciiTable[t.src[t.byteIdx]]&ccIdentPart != 0 {
			t.byteIdx++
		}
		t.runeIdx = t.byteIdx
	} else {
		for t.byteIdx < t.byteLen {
			b := t.src[t.byteIdx]
			if b < utf8.RuneSelf {
				if asciiTable[b]&ccIdentPart == 0 {
					break
				}
				t.byteIdx++
				t.runeIdx++
				continue
			}
			r, size := utf8.DecodeRuneInString(t.src[t.byteIdx:])
			if !isIdentPartRune(r) {
				break
			}
			t.byteIdx += size
			t.runeIdx++
		}
	}
	value := t.src[startByte:t.byteIdx]
	if tokenType, ok := keywordsMap[value]; ok {
		return t.newTokenAt(startRune, startByte, tokenType, value)
	}
	return t.newTokenAt(startRune, startByte, TIdentifier, value)
}

// keywordsMap contains Coldmoon's minimal set of 26 reserved keywords. Legacy
// JS keywords (var, with, void, debugger, do, enum) and redundant operator
// keywords (delete, in) are removed; undefined resolves through the immutable
// global constant; standard strict-mode reserved words remain guarded by
// Parser.checkContextualIdentifierAllowed.
var keywordsMap = map[string]TokenType{
	"if":         TIf,
	"else":       TElse,
	"true":       TTrue,
	"false":      TFalse,
	"null":       TNull,
	"this":       TThis,
	"break":      TBreak,
	"continue":   TContinue,
	"while":      TWhile,
	"throw":      TThrow,
	"return":     TReturn,
	"typeof":     TTypeof,
	"function":   TFunction,
	"instanceof": TInstanceof,
	"new":        TNew,
	"let":        TLet,
	"const":      TConst,
	"try":        TTry,
	"class":      TClass,
	"super":      TSuper,
	"import":     TImport,
	"export":     TExport,
	"default":    TDefault,
	"for":        TFor,
	"switch":     TSwitch,
	"case":       TCase,
}

var keywordTokenTypes = func() map[TokenType]struct{} {
	m := make(map[TokenType]struct{}, len(keywordsMap))
	for _, tokenType := range keywordsMap {
		m[tokenType] = struct{}{}
	}
	return m
}()

func isKeywordTokenType(t TokenType) bool {
	_, ok := keywordTokenTypes[t]
	return ok
}

// ReservedKeywords returns a sorted copy of Coldmoon's minimal reserved keyword
// table. Callers such as CLI introspection can expose the authoritative list
// without duplicating it.
func ReservedKeywords() []string {
	keywords := make([]string, 0, len(keywordsMap))
	for keyword := range keywordsMap {
		keywords = append(keywords, keyword)
	}
	sort.Strings(keywords)
	return keywords
}

func (t *Tokenizer) tryToMatchRegularExpression() (token Token, ok bool) {
	if tokenCanEndExpression(t.NextToken.Type) {
		return
	}
	if !t.hasRegularExpressionTerminator() {
		return
	}
	return t.regularExpression(), true
}

func (t *Tokenizer) hasRegularExpressionTerminator() bool {
	index := t.byteIdx
	inCharacterClass := false
	for index < t.byteLen {
		b := t.src[index]
		if b < utf8.RuneSelf {
			if b == '\n' || b == '\r' {
				return false
			}
			if b == '\\' {
				index++
				if index >= t.byteLen {
					return false
				}
				nb := t.src[index]
				if nb < utf8.RuneSelf {
					if nb == '\n' || nb == '\r' {
						return false
					}
					index++
				} else {
					r, size := utf8.DecodeRuneInString(t.src[index:])
					if isLineTerminatorRune(r) {
						return false
					}
					index += size
				}
				continue
			}
			if b == '[' {
				inCharacterClass = true
			} else if b == ']' {
				inCharacterClass = false
			} else if b == '/' && !inCharacterClass {
				return true
			}
			index++
		} else {
			r, size := utf8.DecodeRuneInString(t.src[index:])
			if isLineTerminatorRune(r) {
				return false
			}
			index += size
		}
	}
	return false
}

func tokenCanEndExpression(tokenType TokenType) bool {
	switch tokenType {
	case TIdentifier,
		TNumber,
		TBigInt,
		TString,
		TRegularExpression,
		TTrue,
		TFalse,
		TNull,
		TThis,
		TRightParen,
		TRightBracket,
		TRightBrace,
		TPlusPlus,
		TMinusMinus,
		TTemplateTail,
		TNoSubstitutionTemplate:
		return true
	default:
		return false
	}
}

func (t *Tokenizer) ReinterpretCurrentSlashAsRegularExpression() {
	if t.CurrentToken.Type != TSlash {
		panic("regular expression rescan requires a slash token")
	}
	t.byteIdx = t.CurrentToken.startByte
	t.runeIdx = t.CurrentToken.StartIndex
	t.line = t.CurrentToken.Line
	t.stepASCII()
	regularExpression := t.regularExpression()
	t.CurrentToken = regularExpression
	t.NextToken = regularExpression
	t.NextToken = t.peek()
}

func (t *Tokenizer) ReinterpretCurrentRegExpAsSlash() {
	if t.CurrentToken.Type != TRegularExpression {
		panic("slash rescan requires a regular expression token")
	}
	startRune := t.CurrentToken.StartIndex
	startByte := t.CurrentToken.startByte
	t.byteIdx = startByte
	t.runeIdx = startRune
	t.line = t.CurrentToken.Line
	t.stepASCII() // consume '/'
	var slash Token
	if t.matchASCII('=') {
		slash = t.newTokenAt(startRune, startByte, TDivideEquals, "/=")
	} else {
		slash = t.newTokenAt(startRune, startByte, TSlash, "/")
	}
	t.CurrentToken = slash
	t.NextToken = slash
	t.NextToken = t.peek()
}

func (t *Tokenizer) RescanGreaterToken() bool {
	switch t.CurrentToken.Type {
	case TGreaterThan:
		return true
	case TRightShift, TUnsignedRightShift, TGreaterThanEquals, TRightShiftEquals, TUnsignedRightShiftEquals:
		startRune := t.CurrentToken.StartIndex
		startByte := t.CurrentToken.startByte
		line := t.CurrentToken.Line
		t.byteIdx = startByte + 1
		t.runeIdx = startRune + 1
		t.line = line
		gt := Token{
			Type:       TGreaterThan,
			Value:      ">",
			Line:       line,
			StartIndex: startRune,
			EndIndex:   startRune + 1,
			startByte:  startByte,
			endByte:    startByte + 1,
		}
		t.CurrentToken = gt
		t.NextToken = gt
		t.NextToken = t.peek()
		return true
	default:
		return false
	}
}

func (t *Tokenizer) regularExpression() Token {
	startRune := t.runeIdx - 1
	startByte := t.byteIdx - 1
	patternStart := t.byteIdx
	inCharacterClass := false
	terminated := false
	for !t.atEnd() {
		b := t.src[t.byteIdx]
		if b < utf8.RuneSelf {
			if b == '\n' || b == '\r' {
				panic(t.parseFailure("unterminated regular expression literal"))
			}
			if b == '\\' {
				t.stepASCII()
				if t.atEnd() {
					panic(t.parseFailure("unterminated regular expression escape"))
				}
				r, _ := utf8.DecodeRuneInString(t.src[t.byteIdx:])
				if isLineTerminatorRune(r) {
					panic(t.parseFailure("unterminated regular expression escape"))
				}
				t.step()
				continue
			}
			if b == '[' {
				inCharacterClass = true
			} else if b == ']' {
				inCharacterClass = false
			} else if b == '/' && !inCharacterClass {
				t.stepASCII()
				terminated = true
				break
			}
			t.stepASCII()
		} else {
			r, _ := utf8.DecodeRuneInString(t.src[t.byteIdx:])
			if isLineTerminatorRune(r) {
				panic(t.parseFailure("unterminated regular expression literal"))
			}
			t.step()
		}
	}
	if !terminated {
		panic(t.parseFailure("unterminated regular expression literal"))
	}
	value := t.src[patternStart : t.byteIdx-1]
	return t.newTokenAt(startRune, startByte, TRegularExpression, value)
}

func (t *Tokenizer) Peek() Token {
	token := t.peek()
	t.PreviousToken = t.CurrentToken
	t.CurrentToken = t.NextToken
	t.NextToken = token
	return t.CurrentToken
}

func (t *Tokenizer) Next() Token {
	t.skipWhiteSpace()
	return t.Peek()
}

func (t *Tokenizer) Match(tokenType TokenType) bool {
	if t.CurrentToken.Type == tokenType {
		t.Next()
		return true
	}
	return false
}

func (t *Tokenizer) MustMatch(tokenType TokenType) {
	if t.Match(tokenType) {
		return
	}
	panic(t.currentParseFailure("unexpected token: " + t.CurrentToken.Value))
}

func (t *Tokenizer) skipWhiteSpace() {
	if t.isASCII {
		for t.byteIdx < t.byteLen {
			b := t.src[t.byteIdx]
			cls := asciiTable[b]
			if cls&(ccWS|ccNL) == 0 {
				break
			}
			if cls&ccNL != 0 && !(b == '\n' && t.byteIdx > 0 && t.src[t.byteIdx-1] == '\r') {
				t.line++
			}
			t.byteIdx++
		}
		t.runeIdx = t.byteIdx
		return
	}
	for t.byteIdx < t.byteLen {
		b := t.src[t.byteIdx]
		if b < utf8.RuneSelf {
			cls := asciiTable[b]
			if cls&(ccWS|ccNL) == 0 {
				break
			}
			if cls&ccNL != 0 && !(b == '\n' && t.byteIdx > 0 && t.src[t.byteIdx-1] == '\r') {
				t.line++
			}
			t.byteIdx++
			t.runeIdx++
			continue
		}
		r, size := utf8.DecodeRuneInString(t.src[t.byteIdx:])
		if isWhitespaceRune(r) {
			t.byteIdx += size
			t.runeIdx++
			continue
		}
		if isLineTerminatorRune(r) {
			t.line++
			t.byteIdx += size
			t.runeIdx++
			continue
		}
		break
	}
}

func (t *Tokenizer) stepASCII() {
	b := t.src[t.byteIdx]
	if (b == '\n' && !(t.byteIdx > 0 && t.src[t.byteIdx-1] == '\r')) || b == '\r' {
		t.line++
	}
	t.byteIdx++
	t.runeIdx++
}

func (t *Tokenizer) step() {
	b := t.src[t.byteIdx]
	if b < utf8.RuneSelf {
		t.stepASCII()
		return
	}
	r, size := utf8.DecodeRuneInString(t.src[t.byteIdx:])
	if isLineTerminatorRune(r) {
		t.line++
	}
	t.byteIdx += size
	t.runeIdx++
}

func (t *Tokenizer) atEnd() bool {
	return t.byteIdx >= t.byteLen
}

func (t *Tokenizer) matchPrefix(prefixes ...string) bool {
	for _, prefix := range prefixes {
		if t.byteIdx+len(prefix) <= t.byteLen && t.src[t.byteIdx:t.byteIdx+len(prefix)] == prefix {
			t.byteIdx += len(prefix)
			t.runeIdx += len(prefix)
			return true
		}
	}
	return false
}

func (t *Tokenizer) matchASCII(ch byte) bool {
	if t.byteIdx >= t.byteLen || t.src[t.byteIdx] != ch {
		return false
	}
	t.stepASCII()
	return true
}

func (t *Tokenizer) peekIdentStart() bool {
	b := t.src[t.byteIdx]
	if b < utf8.RuneSelf {
		return asciiTable[b]&ccIdentStart != 0
	}
	r, _ := utf8.DecodeRuneInString(t.src[t.byteIdx:])
	return isIdentStartRune(r)
}

func (t *Tokenizer) peekIdentPart() bool {
	b := t.src[t.byteIdx]
	if b < utf8.RuneSelf {
		return asciiTable[b]&ccIdentPart != 0
	}
	r, _ := utf8.DecodeRuneInString(t.src[t.byteIdx:])
	return isIdentPartRune(r)
}
