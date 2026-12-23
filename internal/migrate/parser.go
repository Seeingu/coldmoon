package migrate

import (
	"fmt"
	"strings"
)

type parser struct {
	lex                *lexer
	cur                token
	isModule           bool
	inFunction         int
	inGenerator        int
	inAsync            int
	hasStrictDirective bool
	shebangEnd         int
	directiveEnd       int
}

func newParser(src, sourceName string, isModule bool) *parser {
	l := newLexer(src, sourceName)
	p := &parser{
		lex:        l,
		isModule:   isModule,
		shebangEnd: l.shebangEnd,
	}
	if isModule {
		p.inAsync++
	}
	return p
}

func (p *parser) save() lexState {
	return p.lex.save(p.cur)
}

func (p *parser) restore(st lexState) {
	p.lex.restore(st)
	p.cur = st.tok
}

func (p *parser) advance() error {
	tok, err := p.lex.next()
	if err != nil {
		return err
	}
	p.cur = tok
	return nil
}

func (p *parser) fail(msg string) error {
	return p.lex.parseErr(p.cur.start, p.cur.end, msg)
}

func (p *parser) failAt(start, end int, msg string) error {
	return p.lex.parseErr(start, end, msg)
}

func (p *parser) expect(k tokKind) (token, error) {
	if p.cur.kind != k {
		return token{}, p.fail(fmt.Sprintf("unexpected token %q", p.cur.raw))
	}
	tok := p.cur
	if err := p.advance(); err != nil {
		return token{}, err
	}
	return tok, nil
}

func (p *parser) match(k tokKind) bool {
	if p.cur.kind == k {
		_ = p.advance()
		return true
	}
	return false
}

func (p *parser) eatSemicolon() (int, error) {
	if p.cur.kind == tokSemicolon {
		end := p.cur.end
		if err := p.advance(); err != nil {
			return 0, err
		}
		return end, nil
	}
	if p.cur.kind == tokEOF || p.cur.kind == tokRBrace || p.cur.lineTerminatorBefore {
		return p.cur.start, nil
	}
	return 0, p.fail(fmt.Sprintf("expected ';' before %q", p.cur.raw))
}

func (p *parser) isContextual(word string) bool {
	return p.cur.kind == tokIdent && p.cur.raw == word
}

func (p *parser) isBindingIdent(tok token) bool {
	return tok.kind == tokIdent || tok.kind == tokYield || tok.kind == tokAwait
}

func (p *parser) isPropName(tok token) bool {
	return tok.kind == tokIdent || tok.kind.isKeyword()
}

func (p *parser) parseProgram() (*Program, error) {
	if err := p.advance(); err != nil {
		return nil, err
	}
	prog := &Program{baseNode: baseNode{start: p.shebangEnd}}
	atDirectivePrologue := true
	for p.cur.kind != tokEOF {
		st, err := p.parseStatementOrDecl(true)
		if err != nil {
			return nil, err
		}
		if atDirectivePrologue {
			if es, ok := st.(*ExprStmt); ok {
				if lit, ok := es.expression.(*LiteralExpr); ok && lit.kind == litString {
					if lit.raw == `"use strict"` || lit.raw == `'use strict'` {
						p.hasStrictDirective = true
					}
					p.directiveEnd = es.end
				} else {
					atDirectivePrologue = false
				}
			} else {
				atDirectivePrologue = false
			}
		}
		prog.body = append(prog.body, st)
	}
	prog.end = len(p.lex.src)
	return prog, nil
}

func (p *parser) parseStatementOrDecl(allowModule bool) (stmt, error) {
	switch p.cur.kind {
	case tokImport:
		if allowModule {
			// Check import(...) call expression or import.meta.
			st := p.save()
			_ = p.advance()
			nextKind := p.cur.kind
			p.restore(st)
			if nextKind != tokLParen && nextKind != tokDot {
				return p.parseImportDecl()
			}
		}
	case tokExport:
		if allowModule {
			return p.parseExportDecl()
		}
	}
	return p.parseStatement()
}

func (p *parser) parseImportDecl() (stmt, error) {
	start := p.cur.start
	if err := p.advance(); err != nil { // consume 'import'
		return nil, err
	}
	if p.cur.kind == tokString {
		if err := p.advance(); err != nil {
			return nil, err
		}
		if err := p.skipImportAttributes(); err != nil {
			return nil, err
		}
		end, err := p.eatSemicolon()
		return &ImportDecl{baseNode: baseNode{start: start, end: end}}, err
	}
	// import clause
	if p.isBindingIdent(p.cur) {
		if err := p.advance(); err != nil {
			return nil, err
		}
		if p.cur.kind == tokComma {
			if err := p.advance(); err != nil {
				return nil, err
			}
			if err := p.parseNamespaceOrNamedImports(); err != nil {
				return nil, err
			}
		}
	} else {
		if err := p.parseNamespaceOrNamedImports(); err != nil {
			return nil, err
		}
	}
	if !p.isContextual("from") {
		return nil, p.fail("expected 'from' in import declaration")
	}
	if err := p.advance(); err != nil {
		return nil, err
	}
	if p.cur.kind != tokString {
		return nil, p.fail("expected module specifier string")
	}
	if err := p.advance(); err != nil {
		return nil, err
	}
	if err := p.skipImportAttributes(); err != nil {
		return nil, err
	}
	end, err := p.eatSemicolon()
	return &ImportDecl{baseNode: baseNode{start: start, end: end}}, err
}

func (p *parser) parseNamespaceOrNamedImports() error {
	if p.cur.kind == tokStar {
		if err := p.advance(); err != nil {
			return err
		}
		if !p.isContextual("as") {
			return p.fail("expected 'as' in namespace import")
		}
		if err := p.advance(); err != nil {
			return err
		}
		if !p.isBindingIdent(p.cur) {
			return p.fail("expected identifier after 'as'")
		}
		return p.advance()
	}
	if p.cur.kind == tokLBrace {
		if err := p.advance(); err != nil {
			return err
		}
		for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
			if !p.isPropName(p.cur) && p.cur.kind != tokString {
				return p.fail("expected import specifier name")
			}
			if err := p.advance(); err != nil {
				return err
			}
			if p.isContextual("as") {
				if err := p.advance(); err != nil {
					return err
				}
				if !p.isBindingIdent(p.cur) {
					return p.fail("expected identifier after 'as'")
				}
				if err := p.advance(); err != nil {
					return err
				}
			}
			if p.cur.kind == tokComma {
				if err := p.advance(); err != nil {
					return err
				}
			} else {
				break
			}
		}
		_, err := p.expect(tokRBrace)
		return err
	}
	return p.fail("expected import clause")
}

func (p *parser) skipImportAttributes() error {
	if p.isContextual("assert") || p.cur.kind == tokWith {
		if err := p.advance(); err != nil {
			return err
		}
		if p.cur.kind != tokLBrace {
			return p.fail("expected '{' in import attributes")
		}
		depth := 1
		if err := p.advance(); err != nil {
			return err
		}
		for depth > 0 && p.cur.kind != tokEOF {
			if p.cur.kind == tokLBrace {
				depth++
			} else if p.cur.kind == tokRBrace {
				depth--
			}
			if err := p.advance(); err != nil {
				return err
			}
		}
	}
	return nil
}

