package coldmoon

import (
	"strconv"
	"strings"
)

// MARK: - Scope Helpers

func (p *Parser) pushTSScope() *tsScopeDecls {
	if !p.allowTypes {
		return nil
	}
	decls := &tsScopeDecls{
		FunctionOverloads: make(map[string][]*tsFunctionSignature),
	}
	p.scopeStack = append(p.scopeStack, decls)
	return decls
}

func (p *Parser) popTSScope() {
	if !p.allowTypes || len(p.scopeStack) == 0 {
		return
	}
	p.scopeStack = p.scopeStack[:len(p.scopeStack)-1]
}

func (p *Parser) currentTSScope() *tsScopeDecls {
	if len(p.scopeStack) == 0 {
		return nil
	}
	return p.scopeStack[len(p.scopeStack)-1]
}

func (p *Parser) bindTSScope(owner any, decls *tsScopeDecls) {
	if p.typeInfo == nil || owner == nil || decls == nil {
		return
	}
	p.typeInfo.ScopeDecls[owner] = decls
}

func (p *Parser) recordSpan(node any, start int) {
	if p.typeInfo == nil || node == nil {
		return
	}
	end := p.tokenizer.PreviousToken.EndIndex
	if end < start {
		end = start
	}
	p.typeInfo.recordSpan(node, start, end)
}

func (p *Parser) hasFailedTypeArgs(offset int) bool {
	if p.failedTypeArgOffsets == nil {
		return false
	}
	_, ok := p.failedTypeArgOffsets[offset]
	return ok
}

func (p *Parser) markFailedTypeArgs(offset int) {
	if p.failedTypeArgOffsets == nil {
		p.failedTypeArgOffsets = make(map[int]struct{})
	}
	p.failedTypeArgOffsets[offset] = struct{}{}
}

// MARK: - TypeScript Lookahead Helpers

func (p *Parser) isTSIdentifierNameToken(tok Token) bool {
	if tok.Type == TIdentifier {
		return true
	}
	_, isKw := keywordsMap[tok.Value]
	return isKw
}

func (p *Parser) isTSTypeAliasStart() bool {
	if !p.allowTypes || !p.isContextualKeyword("type") {
		return false
	}
	if p.hasLineTerminatorBetween(p.tokenizer.CurrentToken, p.tokenizer.NextToken) {
		return false
	}
	return p.tokenizer.NextToken.Type == TIdentifier
}

func (p *Parser) isTSInterfaceStart() bool {
	if !p.allowTypes || !p.isContextualKeyword("interface") {
		return false
	}
	if p.hasLineTerminatorBetween(p.tokenizer.CurrentToken, p.tokenizer.NextToken) {
		return false
	}
	return p.tokenizer.NextToken.Type == TIdentifier
}

func (p *Parser) isTSEnumStart() bool {
	if !p.allowTypes {
		return false
	}
	cur := p.tokenizer.CurrentToken
	next := p.tokenizer.NextToken
	if cur.Type == TIdentifier && cur.Value == "enum" {
		return !p.hasLineTerminatorBetween(cur, next) && next.Type == TIdentifier
	}
	if cur.Type == TConst && next.Type == TIdentifier && next.Value == "enum" && !p.hasLineTerminatorBetween(cur, next) {
		p.tokenizer.store()
		defer p.tokenizer.restore()
		p.tokenizer.Next() // consume const
		enumTok := p.tokenizer.CurrentToken
		afterEnum := p.tokenizer.NextToken
		return !p.hasLineTerminatorBetween(enumTok, afterEnum) && afterEnum.Type == TIdentifier
	}
	return false
}

func (p *Parser) isTSAbstractClassStart() bool {
	if !p.allowTypes || !p.isContextualKeyword("abstract") {
		return false
	}
	if p.hasLineTerminatorBetween(p.tokenizer.CurrentToken, p.tokenizer.NextToken) {
		return false
	}
	return p.tokenizer.NextToken.Type == TClass
}

func (p *Parser) isTSDeclareStart() bool {
	if !p.allowTypes || !p.isContextualKeyword("declare") {
		return false
	}
	if p.hasLineTerminatorBetween(p.tokenizer.CurrentToken, p.tokenizer.NextToken) {
		return false
	}
	next := p.tokenizer.NextToken
	switch next.Type {
	case TConst, TLet, TFunction, TClass:
		return true
	case TIdentifier:
		switch next.Value {
		case "async", "abstract", "type", "interface", "enum", "namespace", "module", "global", "var":
			return true
		}
	}
	return false
}

func (p *Parser) isTSNamespaceStart() bool {
	if !p.allowTypes || !p.isContextualKeyword("namespace") {
		return false
	}
	if p.hasLineTerminatorBetween(p.tokenizer.CurrentToken, p.tokenizer.NextToken) {
		return false
	}
	return p.tokenizer.NextToken.Type == TIdentifier
}

// isImportTypeModifier checks whether the current contextual "type" token
// right after `import` introduces a type-only import (`import type ...`).
func (p *Parser) isImportTypeModifier() bool {
	if !p.allowTypes || !p.isContextualKeyword("type") {
		return false
	}
	next := p.tokenizer.NextToken
	switch next.Type {
	case TLeftBrace, TStar:
		return true
	case TIdentifier:
		if next.Value != "from" {
			return true
		}
		// Disambiguate `import type from "m"` vs `import type from from "m"`.
		p.tokenizer.store()
		defer p.tokenizer.restore()
		p.tokenizer.Next() // consume "type"
		p.tokenizer.Next() // consume first "from"
		return p.isContextualKeyword("from")
	default:
		return false
	}
}

// isInlineTypeSpecifierModifier checks whether the current "type" token inside
// `import { ... }` or `export { ... }` is an inline type-only modifier rather
// than a specifier named `type`.
func (p *Parser) isInlineTypeSpecifierModifier() bool {
	if !p.allowTypes || !p.isContextualKeyword("type") {
		return false
	}
	next := p.tokenizer.NextToken
	if next.Type == TComma || next.Type == TRightBrace {
		return false
	}
	if next.Type == TIdentifier && next.Value == "as" {
		// Check token after `as`:
		// `{ type as foo }` -> value named `type` aliased to `foo`
		// `{ type as }` -> type-only named `as`
		// `{ type as as foo }` -> type-only named `as` aliased to `foo`
		p.tokenizer.store()
		defer p.tokenizer.restore()
		p.tokenizer.Next() // consume "type"
		p.tokenizer.Next() // consume "as"
		after := p.tokenizer.CurrentToken
		if after.Type == TComma || after.Type == TRightBrace {
			return true
		}
		return after.Type == TIdentifier && after.Value == "as"
	}
	return p.isTSIdentifierNameToken(next) || next.Type == TString
}

// MARK: - Top-Level & Block TypeScript Declarations