func (p *parser) parseExportDecl() (stmt, error) {
	start := p.cur.start
	if err := p.advance(); err != nil { // consume 'export'
		return nil, err
	}
	switch p.cur.kind {
	case tokDefault:
		if err := p.advance(); err != nil {
			return nil, err
		}
		if p.cur.kind == tokFunction || p.isAsyncFunctionStart() {
			fn, err := p.parseFunction(true, true)
			if err != nil {
				return nil, err
			}
			return &ExportDecl{baseNode: baseNode{start: start, end: fn.nodeEnd()}, declaration: fn.(stmt)}, nil
		}
		if p.cur.kind == tokClass {
			cl, err := p.parseClass(true, true)
			if err != nil {
				return nil, err
			}
			return &ExportDecl{baseNode: baseNode{start: start, end: cl.nodeEnd()}, declaration: cl.(stmt)}, nil
		}
		ex, err := p.parseAssignmentExpr(false)
		if err != nil {
			return nil, err
		}
		end, err := p.eatSemicolon()
		return &ExportDecl{baseNode: baseNode{start: start, end: end}, declaration: &ExprStmt{baseNode: baseNode{start: ex.nodeStart(), end: end}, expression: ex}}, err
	case tokStar:
		if err := p.advance(); err != nil {
			return nil, err
		}
		if p.isContextual("as") {
			if err := p.advance(); err != nil {
				return nil, err
			}
			if !p.isPropName(p.cur) && p.cur.kind != tokString {
				return nil, p.fail("expected export name after 'as'")
			}
			if err := p.advance(); err != nil {
				return nil, err
			}
		}
		if !p.isContextual("from") {
			return nil, p.fail("expected 'from' in export declaration")
		}
		if err := p.advance(); err != nil {
			return nil, err
		}
		if p.cur.kind != tokString {
			return nil, p.fail("expected module specifier string")
		}
		if err := p.advance(); err != nil {
			return nil, err
		}
		if err := p.skipImportAttributes(); err != nil {
			return nil, err
		}
		end, err := p.eatSemicolon()
		return &ExportDecl{baseNode: baseNode{start: start, end: end}}, err
	case tokLBrace:
		if err := p.advance(); err != nil {
			return nil, err
		}
		for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
			if !p.isPropName(p.cur) && p.cur.kind != tokString {
				return nil, p.fail("expected export specifier name")
			}
			if err := p.advance(); err != nil {
				return nil, err
			}
			if p.isContextual("as") {
				if err := p.advance(); err != nil {
					return nil, err
				}
				if !p.isPropName(p.cur) && p.cur.kind != tokString {
					return nil, p.fail("expected export alias name")
				}
				if err := p.advance(); err != nil {
					return nil, err
				}
			}
			if p.cur.kind == tokComma {
				if err := p.advance(); err != nil {
					return nil, err
				}
			} else {
				break
			}
		}
		if _, err := p.expect(tokRBrace); err != nil {
			return nil, err
		}
		if p.isContextual("from") {
			if err := p.advance(); err != nil {
				return nil, err
			}
			if p.cur.kind != tokString {
				return nil, p.fail("expected module specifier string")
			}
			if err := p.advance(); err != nil {
				return nil, err
			}
			if err := p.skipImportAttributes(); err != nil {
				return nil, err
			}
		}
		end, err := p.eatSemicolon()
		return &ExportDecl{baseNode: baseNode{start: start, end: end}}, err
	default:
		decl, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		return &ExportDecl{baseNode: baseNode{start: start, end: decl.nodeEnd()}, declaration: decl}, nil
	}
}

func (p *parser) parseStatement() (stmt, error) {
	switch p.cur.kind {
	case tokLBrace:
		return p.parseBlock()
	case tokSemicolon:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &EmptyStmt{baseNode: baseNode{start: tok.start, end: tok.end}}, nil
	case tokVar:
		return p.parseVarDecl(false, false)
	case tokConst:
		return p.parseVarDecl(false, false)
	case tokFunction:
		fn, err := p.parseFunction(true, false)
		if err != nil {
			return nil, err
		}
		return fn.(stmt), nil
	case tokClass:
		cl, err := p.parseClass(true, false)
		if err != nil {
			return nil, err
		}
		return cl.(stmt), nil
	case tokIf:
		return p.parseIf()
	case tokFor:
		return p.parseFor()
	case tokWhile:
		return p.parseWhile()
	case tokDo:
		return p.parseDoWhile()
	case tokSwitch:
		return p.parseSwitch()
	case tokTry:
		return p.parseTry()
	case tokWith:
		return p.parseWith()
	case tokReturn:
		return p.parseReturn()
	case tokThrow:
		return p.parseThrow()
	case tokBreak:
		return p.parseBreak()
	case tokContinue:
		return p.parseContinue()
	case tokDebugger:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		end, err := p.eatSemicolon()
		return &DebuggerStmt{baseNode: baseNode{start: tok.start, end: max(tok.end, end)}}, err
	}

	if p.isContextual("let") && p.isLetDeclStart() {
		return p.parseVarDecl(false, false)
	}
	if p.isAsyncFunctionStart() {
		fn, err := p.parseFunction(true, false)
		if err != nil {
			return nil, err
		}
		return fn.(stmt), nil
	}

	// Labeled statement check: ident ':' stmt
	if p.cur.kind == tokIdent || p.cur.kind == tokYield || p.cur.kind == tokAwait {
		st := p.save()
		label := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		if p.cur.kind == tokColon {
			if err := p.advance(); err != nil {
				return nil, err
			}
			body, err := p.parseStatement()
			if err != nil {
				return nil, err
			}
			return &LabeledStmt{
				baseNode: baseNode{start: label.start, end: body.nodeEnd()},
				label:    label.raw,
				body:     body,
			}, nil
		}
		p.restore(st)
	}

	start := p.cur.start
	ex, err := p.parseExpression(false)
	if err != nil {
		return nil, err
	}
	end, err := p.eatSemicolon()
	if err != nil {
		return nil, err
	}
	return &ExprStmt{
		baseNode:   baseNode{start: start, end: max(ex.nodeEnd(), end)},
		expression: ex,
	}, nil
}

func (p *parser) isLetDeclStart() bool {
	st := p.save()
	defer p.restore(st)
	if err := p.advance(); err != nil {
		return false
	}
	switch p.cur.kind {
	case tokIdent, tokLBrace, tokLBracket, tokYield, tokAwait:
		return true
	default:
		return false
	}
}

func (p *parser) isAsyncFunctionStart() bool {
	if !p.isContextual("async") {
		return false
	}
	st := p.save()
	defer p.restore(st)
	if err := p.advance(); err != nil {
		return false
	}
	return p.cur.kind == tokFunction && !p.cur.lineTerminatorBefore
}

func (p *parser) parseBlock() (*BlockStmt, error) {
	start := p.cur.start
	if _, err := p.expect(tokLBrace); err != nil {
		return nil, err
	}
	b := &BlockStmt{baseNode: baseNode{start: start}}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		st, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		b.body = append(b.body, st)
	}
	rbrace, err := p.expect(tokRBrace)
	if err != nil {
		return nil, err
	}
	b.end = rbrace.end
	return b, nil
}

func (p *parser) parseVarDecl(forInit, noIn bool) (*VarDeclStmt, error) {
	tok := p.cur
	if err := p.advance(); err != nil {
		return nil, err
	}
	decl := &VarDeclStmt{
		baseNode: baseNode{start: tok.start},
		kind:     tok.raw,
		kindEnd:  tok.end,
	}
	for {
		dStart := p.cur.start
		id, err := p.parseBindingPattern()
		if err != nil {
			return nil, err
		}
		var init expr
		dEnd := id.nodeEnd()
		if p.cur.kind == tokAssign {
			if err := p.advance(); err != nil {
				return nil, err
			}
			init, err = p.parseAssignmentExpr(noIn)
			if err != nil {
				return nil, err
			}
			dEnd = init.nodeEnd()
		}
		decl.declarations = append(decl.declarations, &VarDeclarator{
			baseNode: baseNode{start: dStart, end: dEnd},
			id:       id,
			init:     init,
		})
		if p.cur.kind == tokComma {
			if err := p.advance(); err != nil {
				return nil, err
			}
			continue
		}
		break
	}
	if forInit {
		decl.end = decl.declarations[len(decl.declarations)-1].end
		return decl, nil
	}
	end, err := p.eatSemicolon()
	if err != nil {
		return nil, err
	}
	decl.end = max(decl.declarations[len(decl.declarations)-1].end, end)
	return decl, nil
}

func (p *parser) parseIf() (stmt, error) {
	start := p.cur.start
	if err := p.advance(); err != nil {
		return nil, err
	}
	if _, err := p.expect(tokLParen); err != nil {
		return nil, err
	}
	test, err := p.parseExpression(false)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokRParen); err != nil {
		return nil, err
	}
	cons, err := p.parseStatement()
	if err != nil {
		return nil, err
	}
	var alt stmt
	end := cons.nodeEnd()
	if p.cur.kind == tokElse {
		if err := p.advance(); err != nil {
			return nil, err
		}
		alt, err = p.parseStatement()
		if err != nil {
			return nil, err
		}
		end = alt.nodeEnd()
	}
	return &IfStmt{
		baseNode:   baseNode{start: start, end: end},
		test:       test,
		consequent: cons,
		alternate:  alt,
	}, nil
}

func (p *parser) parseFor() (stmt, error) {
	start := p.cur.start
	if err := p.advance(); err != nil {
		return nil, err
	}
	awaitFor := false
	if p.cur.kind == tokAwait {
		awaitFor = true
		if err := p.advance(); err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(tokLParen); err != nil {
		return nil, err
	}

	var init node
	var declKind string
	leftStart := p.cur.start
	leftEnd := p.cur.start

	if p.cur.kind != tokSemicolon {
		if p.cur.kind == tokVar || p.cur.kind == tokConst || (p.isContextual("let") && p.isLetDeclStart()) {
			vd, err := p.parseVarDecl(true, true)
			if err != nil {
				return nil, err
			}
			init = vd
			declKind = vd.kind
			leftStart = vd.start
			leftEnd = vd.end
		} else {
			ex, err := p.parseExpression(true)
			if err != nil {
				return nil, err
			}
			init = ex
			leftStart = ex.nodeStart()
			leftEnd = ex.nodeEnd()
		}
	}

	if init != nil && !awaitFor && p.cur.kind == tokIn {
		if err := p.advance(); err != nil {
			return nil, err
		}
		right, err := p.parseExpression(false)
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokRParen); err != nil {
			return nil, err
		}
		body, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		return &ForInStmt{
			baseNode:  baseNode{start: start, end: body.nodeEnd()},
			left:      init,
			leftStart: leftStart,
			leftEnd:   leftEnd,
			right:     right,
			body:      body,
			declKind:  declKind,
		}, nil
	}

	if init != nil && p.isContextual("of") {
		if err := p.advance(); err != nil {
			return nil, err
		}
		right, err := p.parseAssignmentExpr(false)
		if err != nil {
			return nil, err
		}
		if _, err := p.expect(tokRParen); err != nil {
			return nil, err
		}
		body, err := p.parseStatement()
		if err != nil {
			return nil, err
		}
		return &ForOfStmt{
			baseNode: baseNode{start: start, end: body.nodeEnd()},
			await:    awaitFor,
			left:     init,
			right:    right,
			body:     body,
		}, nil
	}

	if awaitFor {
		return nil, p.fail("for await requires 'of'")
	}
	if _, err := p.expect(tokSemicolon); err != nil {
		return nil, err
	}
	var test expr
	if p.cur.kind != tokSemicolon {
		var err error
		test, err = p.parseExpression(false)
		if err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(tokSemicolon); err != nil {
		return nil, err
	}
	var update expr
	if p.cur.kind != tokRParen {
		var err error
		update, err = p.parseExpression(false)
		if err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(tokRParen); err != nil {
		return nil, err
	}
	body, err := p.parseStatement()
	if err != nil {
		return nil, err
	}
	return &ForStmt{
		baseNode: baseNode{start: start, end: body.nodeEnd()},
		init:     init,
		test:     test,
		update:   update,
		body:     body,
	}, nil
}

func (p *parser) parseWhile() (stmt, error) {
	start := p.cur.start
	if err := p.advance(); err != nil {
		return nil, err
	}
	if _, err := p.expect(tokLParen); err != nil {
		return nil, err
	}
	test, err := p.parseExpression(false)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokRParen); err != nil {
		return nil, err
	}
	body, err := p.parseStatement()
	if err != nil {
		return nil, err
	}
	return &WhileStmt{baseNode: baseNode{start: start, end: body.nodeEnd()}, test: test, body: body}, nil
}

func (p *parser) parseDoWhile() (stmt, error) {
	start := p.cur.start
	if err := p.advance(); err != nil {
		return nil, err
	}
	body, err := p.parseStatement()
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokWhile); err != nil {
		return nil, err
	}
	if _, err := p.expect(tokLParen); err != nil {
		return nil, err
	}
	test, err := p.parseExpression(false)
	if err != nil {
		return nil, err
	}
	rp, err := p.expect(tokRParen)
	if err != nil {
		return nil, err
	}
	end := rp.end
	if p.cur.kind == tokSemicolon {
		end = p.cur.end
		if err := p.advance(); err != nil {
			return nil, err
		}
	}
	return &DoWhileStmt{baseNode: baseNode{start: start, end: end}, body: body, test: test}, nil
}

func (p *parser) parseSwitch() (stmt, error) {
	start := p.cur.start
	if err := p.advance(); err != nil {
		return nil, err
	}
	if _, err := p.expect(tokLParen); err != nil {
		return nil, err
	}
	disc, err := p.parseExpression(false)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokRParen); err != nil {
		return nil, err
	}
	if _, err := p.expect(tokLBrace); err != nil {
		return nil, err
	}
	sw := &SwitchStmt{baseNode: baseNode{start: start}, discriminant: disc}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		cStart := p.cur.start
		var test expr
		if p.cur.kind == tokCase {
			if err := p.advance(); err != nil {
				return nil, err
			}
			test, err = p.parseExpression(false)
			if err != nil {
				return nil, err
			}
		} else if p.cur.kind == tokDefault {
			if err := p.advance(); err != nil {
				return nil, err
			}
		} else {
			return nil, p.fail("expected 'case' or 'default' in switch")
		}
		colon, err := p.expect(tokColon)
		if err != nil {
			return nil, err
		}
		sc := &SwitchCase{baseNode: baseNode{start: cStart, end: colon.end}, test: test}
		for p.cur.kind != tokCase && p.cur.kind != tokDefault && p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
			st, err := p.parseStatement()
			if err != nil {
				return nil, err
			}
			sc.consequent = append(sc.consequent, st)
			sc.end = st.nodeEnd()
		}
		sw.cases = append(sw.cases, sc)
	}
	rb, err := p.expect(tokRBrace)
	if err != nil {
		return nil, err
	}
	sw.end = rb.end
	return sw, nil
}

func (p *parser) parseTry() (stmt, error) {
	start := p.cur.start
	if err := p.advance(); err != nil {
		return nil, err
	}
	block, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	end := block.end
	var handler *CatchClause
	if p.cur.kind == tokCatch {
		hStart := p.cur.start
		if err := p.advance(); err != nil {
			return nil, err
		}
		var param pattern
		if p.cur.kind == tokLParen {
			if err := p.advance(); err != nil {
				return nil, err
			}
			param, err = p.parseBindingPattern()
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(tokRParen); err != nil {
				return nil, err
			}
		}
		hBody, err := p.parseBlock()
		if err != nil {
			return nil, err
		}
		handler = &CatchClause{baseNode: baseNode{start: hStart, end: hBody.end}, param: param, body: hBody}
		end = hBody.end
	}
	var fin *BlockStmt
	if p.cur.kind == tokFinally {
		if err := p.advance(); err != nil {
			return nil, err
		}
		fin, err = p.parseBlock()
		if err != nil {
			return nil, err
		}
		end = fin.end
	}
	return &TryStmt{baseNode: baseNode{start: start, end: end}, block: block, handler: handler, finalizer: fin}, nil
}

func (p *parser) parseWith() (stmt, error) {
	start := p.cur.start
	if err := p.advance(); err != nil {
		return nil, err
	}
	if _, err := p.expect(tokLParen); err != nil {
		return nil, err
	}
	obj, err := p.parseExpression(false)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokRParen); err != nil {
		return nil, err
	}
	body, err := p.parseStatement()
	if err != nil {
		return nil, err
	}
	return &WithStmt{baseNode: baseNode{start: start, end: body.nodeEnd()}, object: obj, body: body}, nil
}

func (p *parser) parseReturn() (stmt, error) {
	start := p.cur.start
	end := p.cur.end
	if err := p.advance(); err != nil {
		return nil, err
	}
	if p.cur.kind == tokSemicolon {
		end = p.cur.end
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &ReturnStmt{baseNode: baseNode{start: start, end: end}}, nil
	}
	if p.cur.kind == tokEOF || p.cur.kind == tokRBrace || p.cur.lineTerminatorBefore {
		return &ReturnStmt{baseNode: baseNode{start: start, end: end}}, nil
	}
	arg, err := p.parseExpression(false)
	if err != nil {
		return nil, err
	}
	semiEnd, err := p.eatSemicolon()
	if err != nil {
		return nil, err
	}
	return &ReturnStmt{baseNode: baseNode{start: start, end: max(arg.nodeEnd(), semiEnd)}, argument: arg}, nil
}

func (p *parser) parseThrow() (stmt, error) {
	start := p.cur.start
	if err := p.advance(); err != nil {
		return nil, err
	}
	if p.cur.lineTerminatorBefore {
		return nil, p.fail("illegal newline after throw")
	}
	arg, err := p.parseExpression(false)
	if err != nil {
		return nil, err
	}
	semiEnd, err := p.eatSemicolon()
	if err != nil {
		return nil, err
	}
	return &ThrowStmt{baseNode: baseNode{start: start, end: max(arg.nodeEnd(), semiEnd)}, argument: arg}, nil
}