func (p *Parser) parseTSTypeAliasDeclaration(exported bool) {
	start := p.tokenizer.CurrentStartIndex()
	p.mustMatchContextualKeyword("type")
	nameStart := p.tokenizer.CurrentStartIndex()
	name := string(p.bindingIdentifier())
	nameEnd := p.tokenizer.PreviousToken.EndIndex
	var typeParams []*tsTypeParamDecl
	if p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	p.tokenizer.MustMatch(TEquals)
	aliased := p.parseTSType()
	p.automaticSemicolonInsertion()
	if scope := p.currentTSScope(); scope != nil {
		decl := &tsTypeAliasDecl{
			Name:       name,
			TypeParams: typeParams,
			Type:       aliased,
			Exported:   exported,
			Span:       tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
		p.typeInfo.recordNameSpan(decl, nameStart, nameEnd)
		scope.TypeAliases = append(scope.TypeAliases, decl)
	}
}

func (p *Parser) parseTSInterfaceDeclaration(exported bool) {
	start := p.tokenizer.CurrentStartIndex()
	p.mustMatchContextualKeyword("interface")
	nameStart := p.tokenizer.CurrentStartIndex()
	name := string(p.bindingIdentifier())
	nameEnd := p.tokenizer.PreviousToken.EndIndex
	var typeParams []*tsTypeParamDecl
	if p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	var extendsRefs []*tsTypeReference
	if p.matchContextualKeyword("extends") {
		for {
			ref := p.parseTSTypeReference()
			extendsRefs = append(extendsRefs, ref)
			if !p.tokenizer.Match(TComma) {
				break
			}
		}
	}
	members := p.parseTSObjectTypeMembers()
	if scope := p.currentTSScope(); scope != nil {
		decl := &tsInterfaceDecl{
			Name:       name,
			TypeParams: typeParams,
			Extends:    extendsRefs,
			Members:    members,
			Exported:   exported,
			Span:       tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
		p.typeInfo.recordNameSpan(decl, nameStart, nameEnd)
		scope.Interfaces = append(scope.Interfaces, decl)
	}
}

func (p *Parser) parseTSEnumDeclaration(exported bool, isDeclare bool) *LexicalDeclaration {
	start := p.tokenizer.CurrentStartIndex()
	isConst := false
	if p.tokenizer.Match(TConst) {
		isConst = true
	}
	p.mustMatchContextualKeyword("enum")
	nameStart := p.tokenizer.CurrentStartIndex()
	name := p.bindingIdentifier()
	nameEnd := p.tokenizer.PreviousToken.EndIndex
	p.tokenizer.MustMatch(TLeftBrace)

	var members []*EnumMember
	for p.tokenizer.CurrentToken.Type != TRightBrace && p.tokenizer.CurrentToken.Type != TEOF {
		memberStart := p.tokenizer.CurrentStartIndex()
		var memberName string
		isIdent := false
		tok := p.tokenizer.CurrentToken
		switch tok.Type {
		case TString:
			memberName = p.stringLiteral().Value
		case TIdentifier:
			memberName = tok.Value
			isIdent = true
			p.tokenizer.Next()
		default:
			if p.isTSIdentifierNameToken(tok) {
				memberName = tok.Value
				isIdent = true
				p.tokenizer.Next()
			} else {
				panic(p.parseFailure("enum member requires an identifier or string literal name"))
			}
		}

		var init Expression
		if p.tokenizer.Match(TEquals) {
			init = p.expression(p.acceptContextHigherThan(TComma))
		}
		memberEnd := p.tokenizer.PreviousToken.EndIndex
		members = append(members, &EnumMember{
			Name:         memberName,
			IsIdentifier: isIdent,
			Initializer:  init,
			Span:         tsSpan{Start: memberStart, End: memberEnd},
		})
		if !p.tokenizer.Match(TComma) {
			break
		}
	}
	p.tokenizer.MustMatch(TRightBrace)
	end := p.tokenizer.PreviousToken.EndIndex

	var runtimeDecl *LexicalDeclaration
	if !isDeclare {
		enumExpr := &EnumExpression{
			Name:    name,
			IsConst: isConst,
			Members: members,
		}
		binding := &LexicalBinding{
			Identifier:  name,
			Initializer: enumExpr,
		}
		runtimeDecl = &LexicalDeclaration{
			Type: LetOrConstConst,
			BindingList: &BindingList{
				Items: []*LexicalBinding{binding},
			},
		}
		if p.typeInfo != nil {
			p.typeInfo.recordSpan(enumExpr, start, end)
			p.typeInfo.recordSpan(binding, start, end)
			p.typeInfo.recordSpan(runtimeDecl, start, end)
		}
	}

	if scope := p.currentTSScope(); scope != nil {
		enumDecl := &tsEnumDecl{
			Name:        string(name),
			IsConst:     isConst,
			IsDeclare:   isDeclare,
			Exported:    exported,
			Members:     members,
			RuntimeDecl: runtimeDecl,
			Span:        tsSpan{Start: start, End: end},
		}
		p.typeInfo.recordNameSpan(enumDecl, nameStart, nameEnd)
		scope.Enums = append(scope.Enums, enumDecl)
	}
	if runtimeDecl != nil && p.typeInfo != nil {
		p.typeInfo.recordNameSpan(runtimeDecl.BindingList.Items[0], nameStart, nameEnd)
	}
	return runtimeDecl
}

func (p *Parser) parseTSDeclareDeclaration(exported bool) {
	start := p.tokenizer.CurrentStartIndex()
	p.mustMatchContextualKeyword("declare")
	cur := p.tokenizer.CurrentToken

	switch {
	case p.isTSTypeAliasStart():
		p.parseTSTypeAliasDeclaration(exported)
		return
	case p.isTSInterfaceStart():
		p.parseTSInterfaceDeclaration(exported)
		return
	case p.isTSEnumStart():
		p.parseTSEnumDeclaration(exported, true)
		return
	case cur.Type == TConst || cur.Type == TLet || (cur.Type == TIdentifier && cur.Value == "var"):
		kind := tsAmbientLet
		if cur.Type == TConst {
			kind = tsAmbientConst
		}
		p.tokenizer.Next()
		for {
			bindStart := p.tokenizer.CurrentStartIndex()
			name := string(p.bindingIdentifier())
			nameEnd := p.tokenizer.PreviousToken.EndIndex
			var ann tsTypeNode
			if p.tokenizer.Match(TColon) {
				ann = p.parseTSType()
			}
			if scope := p.currentTSScope(); scope != nil {
				decl := &tsAmbientValueDecl{
					Kind:     kind,
					Name:     name,
					Exported: exported,
					Type:     ann,
					Span:     tsSpan{Start: bindStart, End: p.tokenizer.PreviousToken.EndIndex},
				}
				p.typeInfo.recordNameSpan(decl, bindStart, nameEnd)
				scope.AmbientValues = append(scope.AmbientValues, decl)
			}
			if !p.tokenizer.Match(TComma) {
				break
			}
		}
		p.automaticSemicolonInsertion()
		return
	case cur.Type == TFunction || (p.isContextualKeyword("async") && p.tokenizer.NextToken.Type == TFunction):
		isAsync := p.matchContextualKeyword("async")
		p.tokenizer.MustMatch(TFunction)
		isGen := p.tokenizer.Match(TStar)
		nameStart := p.tokenizer.CurrentStartIndex()
		name := string(p.bindingIdentifier())
		nameEnd := p.tokenizer.PreviousToken.EndIndex
		sig := p.parseTSFunctionSignatureRest(name, isAsync, isGen, exported, start)
		p.automaticSemicolonInsertion()
		if scope := p.currentTSScope(); scope != nil {
			decl := &tsAmbientValueDecl{
				Kind:        tsAmbientFunction,
				Name:        name,
				Exported:    exported,
				FunctionSig: sig,
				Span:        sig.Span,
			}
			p.typeInfo.recordNameSpan(decl, nameStart, nameEnd)
			scope.AmbientValues = append(scope.AmbientValues, decl)
		}
		return
	case cur.Type == TClass || p.isTSAbstractClassStart():
		isAbstract := p.matchContextualKeyword("abstract")
		p.tokenizer.MustMatch(TClass)
		name := string(p.bindingIdentifier())
		meta := &tsClassMeta{
			Name:       name,
			IsAbstract: isAbstract,
			Members:    make(map[any]*tsClassMemberMeta),
		}
		if p.tokenizer.CurrentToken.Type == TLessThan {
			meta.TypeParams = p.parseTSTypeParameters()
		}
		var superExpr Expression
		if p.matchContextualKeyword("extends") {
			superExpr = p.parseTSClassHeritageBase()
			if p.tokenizer.CurrentToken.Type == TLessThan {
				meta.SuperTypeArgs = p.parseTSTypeArguments()
			}
		}
		if p.matchContextualKeyword("implements") {
			for {
				meta.Implements = append(meta.Implements, p.parseTSTypeReference())
				if !p.tokenizer.Match(TComma) {
					break
				}
			}
		}
		p.tokenizer.MustMatch(TLeftBrace)
		for p.tokenizer.CurrentToken.Type != TRightBrace && p.tokenizer.CurrentToken.Type != TEOF {
			if p.tokenizer.Match(TSemicolon) {
				continue
			}
			member := p.parseTSAmbientClassMember()
			if member != nil {
				meta.ErasedMembers = append(meta.ErasedMembers, member)
			}
		}
		p.tokenizer.MustMatch(TRightBrace)
		meta.Span = tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex}
		if scope := p.currentTSScope(); scope != nil {
			scope.AmbientValues = append(scope.AmbientValues, &tsAmbientValueDecl{
				Kind:       tsAmbientClass,
				Name:       name,
				Exported:   exported,
				ClassMeta:  meta,
				SuperClass: superExpr,
				Span:       meta.Span,
			})
		}
		return
	case p.isContextualKeyword("namespace") || p.isContextualKeyword("module") || p.isContextualKeyword("global"):
		p.tokenizer.Next()
		if p.tokenizer.CurrentToken.Type == TString {
			p.stringLiteral()
		} else if p.tokenizer.CurrentToken.Type == TIdentifier {
			p.tokenizer.Next()
			for p.tokenizer.Match(TDot) {
				if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
					panic(p.parseFailure("expected identifier after '.' in ambient namespace"))
				}
				p.tokenizer.Next()
			}
		}
		if p.tokenizer.Match(TLeftBrace) {
			depth := 1
			for depth > 0 && p.tokenizer.CurrentToken.Type != TEOF {
				switch p.tokenizer.CurrentToken.Type {
				case TLeftBrace:
					depth++
				case TRightBrace:
					depth--
				}
				p.tokenizer.Next()
			}
			if depth != 0 {
				panic(p.parseFailure("unterminated ambient declaration block"))
			}
		} else {
			p.automaticSemicolonInsertion()
		}
		return
	default:
		panic(p.parseFailure("declare: expected declaration"))
	}
}