func (p *parser) parseBreak() (stmt, error) {
	start := p.cur.start
	end := p.cur.end
	if err := p.advance(); err != nil {
		return nil, err
	}
	var label string
	if !p.cur.lineTerminatorBefore && p.isBindingIdent(p.cur) {
		label = p.cur.raw
		end = p.cur.end
		if err := p.advance(); err != nil {
			return nil, err
		}
	}
	semiEnd, err := p.eatSemicolon()
	if err != nil {
		return nil, err
	}
	return &BreakStmt{baseNode: baseNode{start: start, end: max(end, semiEnd)}, label: label}, nil
}

func (p *parser) parseContinue() (stmt, error) {
	start := p.cur.start
	end := p.cur.end
	if err := p.advance(); err != nil {
		return nil, err
	}
	var label string
	if !p.cur.lineTerminatorBefore && p.isBindingIdent(p.cur) {
		label = p.cur.raw
		end = p.cur.end
		if err := p.advance(); err != nil {
			return nil, err
		}
	}
	semiEnd, err := p.eatSemicolon()
	if err != nil {
		return nil, err
	}
	return &ContinueStmt{baseNode: baseNode{start: start, end: max(end, semiEnd)}, label: label}, nil
}

func (p *parser) parseFunction(isDecl, allowAnon bool) (node, error) {
	start := p.cur.start
	async := false
	if p.isContextual("async") {
		async = true
		if err := p.advance(); err != nil {
			return nil, err
		}
	}
	if _, err := p.expect(tokFunction); err != nil {
		return nil, err
	}
	gen := p.match(tokStar)
	var id *IdentExpr
	if p.isBindingIdent(p.cur) {
		id = &IdentExpr{baseNode: baseNode{start: p.cur.start, end: p.cur.end}, name: p.cur.raw}
		if err := p.advance(); err != nil {
			return nil, err
		}
	} else if isDecl && !allowAnon {
		return nil, p.fail("function declaration requires a name")
	}

	prevFn := p.inFunction
	prevGen := p.inGenerator
	prevAsync := p.inAsync
	p.inFunction++
	if gen {
		p.inGenerator = 1
	} else {
		p.inGenerator = 0
	}
	if async {
		p.inAsync = 1
	} else {
		p.inAsync = 0
	}
	defer func() {
		p.inFunction = prevFn
		p.inGenerator = prevGen
		p.inAsync = prevAsync
	}()

	paramsStart := p.cur.start
	params, paramsEnd, err := p.parseFormalParams()
	if err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	if isDecl {
		return &FuncDecl{
			baseNode:    baseNode{start: start, end: body.end},
			async:       async,
			generator:   gen,
			id:          id,
			params:      params,
			paramsStart: paramsStart,
			paramsEnd:   paramsEnd,
			body:        body,
		}, nil
	}
	return &FuncExpr{
		baseNode:    baseNode{start: start, end: body.end},
		async:       async,
		generator:   gen,
		id:          id,
		params:      params,
		paramsStart: paramsStart,
		paramsEnd:   paramsEnd,
		body:        body,
	}, nil
}

func (p *parser) parseFormalParams() ([]pattern, int, error) {
	if _, err := p.expect(tokLParen); err != nil {
		return nil, 0, err
	}
	var params []pattern
	for p.cur.kind != tokRParen && p.cur.kind != tokEOF {
		if p.cur.kind == tokEllipsis {
			rStart := p.cur.start
			if err := p.advance(); err != nil {
				return nil, 0, err
			}
			arg, err := p.parseBindingPattern()
			if err != nil {
				return nil, 0, err
			}
			params = append(params, &RestPattern{baseNode: baseNode{start: rStart, end: arg.nodeEnd()}, argument: arg})
			_ = p.match(tokComma)
			break
		}
		pat, err := p.parseBindingPattern()
		if err != nil {
			return nil, 0, err
		}
		if p.cur.kind == tokAssign {
			if err := p.advance(); err != nil {
				return nil, 0, err
			}
			def, err := p.parseAssignmentExpr(false)
			if err != nil {
				return nil, 0, err
			}
			pat = &AssignPattern{baseNode: baseNode{start: pat.nodeStart(), end: def.nodeEnd()}, left: pat, right: def}
		}
		params = append(params, pat)
		if !p.match(tokComma) {
			break
		}
	}
	rp, err := p.expect(tokRParen)
	if err != nil {
		return nil, 0, err
	}
	return params, rp.end, nil
}

func (p *parser) parseBindingPattern() (pattern, error) {
	switch p.cur.kind {
	case tokLBracket:
		return p.parseArrayPattern()
	case tokLBrace:
		return p.parseObjectPattern()
	default:
		if p.isBindingIdent(p.cur) {
			tok := p.cur
			if err := p.advance(); err != nil {
				return nil, err
			}
			return &IdentPattern{baseNode: baseNode{start: tok.start, end: tok.end}, name: tok.raw}, nil
		}
		return nil, p.fail(fmt.Sprintf("expected binding pattern, got %q", p.cur.raw))
	}
}

func (p *parser) parseArrayPattern() (*ArrayPattern, error) {
	start := p.cur.start
	if _, err := p.expect(tokLBracket); err != nil {
		return nil, err
	}
	ap := &ArrayPattern{baseNode: baseNode{start: start}}
	for p.cur.kind != tokRBracket && p.cur.kind != tokEOF {
		if p.cur.kind == tokComma {
			ap.elements = append(ap.elements, nil)
			if err := p.advance(); err != nil {
				return nil, err
			}
			continue
		}
		if p.cur.kind == tokEllipsis {
			rStart := p.cur.start
			if err := p.advance(); err != nil {
				return nil, err
			}
			arg, err := p.parseBindingPattern()
			if err != nil {
				return nil, err
			}
			ap.elements = append(ap.elements, &RestPattern{baseNode: baseNode{start: rStart, end: arg.nodeEnd()}, argument: arg})
			_ = p.match(tokComma)
			break
		}
		el, err := p.parseBindingPattern()
		if err != nil {
			return nil, err
		}
		if p.cur.kind == tokAssign {
			if err := p.advance(); err != nil {
				return nil, err
			}
			def, err := p.parseAssignmentExpr(false)
			if err != nil {
				return nil, err
			}
			el = &AssignPattern{baseNode: baseNode{start: el.nodeStart(), end: def.nodeEnd()}, left: el, right: def}
		}
		ap.elements = append(ap.elements, el)
		if !p.match(tokComma) {
			break
		}
	}
	rb, err := p.expect(tokRBracket)
	if err != nil {
		return nil, err
	}
	ap.end = rb.end
	return ap, nil
}

func (p *parser) parseObjectPattern() (*ObjectPattern, error) {
	start := p.cur.start
	if _, err := p.expect(tokLBrace); err != nil {
		return nil, err
	}
	op := &ObjectPattern{baseNode: baseNode{start: start}}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		pStart := p.cur.start
		if p.cur.kind == tokEllipsis {
			if err := p.advance(); err != nil {
				return nil, err
			}
			arg, err := p.parseBindingPattern()
			if err != nil {
				return nil, err
			}
			op.properties = append(op.properties, &ObjectPatternProp{
				baseNode: baseNode{start: pStart, end: arg.nodeEnd()},
				isSpread: true,
				value:    arg,
			})
			_ = p.match(tokComma)
			break
		}
		isComputed := false
		var key expr
		if p.cur.kind == tokLBracket {
			isComputed = true
			if err := p.advance(); err != nil {
				return nil, err
			}
			var err error
			key, err = p.parseAssignmentExpr(false)
			if err != nil {
				return nil, err
			}
			if _, err := p.expect(tokRBracket); err != nil {
				return nil, err
			}
		} else if p.cur.kind == tokString || p.cur.kind == tokNumber || p.cur.kind == tokBigInt {
			tok := p.cur
			if err := p.advance(); err != nil {
				return nil, err
			}
			k := litString
			if tok.kind == tokNumber {
				k = litNumber
			} else if tok.kind == tokBigInt {
				k = litBigInt
			}
			key = &LiteralExpr{
				baseNode:         baseNode{start: tok.start, end: tok.end},
				kind:             k,
				raw:              tok.raw,
				normalized:       tok.normalized,
				octalEscapeCount: tok.octalEscapeCount,
				octalLiteral:     tok.octalLiteral,
			}
		} else if p.isPropName(p.cur) {
			tok := p.cur
			if err := p.advance(); err != nil {
				return nil, err
			}
			key = &IdentExpr{baseNode: baseNode{start: tok.start, end: tok.end}, name: tok.raw}
		} else {
			return nil, p.fail("expected property name in object pattern")
		}
		var val pattern
		isShorthand := false
		if p.cur.kind == tokColon {
			if err := p.advance(); err != nil {
				return nil, err
			}
			var err error
			val, err = p.parseBindingPattern()
			if err != nil {
				return nil, err
			}
			if p.cur.kind == tokAssign {
				if err := p.advance(); err != nil {
					return nil, err
				}
				def, err := p.parseAssignmentExpr(false)
				if err != nil {
					return nil, err
				}
				val = &AssignPattern{baseNode: baseNode{start: val.nodeStart(), end: def.nodeEnd()}, left: val, right: def}
			}
		} else {
			id, ok := key.(*IdentExpr)
			if !ok || isComputed {
				return nil, p.fail("expected ':' in object pattern property")
			}
			isShorthand = true
			val = &IdentPattern{baseNode: baseNode{start: id.start, end: id.end}, name: id.name}
			if p.cur.kind == tokAssign {
				if err := p.advance(); err != nil {
					return nil, err
				}
				def, err := p.parseAssignmentExpr(false)
				if err != nil {
					return nil, err
				}
				val = &AssignPattern{baseNode: baseNode{start: id.start, end: def.nodeEnd()}, left: val, right: def}
			}
		}
		op.properties = append(op.properties, &ObjectPatternProp{
			baseNode:    baseNode{start: pStart, end: val.nodeEnd()},
			isComputed:  isComputed,
			isShorthand: isShorthand,
			key:         key,
			value:       val,
		})
		if !p.match(tokComma) {
			break
		}
	}
	rb, err := p.expect(tokRBrace)
	if err != nil {
		return nil, err
	}
	op.end = rb.end
	return op, nil
}

func (p *parser) parseClass(isDecl, allowAnon bool) (node, error) {
	start := p.cur.start
	if _, err := p.expect(tokClass); err != nil {
		return nil, err
	}
	var id *IdentExpr
	if p.isBindingIdent(p.cur) {
		id = &IdentExpr{baseNode: baseNode{start: p.cur.start, end: p.cur.end}, name: p.cur.raw}
		if err := p.advance(); err != nil {
			return nil, err
		}
	} else if isDecl && !allowAnon {
		return nil, p.fail("class declaration requires a name")
	}
	var super expr
	if p.cur.kind == tokExtends {
		if err := p.advance(); err != nil {
			return nil, err
		}
		var err error
		super, err = p.parseLeftHandSideExpr(false)
		if err != nil {
			return nil, err
		}
	}
	body, err := p.parseClassBody()
	if err != nil {
		return nil, err
	}
	if isDecl {
		return &ClassDecl{baseNode: baseNode{start: start, end: body.end}, id: id, superClass: super, body: body}, nil
	}
	return &ClassExpr{baseNode: baseNode{start: start, end: body.end}, id: id, superClass: super, body: body}, nil
}

func (p *parser) parseClassBody() (*ClassBody, error) {
	start := p.cur.start
	if _, err := p.expect(tokLBrace); err != nil {
		return nil, err
	}
	cb := &ClassBody{baseNode: baseNode{start: start}}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		if p.cur.kind == tokSemicolon {
			if err := p.advance(); err != nil {
				return nil, err
			}
			continue
		}
		el, err := p.parseClassElement()
		if err != nil {
			return nil, err
		}
		cb.elements = append(cb.elements, el)
	}
	rb, err := p.expect(tokRBrace)
	if err != nil {
		return nil, err
	}
	cb.end = rb.end
	return cb, nil
}

func (p *parser) parseClassElement() (classElement, error) {
	el := classElement{baseNode: baseNode{start: p.cur.start}}
	if p.isContextual("static") {
		st := p.save()
		if err := p.advance(); err != nil {
			return el, err
		}
		if p.cur.kind == tokLBrace {
			blk, err := p.parseBlock()
			if err != nil {
				return el, err
			}
			el.isStatic = true
			el.isBlock = true
			el.block = blk
			el.end = blk.end
			return el, nil
		}
		if p.cur.kind != tokLParen && p.cur.kind != tokAssign && p.cur.kind != tokSemicolon && p.cur.kind != tokRBrace {
			el.isStatic = true
		} else {
			p.restore(st)
		}
	}
	async := false
	gen := false
	if p.isContextual("async") {
		st := p.save()
		if err := p.advance(); err != nil {
			return el, err
		}
		if !p.cur.lineTerminatorBefore && p.cur.kind != tokLParen && p.cur.kind != tokAssign && p.cur.kind != tokSemicolon && p.cur.kind != tokRBrace {
			async = true
		} else {
			p.restore(st)
		}
	}
	if p.cur.kind == tokStar {
		gen = true
		if err := p.advance(); err != nil {
			return el, err
		}
	}
	if (p.isContextual("get") || p.isContextual("set")) && !async && !gen {
		st := p.save()
		if err := p.advance(); err != nil {
			return el, err
		}
		if p.cur.kind != tokLParen && p.cur.kind != tokAssign && p.cur.kind != tokSemicolon && p.cur.kind != tokRBrace {
			// getter/setter prefix consumed; continue to parse key
		} else {
			p.restore(st)
		}
	}
	var err error
	el.key, el.isComputed, err = p.parsePropertyKey(true)
	if err != nil {
		return el, err
	}
	if p.cur.kind == tokLParen {
		el.isMethod = true
		fn, err := p.parseMethodFunc(async, gen)
		if err != nil {
			return el, err
		}
		el.value = fn
		el.end = fn.end
		return el, nil
	}
	if p.cur.kind == tokAssign {
		if err := p.advance(); err != nil {
			return el, err
		}
		init, err := p.parseAssignmentExpr(false)
		if err != nil {
			return el, err
		}
		el.value = init
		el.end = init.nodeEnd()
	} else {
		el.end = el.key.nodeEnd()
	}
	if p.cur.kind == tokSemicolon {
		el.end = p.cur.end
		if err := p.advance(); err != nil {
			return el, err
		}
	}
	return el, nil
}

func (p *parser) parseMethodFunc(async, gen bool) (*FuncExpr, error) {
	prevFn := p.inFunction
	prevGen := p.inGenerator
	prevAsync := p.inAsync
	p.inFunction++
	if gen {
		p.inGenerator = 1
	} else {
		p.inGenerator = 0
	}
	if async {
		p.inAsync = 1
	} else {
		p.inAsync = 0
	}
	defer func() {
		p.inFunction = prevFn
		p.inGenerator = prevGen
		p.inAsync = prevAsync
	}()

	paramsStart := p.cur.start
	params, paramsEnd, err := p.parseFormalParams()
	if err != nil {
		return nil, err
	}
	body, err := p.parseBlock()
	if err != nil {
		return nil, err
	}
	return &FuncExpr{
		baseNode:    baseNode{start: paramsStart, end: body.end},
		async:       async,
		generator:   gen,
		params:      params,
		paramsStart: paramsStart,
		paramsEnd:   paramsEnd,
		body:        body,
		isMethod:    true,
	}, nil
}

func (p *parser) parsePropertyKey(allowPrivate bool) (expr, bool, error) {
	if p.cur.kind == tokLBracket {
		if err := p.advance(); err != nil {
			return nil, false, err
		}
		k, err := p.parseAssignmentExpr(false)
		if err != nil {
			return nil, false, err
		}
		if _, err := p.expect(tokRBracket); err != nil {
			return nil, false, err
		}
		return k, true, nil
	}
	if allowPrivate && p.cur.kind == tokPrivateIdent {
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, false, err
		}
		return &IdentExpr{baseNode: baseNode{start: tok.start, end: tok.end}, name: tok.raw, isPrivate: true}, false, nil
	}
	if p.cur.kind == tokString || p.cur.kind == tokNumber || p.cur.kind == tokBigInt {
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, false, err
		}
		k := litString
		if tok.kind == tokNumber {
			k = litNumber
		} else if tok.kind == tokBigInt {
			k = litBigInt
		}
		return &LiteralExpr{
			baseNode:         baseNode{start: tok.start, end: tok.end},
			kind:             k,
			raw:              tok.raw,
			normalized:       tok.normalized,
			octalEscapeCount: tok.octalEscapeCount,
			octalLiteral:     tok.octalLiteral,
		}, false, nil
	}
	if p.isPropName(p.cur) {
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, false, err
		}
		return &IdentExpr{baseNode: baseNode{start: tok.start, end: tok.end}, name: tok.raw}, false, nil
	}
	return nil, false, p.fail(fmt.Sprintf("expected property key, got %q", p.cur.raw))
}

// Expressions