func (p *Parser) parseTSAmbientClassMember() *tsErasedClassMember {
	start := p.tokenizer.CurrentStartIndex()
	mods := p.parseTSClassMemberModifiers()

	// Index signature: [key: string]: ValueType
	if p.tokenizer.CurrentToken.Type == TLeftBracket && p.looksLikeTSIndexSignature() {
		idxName, idxType, valType := p.parseTSIndexSignatureBody()
		p.automaticSemicolonInsertion()
		return &tsErasedClassMember{
			Kind:          tsMemberIndex,
			Accessibility: mods.accessibility,
			IsStatic:      mods.isStatic,
			IsReadonly:    mods.isReadonly,
			IsDeclare:     true,
			IndexName:     idxName,
			IndexType:     idxType,
			FieldType:     valType,
			Span:          tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}

	isAsync := false
	isGet := false
	isSet := false
	if p.isContextualKeyword("async") && p.tokenizer.NextToken.Type != TLeftParen && p.tokenizer.NextToken.Type != TColon && p.tokenizer.NextToken.Type != TQuestion && p.tokenizer.NextToken.Type != TLessThan {
		isAsync = true
		p.tokenizer.Next()
	} else if p.isContextualKeyword("get") && p.tokenizer.NextToken.Type != TLeftParen && p.tokenizer.NextToken.Type != TColon && p.tokenizer.NextToken.Type != TQuestion && p.tokenizer.NextToken.Type != TLessThan {
		isGet = true
		p.tokenizer.Next()
	} else if p.isContextualKeyword("set") && p.tokenizer.NextToken.Type != TLeftParen && p.tokenizer.NextToken.Type != TColon && p.tokenizer.NextToken.Type != TQuestion && p.tokenizer.NextToken.Type != TLessThan {
		isSet = true
		p.tokenizer.Next()
	}

	name, ok := p.parseTSMemberNameString()
	if !ok {
		panic(p.parseFailure("ambient class member requires a name"))
	}
	optional := p.tokenizer.Match(TQuestion)
	definite := !optional && p.tokenizer.Match(TNot)

	if p.tokenizer.CurrentToken.Type == TLessThan || p.tokenizer.CurrentToken.Type == TLeftParen {
		sig := p.parseTSFunctionSignatureRest(name, isAsync, false, false, start)
		p.automaticSemicolonInsertion()
		kind := tsMemberMethod
		if isGet {
			kind = tsMemberGetter
		} else if isSet {
			kind = tsMemberSetter
		}
		return &tsErasedClassMember{
			Kind:          kind,
			Name:          name,
			Accessibility: mods.accessibility,
			IsStatic:      mods.isStatic,
			IsReadonly:    mods.isReadonly,
			IsOverride:    mods.isOverride,
			IsAbstract:    mods.isAbstract,
			IsDeclare:     true,
			Optional:      optional,
			Signature:     sig,
			Span:          tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}

	var fieldType tsTypeNode
	if p.tokenizer.Match(TColon) {
		fieldType = p.parseTSType()
	}
	p.automaticSemicolonInsertion()
	return &tsErasedClassMember{
		Kind:          tsMemberProperty,
		Name:          name,
		Accessibility: mods.accessibility,
		IsStatic:      mods.isStatic,
		IsReadonly:    mods.isReadonly,
		IsOverride:    mods.isOverride,
		IsAbstract:    mods.isAbstract,
		IsDeclare:     true,
		Optional:      optional,
		Definite:      definite,
		FieldType:     fieldType,
		Span:          tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) parseTSFunctionSignatureRest(name string, isAsync, isGenerator, exported bool, start int) *tsFunctionSignature {
	var typeParams []*tsTypeParamDecl
	if p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	p.tokenizer.MustMatch(TLeftParen)
	var params *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		params, paramMetas, thisType = p.formalParametersTS(false)
	})
	_ = params
	p.tokenizer.MustMatch(TRightParen)
	var returnType tsTypeNode
	if p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	return &tsFunctionSignature{
		Name:        name,
		TypeParams:  typeParams,
		ThisType:    thisType,
		Params:      paramMetas,
		ReturnType:  returnType,
		IsAsync:     isAsync,
		IsGenerator: isGenerator,
		Exported:    exported,
		Span:        tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

// MARK: - Class Modifiers & Heritage

type tsClassMemberModifiers struct {
	accessibility tsAccessibility
	hasAccess     bool
	isStatic      bool
	isReadonly    bool
	isOverride    bool
	isAbstract    bool
	isDeclare     bool
	isAccessor    bool
}

func (p *Parser) isClassMemberModifierKeyword(keyword string) bool {
	if !p.isContextualKeyword(keyword) {
		return false
	}
	if p.hasLineTerminatorBetween(p.tokenizer.CurrentToken, p.tokenizer.NextToken) {
		return false
	}
	switch p.tokenizer.NextToken.Type {
	case TEquals, TLeftParen, TSemicolon, TRightBrace, TColon, TQuestion, TNot, TLessThan:
		return false
	default:
		return true
	}
}

func (p *Parser) parseTSClassMemberModifiers() tsClassMemberModifiers {
	var mods tsClassMemberModifiers
	for {
		switch {
		case p.isClassMemberModifierKeyword("public"):
			mods.accessibility = tsAccessPublic
			mods.hasAccess = true
			p.tokenizer.Next()
		case p.isClassMemberModifierKeyword("protected"):
			mods.accessibility = tsAccessProtected
			mods.hasAccess = true
			p.tokenizer.Next()
		case p.isClassMemberModifierKeyword("private"):
			mods.accessibility = tsAccessPrivate
			mods.hasAccess = true
			p.tokenizer.Next()
		case p.isStaticClassModifier():
			mods.isStatic = true
			p.tokenizer.Next()
		case p.allowTypes && p.isClassMemberModifierKeyword("readonly"):
			mods.isReadonly = true
			p.tokenizer.Next()
		case p.allowTypes && p.isClassMemberModifierKeyword("override"):
			mods.isOverride = true
			p.tokenizer.Next()
		case p.allowTypes && p.isClassMemberModifierKeyword("abstract"):
			mods.isAbstract = true
			p.tokenizer.Next()
		case p.allowTypes && p.isClassMemberModifierKeyword("declare"):
			mods.isDeclare = true
			p.tokenizer.Next()
		case p.allowTypes && p.isClassMemberModifierKeyword("accessor"):
			mods.isAccessor = true
			p.tokenizer.Next()
		default:
			return mods
		}
	}
}

// parseTSClassHeritageBase parses the LeftHandSideExpression after `extends`
// without swallowing generic `<TypeArguments>` or `implements` into relational
// expressions.
func (p *Parser) parseTSClassHeritageBase() Expression {
	if p.tokenizer.CurrentToken.Type == TSlash {
		p.tokenizer.ReinterpretCurrentSlashAsRegularExpression()
	}
	// Precedence 16 (`new` / member / call) stays strictly above relational `<`
	// (precedence 9) so `extends Base<T> implements I {` never parses `<` as
	// less-than while still supporting `extends Mixin(Base)` and `extends a.b`.
	return p.expression(&acceptContext{precedence: 16})
}

func (p *Parser) looksLikeTSIndexSignature() bool {
	if p.tokenizer.CurrentToken.Type != TLeftBracket {
		return false
	}
	p.tokenizer.store()
	defer p.tokenizer.restore()
	p.tokenizer.Next() // consume '['
	if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
		return false
	}
	p.tokenizer.Next()
	return p.tokenizer.CurrentToken.Type == TColon
}

func (p *Parser) parseTSIndexSignatureBody() (indexName string, indexType tsTypeNode, valueType tsTypeNode) {
	p.tokenizer.MustMatch(TLeftBracket)
	if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
		panic(p.parseFailure("index signature requires a parameter name"))
	}
	indexName = p.tokenizer.CurrentToken.Value
	p.tokenizer.Next()
	p.tokenizer.MustMatch(TColon)
	indexType = p.parseTSType()
	p.tokenizer.MustMatch(TRightBracket)
	p.tokenizer.MustMatch(TColon)
	valueType = p.parseTSType()
	return
}

// MARK: - TypeScript Parameters & Bindings

func (p *Parser) formalParametersTS(isConstructor bool) (*FormalParameters, []*tsParamMeta, tsTypeNode) {
	var items []FormalParametersItem
	var metas []*tsParamMeta
	var thisType tsTypeNode

	for {
		t := p.tokenizer.CurrentToken
		if t.Type == TRightParen || t.Type == TEOF {
			break
		}

		// Optional TypeScript `this: Type` fake first parameter (erased at runtime).
		if p.allowTypes && len(items) == 0 && thisType == nil && t.Type == TThis {
			p.tokenizer.Next()
			if p.tokenizer.Match(TColon) {
				thisType = p.parseTSType()
			}
			if p.tokenizer.Match(TComma) {
				continue
			}
			break
		}

		paramStart := p.tokenizer.CurrentStartIndex()

		// Reject TypeScript constructor parameter properties (`constructor(public x: number)`).
		if p.allowTypes && isConstructor &&
			(p.isClassMemberModifierKeyword("public") ||
				p.isClassMemberModifierKeyword("private") ||
				p.isClassMemberModifierKeyword("protected") ||
				p.isClassMemberModifierKeyword("readonly") ||
				p.isClassMemberModifierKeyword("override")) {
			panic(p.earlyError("constructor parameter properties are not supported; declare class fields explicitly"))
		}

		if b, ok := p.bindingRestElement(); ok {
			var restType tsTypeNode
			if p.allowTypes && p.tokenizer.Match(TColon) {
				restType = p.parseTSType()
			}
			items = append(items, &FormalParameterFunctionRestParameter{
				BindingRestElement: b,
			})
			restName := ""
			if id, ok := b.(*BindingRestElementIdentifier); ok {
				restName = string(id.Identifier)
			}
			if p.allowTypes {
				metas = append(metas, &tsParamMeta{
					Name: restName,
					Type: restType,
					Rest: true,
					Span: tsSpan{Start: paramStart, End: p.tokenizer.PreviousToken.EndIndex},
				})
			}
			p.tokenizer.Match(TComma)
			break
		}

		if b, meta, ok := p.bindingElementTS(); ok {
			items = append(items, &FormalParameter{
				BindingElement: b,
			})
			if p.allowTypes {
				meta.Span.Start = paramStart
				metas = append(metas, meta)
			}
			p.tokenizer.Match(TComma)
		} else {
			panic(p.parseFailure("formalParameters: expected binding element"))
		}
	}

	return &FormalParameters{Items: items}, metas, thisType
}

func (p *Parser) bindingElementTS() (b *BindingElement, meta *tsParamMeta, ok bool) {
	if !p.allowTypes {
		elem, ok := p.bindingElement()
		return elem, nil, ok
	}

	start := p.tokenizer.CurrentStartIndex()
	if p.tokenizer.CurrentToken.Type == TLeftBrace || p.tokenizer.CurrentToken.Type == TLeftBracket {
		pattern := p.bindingPattern()
		optional := p.tokenizer.Match(TQuestion)
		var ann tsTypeNode
		if p.tokenizer.Match(TColon) {
			ann = p.parseTSType()
		}
		var initializer Expression
		if p.tokenizer.Match(TEquals) {
			if optional {
				panic(p.earlyError("parameter cannot have both '?' and an initializer"))
			}
			initializer = p.expression(p.acceptContextHigherThan(TComma))
		}
		elem := &BindingElement{
			BindingPattern: pattern,
			Initializer:    initializer,
		}
		return elem, &tsParamMeta{
			Type:     ann,
			Optional: optional || initializer != nil,
			Span:     tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}, true
	}

	if p.tokenizer.CurrentToken.Type != TIdentifier {
		return nil, nil, false
	}
	identifier := p.bindingIdentifier()
	optional := p.tokenizer.Match(TQuestion)
	var ann tsTypeNode
	if p.tokenizer.Match(TColon) {
		ann = p.parseTSType()
	}
	var init Expression
	if p.tokenizer.Match(TEquals) {
		if optional {
			panic(p.earlyError("parameter cannot have both '?' and an initializer"))
		}
		init = p.expression(p.acceptContextHigherThan(TComma))
	}
	elem := &BindingElement{
		SingleNameBinding: &SingleNameBinding{
			BindingIdentifier: identifier,
			Initializer:       init,
		},
	}
	return elem, &tsParamMeta{
		Name:     string(identifier),
		Type:     ann,
		Optional: optional || init != nil,
		Span:     tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}, true
}

// MARK: - Generic Call / Instantiation Disambiguation

// tryParseGenericCallOrInstantiation speculatively parses `<TypeArguments>`
// after a primary/member/call expression. It commits when followed by `(`,
// template literal, or a TS 4.7 instantiation boundary, and rolls back (caching
// the failed offset for O(n) worst-case complexity) for ordinary `<` comparisons.
func (p *Parser) tryParseGenericCallOrInstantiation(left Expression) (Expression, bool) {
	ltStart := p.tokenizer.CurrentStartIndex()
	if p.hasFailedTypeArgs(ltStart) {
		return nil, false
	}

	type genericResult struct {
		expr Expression
	}

	res, ok := parserRecoverOk(p, func() genericResult {
		typeArgs := p.parseTSTypeArguments()
		next := p.tokenizer.CurrentToken

		// Generic call: foo<T>(args)
		if next.Type == TLeftParen {
			if p.callExpressionForbidden {
				// Inside `new Foo<T>(args)`: record type arguments on callee so
				// `newExpression()` transfers them to the constructed NewExpression.
				if p.typeInfo != nil {
					p.typeInfo.addWrapper(left, tsExprWrapper{
						Kind:     tsWrapInstantiation,
						TypeArgs: typeArgs,
						Span:     tsSpan{Start: ltStart, End: p.tokenizer.PreviousToken.EndIndex},
					})
				}
				return genericResult{expr: left}
			}
			p.commitSpeculation()
			if chain, isOpt := left.(*OptionalExpression); isOpt {
				prop := &OptionalExpressionProperty{
					Arguments: p.arguments(),
					Call:      true,
				}
				chain.Properties = append(chain.Properties, prop)
				if p.typeInfo != nil {
					p.typeInfo.CallTypeArgs[prop] = typeArgs
					p.recordSpan(chain, ltStart)
				}
				return genericResult{expr: chain}
			}
			callExpr := p.callExpression(left)
			if p.typeInfo != nil {
				p.typeInfo.CallTypeArgs[callExpr] = typeArgs
				start := ltStart
				if s, ok := p.typeInfo.spanOf(left); ok {
					start = s.Start
				}
				p.recordSpan(callExpr, start)
			}
			return genericResult{expr: callExpr}
		}

		// Generic tagged template: tag<T>`...`
		if next.Type == TTemplateHead || next.Type == TNoSubstitutionTemplate {
			if _, optional := left.(*OptionalExpression); optional {
				p.commitSpeculation()
				panic(p.earlyError("optional chains cannot be used as tagged template tags"))
			}
			p.commitSpeculation()
			callExpr := &CallExpression{
				Callee:          left,
				TemplateLiteral: p.templateLiteral(true),
			}
			if p.typeInfo != nil {
				p.typeInfo.CallTypeArgs[callExpr] = typeArgs
				start := ltStart
				if s, ok := p.typeInfo.spanOf(left); ok {
					start = s.Start
				}
				p.recordSpan(callExpr, start)
			}
			return genericResult{expr: callExpr}
		}

		// TS 4.7 instantiation expression: `const f = id<number>;`
		if p.isValidInstantiationFollowToken(next) {
			if p.typeInfo != nil {
				p.typeInfo.addWrapper(left, tsExprWrapper{
					Kind:     tsWrapInstantiation,
					TypeArgs: typeArgs,
					Span:     tsSpan{Start: ltStart, End: p.tokenizer.PreviousToken.EndIndex},
				})
			}
			return genericResult{expr: left}
		}

		panic(p.parseFailure("not a generic call or instantiation expression"))
	})

	if !ok {
		p.markFailedTypeArgs(ltStart)
		return nil, false
	}
	return res.expr, true
}

func (p *Parser) isValidInstantiationFollowToken(tok Token) bool {
	switch tok.Type {
	case TSemicolon, TComma, TRightParen, TRightBracket, TRightBrace, TEOF,
		TStrictEquals, TStrictNotEquals, TAmpersandAmpersand, TPipePipe,
		TQuestionQuestion, TQuestion, TColon, TQuestionDot:
		return true
	case TIdentifier:
		if (tok.Value == "as" || tok.Value == "satisfies") && !p.followedByLineTerminator(p.tokenizer.PreviousToken) {
			return true
		}
		return p.followedByLineTerminator(p.tokenizer.PreviousToken)
	default:
		return false
	}
}

// MARK: - TypeScript Type Grammar (Never calls commitSpeculation!)

func (p *Parser) parseTSType() tsTypeNode {
	return p.parseTSTypeWithOptions(false)
}

func (p *Parser) parseTSReturnType() tsTypeNode {
	start := p.tokenizer.CurrentStartIndex()
	// `asserts this [is Type]` or `asserts param [is Type]`
	if p.isContextualKeyword("asserts") && !p.hasLineTerminatorBetween(p.tokenizer.CurrentToken, p.tokenizer.NextToken) {
		next := p.tokenizer.NextToken
		if next.Type == TThis || next.Type == TIdentifier {
			p.tokenizer.Next() // consume "asserts"
			isThis := p.tokenizer.CurrentToken.Type == TThis
			paramName := p.tokenizer.CurrentToken.Value
			p.tokenizer.Next()
			var predType tsTypeNode
			if p.isContextualKeyword("is") && !p.followedByLineTerminator(p.tokenizer.PreviousToken) {
				p.tokenizer.Next()
				predType = p.parseTSType()
			}
			return &tsTypePredicate{
				Asserts:   true,
				ParamName: paramName,
				IsThis:    isThis,
				Type:      predType,
				Span:      tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
			}
		}
	}

	// `this is Type` or `param is Type`
	if (p.tokenizer.CurrentToken.Type == TThis || p.tokenizer.CurrentToken.Type == TIdentifier) &&
		p.tokenizer.NextToken.Type == TIdentifier && p.tokenizer.NextToken.Value == "is" &&
		!p.hasLineTerminatorBetween(p.tokenizer.CurrentToken, p.tokenizer.NextToken) {
		isThis := p.tokenizer.CurrentToken.Type == TThis
		paramName := p.tokenizer.CurrentToken.Value
		p.tokenizer.Next() // consume param / this
		p.tokenizer.Next() // consume "is"
		predType := p.parseTSType()
		return &tsTypePredicate{
			ParamName: paramName,
			IsThis:    isThis,
			Type:      predType,
			Span:      tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}

	return p.parseTSType()
}

func (p *Parser) parseTSTypeWithOptions(disallowConditional bool) tsTypeNode {
	cur := p.tokenizer.CurrentToken

	// Constructor type: `[abstract] new [<T>](params) => ReturnType`
	if cur.Type == TNew || (p.isContextualKeyword("abstract") && p.tokenizer.NextToken.Type == TNew && !p.hasLineTerminatorBetween(cur, p.tokenizer.NextToken)) {
		return p.parseTSConstructorType()
	}

	// Generic function type: `<T>(params) => ReturnType`
	if cur.Type == TLessThan {
		return p.parseTSFunctionType(false, false)
	}

	// Non-generic function type `(params) => ReturnType` vs parenthesized type `(T)`
	if cur.Type == TLeftParen {
		if fnType, ok := parserRecoverOk(p, func() *tsFunctionType {
			return p.parseTSFunctionType(false, false)
		}); ok {
			return fnType
		}
	}

	return p.parseTSConditionalType(disallowConditional)
}

func (p *Parser) parseTSConstructorType() *tsFunctionType {
	isAbstract := p.matchContextualKeyword("abstract")
	return p.parseTSFunctionType(true, isAbstract)
}

func (p *Parser) parseTSFunctionType(isConstructor bool, isAbstract bool) *tsFunctionType {
	start := p.tokenizer.CurrentStartIndex()
	if isConstructor {
		p.tokenizer.MustMatch(TNew)
	}
	var typeParams []*tsTypeParamDecl
	if p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	thisType, params := p.parseTSTypeParameterList()
	p.tokenizer.MustMatch(TArrow)
	ret := p.parseTSReturnType()
	return &tsFunctionType{
		IsConstructor: isConstructor,
		IsAbstract:    isAbstract,
		TypeParams:    typeParams,
		ThisType:      thisType,
		Params:        params,
		ReturnType:    ret,
		Span:          tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) parseTSTypeParameterList() (tsTypeNode, []*tsParamType) {
	p.tokenizer.MustMatch(TLeftParen)
	var thisType tsTypeNode
	var params []*tsParamType
	for p.tokenizer.CurrentToken.Type != TRightParen && p.tokenizer.CurrentToken.Type != TEOF {
		paramStart := p.tokenizer.CurrentStartIndex()
		if len(params) == 0 && thisType == nil && p.tokenizer.CurrentToken.Type == TThis {
			p.tokenizer.Next()
			p.tokenizer.MustMatch(TColon)
			thisType = p.parseTSType()
			if !p.tokenizer.Match(TComma) {
				break
			}
			continue
		}
		rest := p.tokenizer.Match(TDotDotDot)
		var name string
		optional := false
		var paramType tsTypeNode

		// Destructured parameter in type signature: `({ a }: T)` or `([a]: T)`
		if p.tokenizer.CurrentToken.Type == TLeftBrace || p.tokenizer.CurrentToken.Type == TLeftBracket {
			p.bindingPattern()
			optional = p.tokenizer.Match(TQuestion)
			if p.tokenizer.Match(TColon) {
				paramType = p.parseTSType()
			}
		} else {
			if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
				panic(p.parseFailure("function type parameter requires a name"))
			}
			name = p.tokenizer.CurrentToken.Value
			p.tokenizer.Next()
			optional = p.tokenizer.Match(TQuestion)
			if p.tokenizer.Match(TColon) {
				paramType = p.parseTSType()
			} else {
				paramType = &tsKeywordType{Kind: "any", Span: tsSpan{Start: paramStart, End: p.tokenizer.PreviousToken.EndIndex}}
			}
		}

		params = append(params, &tsParamType{
			Name:     name,
			Type:     paramType,
			Optional: optional,
			Rest:     rest,
			Span:     tsSpan{Start: paramStart, End: p.tokenizer.PreviousToken.EndIndex},
		})
		if !p.tokenizer.Match(TComma) {
			break
		}
	}
	p.tokenizer.MustMatch(TRightParen)
	return thisType, params
}

func (p *Parser) parseTSConditionalType(disallowConditional bool) tsTypeNode {
	start := p.tokenizer.CurrentStartIndex()
	checkType := p.parseTSUnionType()
	if !disallowConditional && p.isContextualKeyword("extends") {
		p.tokenizer.Next()
		extendsType := p.parseTSTypeWithOptions(true)
		p.tokenizer.MustMatch(TQuestion)
		trueType := p.parseTSType()
		p.tokenizer.MustMatch(TColon)
		falseType := p.parseTSType()
		return &tsConditionalType{
			CheckType:   checkType,
			ExtendsType: extendsType,
			TrueType:    trueType,
			FalseType:   falseType,
			Span:        tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}
	return checkType
}

func (p *Parser) parseTSUnionType() tsTypeNode {
	start := p.tokenizer.CurrentStartIndex()
	leadingPipe := p.tokenizer.Match(TPipe)
	first := p.parseTSIntersectionType()
	if p.tokenizer.CurrentToken.Type != TPipe {
		if leadingPipe {
			return &tsUnionType{
				Types: []tsTypeNode{first},
				Span:  tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
			}
		}
		return first
	}
	types := []tsTypeNode{first}
	for p.tokenizer.Match(TPipe) {
		types = append(types, p.parseTSIntersectionType())
	}
	return &tsUnionType{
		Types: types,
		Span:  tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) parseTSIntersectionType() tsTypeNode {
	start := p.tokenizer.CurrentStartIndex()
	leadingAmp := p.tokenizer.Match(TAmpersand)
	first := p.parseTSTypeOperator()
	if p.tokenizer.CurrentToken.Type != TAmpersand {
		if leadingAmp {
			return &tsIntersectionType{
				Types: []tsTypeNode{first},
				Span:  tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
			}
		}
		return first
	}
	types := []tsTypeNode{first}
	for p.tokenizer.Match(TAmpersand) {
		types = append(types, p.parseTSTypeOperator())
	}
	return &tsIntersectionType{
		Types: types,
		Span:  tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) parseTSTypeOperator() tsTypeNode {
	start := p.tokenizer.CurrentStartIndex()
	if p.isContextualKeyword("keyof") || p.isContextualKeyword("readonly") || p.isContextualKeyword("unique") {
		op := p.tokenizer.CurrentToken.Value
		p.tokenizer.Next()
		operand := p.parseTSTypeOperator()
		return &tsTypeOperator{
			Operator: op,
			Operand:  operand,
			Span:     tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}
	if p.isContextualKeyword("infer") {
		p.tokenizer.Next()
		if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
			panic(p.parseFailure("infer requires a type parameter name"))
		}
		name := p.tokenizer.CurrentToken.Value
		p.tokenizer.Next()
		var constraint tsTypeNode
		if p.matchContextualKeyword("extends") {
			constraint = p.parseTSTypeOperator()
		}
		return &tsInferType{
			Name:       name,
			Constraint: constraint,
			Span:       tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}
	return p.parseTSPostfixType()
}

func (p *Parser) parseTSPostfixType() tsTypeNode {
	start := p.tokenizer.CurrentStartIndex()
	base := p.parseTSPrimaryType()
	for p.tokenizer.CurrentToken.Type == TLeftBracket {
		p.tokenizer.Next()
		if p.tokenizer.Match(TRightBracket) {
			base = &tsArrayType{
				Element: base,
				Span:    tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
			}
			continue
		}
		index := p.parseTSType()
		p.tokenizer.MustMatch(TRightBracket)
		base = &tsIndexedAccessType{
			ObjectType: base,
			IndexType:  index,
			Span:       tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}
	return base
}

func (p *Parser) parseTSPrimaryType() tsTypeNode {
	start := p.tokenizer.CurrentStartIndex()
	cur := p.tokenizer.CurrentToken

	switch cur.Type {
	case TLeftParen:
		p.tokenizer.Next()
		inner := p.parseTSType()
		p.tokenizer.MustMatch(TRightParen)
		return &tsParenthesizedType{
			Inner: inner,
			Span:  tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	case TLeftBracket:
		return p.parseTSTupleType()
	case TLeftBrace:
		if p.looksLikeTSMappedType() {
			return p.parseTSMappedType()
		}
		members := p.parseTSObjectTypeMembers()
		return &tsObjectType{
			Members: members,
			Span:    tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	case TTypeof:
		return p.parseTSTypeQuery()
	case TImport:
		return p.parseTSImportType()
	case TString:
		lit := p.stringLiteral()
		return &tsLiteralType{
			Kind:      "string",
			StringVal: lit.Value,
			Span:      tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	case TNumber:
		num := p.numericLiteral()
		val, _ := strconv.ParseFloat(num.Value, 64)
		return &tsLiteralType{
			Kind:      "number",
			NumberVal: val,
			Span:      tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	case TBigInt:
		num := p.numericLiteral()
		return &tsLiteralType{
			Kind:      "bigint",
			BigIntVal: num.Value,
			Span:      tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	case TMinus:
		p.tokenizer.Next()
		if p.tokenizer.CurrentToken.Type == TNumber {
			num := p.numericLiteral()
			val, _ := strconv.ParseFloat(num.Value, 64)
			return &tsLiteralType{
				Kind:      "number",
				NumberVal: -val,
				Span:      tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
			}
		}
		if p.tokenizer.CurrentToken.Type == TBigInt {
			num := p.numericLiteral()
			return &tsLiteralType{
				Kind:      "bigint",
				BigIntVal: "-" + num.Value,
				Span:      tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
			}
		}
		panic(p.parseFailure("expected numeric literal after '-' in type"))
	case TTrue, TFalse:
		val := cur.Type == TTrue
		p.tokenizer.Next()
		return &tsLiteralType{
			Kind:    "boolean",
			BoolVal: val,
			Span:    tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	case TNull:
		p.tokenizer.Next()
		return &tsKeywordType{Kind: "null", Span: tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex}}
	case TThis:
		p.tokenizer.Next()
		return &tsKeywordType{Kind: "this", Span: tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex}}
	case TNoSubstitutionTemplate, TTemplateHead:
		return p.parseTSTemplateLiteralType()
	case TIdentifier:
		if isTSBuiltinKeywordType(cur.Value) && p.tokenizer.NextToken.Type != TDot && p.tokenizer.NextToken.Type != TLessThan {
			p.tokenizer.Next()
			return &tsKeywordType{Kind: cur.Value, Span: tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex}}
		}
		return p.parseTSTypeReference()
	default:
		panic(p.parseFailure("expected type, got " + strconv.Quote(cur.Value)))
	}
}

func isTSBuiltinKeywordType(name string) bool {
	switch name {
	case "any", "unknown", "never", "void", "undefined", "boolean", "number", "string", "bigint", "symbol", "object":
		return true
	default:
		return false
	}
}

func (p *Parser) parseTSTypeReference() *tsTypeReference {
	start := p.tokenizer.CurrentStartIndex()
	if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
		panic(p.parseFailure("expected type name"))
	}
	names := []string{p.tokenizer.CurrentToken.Value}
	p.tokenizer.Next()
	for p.tokenizer.Match(TDot) {
		if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
			panic(p.parseFailure("expected qualified type name after '.'"))
		}
		names = append(names, p.tokenizer.CurrentToken.Value)
		p.tokenizer.Next()
	}
	var typeArgs []tsTypeNode
	if p.tokenizer.CurrentToken.Type == TLessThan {
		typeArgs = p.parseTSTypeArguments()
	}
	return &tsTypeReference{
		Name:     names,
		TypeArgs: typeArgs,
		Span:     tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) parseTSTypeQuery() tsTypeNode {
	start := p.tokenizer.CurrentStartIndex()
	p.tokenizer.MustMatch(TTypeof)
	if p.tokenizer.CurrentToken.Type == TImport {
		return p.parseTSImportType()
	}
	if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) && p.tokenizer.CurrentToken.Type != TThis {
		panic(p.parseFailure("typeof type query requires an identifier"))
	}
	names := []string{p.tokenizer.CurrentToken.Value}
	p.tokenizer.Next()
	for p.tokenizer.Match(TDot) {
		if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
			panic(p.parseFailure("expected identifier after '.' in typeof type query"))
		}
		names = append(names, p.tokenizer.CurrentToken.Value)
		p.tokenizer.Next()
	}
	var typeArgs []tsTypeNode
	if p.tokenizer.CurrentToken.Type == TLessThan {
		typeArgs = p.parseTSTypeArguments()
	}
	return &tsTypeQuery{
		ExprName: names,
		TypeArgs: typeArgs,
		Span:     tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) parseTSImportType() *tsImportType {
	start := p.tokenizer.CurrentStartIndex()
	p.tokenizer.MustMatch(TImport)
	p.tokenizer.MustMatch(TLeftParen)
	spec := p.stringLiteral().Value
	p.tokenizer.MustMatch(TRightParen)
	var qualifier []string
	for p.tokenizer.Match(TDot) {
		if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
			panic(p.parseFailure("expected identifier after '.' in import type"))
		}
		qualifier = append(qualifier, p.tokenizer.CurrentToken.Value)
		p.tokenizer.Next()
	}
	var typeArgs []tsTypeNode
	if p.tokenizer.CurrentToken.Type == TLessThan {
		typeArgs = p.parseTSTypeArguments()
	}
	return &tsImportType{
		ModuleSpecifier: spec,
		Qualifier:       qualifier,
		TypeArgs:        typeArgs,
		Span:            tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) parseTSTemplateLiteralType() *tsTemplateLiteralType {
	start := p.tokenizer.CurrentStartIndex()
	if p.tokenizer.CurrentToken.Type == TNoSubstitutionTemplate {
		raw := p.tokenizer.CurrentToken.Value
		p.tokenizer.Next()
		// Strip surrounding backticks from TNoSubstitutionTemplate.
		cooked := raw
		if len(cooked) >= 2 && cooked[0] == '`' && cooked[len(cooked)-1] == '`' {
			cooked = cooked[1 : len(cooked)-1]
		}
		return &tsTemplateLiteralType{
			Quasis: []string{cooked},
			Span:   tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}

	head := p.tokenizer.CurrentToken.Value
	if len(head) >= 1 && head[0] == '`' {
		head = head[1:]
	}
	p.tokenizer.MustMatch(TTemplateHead)
	quasis := []string{head}
	var types []tsTypeNode

	for {
		types = append(types, p.parseTSType())
		cur := p.tokenizer.CurrentToken
		if cur.Type == TTemplateTail {
			tail := cur.Value
			if len(tail) >= 1 && tail[0] == '}' {
				tail = tail[1:]
			}
			quasis = append(quasis, tail)
			p.tokenizer.Next()
			break
		}
		if cur.Type == TTemplateMiddle {
			mid := cur.Value
			if len(mid) >= 1 && mid[0] == '}' {
				mid = mid[1:]
			}
			quasis = append(quasis, mid)
			p.tokenizer.Next()
			continue
		}
		panic(p.parseFailure("expected template literal type continuation"))
	}
	return &tsTemplateLiteralType{
		Quasis: quasis,
		Types:  types,
		Span:   tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) parseTSTupleType() *tsTupleType {
	start := p.tokenizer.CurrentStartIndex()
	p.tokenizer.MustMatch(TLeftBracket)
	var elements []*tsTupleElement
	for p.tokenizer.CurrentToken.Type != TRightBracket && p.tokenizer.CurrentToken.Type != TEOF {
		elemStart := p.tokenizer.CurrentStartIndex()
		rest := p.tokenizer.Match(TDotDotDot)

		var label string
		var optional bool
		var elemType tsTypeNode

		// Named tuple element: `label?: Type` or `label: Type`
		if p.isTSNamedTupleElement() {
			label = p.tokenizer.CurrentToken.Value
			p.tokenizer.Next()
			optional = p.tokenizer.Match(TQuestion)
			p.tokenizer.MustMatch(TColon)
			elemType = p.parseTSType()
		} else {
			elemType = p.parseTSType()
			optional = p.tokenizer.Match(TQuestion)
		}

		elements = append(elements, &tsTupleElement{
			Label:    label,
			Type:     elemType,
			Optional: optional,
			Rest:     rest,
			Span:     tsSpan{Start: elemStart, End: p.tokenizer.PreviousToken.EndIndex},
		})
		if !p.tokenizer.Match(TComma) {
			break
		}
	}
	p.tokenizer.MustMatch(TRightBracket)
	return &tsTupleType{
		Elements: elements,
		Span:     tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) isTSNamedTupleElement() bool {
	if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
		return false
	}
	if p.tokenizer.NextToken.Type == TColon {
		return true
	}
	if p.tokenizer.NextToken.Type == TQuestion {
		p.tokenizer.store()
		defer p.tokenizer.restore()
		p.tokenizer.Next() // consume name
		p.tokenizer.Next() // consume '?'
		return p.tokenizer.CurrentToken.Type == TColon
	}
	return false
}

func (p *Parser) looksLikeTSMappedType() bool {
	if p.tokenizer.CurrentToken.Type != TLeftBrace {
		return false
	}
	p.tokenizer.store()
	defer p.tokenizer.restore()
	p.tokenizer.Next() // '{'
	if p.tokenizer.CurrentToken.Type == TPlus || p.tokenizer.CurrentToken.Type == TMinus {
		p.tokenizer.Next()
		if !p.isContextualKeyword("readonly") {
			return false
		}
		p.tokenizer.Next()
	} else if p.isContextualKeyword("readonly") {
		p.tokenizer.Next()
	}
	if p.tokenizer.CurrentToken.Type != TLeftBracket {
		return false
	}
	p.tokenizer.Next() // '['
	if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
		return false
	}
	p.tokenizer.Next()
	return p.isContextualKeyword("in")
}

func (p *Parser) parseTSMappedType() *tsMappedType {
	start := p.tokenizer.CurrentStartIndex()
	p.tokenizer.MustMatch(TLeftBrace)
	readonlyMod := ""
	if p.tokenizer.Match(TPlus) {
		p.mustMatchContextualKeyword("readonly")
		readonlyMod = "+"
	} else if p.tokenizer.Match(TMinus) {
		p.mustMatchContextualKeyword("readonly")
		readonlyMod = "-"
	} else if p.matchContextualKeyword("readonly") {
		readonlyMod = "+"
	}

	p.tokenizer.MustMatch(TLeftBracket)
	if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
		panic(p.parseFailure("mapped type requires a type parameter name"))
	}
	paramName := p.tokenizer.CurrentToken.Value
	p.tokenizer.Next()
	p.mustMatchContextualKeyword("in")
	constraint := p.parseTSType()

	var nameType tsTypeNode
	if p.matchContextualKeyword("as") {
		nameType = p.parseTSType()
	}
	p.tokenizer.MustMatch(TRightBracket)

	optionalMod := ""
	if p.tokenizer.Match(TPlus) {
		p.tokenizer.MustMatch(TQuestion)
		optionalMod = "+"
	} else if p.tokenizer.Match(TMinus) {
		p.tokenizer.MustMatch(TQuestion)
		optionalMod = "-"
	} else if p.tokenizer.Match(TQuestion) {
		optionalMod = "+"
	}

	var valueType tsTypeNode
	if p.tokenizer.Match(TColon) {
		valueType = p.parseTSType()
	} else {
		valueType = &tsKeywordType{Kind: "any", Span: tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex}}
	}
	p.tokenizer.Match(TSemicolon)
	p.tokenizer.MustMatch(TRightBrace)

	return &tsMappedType{
		ReadonlyMod: readonlyMod,
		OptionalMod: optionalMod,
		ParamName:   paramName,
		Constraint:  constraint,
		NameType:    nameType,
		ValueType:   valueType,
		Span:        tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) parseTSObjectTypeMembers() []*tsTypeMember {
	p.tokenizer.MustMatch(TLeftBrace)
	var members []*tsTypeMember
	for p.tokenizer.CurrentToken.Type != TRightBrace && p.tokenizer.CurrentToken.Type != TEOF {
		if p.tokenizer.Match(TSemicolon) || p.tokenizer.Match(TComma) {
			continue
		}
		member := p.parseTSObjectTypeMember()
		members = append(members, member)
		if !p.tokenizer.Match(TSemicolon) && !p.tokenizer.Match(TComma) {
			if p.tokenizer.CurrentToken.Type != TRightBrace && !p.followedByLineTerminator(p.tokenizer.PreviousToken) {
				panic(p.parseFailure("expected ';', ',', or newline after object type member"))
			}
		}
	}
	p.tokenizer.MustMatch(TRightBrace)
	return members
}

func (p *Parser) parseTSObjectTypeMember() *tsTypeMember {
	start := p.tokenizer.CurrentStartIndex()

	// Call signature: `[<T>](params): ReturnType`
	if p.tokenizer.CurrentToken.Type == TLeftParen || p.tokenizer.CurrentToken.Type == TLessThan {
		var typeParams []*tsTypeParamDecl
		if p.tokenizer.CurrentToken.Type == TLessThan {
			typeParams = p.parseTSTypeParameters()
		}
		thisType, params := p.parseTSTypeParameterList()
		var ret tsTypeNode
		if p.tokenizer.Match(TColon) {
			ret = p.parseTSReturnType()
		} else {
			ret = &tsKeywordType{Kind: "any", Span: tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex}}
		}
		return &tsTypeMember{
			Kind:       tsMemberCall,
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     params,
			ReturnType: ret,
			Span:       tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}

	// Construct signature: `new [<T>](params): ReturnType`
	if p.tokenizer.CurrentToken.Type == TNew && (p.tokenizer.NextToken.Type == TLeftParen || p.tokenizer.NextToken.Type == TLessThan) {
		p.tokenizer.Next()
		var typeParams []*tsTypeParamDecl
		if p.tokenizer.CurrentToken.Type == TLessThan {
			typeParams = p.parseTSTypeParameters()
		}
		thisType, params := p.parseTSTypeParameterList()
		var ret tsTypeNode
		if p.tokenizer.Match(TColon) {
			ret = p.parseTSReturnType()
		} else {
			ret = &tsKeywordType{Kind: "any", Span: tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex}}
		}
		return &tsTypeMember{
			Kind:       tsMemberConstruct,
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     params,
			ReturnType: ret,
			Span:       tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}

	readonly := false
	if p.isContextualKeyword("readonly") &&
		p.tokenizer.NextToken.Type != TColon &&
		p.tokenizer.NextToken.Type != TQuestion &&
		p.tokenizer.NextToken.Type != TLeftParen &&
		p.tokenizer.NextToken.Type != TLessThan &&
		p.tokenizer.NextToken.Type != TSemicolon &&
		p.tokenizer.NextToken.Type != TComma &&
		p.tokenizer.NextToken.Type != TRightBrace {
		readonly = true
		p.tokenizer.Next()
	}

	// Index signature: `[key: string]: ValueType`
	if p.tokenizer.CurrentToken.Type == TLeftBracket && p.looksLikeTSIndexSignature() {
		idxName, idxType, valType := p.parseTSIndexSignatureBody()
		return &tsTypeMember{
			Kind:      tsMemberIndex,
			Readonly:  readonly,
			IndexName: idxName,
			IndexType: idxType,
			Type:      valType,
			Span:      tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}

	// Getter / Setter signature: `get prop(): T` / `set prop(v: T)`
	isGet := false
	isSet := false
	if !readonly && (p.isContextualKeyword("get") || p.isContextualKeyword("set")) &&
		p.tokenizer.NextToken.Type != TColon &&
		p.tokenizer.NextToken.Type != TQuestion &&
		p.tokenizer.NextToken.Type != TLeftParen &&
		p.tokenizer.NextToken.Type != TLessThan &&
		p.tokenizer.NextToken.Type != TSemicolon &&
		p.tokenizer.NextToken.Type != TComma &&
		p.tokenizer.NextToken.Type != TRightBrace {
		if p.isContextualKeyword("get") {
			isGet = true
		} else {
			isSet = true
		}
		p.tokenizer.Next()
	}

	name, ok := p.parseTSMemberNameString()
	if !ok {
		panic(p.parseFailure("expected property or method name in object type"))
	}
	optional := p.tokenizer.Match(TQuestion)

	// Method / Getter / Setter signature
	if p.tokenizer.CurrentToken.Type == TLessThan || p.tokenizer.CurrentToken.Type == TLeftParen {
		var typeParams []*tsTypeParamDecl
		if p.tokenizer.CurrentToken.Type == TLessThan {
			typeParams = p.parseTSTypeParameters()
		}
		thisType, params := p.parseTSTypeParameterList()
		var ret tsTypeNode
		if p.tokenizer.Match(TColon) {
			ret = p.parseTSReturnType()
		} else if isSet {
			ret = &tsKeywordType{Kind: "void", Span: tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex}}
		} else {
			ret = &tsKeywordType{Kind: "any", Span: tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex}}
		}
		kind := tsMemberMethod
		if isGet {
			kind = tsMemberGetter
		} else if isSet {
			kind = tsMemberSetter
		}
		return &tsTypeMember{
			Kind:       kind,
			Name:       name,
			Optional:   optional,
			Readonly:   readonly,
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     params,
			ReturnType: ret,
			Span:       tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
		}
	}

	var propType tsTypeNode
	if p.tokenizer.Match(TColon) {
		propType = p.parseTSType()
	} else {
		propType = &tsKeywordType{Kind: "any", Span: tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex}}
	}
	return &tsTypeMember{
		Kind:     tsMemberProperty,
		Name:     name,
		Optional: optional,
		Readonly: readonly,
		Type:     propType,
		Span:     tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
	}
}

func (p *Parser) parseTSMemberNameString() (string, bool) {
	tok := p.tokenizer.CurrentToken
	switch tok.Type {
	case TIdentifier:
		p.tokenizer.Next()
		return tok.Value, true
	case TString:
		return p.stringLiteral().Value, true
	case TNumber, TBigInt:
		return p.numericLiteral().Value, true
	case TPrivateIdentifier:
		p.tokenizer.Next()
		return tok.Value, true
	case TLeftBracket:
		p.tokenizer.Next()
		expr := p.expression(p.acceptContextLowest())
		p.tokenizer.MustMatch(TRightBracket)
		if lit, ok := expr.(*StringLiteral); ok {
			return lit.Value, true
		}
		if num, ok := expr.(*NumericLiteral); ok {
			return num.Value, true
		}
		return "[" + expr.String() + "]", true
	default:
		if p.isTSIdentifierNameToken(tok) {
			p.tokenizer.Next()
			return tok.Value, true
		}
		return "", false
	}
}

// MARK: - Type Parameters & Type Arguments

func (p *Parser) parseTSTypeParameters() []*tsTypeParamDecl {
	p.tokenizer.MustMatch(TLessThan)
	var params []*tsTypeParamDecl
	for {
		if p.tokenizer.RescanGreaterToken() {
			break
		}
		paramStart := p.tokenizer.CurrentStartIndex()
		isConst := false
		variance := ""
		if p.tokenizer.Match(TConst) {
			isConst = true
		}
		if p.isContextualKeyword("in") && p.tokenizer.NextToken.Type == TIdentifier && p.tokenizer.NextToken.Value != "extends" {
			p.tokenizer.Next()
			variance = "in"
		}
		if p.isContextualKeyword("out") && p.tokenizer.NextToken.Type == TIdentifier && p.tokenizer.NextToken.Value != "extends" {
			p.tokenizer.Next()
			if variance == "in" {
				variance = "in out"
			} else {
				variance = "out"
			}
		}
		if !isConst && p.tokenizer.Match(TConst) {
			isConst = true
		}
		if !p.isTSIdentifierNameToken(p.tokenizer.CurrentToken) {
			panic(p.parseFailure("expected type parameter name"))
		}
		name := p.tokenizer.CurrentToken.Value
		p.tokenizer.Next()

		var constraint tsTypeNode
		if p.matchContextualKeyword("extends") {
			constraint = p.parseTSType()
		}
		var defaultType tsTypeNode
		if p.tokenizer.Match(TEquals) {
			defaultType = p.parseTSType()
		}
		params = append(params, &tsTypeParamDecl{
			Name:       name,
			Constraint: constraint,
			Default:    defaultType,
			IsConst:    isConst,
			Variance:   variance,
			Span:       tsSpan{Start: paramStart, End: p.tokenizer.PreviousToken.EndIndex},
		})
		if !p.tokenizer.Match(TComma) {
			break
		}
	}
	if !p.tokenizer.RescanGreaterToken() {
		panic(p.parseFailure("expected '>' to close type parameter list"))
	}
	p.tokenizer.MustMatch(TGreaterThan)
	if len(params) == 0 {
		panic(p.parseFailure("type parameter list cannot be empty"))
	}
	return params
}

func (p *Parser) parseTSTypeArguments() []tsTypeNode {
	p.tokenizer.MustMatch(TLessThan)
	var args []tsTypeNode
	for {
		if p.tokenizer.RescanGreaterToken() {
			break
		}
		args = append(args, p.parseTSType())
		if !p.tokenizer.Match(TComma) {
			break
		}
	}
	if !p.tokenizer.RescanGreaterToken() {
		panic(p.parseFailure("expected '>' to close type argument list"))
	}
	p.tokenizer.MustMatch(TGreaterThan)
	if len(args) == 0 {
		panic(p.parseFailure("type argument list cannot be empty"))
	}
	return args
}

// MARK: - Helper to Inspect PropertyName String

func propertyNameDisplay(prop PropertyName) string {
	switch p := prop.(type) {
	case *PropertyNameLiteralIdentifier:
		return string(p.Identifier)
	case *PropertyNameLiteralString:
		return p.StringLiteral.Value
	case *PropertyNameLiteralNumeric:
		return p.NumericLiteral.Value
	case *PropertyNamePrivateIdentifier:
		return string(p.Identifier)
	case *ComputedPropertyName:
		if s, ok := p.Expression.(*StringLiteral); ok {
			return s.Value
		}
		return "[" + p.Expression.String() + "]"
	default:
		return ""
	}
}

func formatQualifiedName(parts []string) string {
	return strings.Join(parts, ".")
}