func (p *parser) parseExpression(noIn bool) (expr, error) {
	first, err := p.parseAssignmentExpr(noIn)
	if err != nil {
		return nil, err
	}
	if p.cur.kind != tokComma {
		return first, nil
	}
	seq := &SequenceExpr{
		baseNode:    baseNode{start: first.nodeStart()},
		expressions: []expr{first},
	}
	for p.cur.kind == tokComma {
		if err := p.advance(); err != nil {
			return nil, err
		}
		next, err := p.parseAssignmentExpr(noIn)
		if err != nil {
			return nil, err
		}
		seq.expressions = append(seq.expressions, next)
		seq.end = next.nodeEnd()
	}
	return seq, nil
}

func (p *parser) parseAssignmentExpr(noIn bool) (expr, error) {
	if p.inGenerator > 0 && p.cur.kind == tokYield {
		return p.parseYieldExpr(noIn)
	}
	if arr, ok, err := p.tryParseArrow(noIn); err != nil {
		return nil, err
	} else if ok {
		return arr, nil
	}
	left, err := p.parseConditionalExpr(noIn)
	if err != nil {
		return nil, err
	}
	if isAssignOp(p.cur.kind) {
		op := p.cur.raw
		if err := p.advance(); err != nil {
			return nil, err
		}
		right, err := p.parseAssignmentExpr(noIn)
		if err != nil {
			return nil, err
		}
		return &AssignExpr{
			baseNode: baseNode{start: left.nodeStart(), end: right.nodeEnd()},
			operator: op,
			left:     left,
			right:    right,
		}, nil
	}
	return left, nil
}

func isAssignOp(k tokKind) bool {
	switch k {
	case tokAssign, tokPlusAssign, tokMinusAssign, tokStarAssign, tokExpAssign,
		tokSlashAssign, tokPercentAssign, tokLShiftAssign, tokRShiftAssign,
		tokURShiftAssign, tokAmpAssign, tokPipeAssign, tokCaretAssign,
		tokAndAssign, tokOrAssign, tokNullishAssign:
		return true
	}
	return false
}

func (p *parser) parseYieldExpr(noIn bool) (expr, error) {
	start := p.cur.start
	end := p.cur.end
	if err := p.advance(); err != nil {
		return nil, err
	}
	if p.cur.lineTerminatorBefore {
		return &YieldExpr{baseNode: baseNode{start: start, end: end}}, nil
	}
	delegate := p.match(tokStar)
	switch p.cur.kind {
	case tokSemicolon, tokRBrace, tokRParen, tokRBracket, tokComma, tokColon, tokEOF:
		if !delegate {
			return &YieldExpr{baseNode: baseNode{start: start, end: end}}, nil
		}
	}
	arg, err := p.parseAssignmentExpr(noIn)
	if err != nil {
		return nil, err
	}
	return &YieldExpr{baseNode: baseNode{start: start, end: arg.nodeEnd()}, delegate: delegate, argument: arg}, nil
}

func (p *parser) tryParseArrow(noIn bool) (*ArrowExpr, bool, error) {
	start := p.cur.start
	async := false
	// Quick reject before saving state.
	if p.cur.kind != tokLParen && !p.isBindingIdent(p.cur) {
		return nil, false, nil
	}
	st := p.save()
	if p.isContextual("async") {
		if err := p.advance(); err != nil {
			p.restore(st)
			return nil, false, nil
		}
		if p.cur.lineTerminatorBefore || (p.cur.kind != tokLParen && !p.isBindingIdent(p.cur)) {
			p.restore(st)
			return nil, false, nil
		}
		async = true
	}
	var params []pattern
	paramsStart := p.cur.start
	paramsEnd := p.cur.end
	if p.cur.kind == tokLParen {
		var err error
		params, paramsEnd, err = p.parseFormalParams()
		if err != nil {
			p.restore(st)
			return nil, false, nil
		}
	} else if p.isBindingIdent(p.cur) {
		tok := p.cur
		if err := p.advance(); err != nil {
			p.restore(st)
			return nil, false, nil
		}
		params = []pattern{&IdentPattern{baseNode: baseNode{start: tok.start, end: tok.end}, name: tok.raw}}
	} else {
		p.restore(st)
		return nil, false, nil
	}
	if p.cur.kind != tokArrow || p.cur.lineTerminatorBefore {
		p.restore(st)
		return nil, false, nil
	}
	if err := p.advance(); err != nil { // consume '=>'
		return nil, false, err
	}
	prevAsync := p.inAsync
	prevGen := p.inGenerator
	if async {
		p.inAsync = 1
	} else {
		p.inAsync = 0
	}
	p.inGenerator = 0
	defer func() {
		p.inAsync = prevAsync
		p.inGenerator = prevGen
	}()

	var body node
	var err error
	if p.cur.kind == tokLBrace {
		body, err = p.parseBlock()
	} else {
		body, err = p.parseAssignmentExpr(noIn)
	}
	if err != nil {
		return nil, false, err
	}
	return &ArrowExpr{
		baseNode:    baseNode{start: start, end: body.nodeEnd()},
		async:       async,
		params:      params,
		paramsStart: paramsStart,
		paramsEnd:   paramsEnd,
		body:        body,
	}, true, nil
}

func (p *parser) parseConditionalExpr(noIn bool) (expr, error) {
	test, err := p.parseBinaryExpr(1, noIn)
	if err != nil {
		return nil, err
	}
	if p.cur.kind != tokQuestion {
		return test, nil
	}
	if err := p.advance(); err != nil {
		return nil, err
	}
	cons, err := p.parseAssignmentExpr(false)
	if err != nil {
		return nil, err
	}
	if _, err := p.expect(tokColon); err != nil {
		return nil, err
	}
	alt, err := p.parseAssignmentExpr(noIn)
	if err != nil {
		return nil, err
	}
	return &ConditionalExpr{
		baseNode:   baseNode{start: test.nodeStart(), end: alt.nodeEnd()},
		test:       test,
		consequent: cons,
		alternate:  alt,
	}, nil
}

func binaryPrec(k tokKind, noIn bool) (int, bool) {
	switch k {
	case tokNullish:
		return 1, false
	case tokOr:
		return 2, false
	case tokAnd:
		return 3, false
	case tokPipe:
		return 4, false
	case tokCaret:
		return 5, false
	case tokAmp:
		return 6, false
	case tokEq, tokNeq, tokStrictEq, tokStrictNeq:
		return 7, false
	case tokLt, tokLte, tokGt, tokGte, tokInstanceof:
		return 8, false
	case tokIn:
		if noIn {
			return 0, false
		}
		return 8, false
	case tokLShift, tokRShift, tokURShift:
		return 9, false
	case tokPlus, tokMinus:
		return 10, false
	case tokStar, tokSlash, tokPercent:
		return 11, false
	case tokExp:
		return 12, true
	}
	return 0, false
}

func (p *parser) parseBinaryExpr(minPrec int, noIn bool) (expr, error) {
	left, err := p.parseUnaryExpr()
	if err != nil {
		return nil, err
	}
	for {
		prec, rightAssoc := binaryPrec(p.cur.kind, noIn)
		if prec < minPrec {
			break
		}
		opTok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		nextMin := prec + 1
		if rightAssoc {
			nextMin = prec
		}
		right, err := p.parseBinaryExpr(nextMin, noIn)
		if err != nil {
			return nil, err
		}
		left = &BinaryExpr{
			baseNode: baseNode{start: left.nodeStart(), end: right.nodeEnd()},
			operator: opTok.raw,
			opStart:  opTok.start,
			opEnd:    opTok.end,
			left:     left,
			right:    right,
		}
	}
	return left, nil
}

func (p *parser) parseUnaryExpr() (expr, error) {
	switch p.cur.kind {
	case tokBang, tokTilde, tokPlus, tokMinus, tokTypeof, tokVoid, tokDelete:
		opTok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		arg, err := p.parseUnaryExpr()
		if err != nil {
			return nil, err
		}
		return &UnaryExpr{
			baseNode: baseNode{start: opTok.start, end: arg.nodeEnd()},
			operator: opTok.raw,
			opEnd:    opTok.end,
			argument: arg,
		}, nil
	case tokPlusPlus, tokMinusMinus:
		opTok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		arg, err := p.parseUnaryExpr()
		if err != nil {
			return nil, err
		}
		return &UpdateExpr{
			baseNode: baseNode{start: opTok.start, end: arg.nodeEnd()},
			operator: opTok.raw,
			prefix:   true,
			argument: arg,
		}, nil
	case tokAwait:
		if p.inAsync > 0 {
			opTok := p.cur
			if err := p.advance(); err != nil {
				return nil, err
			}
			arg, err := p.parseUnaryExpr()
			if err != nil {
				return nil, err
			}
			return &UnaryExpr{
				baseNode: baseNode{start: opTok.start, end: arg.nodeEnd()},
				operator: "await",
				opEnd:    opTok.end,
				argument: arg,
			}, nil
		}
	}
	ex, err := p.parseLeftHandSideExpr(false)
	if err != nil {
		return nil, err
	}
	if !p.cur.lineTerminatorBefore && (p.cur.kind == tokPlusPlus || p.cur.kind == tokMinusMinus) {
		opTok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &UpdateExpr{
			baseNode: baseNode{start: ex.nodeStart(), end: opTok.end},
			operator: opTok.raw,
			prefix:   false,
			argument: ex,
		}, nil
	}
	return ex, nil
}

func (p *parser) parseLeftHandSideExpr(inNew bool) (expr, error) {
	var ex expr
	var err error
	if p.cur.kind == tokNew {
		start := p.cur.start
		if err := p.advance(); err != nil {
			return nil, err
		}
		if p.cur.kind == tokDot {
			if err := p.advance(); err != nil {
				return nil, err
			}
			propTok := p.cur
			if !p.isPropName(propTok) {
				return nil, p.fail("expected property after new.")
			}
			if err := p.advance(); err != nil {
				return nil, err
			}
			ex = &MetaPropExpr{baseNode: baseNode{start: start, end: propTok.end}, meta: "new", property: propTok.raw}
		} else {
			callee, err := p.parseLeftHandSideExpr(true)
			if err != nil {
				return nil, err
			}
			var args []expr
			hasParens := false
			end := callee.nodeEnd()
			if p.cur.kind == tokLParen {
				hasParens = true
				args, end, err = p.parseCallArgs()
				if err != nil {
					return nil, err
				}
			}
			ex = &CallExpr{
				baseNode:  baseNode{start: start, end: end},
				callee:    callee,
				args:      args,
				isNew:     true,
				hasParens: hasParens,
			}
		}
	} else {
		ex, err = p.parsePrimaryExpr()
		if err != nil {
			return nil, err
		}
	}

	for {
		switch p.cur.kind {
		case tokDot:
			if err := p.advance(); err != nil {
				return nil, err
			}
			if p.cur.kind == tokPrivateIdent || p.isPropName(p.cur) {
				tok := p.cur
				if err := p.advance(); err != nil {
					return nil, err
				}
				ex = &MemberExpr{
					baseNode: baseNode{start: ex.nodeStart(), end: tok.end},
					object:   ex,
					property: &IdentExpr{baseNode: baseNode{start: tok.start, end: tok.end}, name: tok.raw, isPrivate: tok.kind == tokPrivateIdent},
				}
			} else {
				return nil, p.fail(fmt.Sprintf("expected property name after '.', got %q", p.cur.raw))
			}
		case tokLBracket:
			if err := p.advance(); err != nil {
				return nil, err
			}
			prop, err := p.parseExpression(false)
			if err != nil {
				return nil, err
			}
			rb, err := p.expect(tokRBracket)
			if err != nil {
				return nil, err
			}
			ex = &MemberExpr{
				baseNode: baseNode{start: ex.nodeStart(), end: rb.end},
				object:   ex,
				property: prop,
				computed: true,
			}
		case tokQuestionDot:
			if err := p.advance(); err != nil {
				return nil, err
			}
			if p.cur.kind == tokLBracket {
				if err := p.advance(); err != nil {
					return nil, err
				}
				prop, err := p.parseExpression(false)
				if err != nil {
					return nil, err
				}
				rb, err := p.expect(tokRBracket)
				if err != nil {
					return nil, err
				}
				ex = &MemberExpr{
					baseNode: baseNode{start: ex.nodeStart(), end: rb.end},
					object:   ex,
					property: prop,
					computed: true,
					optional: true,
				}
			} else if p.cur.kind == tokLParen {
				args, end, err := p.parseCallArgs()
				if err != nil {
					return nil, err
				}
				ex = &CallExpr{
					baseNode:  baseNode{start: ex.nodeStart(), end: end},
					callee:    ex,
					args:      args,
					optional:  true,
					hasParens: true,
				}
			} else if p.cur.kind == tokPrivateIdent || p.isPropName(p.cur) {
				tok := p.cur
				if err := p.advance(); err != nil {
					return nil, err
				}
				ex = &MemberExpr{
					baseNode: baseNode{start: ex.nodeStart(), end: tok.end},
					object:   ex,
					property: &IdentExpr{baseNode: baseNode{start: tok.start, end: tok.end}, name: tok.raw, isPrivate: tok.kind == tokPrivateIdent},
					optional: true,
				}
			} else {
				return nil, p.fail("expected property, bracket, or call after '?.'")
			}
		case tokLParen:
			if inNew {
				return ex, nil
			}
			args, end, err := p.parseCallArgs()
			if err != nil {
				return nil, err
			}
			ex = &CallExpr{
				baseNode:  baseNode{start: ex.nodeStart(), end: end},
				callee:    ex,
				args:      args,
				hasParens: true,
			}
		case tokTemplateNoSub, tokTemplateHead:
			quasi, err := p.parseTemplateExpr()
			if err != nil {
				return nil, err
			}
			ex = &TaggedTemplateExpr{
				baseNode: baseNode{start: ex.nodeStart(), end: quasi.end},
				tag:      ex,
				quasi:    quasi,
			}
		default:
			return ex, nil
		}
	}
}

func (p *parser) parseCallArgs() ([]expr, int, error) {
	if _, err := p.expect(tokLParen); err != nil {
		return nil, 0, err
	}
	var args []expr
	for p.cur.kind != tokRParen && p.cur.kind != tokEOF {
		if p.cur.kind == tokEllipsis {
			sStart := p.cur.start
			if err := p.advance(); err != nil {
				return nil, 0, err
			}
			arg, err := p.parseAssignmentExpr(false)
			if err != nil {
				return nil, 0, err
			}
			args = append(args, &SpreadExpr{baseNode: baseNode{start: sStart, end: arg.nodeEnd()}, argument: arg})
		} else {
			arg, err := p.parseAssignmentExpr(false)
			if err != nil {
				return nil, 0, err
			}
			args = append(args, arg)
		}
		if !p.match(tokComma) {
			break
		}
	}
	rp, err := p.expect(tokRParen)
	if err != nil {
		return nil, 0, err
	}
	return args, rp.end, nil
}

func (p *parser) parsePrimaryExpr() (expr, error) {
	switch p.cur.kind {
	case tokSlash, tokSlashAssign:
		reTok, err := p.lex.readRegExp(p.cur)
		if err != nil {
			return nil, err
		}
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &LiteralExpr{
			baseNode: baseNode{start: reTok.start, end: reTok.end},
			kind:     litRegExp,
			raw:      reTok.raw,
		}, nil
	case tokString:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &LiteralExpr{
			baseNode:         baseNode{start: tok.start, end: tok.end},
			kind:             litString,
			raw:              tok.raw,
			normalized:       tok.normalized,
			octalEscapeCount: tok.octalEscapeCount,
		}, nil
	case tokNumber:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &LiteralExpr{
			baseNode:     baseNode{start: tok.start, end: tok.end},
			kind:         litNumber,
			raw:          tok.raw,
			normalized:   tok.normalized,
			octalLiteral: tok.octalLiteral,
		}, nil
	case tokBigInt:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &LiteralExpr{baseNode: baseNode{start: tok.start, end: tok.end}, kind: litBigInt, raw: tok.raw}, nil
	case tokTrue, tokFalse:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &LiteralExpr{baseNode: baseNode{start: tok.start, end: tok.end}, kind: litBool, raw: tok.raw}, nil
	case tokNull:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &LiteralExpr{baseNode: baseNode{start: tok.start, end: tok.end}, kind: litNull, raw: tok.raw}, nil
	case tokThis:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &LiteralExpr{baseNode: baseNode{start: tok.start, end: tok.end}, kind: litThis, raw: tok.raw}, nil
	case tokSuper:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &LiteralExpr{baseNode: baseNode{start: tok.start, end: tok.end}, kind: litSuper, raw: tok.raw}, nil
	case tokTemplateNoSub, tokTemplateHead:
		return p.parseTemplateExpr()
	case tokLParen:
		start := p.cur.start
		if err := p.advance(); err != nil {
			return nil, err
		}
		inner, err := p.parseExpression(false)
		if err != nil {
			return nil, err
		}
		rp, err := p.expect(tokRParen)
		if err != nil {
			return nil, err
		}
		return &ParenExpr{baseNode: baseNode{start: start, end: rp.end}, expression: inner}, nil
	case tokLBracket:
		return p.parseArrayLiteral()
	case tokLBrace:
		return p.parseObjectLiteral()
	case tokFunction:
		fn, err := p.parseFunction(false, true)
		if err != nil {
			return nil, err
		}
		return fn.(expr), nil
	case tokClass:
		cl, err := p.parseClass(false, true)
		if err != nil {
			return nil, err
		}
		return cl.(expr), nil
	case tokImport:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		if p.cur.kind == tokDot {
			if err := p.advance(); err != nil {
				return nil, err
			}
			prop := p.cur
			if !p.isPropName(prop) {
				return nil, p.fail("expected 'meta' after import.")
			}
			if err := p.advance(); err != nil {
				return nil, err
			}
			return &MetaPropExpr{baseNode: baseNode{start: tok.start, end: prop.end}, meta: "import", property: prop.raw}, nil
		}
		return &IdentExpr{baseNode: baseNode{start: tok.start, end: tok.end}, name: "import"}, nil
	case tokPrivateIdent:
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &IdentExpr{baseNode: baseNode{start: tok.start, end: tok.end}, name: tok.raw, isPrivate: true}, nil
	case tokIdent, tokYield, tokAwait:
		if p.isAsyncFunctionStart() {
			fn, err := p.parseFunction(false, true)
			if err != nil {
				return nil, err
			}
			return fn.(expr), nil
		}
		tok := p.cur
		if err := p.advance(); err != nil {
			return nil, err
		}
		return &IdentExpr{baseNode: baseNode{start: tok.start, end: tok.end}, name: tok.raw}, nil
	default:
		return nil, p.fail(fmt.Sprintf("unexpected token %q in expression", p.cur.raw))
	}
}

func (p *parser) parseTemplateExpr() (*TemplateExpr, error) {
	start := p.cur.start
	te := &TemplateExpr{baseNode: baseNode{start: start}}
	if p.cur.kind == tokTemplateNoSub {
		te.end = p.cur.end
		if err := p.advance(); err != nil {
			return nil, err
		}
		return te, nil
	}
	if err := p.advance(); err != nil { // consume tokTemplateHead
		return nil, err
	}
	for {
		ex, err := p.parseExpression(false)
		if err != nil {
			return nil, err
		}
		te.expressions = append(te.expressions, ex)
		if p.cur.kind == tokTemplateTail {
			te.end = p.cur.end
			if err := p.advance(); err != nil {
				return nil, err
			}
			return te, nil
		}
		if p.cur.kind == tokTemplateMiddle {
			if err := p.advance(); err != nil {
				return nil, err
			}
			continue
		}
		return nil, p.fail(fmt.Sprintf("expected template continuation, got %q", p.cur.raw))
	}
}

func (p *parser) parseArrayLiteral() (*ArrayExpr, error) {
	start := p.cur.start
	if _, err := p.expect(tokLBracket); err != nil {
		return nil, err
	}
	arr := &ArrayExpr{baseNode: baseNode{start: start}}
	for p.cur.kind != tokRBracket && p.cur.kind != tokEOF {
		if p.cur.kind == tokComma {
			arr.elements = append(arr.elements, nil)
			if err := p.advance(); err != nil {
				return nil, err
			}
			continue
		}
		if p.cur.kind == tokEllipsis {
			sStart := p.cur.start
			if err := p.advance(); err != nil {
				return nil, err
			}
			arg, err := p.parseAssignmentExpr(false)
			if err != nil {
				return nil, err
			}
			arr.elements = append(arr.elements, &SpreadExpr{baseNode: baseNode{start: sStart, end: arg.nodeEnd()}, argument: arg})
		} else {
			el, err := p.parseAssignmentExpr(false)
			if err != nil {
				return nil, err
			}
			arr.elements = append(arr.elements, el)
		}
		if !p.match(tokComma) {
			break
		}
	}
	rb, err := p.expect(tokRBracket)
	if err != nil {
		return nil, err
	}
	arr.end = rb.end
	return arr, nil
}

func (p *parser) parseObjectLiteral() (*ObjectExpr, error) {
	start := p.cur.start
	if _, err := p.expect(tokLBrace); err != nil {
		return nil, err
	}
	obj := &ObjectExpr{baseNode: baseNode{start: start}}
	for p.cur.kind != tokRBrace && p.cur.kind != tokEOF {
		pStart := p.cur.start
		if p.cur.kind == tokEllipsis {
			if err := p.advance(); err != nil {
				return nil, err
			}
			arg, err := p.parseAssignmentExpr(false)
			if err != nil {
				return nil, err
			}
			obj.properties = append(obj.properties, &ObjectProp{
				baseNode: baseNode{start: pStart, end: arg.nodeEnd()},
				isSpread: true,
				value:    arg,
			})
			if !p.match(tokComma) {
				break
			}
			continue
		}
		async := false
		gen := false
		isAccessor := false
		if p.isContextual("async") {
			st := p.save()
			if err := p.advance(); err != nil {
				return nil, err
			}
			if !p.cur.lineTerminatorBefore && p.cur.kind != tokColon && p.cur.kind != tokComma && p.cur.kind != tokRBrace && p.cur.kind != tokLParen && p.cur.kind != tokAssign {
				async = true
			} else {
				p.restore(st)
			}
		}
		if p.cur.kind == tokStar {
			gen = true
			if err := p.advance(); err != nil {
				return nil, err
			}
		}
		if !async && !gen && (p.isContextual("get") || p.isContextual("set")) {
			st := p.save()
			if err := p.advance(); err != nil {
				return nil, err
			}
			if p.cur.kind != tokColon && p.cur.kind != tokComma && p.cur.kind != tokRBrace && p.cur.kind != tokLParen && p.cur.kind != tokAssign {
				isAccessor = true
			} else {
				p.restore(st)
			}
		}
		key, isComputed, err := p.parsePropertyKey(false)
		if err != nil {
			return nil, err
		}
		if p.cur.kind == tokLParen {
			fn, err := p.parseMethodFunc(async, gen)
			if err != nil {
				return nil, err
			}
			obj.properties = append(obj.properties, &ObjectProp{
				baseNode:   baseNode{start: pStart, end: fn.end},
				isMethod:   true,
				isComputed: isComputed,
				key:        key,
				value:      fn,
			})
		} else if p.cur.kind == tokColon {
			if err := p.advance(); err != nil {
				return nil, err
			}
			val, err := p.parseAssignmentExpr(false)
			if err != nil {
				return nil, err
			}
			isProto := !isComputed && !isAccessor && !async && !gen && isProtoPropertyKey(key)
			if isProto {
				obj.hasProto = true
			}
			obj.properties = append(obj.properties, &ObjectProp{
				baseNode:   baseNode{start: pStart, end: val.nodeEnd()},
				isComputed: isComputed,
				isProto:    isProto,
				key:        key,
				value:      val,
			})
		} else {
			id, ok := key.(*IdentExpr)
			if !ok || isComputed {
				return nil, p.fail("expected ':' or '(' in object literal property")
			}
			val := expr(id)
			if p.cur.kind == tokAssign {
				if err := p.advance(); err != nil {
					return nil, err
				}
				rhs, err := p.parseAssignmentExpr(false)
				if err != nil {
					return nil, err
				}
				val = &AssignExpr{baseNode: baseNode{start: id.start, end: rhs.nodeEnd()}, operator: "=", left: id, right: rhs}
			}
			obj.properties = append(obj.properties, &ObjectProp{
				baseNode:    baseNode{start: pStart, end: val.nodeEnd()},
				isShorthand: true,
				key:         key,
				value:       val,
			})
		}
		if !p.match(tokComma) {
			break
		}
	}
	rb, err := p.expect(tokRBrace)
	if err != nil {
		return nil, err
	}
	obj.end = rb.end
	return obj, nil
}

func isProtoPropertyKey(key expr) bool {
	switch k := key.(type) {
	case *IdentExpr:
		return k.name == "__proto__"
	case *LiteralExpr:
		if k.kind == litString {
			u, ok := unquoteSimpleString(k.raw)
			return ok && u == "__proto__"
		}
	}
	return false
}

func isReturnThisBody(s string) bool {
	t := strings.TrimSpace(s)
	t = strings.TrimSuffix(t, ";")
	t = strings.TrimSpace(t)
	return t == "return this"
}
