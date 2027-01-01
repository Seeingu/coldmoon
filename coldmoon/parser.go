package coldmoon

import (
	"strconv"

	"github.com/samber/lo"
)

type Parser struct {
	SourceText              string
	tokenizer               *Tokenizer
	inFunctionBody          bool
	inFormalParameters      bool
	inClassBody             bool
	inMethodDefinition      bool
	inClassConstructor      bool
	inIteration             bool
	inBreakable             bool
	activeLabels            map[string]bool
	inModule                bool
	inAsync                 bool
	inGenerator             bool
	callExpressionForbidden bool
	ctx                     ParserContext
	speculation             []bool
	allowTypes              bool
	typeInfo                *tsTypeInfo
	scopeStack              []*tsScopeDecls
	failedTypeArgOffsets    map[int]struct{}
}

func (p *Parser) parseFailure(message string) *parseFailure {
	token := p.tokenizer.CurrentToken
	return &parseFailure{
		message:    message,
		start:      token.StartIndex,
		end:        token.EndIndex,
		incomplete: token.Type == TEOF,
		committed:  p.speculationCommitted(),
		sourceName: p.ctx.FileName,
		sourceText: p.SourceText,
	}
}

func (p *Parser) speculationCommitted() bool {
	return len(p.speculation) > 0 && p.speculation[len(p.speculation)-1]
}

func (p *Parser) commitSpeculation() {
	if len(p.speculation) > 0 {
		p.speculation[len(p.speculation)-1] = true
	}
}

func (p *Parser) earlyError(message string) *parseFailure {
	failure := p.parseFailure(message)
	failure.incomplete = false
	return failure
}

func (p *Parser) isContextualKeyword(keyword string) bool {
	return p.tokenizer.CurrentToken.Type == TIdentifier && p.tokenizer.CurrentToken.Value == keyword
}

func (p *Parser) matchContextualKeyword(keyword string) bool {
	if p.isContextualKeyword(keyword) {
		p.tokenizer.Next()
		return true
	}
	return false
}

func (p *Parser) mustMatchContextualKeyword(keyword string) {
	if p.matchContextualKeyword(keyword) {
		return
	}
	panic(p.parseFailure("expected " + keyword + ", got " + strconv.Quote(p.tokenizer.CurrentToken.Value)))
}

func (p *Parser) isStaticClassModifier() bool {
	if !p.isContextualKeyword("static") {
		return false
	}
	switch p.tokenizer.NextToken.Type {
	case TEquals, TLeftParen, TSemicolon, TRightBrace:
		return false
	case TColon, TQuestion, TNot, TLessThan:
		if p.allowTypes {
			return false
		}
		return true
	default:
		return true
	}
}

func (p *Parser) validateFormalParameters(params *FormalParameters) {
	seen := make(map[IdentifierName]bool)
	for _, name := range params.BoundNames() {
		if seen[name] {
			panic(p.earlyError("Duplicate parameter name " + strconv.Quote(string(name)) + " not allowed"))
		}
		seen[name] = true
	}
}

func (p *Parser) withAsyncGeneratorScope(inAsync, inGenerator bool, parse func()) {
	prevAsync := p.inAsync
	prevGenerator := p.inGenerator
	p.inAsync = inAsync
	p.inGenerator = inGenerator
	defer func() {
		p.inAsync = prevAsync
		p.inGenerator = prevGenerator
	}()
	parse()
}

// standardStrictReservedIdentifiers lists ECMAScript / TypeScript strict-mode
// reserved words that Coldmoon removes from keywordsMap (or treats
// contextually) while still forbidding them as ordinary variable, parameter,
// or label identifiers so every valid Coldmoon program remains a strict subset
// of standard TypeScript.
func isStandardStrictReservedIdentifier(name string) bool {
	switch name {
	case "extends", "catch", "finally", "static", "yield",
		"implements", "interface", "package", "private", "protected", "public":
		return true
	}
	return false
}

func (p *Parser) checkContextualIdentifierAllowed(name string) {
	if isStandardStrictReservedIdentifier(name) {
		panic(p.earlyError("'" + name + "' is a reserved word in strict-mode TypeScript/JavaScript"))
	}
	if (p.inAsync || p.inModule) && name == "await" {
		panic(p.earlyError("'await' is not allowed as an identifier in an async or module context"))
	}
}

func (p *Parser) validateContextualIdentifiersInParams(params *FormalParameters, inAsync, inGenerator bool) {
	for _, name := range params.BoundNames() {
		if isStandardStrictReservedIdentifier(string(name)) {
			panic(p.earlyError("'" + string(name) + "' is a reserved word in strict-mode TypeScript/JavaScript"))
		}
		if (inAsync || p.inModule) && name == "await" {
			panic(p.earlyError("'await' is not allowed as a parameter name in an async or module context"))
		}
	}
}

func isYieldTerminator(tokenType TokenType) bool {
	switch tokenType {
	case TSemicolon, TRightBrace, TRightParen, TRightBracket, TComma, TColon, TEOF:
		return true
	default:
		return false
	}
}

func NewParser(sourceText string, ctx ParserContext) *Parser {
	allowTypes := ctx.Syntax == SyntaxTS
	var typeInfo *tsTypeInfo
	if ctx.RetainTypes || allowTypes {
		typeInfo = newTSTypeInfo()
	}
	return &Parser{
		SourceText:   sourceText,
		tokenizer:    newTokenizer(sourceText, ctx.FileName),
		activeLabels: make(map[string]bool),
		ctx:          ctx,
		allowTypes:   allowTypes,
		typeInfo:     typeInfo,
	}
}

func (p *Parser) Parse() *Script {
	decls := p.pushTSScope()
	defer p.popTSScope()
	script := &Script{
		StatementList: p.ParseNode(),
	}
	p.bindTSScope(script, decls)
	p.tokenizer.MustMatch(TEOF)
	p.validateScriptEarlyErrors(script)
	return script
}

func (p *Parser) validateScriptEarlyErrors(script *Script) {
	static := (StaticSemantics{}).AnalyzeScript(script)
	lexicalNames := make(map[IdentifierName]bool)
	for _, declaration := range static.LexicalDeclarations {
		for _, name := range declaration.BoundNames() {
			if lexicalNames[name] {
				panic(p.earlyError("Identifier \"" + string(name) + "\" has already been declared"))
			}
			lexicalNames[name] = true
		}
	}
	for _, declaration := range static.HoistableDeclarations {
		for _, name := range declaration.BoundNames() {
			if lexicalNames[name] {
				panic(p.earlyError("Identifier \"" + string(name) + "\" has already been declared"))
			}
		}
	}
}

func (p *Parser) ParseModule() *Module {
	inModule := p.inModule
	inAsync := p.inAsync
	inGenerator := p.inGenerator
	p.inModule = true
	p.inAsync = true
	p.inGenerator = false
	defer func() {
		p.inModule = inModule
		p.inAsync = inAsync
		p.inGenerator = inGenerator
	}()

	module := p.module()
	p.tokenizer.MustMatch(TEOF)
	p.validateModuleEarlyErrors(module)
	return module
}

func (p *Parser) validateModuleEarlyErrors(module *Module) {
	lexicalNames := make(map[IdentifierName]bool)
	declaredNames := make(map[IdentifierName]bool)
	addLexicalName := func(name IdentifierName) {
		if lexicalNames[name] {
			panic(p.earlyError("Identifier \"" + string(name) + "\" has already been declared"))
		}
		lexicalNames[name] = true
		declaredNames[name] = true
	}
	for _, entry := range module.importEntries() {
		addLexicalName(IdentifierName(entry.LocalName))
	}
	for _, declaration := range moduleLexicallyScopedDeclarations(module) {
		for _, name := range declaration.boundNames {
			addLexicalName(name)
		}
	}

	exportedNames := make(map[string]bool)
	for _, entry := range module.exportEntries() {
		if entry.ImportName == ImportNameAllButDefault {
			continue
		}
		if exportedNames[entry.ExportName] {
			panic(p.earlyError("Duplicate export \"" + entry.ExportName + "\""))
		}
		exportedNames[entry.ExportName] = true
		if entry.ModuleRequest == "" && entry.LocalName != "" && !declaredNames[IdentifierName(entry.LocalName)] {
			panic(p.earlyError("Exported binding \"" + entry.LocalName + "\" is not declared"))
		}
	}
}

func (p *Parser) module() *Module {
	decls := p.pushTSScope()
	defer p.popTSScope()
	moduleItemList := p.moduleItemList()
	mod := &Module{
		ModuleItemList: moduleItemList,
	}
	p.bindTSScope(mod, decls)
	return mod
}

func (p *Parser) moduleItemList() ModuleItemList {
	var items ModuleItemList
	for {
		item := p.moduleItem()
		if item == nil {
			break
		}
		items = append(items, item)
	}
	return items
}

func (p *Parser) moduleItem() ModuleItem {
	t := p.tokenizer.CurrentToken
	switch t.Type {
	case TImport:
		return p.importDeclaration()
	case TExport:
		return p.exportDeclaration()
	case TEOF, TRightBrace:
		return nil
	default:
		item := p.statementListItem()
		if item == nil {
			return nil
		}
		return &ModuleItemStatementListItem{
			StatementListItem: item,
		}
	}
}

func (p *Parser) emptyModuleItem() ModuleItem {
	return &ModuleItemStatementListItem{
		StatementListItem: &StatementListItemStatement{
			Statement: &StatementEmpty{},
		},
	}
}

func (p *Parser) exportDeclaration() ModuleItem {
	exportStart := p.tokenizer.CurrentStartIndex()
	m := &ModuleItemExportDeclaration{}
	p.tokenizer.MustMatch(TExport)

	if p.allowTypes {
		// Reject legacy CommonJS `export = expr` and `export as namespace X`.
		if p.tokenizer.CurrentToken.Type == TEquals {
			panic(p.earlyError("CommonJS 'export =' is not supported; use ES module export syntax instead"))
		}
		if p.isContextualKeyword("as") && p.tokenizer.NextToken.Type == TIdentifier && p.tokenizer.NextToken.Value == "namespace" {
			panic(p.earlyError("'export as namespace' is not supported; use ES module exports instead"))
		}

		// `export type { ... } [from "..."]`, `export type * [as ns] from "..."`, or `export type Foo = ...`
		if p.isContextualKeyword("type") && !p.hasLineTerminatorBetween(p.tokenizer.CurrentToken, p.tokenizer.NextToken) {
			next := p.tokenizer.NextToken
			if next.Type == TLeftBrace {
				p.tokenizer.Next() // consume "type"
				return p.parseTSExportTypeNamed(exportStart)
			}
			if next.Type == TStar {
				p.tokenizer.Next() // consume "type"
				return p.parseTSExportTypeStar(exportStart)
			}
			if next.Type == TIdentifier {
				p.parseTSTypeAliasDeclaration(true)
				return p.emptyModuleItem()
			}
		}

		if p.isTSInterfaceStart() {
			p.parseTSInterfaceDeclaration(true)
			return p.emptyModuleItem()
		}
		if p.isTSDeclareStart() {
			p.parseTSDeclareDeclaration(true)
			return p.emptyModuleItem()
		}
		if p.isTSNamespaceStart() {
			panic(p.earlyError("runtime 'namespace' declarations are not supported; use ES modules instead"))
		}
		if p.isTSEnumStart() {
			m.Declaration = p.parseTSEnumDeclaration(true, false)
			p.recordSpan(m, exportStart)
			return m
		}
		if p.isTSAbstractClassStart() {
			m.Declaration = p.classDeclarationWithAbstract(true, false)
			p.recordSpan(m, exportStart)
			return m
		}
	}

	if p.tokenizer.Match(TDefault) {
		if p.allowTypes && p.isTSInterfaceStart() {
			p.parseTSInterfaceDeclaration(true)
			if scope := p.currentTSScope(); scope != nil && len(scope.Interfaces) > 0 {
				iface := scope.Interfaces[len(scope.Interfaces)-1]
				scope.TypeExports = append(scope.TypeExports, &tsTypeExportDecl{
					Specifiers: []*tsTypeExportSpecifier{{LocalName: iface.Name, ExportName: "default", Span: iface.Span}},
					Span:       iface.Span,
				})
			}
			return p.emptyModuleItem()
		}
		if p.allowTypes && p.isTSAbstractClassStart() {
			m.DefaultClassDeclaration = p.classDeclarationWithAbstract(true, true)
			p.recordSpan(m, exportStart)
			return m
		}
		if d, ok := parserRecoverOk(p, p.hoistableDeclaration); ok {
			if d == nil {
				// Exported default function overload signature (erased at runtime).
				return p.emptyModuleItem()
			}
			m.DefaultHoistableDeclaration = d
		} else if c, ok := parserRecoverOk(p, p.classDeclaration); ok {
			m.DefaultClassDeclaration = c
		} else if e, ok := parserRecoverOk[Expression](p, func() Expression {
			return p.expression(p.acceptContextLowest())
		}); ok {
			m.DefaultExpression = e
		} else {
			panic(p.parseFailure("exportDeclaration: expected hoistable declaration, class declaration or expression"))
		}
		p.recordSpan(m, exportStart)
		return m
	}

	// Handle `export { ... } [from "..."]` and `export * [as ns] from "..."` with
	// support for TypeScript inline `type` export specifiers.
	if p.tokenizer.CurrentToken.Type == TStar {
		m.ExportFrom = p.exportFrom()
		p.recordSpan(m, exportStart)
		return m
	}
	if p.tokenizer.CurrentToken.Type == TLeftBrace {
		valueExports, typeSpecs := p.parseExportSpecifierListTS()
		if p.matchContextualKeyword("from") {
			modSpec := p.stringLiteral()
			p.automaticSemicolonInsertion()
			if len(typeSpecs) > 0 {
				if scope := p.currentTSScope(); scope != nil {
					scope.TypeExports = append(scope.TypeExports, &tsTypeExportDecl{
						ModuleSpecifier: modSpec.Value,
						Specifiers:      typeSpecs,
						Span:            tsSpan{Start: exportStart, End: p.tokenizer.PreviousToken.EndIndex},
					})
				}
			}
			m.ExportFrom = &ExportFrom{
				ExportFromClause: &ExportFromClause{
					NamedExports: &NamedExports{ExportsList: valueExports},
				},
				ModuleSpecifier: modSpec,
			}
			p.recordSpan(m, exportStart)
			return m
		}
		p.automaticSemicolonInsertion()
		if len(typeSpecs) > 0 {
			if scope := p.currentTSScope(); scope != nil {
				scope.TypeExports = append(scope.TypeExports, &tsTypeExportDecl{
					Specifiers: typeSpecs,
					Span:       tsSpan{Start: exportStart, End: p.tokenizer.PreviousToken.EndIndex},
				})
			}
		}
		if len(valueExports.Items) == 0 && len(typeSpecs) > 0 {
			return p.emptyModuleItem()
		}
		m.NamedExports = &NamedExports{ExportsList: valueExports}
		p.recordSpan(m, exportStart)
		return m
	}

	if d, ok := parserRecoverOk(p, p.declarationOrOverload); ok {
		if d == nil {
			// Exported function overload signature: mark Exported on last recorded overload.
			if scope := p.currentTSScope(); scope != nil {
				for _, overloads := range scope.FunctionOverloads {
					if len(overloads) > 0 {
						overloads[len(overloads)-1].Exported = true
					}
				}
			}
			return p.emptyModuleItem()
		}
		m.Declaration = d
		p.recordSpan(m, exportStart)
		return m
	}
	panic(p.parseFailure("exportDeclaration: expected export clause or declaration"))
}

func (p *Parser) parseTSExportTypeNamed(exportStart int) ModuleItem {
	valueList, extraTypes := p.parseExportSpecifierListTS()
	var specs []*tsTypeExportSpecifier
	for _, item := range valueList.Items {
		local := item.Name.StringValue()
		exported := local
		if item.Alias != nil {
			exported = item.Alias.StringValue()
		}
		span, _ := p.typeInfo.spanOf(item)
		specs = append(specs, &tsTypeExportSpecifier{
			LocalName:  local,
			ExportName: exported,
			Span:       span,
		})
	}
	specs = append(specs, extraTypes...)

	modSpec := ""
	if p.matchContextualKeyword("from") {
		modSpec = p.stringLiteral().Value
	}
	p.automaticSemicolonInsertion()
	if scope := p.currentTSScope(); scope != nil {
		scope.TypeExports = append(scope.TypeExports, &tsTypeExportDecl{
			ModuleSpecifier: modSpec,
			Specifiers:      specs,
			Span:            tsSpan{Start: exportStart, End: p.tokenizer.PreviousToken.EndIndex},
		})
	}
	return p.emptyModuleItem()
}

func (p *Parser) parseTSExportTypeStar(exportStart int) ModuleItem {
	p.tokenizer.MustMatch(TStar)
	starAs := ""
	if p.matchContextualKeyword("as") {
		name, ok := p.moduleExportName()
		if !ok {
			panic(p.parseFailure("export type * as requires an export name"))
		}
		starAs = name.StringValue()
	}
	p.mustMatchContextualKeyword("from")
	modSpec := p.stringLiteral().Value
	p.automaticSemicolonInsertion()
	if scope := p.currentTSScope(); scope != nil {
		scope.TypeExports = append(scope.TypeExports, &tsTypeExportDecl{
			ModuleSpecifier: modSpec,
			Star:            true,
			StarAs:          starAs,
			Span:            tsSpan{Start: exportStart, End: p.tokenizer.PreviousToken.EndIndex},
		})
	}
	return p.emptyModuleItem()
}

func (p *Parser) parseExportSpecifierListTS() (*ExportsList, []*tsTypeExportSpecifier) {
	p.tokenizer.MustMatch(TLeftBrace)
	var valueItems []*ExportSpecifier
	var typeItems []*tsTypeExportSpecifier
	for {
		if p.tokenizer.CurrentToken.Type == TRightBrace {
			break
		}
		specStart := p.tokenizer.CurrentStartIndex()
		isType := p.isInlineTypeSpecifierModifier()
		if isType {
			p.tokenizer.Next() // consume inline "type"
		}
		item, ok := p.exportSpecifier()
		if !ok {
			break
		}
		p.recordSpan(item, specStart)
		if isType {
			local := item.Name.StringValue()
			exported := local
			if item.Alias != nil {
				exported = item.Alias.StringValue()
			}
			typeItems = append(typeItems, &tsTypeExportSpecifier{
				LocalName:  local,
				ExportName: exported,
				Span:       tsSpan{Start: specStart, End: p.tokenizer.PreviousToken.EndIndex},
			})
		} else {
			valueItems = append(valueItems, item)
		}
		if p.tokenizer.Match(TComma) {
			continue
		}
		if p.tokenizer.CurrentToken.Type == TRightBrace {
			break
		}
	}
	p.tokenizer.MustMatch(TRightBrace)
	return &ExportsList{Items: valueItems}, typeItems
}

func (p *Parser) exportFrom() *ExportFrom {
	specifiers := p.exportFromClause()
	p.mustMatchContextualKeyword("from")
	moduleSpecifier := p.stringLiteral()
	p.automaticSemicolonInsertion()
	return &ExportFrom{
		ExportFromClause: specifiers,
		ModuleSpecifier:  moduleSpecifier,
	}
}

func (p *Parser) exportFromClause() (e *ExportFromClause) {
	e = &ExportFromClause{}
	if p.tokenizer.Match(TStar) {
		if p.matchContextualKeyword("as") {
			e.StarAs, _ = p.moduleExportName()
			return
		} else {
			e.Star = true
			return
		}
	} else if n, ok := p.namedExports(); ok {
		e.NamedExports = n
		return
	}
	panic(p.parseFailure("exportFromClause: expected * or named exports"))
}

func (p *Parser) moduleExportName() (m *ModuleExportName, ok bool) {
	m = &ModuleExportName{}
	t := p.tokenizer.CurrentToken
	if t.Type == TIdentifier || lo.Contains(lo.Values(keywordsMap), t.Type) {
		p.tokenizer.Next()
		m.IdentifierName = IdentifierName(t.Value)
		return m, true
	} else if s, _ok := parserRecoverOk(p, p.stringLiteral); _ok {
		m.StringLiteral = s
		ok = _ok
		return
	} else {
		return
	}
}

func (p *Parser) namedExports() (n *NamedExports, ok bool) {
	specifiers, ok := p.exportSpecifierList()
	if !ok {
		return
	}
	return &NamedExports{
		ExportsList: specifiers,
	}, true
}

func (p *Parser) exportSpecifierList() (s *ExportsList, ok bool) {
	if !p.tokenizer.Match(TLeftBrace) {
		return
	}
	var items []*ExportSpecifier
	for {
		item, ok := p.exportSpecifier()
		if !ok {
			break
		}
		items = append(items, item)
		if p.tokenizer.Match(TComma) {
			continue
		}
		if p.tokenizer.CurrentToken.Type == TRightBrace {
			break
		}
	}
	p.tokenizer.MustMatch(TRightBrace)
	return &ExportsList{
		Items: items,
	}, true
}

func (p *Parser) exportSpecifier() (s *ExportSpecifier, ok bool) {
	nameStart := p.tokenizer.CurrentStartIndex()
	name, ok := p.moduleExportName()
	if !ok {
		return
	}
	nameEnd := p.tokenizer.PreviousToken.EndIndex
	var alias *ModuleExportName
	if p.matchContextualKeyword("as") {
		alias, ok = p.moduleExportName()
		if !ok {
			return
		}
	}
	spec := &ExportSpecifier{
		Name:  name,
		Alias: alias,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordNameSpan(spec, nameStart, nameEnd)
	}
	return spec, true
}

func (p *Parser) importDeclaration() ModuleItem {
	importStart := p.tokenizer.CurrentStartIndex()
	p.tokenizer.MustMatch(TImport)

	// Reject legacy CommonJS `import x = require(...)`.
	if p.allowTypes && p.tokenizer.CurrentToken.Type == TIdentifier && p.tokenizer.NextToken.Type == TEquals {
		panic(p.earlyError("CommonJS 'import = require()' is not supported; use ES module import syntax instead"))
	}

	// import "m"; — a side-effect-only import has no clause and no from.
	if p.tokenizer.CurrentToken.Type == TString {
		moduleSpecifier := p.stringLiteral()
		p.automaticSemicolonInsertion()
		decl := &ImportDeclaration{
			ModuleSpecifier: moduleSpecifier,
		}
		p.recordSpan(decl, importStart)
		return &ModuleItemImportDeclaration{
			ImportDeclaration: decl,
		}
	}

	// Type-only import: `import type Default from "m"`, `import type * as ns from "m"`,
	// `import type { A, B as C } from "m"`.
	if p.isImportTypeModifier() {
		p.tokenizer.Next() // consume "type"
		var specs []*tsTypeImportSpecifier
		switch {
		case p.tokenizer.Match(TStar):
			p.mustMatchContextualKeyword("as")
			nsStart := p.tokenizer.CurrentStartIndex()
			ns := string(p.bindingIdentifier())
			nsEnd := p.tokenizer.PreviousToken.EndIndex
			spec := &tsTypeImportSpecifier{
				LocalName:   ns,
				IsNamespace: true,
				Span:        tsSpan{Start: nsStart, End: nsEnd},
			}
			p.typeInfo.recordNameSpan(spec, nsStart, nsEnd)
			specs = append(specs, spec)
		case p.tokenizer.CurrentToken.Type == TLeftBrace:
			valList, inlineTypes := p.importsListTS()
			for _, item := range valList.Items {
				imported := string(item.ImportedBinding)
				if item.ModuleExportName != nil {
					imported = item.ModuleExportName.StringValue()
				}
				span, _ := p.typeInfo.spanOf(item)
				nameSpan, ok := p.typeInfo.nameSpanOf(item)
				if !ok {
					nameSpan = span
				}
				spec := &tsTypeImportSpecifier{
					ImportedName: imported,
					LocalName:    string(item.ImportedBinding),
					Span:         span,
				}
				p.typeInfo.recordNameSpan(spec, nameSpan.Start, nameSpan.End)
				specs = append(specs, spec)
			}
			specs = append(specs, inlineTypes...)
		default:
			defStart := p.tokenizer.CurrentStartIndex()
			defName := string(p.bindingIdentifier())
			defEnd := p.tokenizer.PreviousToken.EndIndex
			if p.tokenizer.CurrentToken.Type == TComma {
				panic(p.earlyError("a type-only import can specify a default import or named bindings, but not both"))
			}
			spec := &tsTypeImportSpecifier{
				ImportedName: "default",
				LocalName:    defName,
				IsDefault:    true,
				Span:         tsSpan{Start: defStart, End: defEnd},
			}
			p.typeInfo.recordNameSpan(spec, defStart, defEnd)
			specs = append(specs, spec)
		}
		p.mustMatchContextualKeyword("from")
		moduleSpecifier := p.stringLiteral()
		p.automaticSemicolonInsertion()
		if scope := p.currentTSScope(); scope != nil {
			scope.TypeImports = append(scope.TypeImports, &tsTypeImportDecl{
				ModuleSpecifier: moduleSpecifier.Value,
				Specifiers:      specs,
				Span:            tsSpan{Start: importStart, End: p.tokenizer.PreviousToken.EndIndex},
			})
		}
		return p.emptyModuleItem()
	}

	importClause, inlineTypes := p.importClauseTS()
	p.mustMatchContextualKeyword("from")
	moduleSpecifier := p.stringLiteral()
	p.automaticSemicolonInsertion()

	if len(inlineTypes) > 0 {
		if scope := p.currentTSScope(); scope != nil {
			scope.TypeImports = append(scope.TypeImports, &tsTypeImportDecl{
				ModuleSpecifier: moduleSpecifier.Value,
				Specifiers:      inlineTypes,
				Span:            tsSpan{Start: importStart, End: p.tokenizer.PreviousToken.EndIndex},
			})
		}
	}

	// Under verbatimModuleSyntax, `import { type A } from "m"` preserves the
	// module side-effect import while dropping type-only specifiers.
	if importClause.ImportedDefaultBinding == "" && importClause.NamespaceImport == "" &&
		(importClause.NamedImports == nil || len(importClause.NamedImports.Items) == 0) {
		decl := &ImportDeclaration{
			ModuleSpecifier: moduleSpecifier,
		}
		p.recordSpan(decl, importStart)
		return &ModuleItemImportDeclaration{
			ImportDeclaration: decl,
		}
	}

	decl := &ImportDeclaration{
		ImportClause:    importClause,
		ModuleSpecifier: moduleSpecifier,
	}
	p.recordSpan(decl, importStart)
	return &ModuleItemImportDeclaration{
		ImportDeclaration: decl,
	}
}

func (p *Parser) importClauseTS() (*ImportClause, []*tsTypeImportSpecifier) {
	clause := &ImportClause{}
	var inlineTypes []*tsTypeImportSpecifier
	switch {
	case p.tokenizer.Match(TStar):
		// import * as ns from "m"
		p.mustMatchContextualKeyword("as")
		namespace, ok := parserRecoverOk(p, p.bindingIdentifier)
		if !ok {
			panic(p.parseFailure("import namespace requires a binding identifier"))
		}
		clause.NamespaceImport = namespace
	case p.tokenizer.CurrentToken.Type == TLeftBrace:
		// import { a, type b } from "m"
		clause.NamedImports, inlineTypes = p.importsListTS()
	default:
		// import default from "m" [ , { named } | * as ns ] from "m"
		defaultBinding, ok := parserRecoverOk(p, p.bindingIdentifier)
		if !ok {
			panic(p.parseFailure("invalid import clause"))
		}
		clause.ImportedDefaultBinding = defaultBinding
		if p.tokenizer.Match(TComma) {
			if p.tokenizer.Match(TStar) {
				p.mustMatchContextualKeyword("as")
				namespace, ok := parserRecoverOk(p, p.bindingIdentifier)
				if !ok {
					panic(p.parseFailure("import namespace requires a binding identifier"))
				}
				clause.NamespaceImport = namespace
			} else {
				clause.NamedImports, inlineTypes = p.importsListTS()
			}
		}
	}
	return clause, inlineTypes
}

func (p *Parser) importsListTS() (*ImportsList, []*tsTypeImportSpecifier) {
	p.tokenizer.MustMatch(TLeftBrace)
	var items []*ImportSpecifier
	var typeItems []*tsTypeImportSpecifier
	for {
		if p.tokenizer.CurrentToken.Type == TRightBrace {
			break
		}
		specStart := p.tokenizer.CurrentStartIndex()
		isType := p.isInlineTypeSpecifierModifier()
		if isType {
			p.tokenizer.Next() // consume inline "type"
		}
		item, ok := p.importSpecifier()
		if !ok {
			break
		}
		p.recordSpan(item, specStart)
		if isType {
			imported := string(item.ImportedBinding)
			if item.ModuleExportName != nil {
				imported = item.ModuleExportName.StringValue()
			}
			typeItems = append(typeItems, &tsTypeImportSpecifier{
				ImportedName: imported,
				LocalName:    string(item.ImportedBinding),
				Span:         tsSpan{Start: specStart, End: p.tokenizer.PreviousToken.EndIndex},
			})
		} else {
			items = append(items, item)
		}
		if p.tokenizer.Match(TComma) {
			continue
		}
		if p.tokenizer.CurrentToken.Type == TRightBrace {
			break
		}
	}
	p.tokenizer.MustMatch(TRightBrace)
	return &ImportsList{
		Items: items,
	}, typeItems
}

func (p *Parser) importSpecifier() (s *ImportSpecifier, ok bool) {
	nameStart := p.tokenizer.CurrentStartIndex()
	name, ok := p.moduleExportName()
	if !ok {
		return
	}
	nameEnd := p.tokenizer.PreviousToken.EndIndex
	if p.matchContextualKeyword("as") {
		aliasStart := p.tokenizer.CurrentStartIndex()
		alias := p.bindingIdentifier()
		aliasEnd := p.tokenizer.PreviousToken.EndIndex
		spec := &ImportSpecifier{
			ModuleExportName: name,
			ImportedBinding:  alias,
		}
		if p.typeInfo != nil {
			p.typeInfo.recordNameSpan(spec, aliasStart, aliasEnd)
		}
		return spec, true
	}
	if name.StringLiteral != nil {
		panic(p.parseFailure("importSpecifier: string export name requires 'as' binding"))
	}
	if _, isKeyword := keywordsMap[string(name.IdentifierName)]; isKeyword {
		panic(p.parseFailure("importSpecifier: reserved word requires 'as' binding"))
	}
	p.checkContextualIdentifierAllowed(string(name.IdentifierName))
	spec := &ImportSpecifier{
		ImportedBinding: name.IdentifierName,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordNameSpan(spec, nameStart, nameEnd)
	}
	return spec, true
}

// MARK: - ParserContext

type ParserContext struct {
	FileName    string
	BaseDir     string
	Syntax      SyntaxMode
	RetainTypes bool
}

// MARK: - Precedence

type (
	precedence                 int
	precedenceAssociativityAlt int
)

const (
	precAssocNewArgs precedenceAssociativityAlt = iota
	precAssocFunctionArgs
	precAssocPostfixIncrement
	precAssocPostfixDecrement
	precAssocUnaryPlus
	precAssocUnaryMinus
	precAssocPrefixIncrement
	precAssocPrefixDecrement
)

type associativity int

const (
	associativeNone associativity = iota
	associativeLeft
	associativeRight
)

type acceptContext struct {
	precedence    precedence
	associativity associativity
}

func (p *Parser) acceptContextLowest() *acceptContext {
	return &acceptContext{
		precedence: 0,
	}
}

// add 1 to the precedence
func (p *Parser) acceptContextHigherThan(t TokenType) *acceptContext {
	c := p.acceptContext(t)
	c.precedence += 1
	return c
}

func (p *Parser) acceptContext(t TokenType) *acceptContext {
	switch t {
	case TLeftParen, TTemplateHead, TNoSubstitutionTemplate:
		return &acceptContext{
			precedence: 18,
		}
	case TDot, TQuestionDot:
		return &acceptContext{
			precedence:    17,
			associativity: associativeLeft,
		}
	case TLeftBracket:
		return &acceptContext{
			precedence: 17,
		}
	case TNew:
		return &acceptContext{
			precedence: 16,
		}
	case TPlusPlus, TMinusMinus:
		return &acceptContext{
			precedence: 15,
		}
	case TWave, TTilde, TTypeof, TNot:
		return &acceptContext{
			precedence: 14,
		}
	case TStarStar:
		return &acceptContext{
			precedence:    13,
			associativity: associativeRight,
		}
	case TStar, TSlash, TPercent:
		return &acceptContext{
			precedence:    12,
			associativity: associativeLeft,
		}
	case TPlus, TMinus:
		return &acceptContext{
			precedence:    11,
			associativity: associativeLeft,
		}
	case TLeftShift, TRightShift, TUnsignedRightShift:
		return &acceptContext{
			precedence:    10,
			associativity: associativeLeft,
		}
	case TLessThan, TLessThanEquals, TGreaterThan, TGreaterThanEquals, TInstanceof:
		return &acceptContext{
			precedence:    9,
			associativity: associativeLeft,
		}
	case TStrictEquals, TStrictNotEquals:
		return &acceptContext{
			precedence:    8,
			associativity: associativeLeft,
		}
	case TAmpersand:
		return &acceptContext{
			precedence:    7,
			associativity: associativeLeft,
		}
	case TCaret:
		return &acceptContext{
			precedence:    6,
			associativity: associativeLeft,
		}
	case TPipe:
		return &acceptContext{
			precedence:    5,
			associativity: associativeLeft,
		}
	case TAmpersandAmpersand:
		return &acceptContext{
			precedence:    4,
			associativity: associativeLeft,
		}
	case TPipePipe, TQuestionQuestion:
		return &acceptContext{
			precedence:    3,
			associativity: associativeLeft,
		}
	case TEquals,
		TPlusEquals,
		TMinusEquals,
		TStarEquals,
		TStarStarEquals,
		TDivideEquals,
		TPercentEquals,
		TLeftShiftEquals,
		TRightShiftEquals,
		TUnsignedRightShiftEquals,
		TAmpersandEquals,
		TCaretEquals,
		TPipeEquals,
		TAmpersandAmpersandEquals,
		TPipePipeEquals,
		TQuestionQuestionEquals:
		return &acceptContext{
			precedence:    2,
			associativity: associativeRight,
		}
	case TQuestion:
		return &acceptContext{
			precedence:    2,
			associativity: associativeRight,
		}
	case TArrow:
		return &acceptContext{
			precedence:    2,
			associativity: associativeRight,
		}
	case TDotDotDot:
		return &acceptContext{
			precedence: 2,
		}
	case TComma:
		return &acceptContext{
			precedence:    1,
			associativity: associativeLeft,
		}
	default:
		return p.acceptContextLowest()
	}
}

func (p *Parser) precedence(t TokenType) precedence {
	return p.acceptContext(t).precedence
}

func (p *Parser) acceptContextAlt(flag precedenceAssociativityAlt) *acceptContext {
	switch flag {
	case precAssocNewArgs, precAssocFunctionArgs:
		return &acceptContext{
			precedence: 17,
		}
	case precAssocPostfixIncrement, precAssocPostfixDecrement:
		return &acceptContext{
			precedence: 15,
		}
	case precAssocPrefixIncrement, precAssocPrefixDecrement, precAssocUnaryPlus, precAssocUnaryMinus:
		return &acceptContext{
			precedence: 14,
		}
	}
	panic("unreachable")
}

func (p *Parser) precedenceAlt(flag precedenceAssociativityAlt) precedence {
	return p.acceptContextAlt(flag).precedence
}

func (p *Parser) associativity(t TokenType) associativity {
	return p.acceptContext(t).associativity
}

func (p *Parser) associativityAlt(flag precedenceAssociativityAlt) associativity {
	return p.acceptContextAlt(flag).associativity
}

// MARK: - Parse

func (p *Parser) ParseNode() StatementList {
	return p.statementList()
}

func (p *Parser) statementList() (list StatementList) {
	for {
		item := p.statementListItem()
		if item == nil {
			break
		}
		switch stmt := item.(type) {
		case *StatementListItemStatement:
			if _, ok := stmt.Statement.(*StatementEmpty); ok {
				break
			}
		}
		list = append(list, item)
	}

	return
}

func (p *Parser) functionBody(functionType FunctionType) *FunctionBody {
	inFunctionBodyBefore := p.inFunctionBody
	inIterationBefore := p.inIteration
	inBreakableBefore := p.inBreakable
	activeLabelsBefore := p.activeLabels
	inAsyncBefore := p.inAsync
	inGeneratorBefore := p.inGenerator
	p.inFunctionBody = true
	p.inIteration = false
	p.inBreakable = false
	p.activeLabels = make(map[string]bool)
	p.inAsync = functionType == FunctionTypeAsync || functionType == FunctionTypeAsyncGenerator
	p.inGenerator = functionType == FunctionTypeGenerator || functionType == FunctionTypeAsyncGenerator
	decls := p.pushTSScope()
	defer func() {
		p.popTSScope()
		p.inFunctionBody = inFunctionBodyBefore
		p.inIteration = inIterationBefore
		p.inBreakable = inBreakableBefore
		p.activeLabels = activeLabelsBefore
		p.inAsync = inAsyncBefore
		p.inGenerator = inGeneratorBefore
	}()

	list := p.statementList()
	body := &FunctionBody{
		StatementList: list,
		Type:          functionType,
	}
	p.bindTSScope(body, decls)
	return body
}

func (p *Parser) statementListItem() (stmt StatementListItem) {
	t := p.tokenizer.CurrentToken
	if p.allowTypes {
		switch {
		case p.isTSTypeAliasStart():
			p.parseTSTypeAliasDeclaration(false)
			return &StatementListItemStatement{Statement: &StatementEmpty{}}
		case p.isTSInterfaceStart():
			p.parseTSInterfaceDeclaration(false)
			return &StatementListItemStatement{Statement: &StatementEmpty{}}
		case p.isTSDeclareStart():
			p.parseTSDeclareDeclaration(false)
			return &StatementListItemStatement{Statement: &StatementEmpty{}}
		case p.isTSNamespaceStart():
			panic(p.earlyError("runtime 'namespace' declarations are not supported; use ES modules instead"))
		case p.isTSEnumStart():
			d := p.parseTSEnumDeclaration(false, false)
			return &StatementListItemDeclaration{Declaration: d}
		case p.isTSAbstractClassStart():
			d := p.classDeclarationWithAbstract(true, false)
			return &StatementListItemDeclaration{Declaration: d}
		}
	}
	switch t.Type {
	case TFunction, TLet, TConst, TClass:
		d := p.declarationOrOverload()
		if d == nil {
			return &StatementListItemStatement{Statement: &StatementEmpty{}}
		}
		stmt = &StatementListItemDeclaration{
			Declaration: d,
		}
	case TIdentifier:
		if t.Value == "async" && p.tokenizer.NextToken.Type == TFunction && !p.hasLineTerminatorBetween(t, p.tokenizer.NextToken) {
			d := p.declarationOrOverload()
			if d == nil {
				return &StatementListItemStatement{Statement: &StatementEmpty{}}
			}
			stmt = &StatementListItemDeclaration{
				Declaration: d,
			}
		} else {
			stmt = &StatementListItemStatement{
				Statement: p.statement(),
			}
		}
	default:
		s := p.statement()
		if s == nil {
			p.automaticSemicolonInsertion()
			return nil
		}

		stmt = &StatementListItemStatement{
			Statement: s,
		}
	}
	return stmt
}

func (p *Parser) automaticSemicolonInsertion() {
	if p.tokenizer.Match(TSemicolon) {
		return
	}
	if p.tokenizer.CurrentToken.Type == TRightBrace || p.tokenizer.CurrentToken.Type == TEOF {
		return
	}
	if p.followedByLineTerminator(p.tokenizer.PreviousToken) {
		return
	}
	panic(p.parseFailure("automaticSemicolonInsertion: expected semicolon"))
}

func (p *Parser) statement() Statement {
	t := p.tokenizer.CurrentToken
	if t.Type == TSlash {
		p.tokenizer.ReinterpretCurrentSlashAsRegularExpression()
		t = p.tokenizer.CurrentToken
	}
	if t.Type == TIdentifier && p.tokenizer.NextToken.Type == TColon {
		return p.labelledStatement()
	}
	switch t.Type {
	case TSemicolon:
		p.tokenizer.Next()
		return &StatementEmpty{}
	case TEOF:
		return nil
	case TLeftBrace:
		return p.blockStatement()
	case TIf:
		return p.ifStatement()
	case TWhile, TFor, TSwitch:
		return p.breakableStatement()
	case TThrow:
		return p.throwStatement()
	case TTry:
		return p.tryStatement()
	case TRightBrace:
		return nil
	case TReturn:
		return p.returnStatement()
	case TContinue:
		return p.continueStatement()
	case TBreak:
		return p.breakStatement()
	default:
		return p.expressionStatement()
	}
}

func (p *Parser) requiredStatement(context string) Statement {
	statement := p.statement()
	if statement == nil {
		panic(p.parseFailure(context + ": expected statement"))
	}
	return statement
}

func (p *Parser) labelledStatement() Statement {
	label := p.tokenizer.CurrentToken.Value
	p.checkContextualIdentifierAllowed(label)
	if _, exists := p.activeLabels[label]; exists {
		panic(p.earlyError("labelledStatement: duplicate label"))
	}
	p.tokenizer.Next()
	p.tokenizer.MustMatch(TColon)
	p.activeLabels[label] = p.labelledItemIsIteration()
	defer delete(p.activeLabels, label)
	return &LabelledStatement{
		Label: IdentifierName(label),
		Item:  p.requiredStatement("labelledStatement"),
	}
}

// labelledItemIsIteration looks through a chain such as `first: second: for`
// so every label in the chain is a valid continue target while the loop body
// is being parsed.
func (p *Parser) labelledItemIsIteration() bool {
	p.tokenizer.store()
	defer p.tokenizer.restore()
	for p.tokenizer.CurrentToken.Type == TIdentifier && p.tokenizer.NextToken.Type == TColon {
		p.tokenizer.Next()
		p.tokenizer.Next()
	}
	switch p.tokenizer.CurrentToken.Type {
	case TWhile, TFor:
		return true
	default:
		return false
	}
}

func (p *Parser) breakStatement() *BreakStatement {
	keyword := p.tokenizer.CurrentToken
	p.tokenizer.MustMatch(TBreak)
	t := p.tokenizer.CurrentToken
	var label string
	if !p.followedByLineTerminator(keyword) && t.Type == TIdentifier {
		label = t.Value
		p.tokenizer.Next()
	}
	if label == "" && !p.inBreakable {
		panic(p.earlyError("breakStatement: not in breakable"))
	}
	if label != "" {
		if _, exists := p.activeLabels[label]; !exists {
			panic(p.earlyError("breakStatement: undefined label"))
		}
	}
	p.automaticSemicolonInsertion()
	return &BreakStatement{
		Label: IdentifierName(label),
	}
}

func (p *Parser) continueStatement() *StatementContinue {
	keyword := p.tokenizer.CurrentToken
	p.tokenizer.MustMatch(TContinue)
	t := p.tokenizer.CurrentToken
	var label string
	if !p.followedByLineTerminator(keyword) && t.Type == TIdentifier {
		label = t.Value
		p.tokenizer.Next()
	}
	if label == "" && !p.inIteration {
		panic(p.earlyError("continueStatement: not in iteration"))
	}
	if label != "" {
		iterationTarget, exists := p.activeLabels[label]
		if !exists {
			panic(p.earlyError("continueStatement: undefined label"))
		}
		if !iterationTarget {
			panic(p.earlyError("continueStatement: label does not target an iteration statement"))
		}
	}
	p.automaticSemicolonInsertion()
	return &StatementContinue{
		Label: IdentifierName(label),
	}
}

func (p *Parser) throwStatement() *ThrowStatement {
	p.tokenizer.MustMatch(TThrow)
	p.noLineTerminatorHere()
	expr := p.expression(p.acceptContextLowest())
	p.automaticSemicolonInsertion()
	return &ThrowStatement{
		Expression: expr,
	}
}

func (p *Parser) tryStatement() *TryStatement {
	p.tokenizer.MustMatch(TTry)
	block := p.block()
	var catch *Block
	var finally *Block
	var catchParameter *CatchParameter
	if p.matchContextualKeyword("catch") {
		if p.tokenizer.CurrentToken.Type == TLeftParen {
			p.tokenizer.Next()
			catchParameter = &CatchParameter{}
			if p.tokenizer.CurrentToken.Type == TLeftBrace || p.tokenizer.CurrentToken.Type == TLeftBracket {
				catchParameter.Pattern = p.bindingPattern()
			} else {
				catchParameter.Identifier = &BindingIdentifier{
					identifier: p.bindingIdentifier(),
				}
			}
			if p.allowTypes && p.tokenizer.Match(TColon) {
				catchType := p.parseTSType()
				if p.typeInfo != nil {
					p.typeInfo.CatchTypes[catchParameter] = catchType
				}
			}
			p.tokenizer.MustMatch(TRightParen)
		}
		catch = p.block()
	}
	if p.isContextualKeyword("finally") && (catch == nil || p.tokenizer.NextToken.Type == TLeftBrace) {
		p.tokenizer.Next()
		finally = p.block()
	}
	if catch == nil && finally == nil {
		panic(p.parseFailure("tryStatement: expected catch or finally"))
	}
	var catchClause *Catch
	if catch != nil {
		catchClause = &Catch{
			CatchParameter: catchParameter,
			CatchBlock:     catch,
		}
	}
	return &TryStatement{
		Catch:        catchClause,
		TryBlock:     block,
		FinallyBlock: finally,
	}
}

func (p *Parser) bindingRestElement() (b BindingRestElement, ok bool) {
	if !p.tokenizer.Match(TDotDotDot) {
		return
	}
	if p.tokenizer.CurrentToken.Type == TLeftBrace || p.tokenizer.CurrentToken.Type == TLeftBracket {
		return &BindingRestElementPattern{Pattern: p.bindingPattern()}, true
	}
	identifier := p.bindingIdentifier()
	b = &BindingRestElementIdentifier{
		Identifier: identifier,
	}
	return b, true
}

func (p *Parser) bindingElement() (b *BindingElement, ok bool) {
	if p.tokenizer.CurrentToken.Type == TLeftBrace || p.tokenizer.CurrentToken.Type == TLeftBracket {
		pattern := p.bindingPattern()
		var initializer Expression
		if p.tokenizer.Match(TEquals) {
			initializer = p.expression(p.acceptContextHigherThan(TComma))
		}
		return &BindingElement{
			BindingPattern: pattern,
			Initializer:    initializer,
		}, true
	}

	t := p.tokenizer.CurrentToken.Type
	if t != TIdentifier {
		return nil, false
	}
	identifier := p.bindingIdentifier()
	var init Expression
	if p.tokenizer.Match(TEquals) {
		init = p.expression(p.acceptContextHigherThan(TComma))
	}
	b = &BindingElement{
		SingleNameBinding: &SingleNameBinding{
			BindingIdentifier: identifier,
			Initializer:       init,
		},
	}
	return b, true
}

func (p *Parser) formalParameters() *FormalParameters {
	var items []FormalParametersItem
	for {
		t := p.tokenizer.CurrentToken
		if t.Type == TRightParen || t.Type == TEOF {
			break
		}
		if b, ok := p.bindingRestElement(); ok {
			items = append(items, &FormalParameterFunctionRestParameter{
				BindingRestElement: b,
			})
			break
		} else if b, ok := p.bindingElement(); ok {
			items = append(items, &FormalParameter{
				BindingElement: b,
			})
			p.tokenizer.Match(TComma)
		} else {
			panic(p.parseFailure("formalParameters: expected binding element"))
		}
	}

	return &FormalParameters{
		Items: items,
	}
}

func (p *Parser) functionDeclaration() *FunctionDeclaration {
	startOffset := p.tokenizer.CurrentStartIndex()
	p.tokenizer.MustMatch(TFunction)
	nameStart := p.tokenizer.CurrentStartIndex()
	identifier := p.bindingIdentifier()
	nameEnd := p.tokenizer.PreviousToken.EndIndex
	var typeParams []*tsTypeParamDecl
	if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	p.tokenizer.MustMatch(TLeftParen)
	var params *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		params, paramMetas, thisType = p.formalParametersTS(false)
	})
	p.validateFormalParameters(params)
	p.tokenizer.MustMatch(TRightParen)
	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	if p.allowTypes && p.tokenizer.CurrentToken.Type != TLeftBrace {
		p.automaticSemicolonInsertion()
		if scope := p.currentTSScope(); scope != nil {
			scope.FunctionOverloads[string(identifier)] = append(scope.FunctionOverloads[string(identifier)], &tsFunctionSignature{
				Name:       string(identifier),
				TypeParams: typeParams,
				ThisType:   thisType,
				Params:     paramMetas,
				ReturnType: returnType,
				Span:       tsSpan{Start: startOffset, End: p.tokenizer.PreviousToken.EndIndex},
			})
		}
		return nil
	}
	p.tokenizer.MustMatch(TLeftBrace)
	functionBody := p.functionBody(FunctionTypeNormal)
	p.tokenizer.MustMatch(TRightBrace)
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startOffset:endIndex]
	decl := &FunctionDeclaration{
		Identifier:       identifier,
		FormalParameters: params,
		SourceText:       sourceText,
		Body:             functionBody,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(decl, startOffset, endIndex)
		p.typeInfo.recordNameSpan(decl, nameStart, nameEnd)
		p.typeInfo.Functions[decl] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: startOffset, End: endIndex},
		}
	}
	return decl
}

func (p *Parser) asyncArrowFunction() *AsyncArrowFunction {
	startOffset := p.tokenizer.CurrentStartIndex()
	p.mustMatchContextualKeyword("async")
	p.noLineTerminatorHere()
	var typeParams []*tsTypeParamDecl
	var params *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
			typeParams = p.parseTSTypeParameters()
			p.tokenizer.MustMatch(TLeftParen)
			params, paramMetas, thisType = p.formalParametersTS(false)
			p.tokenizer.MustMatch(TRightParen)
		} else if p.tokenizer.Match(TLeftParen) {
			params, paramMetas, thisType = p.formalParametersTS(false)
			p.tokenizer.MustMatch(TRightParen)
		} else {
			paramStart := p.tokenizer.CurrentStartIndex()
			identifier := p.bindingIdentifier()
			params = &FormalParameters{
				Items: []FormalParametersItem{
					&FormalParameter{
						BindingElement: &BindingElement{
							SingleNameBinding: &SingleNameBinding{
								BindingIdentifier: identifier,
							},
						},
					},
				},
			}
			if p.allowTypes {
				paramMetas = []*tsParamMeta{{
					Name: string(identifier),
					Span: tsSpan{Start: paramStart, End: p.tokenizer.PreviousToken.EndIndex},
				}}
			}
		}
	})
	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	p.noLineTerminatorHere()
	p.tokenizer.MustMatch(TArrow)
	p.commitSpeculation()
	p.validateFormalParameters(params)
	p.validateContextualIdentifiersInParams(params, true, false)
	var body *FunctionBody
	if p.tokenizer.Match(TLeftBrace) {
		body = p.functionBody(FunctionTypeAsync)
		p.tokenizer.MustMatch(TRightBrace)
	} else {
		var e Expression
		p.withAsyncGeneratorScope(true, false, func() {
			e = p.expression(p.acceptContextHigherThan(TComma))
		})
		body = &FunctionBody{
			Type: FunctionTypeAsync,
			StatementList: StatementList{
				&StatementListItemStatement{
					Statement: &ReturnStatement{
						Expression: e,
					},
				},
			},
		}
	}
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startOffset:endIndex]
	fn := &AsyncArrowFunction{
		FormalParameters: params,
		SourceText:       sourceText,
		Body:             body,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(fn, startOffset, endIndex)
		p.typeInfo.Functions[fn] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: startOffset, End: endIndex},
		}
	}
	return fn
}

func (p *Parser) asyncFunctionExpression() *AsyncFunctionExpression {
	startOffset := p.tokenizer.CurrentStartIndex()
	p.mustMatchContextualKeyword("async")
	p.noLineTerminatorHere()
	p.tokenizer.MustMatch(TFunction)
	var identifier IdentifierName
	var nameStart, nameEnd int
	p.withAsyncGeneratorScope(true, false, func() {
		if isBindingIdentifierToken(p.tokenizer.CurrentToken.Type) {
			nameStart = p.tokenizer.CurrentStartIndex()
			identifier = p.bindingIdentifier()
			nameEnd = p.tokenizer.PreviousToken.EndIndex
		}
	})
	var typeParams []*tsTypeParamDecl
	if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	p.tokenizer.MustMatch(TLeftParen)
	var params *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		params, paramMetas, thisType = p.formalParametersTS(false)
	})
	p.validateFormalParameters(params)
	p.validateContextualIdentifiersInParams(params, true, false)
	p.tokenizer.MustMatch(TRightParen)
	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	p.tokenizer.MustMatch(TLeftBrace)
	body := p.functionBody(FunctionTypeAsync)
	p.tokenizer.MustMatch(TRightBrace)
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startOffset:endIndex]
	fn := &AsyncFunctionExpression{
		Identifier:       identifier,
		FormalParameters: params,
		SourceText:       sourceText,
		Body:             body,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(fn, startOffset, endIndex)
		if identifier != "" {
			p.typeInfo.recordNameSpan(fn, nameStart, nameEnd)
		}
		p.typeInfo.Functions[fn] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: startOffset, End: endIndex},
		}
	}
	return fn
}

func (p *Parser) asyncGeneratorExpression() *PrimaryExpressionAsyncGeneratorExpression {
	startOffset := p.tokenizer.CurrentStartIndex()
	p.mustMatchContextualKeyword("async")
	p.noLineTerminatorHere()
	p.tokenizer.MustMatch(TFunction)
	p.tokenizer.MustMatch(TStar)
	var identifier IdentifierName
	var nameStart, nameEnd int
	p.withAsyncGeneratorScope(true, true, func() {
		if isBindingIdentifierToken(p.tokenizer.CurrentToken.Type) {
			nameStart = p.tokenizer.CurrentStartIndex()
			identifier = p.bindingIdentifier()
			nameEnd = p.tokenizer.PreviousToken.EndIndex
		}
	})
	var typeParams []*tsTypeParamDecl
	if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	p.tokenizer.MustMatch(TLeftParen)
	var params *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		params, paramMetas, thisType = p.formalParametersTS(false)
	})
	p.validateFormalParameters(params)
	p.validateContextualIdentifiersInParams(params, true, true)
	p.tokenizer.MustMatch(TRightParen)
	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	p.tokenizer.MustMatch(TLeftBrace)
	body := p.functionBody(FunctionTypeAsyncGenerator)
	p.tokenizer.MustMatch(TRightBrace)
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startOffset:endIndex]
	fn := &PrimaryExpressionAsyncGeneratorExpression{
		IdentifierName:   identifier,
		FormalParameters: params,
		SourceText:       sourceText,
		Body:             body,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(fn, startOffset, endIndex)
		if identifier != "" {
			p.typeInfo.recordNameSpan(fn, nameStart, nameEnd)
		}
		p.typeInfo.Functions[fn] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: startOffset, End: endIndex},
		}
	}
	return fn
}

func (p *Parser) generatorExpression() *GeneratorExpression {
	startOffset := p.tokenizer.CurrentStartIndex()
	p.tokenizer.MustMatch(TFunction)
	p.tokenizer.MustMatch(TStar)
	var identifier IdentifierName
	var nameStart, nameEnd int
	p.withAsyncGeneratorScope(false, true, func() {
		if isBindingIdentifierToken(p.tokenizer.CurrentToken.Type) {
			nameStart = p.tokenizer.CurrentStartIndex()
			identifier = p.bindingIdentifier()
			nameEnd = p.tokenizer.PreviousToken.EndIndex
		}
	})
	var typeParams []*tsTypeParamDecl
	if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	p.tokenizer.MustMatch(TLeftParen)
	var params *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		params, paramMetas, thisType = p.formalParametersTS(false)
	})
	p.validateFormalParameters(params)
	p.validateContextualIdentifiersInParams(params, false, true)
	p.tokenizer.MustMatch(TRightParen)
	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	p.tokenizer.MustMatch(TLeftBrace)
	body := p.functionBody(FunctionTypeGenerator)
	p.tokenizer.MustMatch(TRightBrace)
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startOffset:endIndex]
	fn := &GeneratorExpression{
		IdentifierName:   identifier,
		FormalParameters: params,
		SourceText:       sourceText,
		Body:             body,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(fn, startOffset, endIndex)
		if identifier != "" {
			p.typeInfo.recordNameSpan(fn, nameStart, nameEnd)
		}
		p.typeInfo.Functions[fn] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: startOffset, End: endIndex},
		}
	}
	return fn
}

func (p *Parser) functionExpression() *FunctionExpression {
	startOffset := p.tokenizer.CurrentStartIndex()
	p.tokenizer.MustMatch(TFunction)
	var identifier IdentifierName
	var nameStart, nameEnd int
	var typeParams []*tsTypeParamDecl
	var params *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		if isBindingIdentifierToken(p.tokenizer.CurrentToken.Type) {
			nameStart = p.tokenizer.CurrentStartIndex()
			identifier = p.bindingIdentifier()
			nameEnd = p.tokenizer.PreviousToken.EndIndex
		}
		if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
			typeParams = p.parseTSTypeParameters()
		}
		p.tokenizer.MustMatch(TLeftParen)
		params, paramMetas, thisType = p.formalParametersTS(false)
	})
	p.validateFormalParameters(params)
	p.tokenizer.MustMatch(TRightParen)
	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	p.tokenizer.MustMatch(TLeftBrace)
	functionBody := p.functionBody(FunctionTypeNormal)
	p.tokenizer.MustMatch(TRightBrace)
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startOffset:endIndex]
	fn := &FunctionExpression{
		Identifier:       identifier,
		FormalParameters: params,
		SourceText:       sourceText,
		Body:             functionBody,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(fn, startOffset, endIndex)
		if identifier != "" {
			p.typeInfo.recordNameSpan(fn, nameStart, nameEnd)
		}
		p.typeInfo.Functions[fn] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: startOffset, End: endIndex},
		}
	}
	return fn
}

func (p *Parser) noLineTerminatorHere() {
	if p.followedByLineTerminator(p.tokenizer.PreviousToken) {
		panic(p.earlyError("line terminator not allowed here"))
	}
}

func (p *Parser) classDeclaration() *ClassDeclaration {
	return p.classDeclarationWithAbstract(false, false)
}

func (p *Parser) classDeclarationWithAbstract(isAbstract bool, allowAnonymous bool) *ClassDeclaration {
	startIndex := p.tokenizer.CurrentStartIndex()
	if isAbstract {
		p.mustMatchContextualKeyword("abstract")
	}
	p.tokenizer.MustMatch(TClass)
	var identifier IdentifierName
	var nameStart, nameEnd int
	if !allowAnonymous || (isBindingIdentifierToken(p.tokenizer.CurrentToken.Type) &&
		(!p.allowTypes || (!p.isContextualKeyword("extends") && !p.isContextualKeyword("implements")))) {
		nameStart = p.tokenizer.CurrentStartIndex()
		identifier = p.bindingIdentifier()
		nameEnd = p.tokenizer.PreviousToken.EndIndex
	}
	var meta *tsClassMeta
	if p.allowTypes {
		meta = &tsClassMeta{
			Name:       string(identifier),
			IsAbstract: isAbstract,
			Members:    make(map[any]*tsClassMemberMeta),
		}
		if p.tokenizer.CurrentToken.Type == TLessThan {
			meta.TypeParams = p.parseTSTypeParameters()
		}
	}
	classTail := p.classTailTS(meta)
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startIndex:endIndex]
	decl := &ClassDeclaration{
		IdentifierName: identifier,
		ClassTail:      classTail,
		SourceText:     sourceText,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(decl, startIndex, endIndex)
		if identifier != "" {
			p.typeInfo.recordNameSpan(decl, nameStart, nameEnd)
		}
		if meta != nil {
			meta.Span = tsSpan{Start: startIndex, End: endIndex}
			p.typeInfo.Classes[decl] = meta
		}
	}
	return decl
}

func (p *Parser) classTail() *ClassTail {
	return p.classTailTS(nil)
}

func (p *Parser) classTailTS(meta *tsClassMeta) *ClassTail {
	var classHeritage Expression
	if p.matchContextualKeyword("extends") {
		if p.allowTypes {
			classHeritage = p.parseTSClassHeritageBase()
			if p.tokenizer.CurrentToken.Type == TLessThan {
				typeArgs := p.parseTSTypeArguments()
				if meta != nil {
					meta.SuperTypeArgs = typeArgs
				}
			}
		} else {
			if p.tokenizer.CurrentToken.Type == TSlash {
				p.tokenizer.ReinterpretCurrentSlashAsRegularExpression()
			}
			classHeritage = p.expression(p.acceptContextLowest())
		}
	}
	if p.allowTypes && p.matchContextualKeyword("implements") {
		for {
			ref := p.parseTSTypeReference()
			if meta != nil {
				meta.Implements = append(meta.Implements, ref)
			}
			if !p.tokenizer.Match(TComma) {
				break
			}
		}
	}
	p.tokenizer.MustMatch(TLeftBrace)
	p.commitSpeculation()
	classBody := p.classBodyTS(meta)
	p.tokenizer.MustMatch(TRightBrace)
	return &ClassTail{
		ClassHeritage: classHeritage,
		ClassBody:     classBody,
	}
}

func (p *Parser) classBodyTS(meta *tsClassMeta) *ClassBody {
	var items []ClassElement
	inClassBody := p.inClassBody
	p.inClassBody = true
	defer func() {
		p.inClassBody = inClassBody
	}()
	for {
		if p.tokenizer.CurrentToken.Type == TRightBrace {
			break
		}
		if p.tokenizer.Match(TSemicolon) {
			continue
		}
		elem := p.classElementTS(meta)
		if elem != nil {
			if _, empty := elem.(*ClassElementEmpty); !empty {
				items = append(items, elem)
			}
		}
	}
	return &ClassBody{
		ClassElementList: &ClassElementList{
			Items: items,
		},
	}
}

func (p *Parser) classElementTS(meta *tsClassMeta) ClassElement {
	defer func() {
		p.tokenizer.Match(TSemicolon)
	}()
	if !p.allowTypes {
		return p.classElement()
	}

	elemStart := p.tokenizer.CurrentStartIndex()
	mods := p.parseTSClassMemberModifiers()

	// Static initialization block: `static { ... }`
	if mods.isStatic && !mods.hasAccess && !mods.isReadonly && !mods.isAbstract && !mods.isDeclare && p.tokenizer.Match(TLeftBrace) {
		inFunctionBodyBefore := p.inFunctionBody
		inIterationBefore := p.inIteration
		inBreakableBefore := p.inBreakable
		activeLabelsBefore := p.activeLabels
		inAsyncBefore := p.inAsync
		inGeneratorBefore := p.inGenerator
		p.inFunctionBody = false
		p.inIteration = false
		p.inBreakable = false
		p.activeLabels = make(map[string]bool)
		p.inAsync = false
		p.inGenerator = false
		decls := p.pushTSScope()
		defer func() {
			p.popTSScope()
			p.inFunctionBody = inFunctionBodyBefore
			p.inIteration = inIterationBefore
			p.inBreakable = inBreakableBefore
			p.activeLabels = activeLabelsBefore
			p.inAsync = inAsyncBefore
			p.inGenerator = inGeneratorBefore
		}()
		statementList := p.statementList()
		p.tokenizer.MustMatch(TRightBrace)
		block := &ClassElementStaticBlock{
			StatementList: statementList,
		}
		p.bindTSScope(block, decls)
		p.recordSpan(block, elemStart)
		return block
	}

	// Class index signature: `[key: string]: ValueType;`
	if p.tokenizer.CurrentToken.Type == TLeftBracket && p.looksLikeTSIndexSignature() {
		idxName, idxType, valType := p.parseTSIndexSignatureBody()
		p.automaticSemicolonInsertion()
		if meta != nil {
			meta.ErasedMembers = append(meta.ErasedMembers, &tsErasedClassMember{
				Kind:          tsMemberIndex,
				Accessibility: mods.accessibility,
				IsStatic:      mods.isStatic,
				IsReadonly:    mods.isReadonly,
				IndexName:     idxName,
				IndexType:     idxType,
				FieldType:     valType,
				Span:          tsSpan{Start: elemStart, End: p.tokenizer.PreviousToken.EndIndex},
			})
		}
		return &ClassElementEmpty{}
	}

	// Try method definition (including overload/abstract/declare method signatures).
	type methodParseResult struct {
		def       *MethodDefinition
		erasedSig *tsErasedClassMember
		optional  bool
	}
	if res, ok := parserRecoverOk(p, func() methodParseResult {
		def, erasedSig, optional := p.methodDefinitionTS(MethodDefinitionTypeNil, true, mods, elemStart)
		return methodParseResult{def: def, erasedSig: erasedSig, optional: optional}
	}); ok {
		if res.erasedSig != nil {
			if meta != nil {
				meta.ErasedMembers = append(meta.ErasedMembers, res.erasedSig)
			}
			return &ClassElementEmpty{}
		}
		elem := &ClassElementMethodDefinition{
			MethodDefinition: res.def,
			IsStatic:         mods.isStatic,
		}
		if p.typeInfo != nil {
			p.recordSpan(elem, elemStart)
			if res.def != nil {
				if ns, ok := p.typeInfo.nameSpanOf(res.def); ok {
					p.typeInfo.recordNameSpan(elem, ns.Start, ns.End)
				}
			}
			if meta != nil {
				meta.Members[elem] = &tsClassMemberMeta{
					Accessibility: mods.accessibility,
					IsStatic:      mods.isStatic,
					IsReadonly:    mods.isReadonly,
					IsOverride:    mods.isOverride,
					IsAbstract:    mods.isAbstract,
					Optional:      res.optional,
					Span:          tsSpan{Start: elemStart, End: p.tokenizer.PreviousToken.EndIndex},
				}
			}
		}
		return elem
	}

	// Field definition (concrete or erased `declare` / `abstract`).
	field, fieldMeta, erasedField := p.fieldDefinitionTS(mods, elemStart)
	if erasedField != nil {
		if meta != nil {
			meta.ErasedMembers = append(meta.ErasedMembers, erasedField)
		}
		return &ClassElementEmpty{}
	}
	elem := &ClassElementFieldDefinition{
		IsStatic:        mods.isStatic,
		FieldDefinition: field,
	}
	if p.typeInfo != nil {
		p.recordSpan(elem, elemStart)
		if meta != nil && fieldMeta != nil {
			meta.Members[elem] = fieldMeta
		}
	}
	return elem
}

func (p *Parser) fieldDefinitionTS(mods tsClassMemberModifiers, elemStart int) (*FieldDefinition, *tsClassMemberMeta, *tsErasedClassMember) {
	propNameStart := p.tokenizer.CurrentStartIndex()
	propertyName, ok := p.classElementName()
	if !ok {
		panic(p.parseFailure("class field requires a property name"))
	}
	propNameEnd := p.tokenizer.PreviousToken.EndIndex
	optional := p.tokenizer.Match(TQuestion)
	definite := !optional && p.tokenizer.Match(TNot)
	var fieldType tsTypeNode
	if p.tokenizer.Match(TColon) {
		fieldType = p.parseTSType()
	}
	var initializer Expression
	if p.tokenizer.Match(TEquals) {
		if mods.isDeclare || mods.isAbstract {
			panic(p.earlyError("ambient or abstract class field cannot have an initializer"))
		}
		p.withAsyncGeneratorScope(false, false, func() {
			initializer = p.expression(p.acceptContextLowest())
		})
	}
	p.automaticSemicolonInsertion()
	end := p.tokenizer.PreviousToken.EndIndex

	if mods.isDeclare || mods.isAbstract {
		return nil, nil, &tsErasedClassMember{
			Kind:          tsMemberProperty,
			Name:          propertyNameDisplay(propertyName),
			Accessibility: mods.accessibility,
			IsStatic:      mods.isStatic,
			IsReadonly:    mods.isReadonly,
			IsOverride:    mods.isOverride,
			IsAbstract:    mods.isAbstract,
			IsDeclare:     mods.isDeclare,
			Optional:      optional,
			Definite:      definite,
			FieldType:     fieldType,
			Span:          tsSpan{Start: elemStart, End: end},
		}
	}

	field := &FieldDefinition{
		PropertyName: propertyName,
		Initializer:  initializer,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordNameSpan(field, propNameStart, propNameEnd)
	}
	memberMeta := &tsClassMemberMeta{
		Accessibility: mods.accessibility,
		IsStatic:      mods.isStatic,
		IsReadonly:    mods.isReadonly,
		IsOverride:    mods.isOverride,
		IsAbstract:    mods.isAbstract,
		Optional:      optional,
		Definite:      definite,
		FieldType:     fieldType,
		Span:          tsSpan{Start: elemStart, End: end},
	}
	return field, memberMeta, nil
}

func (p *Parser) classElement() ClassElement {
	defer func() {
		p.tokenizer.Match(TSemicolon)
	}()
	if p.isStaticClassModifier() {
		p.tokenizer.Next()
		if p.tokenizer.Match(TLeftBrace) {
			inFunctionBodyBefore := p.inFunctionBody
			inIterationBefore := p.inIteration
			inBreakableBefore := p.inBreakable
			activeLabelsBefore := p.activeLabels
			inAsyncBefore := p.inAsync
			inGeneratorBefore := p.inGenerator
			p.inFunctionBody = false
			p.inIteration = false
			p.inBreakable = false
			p.activeLabels = make(map[string]bool)
			p.inAsync = false
			p.inGenerator = false
			defer func() {
				p.inFunctionBody = inFunctionBodyBefore
				p.inIteration = inIterationBefore
				p.inBreakable = inBreakableBefore
				p.activeLabels = activeLabelsBefore
				p.inAsync = inAsyncBefore
				p.inGenerator = inGeneratorBefore
			}()
			statementList := p.statementList()
			p.tokenizer.MustMatch(TRightBrace)
			return &ClassElementStaticBlock{
				StatementList: statementList,
			}
		}
		if def, ok := parserRecoverOk(p, func() *MethodDefinition {
			return p.methodDefinition(MethodDefinitionTypeNil, true)
		}); ok {
			return &ClassElementMethodDefinition{
				MethodDefinition: def,
				IsStatic:         true,
			}
		} else {
			field := p.fieldDefinition()
			return &ClassElementFieldDefinition{
				IsStatic:        true,
				FieldDefinition: field,
			}
		}
	} else {
		if def, ok := parserRecoverOk(p, func() *MethodDefinition {
			return p.methodDefinition(MethodDefinitionTypeNil, true)
		}); ok {
			return &ClassElementMethodDefinition{
				MethodDefinition: def,
			}
		} else {
			field := p.fieldDefinition()
			return &ClassElementFieldDefinition{
				FieldDefinition: field,
			}
		}
	}
}

func (p *Parser) fieldDefinition() *FieldDefinition {
	propertyName, ok := p.classElementName()
	if !ok {
		panic(p.parseFailure("class field requires a property name"))
	}
	var initializer Expression
	if p.tokenizer.Match(TEquals) {
		p.withAsyncGeneratorScope(false, false, func() {
			initializer = p.expression(p.acceptContextLowest())
		})
	}
	p.automaticSemicolonInsertion()
	return &FieldDefinition{
		PropertyName: propertyName,
		Initializer:  initializer,
	}
}

func (p *Parser) lexicalDeclaration() *LexicalDeclaration {
	t := p.tokenizer.CurrentToken
	var lexicalType LetOrConst
	if t.Type == TLet {
		lexicalType = LetOrConstLet
	} else if t.Type == TConst {
		lexicalType = LetOrConstConst
	} else {
		panic(p.parseFailure("lexicalDeclaration: expected let or const"))
	}
	p.tokenizer.Next()
	list := p.bindingList()
	if lexicalType == LetOrConstConst {
		for _, binding := range list.Items {
			if binding.Initializer == nil {
				panic(p.parseFailure("Missing initializer in const declaration"))
			}
		}
	}
	p.automaticSemicolonInsertion()
	return &LexicalDeclaration{
		Type:        lexicalType,
		BindingList: list,
	}
}

func (p *Parser) bindingList() *BindingList {
	var items []*LexicalBinding
	for {
		item := p.lexicalBinding()
		items = append(items, item)
		if p.tokenizer.CurrentToken.Type == TComma {
			p.tokenizer.Next()
		} else {
			break
		}
	}
	return &BindingList{
		Items: items,
	}
}

func (p *Parser) lexicalBinding() *LexicalBinding {
	start := p.tokenizer.CurrentStartIndex()
	var identifier IdentifierName
	var nameStart, nameEnd int
	var pattern *BindingPattern
	var definite bool
	var ann tsTypeNode
	if p.tokenizer.CurrentToken.Type == TLeftBrace || p.tokenizer.CurrentToken.Type == TLeftBracket {
		pattern = p.bindingPattern()
		if p.allowTypes && p.tokenizer.Match(TColon) {
			ann = p.parseTSType()
		}
	} else {
		nameStart = p.tokenizer.CurrentStartIndex()
		identifier = p.bindingIdentifier()
		nameEnd = p.tokenizer.PreviousToken.EndIndex
		if p.allowTypes {
			if p.tokenizer.CurrentToken.Type == TNot && p.tokenizer.NextToken.Type == TColon {
				p.tokenizer.Next()
				definite = true
			}
			if p.tokenizer.Match(TColon) {
				ann = p.parseTSType()
			}
		}
	}
	var init Expression
	if p.tokenizer.CurrentToken.Type == TEquals {
		if definite {
			panic(p.earlyError("variable with definite assignment assertion '!' cannot have an initializer"))
		}
		p.tokenizer.Next()
		init = p.expression(p.acceptContextHigherThan(TComma))
	}
	if pattern != nil && init == nil {
		panic(p.parseFailure("lexicalBinding: a binding pattern requires an initializer"))
	}
	binding := &LexicalBinding{
		Identifier:     identifier,
		BindingPattern: pattern,
		Initializer:    init,
	}
	if p.typeInfo != nil {
		p.recordSpan(binding, start)
		if identifier != "" {
			p.typeInfo.recordNameSpan(binding, nameStart, nameEnd)
		}
		if ann != nil || definite {
			p.typeInfo.Bindings[binding] = &tsBindingMeta{
				Type:     ann,
				Definite: definite,
				Span:     tsSpan{Start: start, End: p.tokenizer.PreviousToken.EndIndex},
			}
		}
	}
	return binding
}

func (p *Parser) hoistableDeclaration() DeclarationHoistable {
	t := p.tokenizer.CurrentToken
	if t.Type == TFunction && p.tokenizer.NextToken.Type == TStar {
		d := p.generatorDeclaration()
		if d == nil {
			return nil
		}
		return &DeclarationHoistableGenerator{
			GeneratorDeclaration: d,
		}
	} else if t.Type == TFunction {
		functionDeclaration := p.functionDeclaration()
		if functionDeclaration == nil {
			return nil
		}
		return &DeclarationHoistableFunction{
			FunctionDeclaration: functionDeclaration,
		}
	} else if p.isContextualKeyword("async") {
		startOffset := p.tokenizer.CurrentStartIndex()
		p.tokenizer.Next()
		p.noLineTerminatorHere()
		p.tokenizer.MustMatch(TFunction)
		if p.tokenizer.CurrentToken.Type == TStar {
			d := p.asyncGeneratorDeclaration(startOffset)
			if d == nil {
				return nil
			}
			return &DeclarationHoistableAsyncGenerator{
				AsyncGeneratorDeclaration: d,
			}
		}
		d := p.asyncFunctionDeclaration(startOffset)
		if d == nil {
			return nil
		}
		return &DeclarationHoistableAsyncFunction{
			AsyncFunctionDeclaration: d,
		}

	}
	panic(p.parseFailure("hoistableDeclaration: expected function declaration"))
}

func (p *Parser) asyncFunctionDeclaration(startOffset int) *AsyncFunctionDeclaration {
	nameStart := p.tokenizer.CurrentStartIndex()
	identifier := p.bindingIdentifier()
	nameEnd := p.tokenizer.PreviousToken.EndIndex
	var typeParams []*tsTypeParamDecl
	if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	p.tokenizer.MustMatch(TLeftParen)
	var params *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		params, paramMetas, thisType = p.formalParametersTS(false)
	})
	p.validateFormalParameters(params)
	p.validateContextualIdentifiersInParams(params, true, false)
	p.tokenizer.MustMatch(TRightParen)
	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	if p.allowTypes && p.tokenizer.CurrentToken.Type != TLeftBrace {
		p.automaticSemicolonInsertion()
		if scope := p.currentTSScope(); scope != nil {
			scope.FunctionOverloads[string(identifier)] = append(scope.FunctionOverloads[string(identifier)], &tsFunctionSignature{
				Name:       string(identifier),
				TypeParams: typeParams,
				ThisType:   thisType,
				Params:     paramMetas,
				ReturnType: returnType,
				IsAsync:    true,
				Span:       tsSpan{Start: startOffset, End: p.tokenizer.PreviousToken.EndIndex},
			})
		}
		return nil
	}
	p.tokenizer.MustMatch(TLeftBrace)
	body := p.functionBody(FunctionTypeAsync)
	p.tokenizer.MustMatch(TRightBrace)
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startOffset:endIndex]
	decl := &AsyncFunctionDeclaration{
		Identifier:       identifier,
		FormalParameters: params,
		SourceText:       sourceText,
		Body:             body,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(decl, startOffset, endIndex)
		p.typeInfo.recordNameSpan(decl, nameStart, nameEnd)
		p.typeInfo.Functions[decl] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: startOffset, End: endIndex},
		}
	}
	return decl
}

func (p *Parser) asyncGeneratorDeclaration(startOffset int) *AsyncGeneratorDeclaration {
	p.tokenizer.MustMatch(TStar)
	nameStart := p.tokenizer.CurrentStartIndex()
	identifier := p.bindingIdentifier()
	nameEnd := p.tokenizer.PreviousToken.EndIndex
	var typeParams []*tsTypeParamDecl
	if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	p.tokenizer.MustMatch(TLeftParen)
	var formalParams *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		formalParams, paramMetas, thisType = p.formalParametersTS(false)
	})
	p.validateFormalParameters(formalParams)
	p.validateContextualIdentifiersInParams(formalParams, true, true)
	p.tokenizer.MustMatch(TRightParen)
	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	if p.allowTypes && p.tokenizer.CurrentToken.Type != TLeftBrace {
		p.automaticSemicolonInsertion()
		if scope := p.currentTSScope(); scope != nil {
			scope.FunctionOverloads[string(identifier)] = append(scope.FunctionOverloads[string(identifier)], &tsFunctionSignature{
				Name:        string(identifier),
				TypeParams:  typeParams,
				ThisType:    thisType,
				Params:      paramMetas,
				ReturnType:  returnType,
				IsAsync:     true,
				IsGenerator: true,
				Span:        tsSpan{Start: startOffset, End: p.tokenizer.PreviousToken.EndIndex},
			})
		}
		return nil
	}
	p.tokenizer.MustMatch(TLeftBrace)
	body := p.functionBody(FunctionTypeAsyncGenerator)
	p.tokenizer.MustMatch(TRightBrace)
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startOffset:endIndex]
	decl := &AsyncGeneratorDeclaration{
		Identifier:       identifier,
		FormalParameters: formalParams,
		SourceText:       sourceText,
		Body:             body,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(decl, startOffset, endIndex)
		p.typeInfo.recordNameSpan(decl, nameStart, nameEnd)
		p.typeInfo.Functions[decl] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: startOffset, End: endIndex},
		}
	}
	return decl
}

func (p *Parser) generatorDeclaration() *GeneratorDeclaration {
	startOffset := p.tokenizer.CurrentStartIndex()
	p.tokenizer.MustMatch(TFunction)
	p.tokenizer.MustMatch(TStar)
	nameStart := p.tokenizer.CurrentStartIndex()
	identifier := p.bindingIdentifier()
	nameEnd := p.tokenizer.PreviousToken.EndIndex
	var typeParams []*tsTypeParamDecl
	if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	p.tokenizer.MustMatch(TLeftParen)
	var formalParams *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		formalParams, paramMetas, thisType = p.formalParametersTS(false)
	})
	p.validateFormalParameters(formalParams)
	p.validateContextualIdentifiersInParams(formalParams, false, true)
	p.tokenizer.MustMatch(TRightParen)
	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	if p.allowTypes && p.tokenizer.CurrentToken.Type != TLeftBrace {
		p.automaticSemicolonInsertion()
		if scope := p.currentTSScope(); scope != nil {
			scope.FunctionOverloads[string(identifier)] = append(scope.FunctionOverloads[string(identifier)], &tsFunctionSignature{
				Name:        string(identifier),
				TypeParams:  typeParams,
				ThisType:    thisType,
				Params:      paramMetas,
				ReturnType:  returnType,
				IsGenerator: true,
				Span:        tsSpan{Start: startOffset, End: p.tokenizer.PreviousToken.EndIndex},
			})
		}
		return nil
	}
	p.tokenizer.MustMatch(TLeftBrace)
	functionBody := p.functionBody(FunctionTypeGenerator)
	p.tokenizer.MustMatch(TRightBrace)
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startOffset:endIndex]
	decl := &GeneratorDeclaration{
		Identifier:       identifier,
		FormalParameters: formalParams,
		SourceText:       sourceText,
		Body:             functionBody,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(decl, startOffset, endIndex)
		p.typeInfo.recordNameSpan(decl, nameStart, nameEnd)
		p.typeInfo.Functions[decl] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: startOffset, End: endIndex},
		}
	}
	return decl
}

func (p *Parser) declaration() Declaration {
	d := p.declarationOrOverload()
	if d == nil {
		panic(p.parseFailure("declaration: expected declaration body"))
	}
	return d
}

func (p *Parser) declarationOrOverload() Declaration {
	t := p.tokenizer.CurrentToken
	if p.allowTypes && p.isTSEnumStart() {
		return p.parseTSEnumDeclaration(false, false)
	}
	if p.allowTypes && p.isTSAbstractClassStart() {
		return p.classDeclarationWithAbstract(true, false)
	}
	if t.Type == TFunction || p.isContextualKeyword("async") {
		return p.hoistableDeclaration()
	}
	if t.Type == TClass {
		return p.classDeclaration()
	}
	if t.Type == TLet || t.Type == TConst {
		return p.lexicalDeclaration()
	}
	panic(p.parseFailure("declaration: expected hoistable, class, or lexical declaration"))
}

func (p *Parser) breakableStatement() *BreakableStatement {
	inBreakable := p.inBreakable
	p.inBreakable = true
	defer func() {
		p.inBreakable = inBreakable
	}()
	if p.tokenizer.CurrentToken.Type == TSwitch {
		return &BreakableStatement{
			SwitchStatement: p.switchStatement(),
		}
	}
	return &BreakableStatement{
		IterationStatement: p.iterationStatement(),
	}
}

func (p *Parser) switchStatement() *SwitchStatement {
	p.tokenizer.MustMatch(TSwitch)
	p.tokenizer.MustMatch(TLeftParen)
	expression := p.expression(p.acceptContextLowest())
	p.tokenizer.MustMatch(TRightParen)
	p.tokenizer.MustMatch(TLeftBrace)
	var casesBeforeDefault []*CaseClause
	var casesAfterDefault []*CaseClause
	var defaultClause *DefaultClause
	for {
		if p.tokenizer.CurrentToken.Type == TRightBrace {
			break
		}
		if p.tokenizer.CurrentToken.Type == TDefault {
			if defaultClause != nil {
				panic(p.earlyError("switchStatement: duplicate default clause"))
			}
			defaultClause = p.defaultClause()
		} else if p.tokenizer.CurrentToken.Type == TCase {
			clause := p.caseClause()
			if defaultClause == nil {
				casesBeforeDefault = append(casesBeforeDefault, clause)
			} else {
				casesAfterDefault = append(casesAfterDefault, clause)
			}
		} else {
			panic(p.parseFailure("switchStatement: expected case or default"))
		}
	}
	p.tokenizer.MustMatch(TRightBrace)
	return &SwitchStatement{
		Expression: expression,
		CaseBlock: &CaseBlock{
			CaseClauses:             casesBeforeDefault,
			DefaultClause:           defaultClause,
			CaseClausesAfterDefault: casesAfterDefault,
		},
	}
}

func (p *Parser) caseClause() *CaseClause {
	p.tokenizer.MustMatch(TCase)
	expression := p.expression(p.acceptContextLowest())
	p.tokenizer.MustMatch(TColon)
	decls := p.pushTSScope()
	defer p.popTSScope()
	var statements []StatementListItem
	for {
		tt := p.tokenizer.CurrentToken.Type
		if tt == TCase || tt == TDefault || tt == TRightBrace {
			break
		}
		if tt == TEOF {
			panic(p.parseFailure("caseClause: unterminated switch statement"))
		}
		statements = append(statements, p.statementListItem())
	}
	clause := &CaseClause{
		Expression:    expression,
		StatementList: statements,
	}
	p.bindTSScope(clause, decls)
	return clause
}

func (p *Parser) defaultClause() *DefaultClause {
	p.tokenizer.MustMatch(TDefault)
	p.tokenizer.MustMatch(TColon)
	decls := p.pushTSScope()
	defer p.popTSScope()
	var statements []StatementListItem
	for {
		tt := p.tokenizer.CurrentToken.Type
		if tt == TCase || tt == TDefault || tt == TRightBrace {
			break
		}
		if tt == TEOF {
			panic(p.parseFailure("defaultClause: unterminated switch statement"))
		}
		statements = append(statements, p.statementListItem())
	}
	clause := &DefaultClause{
		StatementList: statements,
	}
	p.bindTSScope(clause, decls)
	return clause
}

// MARK: - Iteration

func (p *Parser) iterationStatement() IterationStatement {
	t := p.tokenizer.CurrentToken
	inIteration := p.inIteration
	p.inIteration = true
	defer func() {
		p.inIteration = inIteration
	}()

	switch t.Type {
	case TWhile:
		return p.whileStatement()
	case TFor:
		if e, ok := parserRecoverOk(p, p.forOfStatement); ok {
			return e
		}
		return p.forStatement()
	default:
		panic(p.parseFailure("iterationStatement: expected while or for"))
	}
}

func (p *Parser) forOfStatement() *ForOfStatement {
	p.tokenizer.MustMatch(TFor)
	var isAwait bool
	if p.matchContextualKeyword("await") {
		if !p.inAsync {
			p.commitSpeculation()
			panic(p.earlyError("for await...of is only allowed in async functions and top-level modules"))
		}
		isAwait = true
	}
	p.tokenizer.MustMatch(TLeftParen)
	init := &ForOfStatementInitializer{}
	if p.tokenizer.CurrentToken.Type == TLet || p.tokenizer.CurrentToken.Type == TConst {
		init.ForDeclaration = p.forDeclaration()
	} else {
		init.LeftHandSideExpression = p.expression(p.acceptContextHigherThan(TInstanceof))
	}

	if init.ForDeclaration != nil && p.isContextualKeyword("in") {
		p.commitSpeculation()
		panic(p.earlyError("for...in loops are disabled; use for...of instead"))
	}
	if !p.matchContextualKeyword("of") {
		panic(p.parseFailure("forOfStatement: expected of"))
	}
	p.commitSpeculation()

	expression := p.expression(p.acceptContextLowest())
	p.tokenizer.MustMatch(TRightParen)
	body := p.requiredStatement("forOfStatement")

	return &ForOfStatement{
		IsAwait:     isAwait,
		Initializer: init,
		Expression:  expression,
		Body:        body,
	}
}

func (p *Parser) forDeclaration() *ForDeclaration {
	var letOrConst LetOrConst
	if p.tokenizer.Match(TLet) {
		letOrConst = LetOrConstLet
	} else if p.tokenizer.Match(TConst) {
		letOrConst = LetOrConstConst
	} else {
		panic(p.parseFailure("forDeclaration: expected let or const"))
	}
	return &ForDeclaration{
		LetOrConst: letOrConst,
		ForBinding: p.forBinding(),
	}
}

func (p *Parser) forBinding() *ForBinding {
	f := &ForBinding{}
	if identifier, ok := parserRecoverOk(p, p.bindingIdentifier); ok {
		f.BindingIdentifier = identifier
	} else {
		f.BindingPattern = p.bindingPattern()
	}

	return f
}

func (p *Parser) bindingPattern() *BindingPattern {
	switch p.tokenizer.CurrentToken.Type {
	case TLeftBrace:
		return &BindingPattern{ObjectBindingPattern: p.objectBindingPattern()}
	case TLeftBracket:
		return &BindingPattern{ArrayBindingPattern: p.arrayBindingPattern()}
	default:
		panic(p.parseFailure("bindingPattern: expected object or array binding pattern"))
	}
}

func (p *Parser) objectBindingPattern() *ObjectBindingPattern {
	p.tokenizer.MustMatch(TLeftBrace)
	pattern := &ObjectBindingPattern{}
	if p.tokenizer.Match(TRightBrace) {
		return pattern
	}

	properties := &struct {
		BindingPropertyList []BindingProperty
		BindingRestProperty *BindingRestProperty
	}{}
	for {
		if p.tokenizer.Match(TDotDotDot) {
			properties.BindingRestProperty = &BindingRestProperty{
				BindingIdentifier: p.bindingIdentifier(),
			}
			if p.tokenizer.CurrentToken.Type == TComma {
				panic(p.parseFailure("objectBindingPattern: rest property must be last"))
			}
			break
		}

		properties.BindingPropertyList = append(properties.BindingPropertyList, p.bindingProperty())
		if !p.tokenizer.Match(TComma) || p.tokenizer.CurrentToken.Type == TRightBrace {
			break
		}
	}
	p.tokenizer.MustMatch(TRightBrace)
	pattern.Properties = append(pattern.Properties, properties)
	return pattern
}

func (p *Parser) bindingProperty() BindingProperty {
	t := p.tokenizer.CurrentToken
	if t.Type == TIdentifier && p.tokenizer.NextToken.Type != TColon {
		identifier := p.bindingIdentifier()
		var initializer Expression
		if p.tokenizer.Match(TEquals) {
			initializer = p.expression(p.acceptContextHigherThan(TComma))
		}
		return BindingProperty{
			SingleNameBinding: &SingleNameBinding{
				BindingIdentifier: identifier,
				Initializer:       initializer,
			},
		}
	}

	propertyName, ok := p.propertyName()
	if !ok {
		panic(p.parseFailure("bindingProperty: expected property name"))
	}
	p.tokenizer.MustMatch(TColon)
	bindingElement, ok := p.bindingElement()
	if !ok {
		panic(p.parseFailure("bindingProperty: expected binding element"))
	}
	return BindingProperty{
		PropertyNameAndBindingElement: &struct {
			PropertyName   PropertyName
			BindingElement *BindingElement
		}{
			PropertyName:   propertyName,
			BindingElement: bindingElement,
		},
	}
}

func (p *Parser) arrayBindingPattern() *ArrayBindingPattern {
	p.tokenizer.MustMatch(TLeftBracket)
	pattern := &ArrayBindingPattern{}
	for {
		if p.tokenizer.Match(TRightBracket) {
			return pattern
		}
		if p.tokenizer.Match(TComma) {
			pattern.Elements = append(pattern.Elements, &struct {
				Elision            bool
				BindingRestElement BindingRestElement
				BindingElement     *BindingElement
			}{Elision: true})
			continue
		}
		if p.tokenizer.CurrentToken.Type == TDotDotDot {
			restElement, ok := p.bindingRestElement()
			Assert(ok)
			pattern.Elements = append(pattern.Elements, &struct {
				Elision            bool
				BindingRestElement BindingRestElement
				BindingElement     *BindingElement
			}{BindingRestElement: restElement})
			if p.tokenizer.CurrentToken.Type == TComma {
				panic(p.parseFailure("arrayBindingPattern: rest element must be last"))
			}
			p.tokenizer.MustMatch(TRightBracket)
			return pattern
		}

		bindingElement, ok := p.bindingElement()
		if !ok {
			panic(p.parseFailure("arrayBindingPattern: expected binding element"))
		}
		pattern.Elements = append(pattern.Elements, &struct {
			Elision            bool
			BindingRestElement BindingRestElement
			BindingElement     *BindingElement
		}{BindingElement: bindingElement})
		if p.tokenizer.Match(TComma) {
			continue
		}
		p.tokenizer.MustMatch(TRightBracket)
		return pattern
	}
}

func (p *Parser) forStatement() *ForStatement {
	p.tokenizer.MustMatch(TFor)
	p.tokenizer.MustMatch(TLeftParen)
	var init ForStatementInitializer
	t := p.tokenizer.CurrentToken
	if t.Type == TLet || t.Type == TConst {
		init = &ForStatementInitializerLexicalDeclaration{
			LexicalDeclaration: p.lexicalDeclaration(),
		}
	} else {
		// for (;;) — an empty initializer is allowed; consume its separator so
		// the condition position starts after it.
		if p.tokenizer.CurrentToken.Type == TSemicolon {
			p.tokenizer.MustMatch(TSemicolon)
		} else {
			init = p.expression(p.acceptContextLowest())
			p.tokenizer.MustMatch(TSemicolon)
		}
	}
	var condition Expression
	if p.tokenizer.CurrentToken.Type != TSemicolon {
		condition = p.expression(p.acceptContextLowest())
	}
	p.tokenizer.MustMatch(TSemicolon)
	var increment Expression
	if p.tokenizer.CurrentToken.Type != TRightParen {
		increment = p.expression(p.acceptContextLowest())
	}
	p.tokenizer.MustMatch(TRightParen)
	body := p.requiredStatement("forStatement")

	return &ForStatement{
		Initializer: init,
		Condition:   condition,
		Increment:   increment,
		Body:        body,
	}
}

func (p *Parser) whileStatement() *WhileStatement {
	p.tokenizer.MustMatch(TWhile)
	p.tokenizer.MustMatch(TLeftParen)
	condition := p.expression(p.acceptContextLowest())
	p.tokenizer.MustMatch(TRightParen)
	body := p.requiredStatement("whileStatement")

	return &WhileStatement{
		Condition: condition,
		Body:      body,
	}
}

// MARK: - CompletionTypeReturn

func (p *Parser) returnStatement() *ReturnStatement {
	start := p.tokenizer.CurrentStartIndex()
	keyword := p.tokenizer.CurrentToken
	p.tokenizer.MustMatch(TReturn)
	t := p.tokenizer.CurrentToken

	if !p.inFunctionBody {
		panic(p.earlyError("returnStatement: not in function"))
	}

	if t.Type == TSemicolon || t.Type == TRightBrace || t.Type == TEOF || p.followedByLineTerminator(keyword) {
		p.automaticSemicolonInsertion()
		stmt := &ReturnStatement{}
		p.recordSpan(stmt, start)
		return stmt
	}
	expr := p.expression(p.acceptContextLowest())
	p.automaticSemicolonInsertion()
	stmt := &ReturnStatement{
		Expression: expr,
	}
	p.recordSpan(stmt, start)
	return stmt
}

// MARK: - Condition

func (p *Parser) ifStatement() *IfStatement {
	p.tokenizer.MustMatch(TIf)
	p.tokenizer.MustMatch(TLeftParen)
	condition := p.expression(p.acceptContextLowest())
	p.tokenizer.MustMatch(TRightParen)
	consequent := p.requiredStatement("ifStatement")

	var alternate Statement
	if p.tokenizer.Match(TElse) {
		alternate = p.requiredStatement("ifStatement else")
	}

	return &IfStatement{
		Condition:  condition,
		Consequent: consequent,
		Alternate:  alternate,
	}
}

func (p *Parser) expressionStatement() *StatementExpression {
	expr := p.expression(p.acceptContextLowest())
	p.automaticSemicolonInsertion()
	if expr == nil {
		panic(p.parseFailure("expressionStatement: expected expression"))
	}

	return &StatementExpression{
		Expression: expr,
	}
}

func (p *Parser) importCall() (*ExpressionImportCall, bool) {
	t := p.tokenizer.CurrentToken
	if t.Type != TImport {
		return nil, false
	}
	p.tokenizer.Next()
	p.tokenizer.MustMatch(TLeftParen)
	e := p.expression(p.acceptContextLowest())
	p.tokenizer.MustMatch(TRightParen)
	return &ExpressionImportCall{
		Expression: e,
	}, true
}

func (p *Parser) superCall() (*SuperCall, bool) {
	t := p.tokenizer.CurrentToken
	if t.Type != TSuper {
		return nil, false
	}
	p.tokenizer.Next()
	args := p.arguments()
	if !p.inClassConstructor {
		panic(p.earlyError("superCall: not in class constructor"))
	}
	return &SuperCall{
		Arguments: args,
	}, true
}

func (p *Parser) hasLineTerminatorBetween(previous, next Token) bool {
	return p.tokenizer.hasLineTerminatorBetween(previous, next)
}

func (p *Parser) followedByLineTerminator(previous Token) bool {
	return p.hasLineTerminatorBetween(previous, p.tokenizer.CurrentToken)
}

func (p *Parser) yieldExpression() (*YieldExpression, bool) {
	if !p.inGenerator || !p.isContextualKeyword("yield") {
		return nil, false
	}
	t := p.tokenizer.CurrentToken
	p.tokenizer.Next()
	if p.followedByLineTerminator(t) || isYieldTerminator(p.tokenizer.CurrentToken.Type) {
		return &YieldExpression{AssignmentExpression: nil}, true
	}
	hasStar := p.tokenizer.Match(TStar)
	if p.tokenizer.CurrentToken.Type == TSlash {
		p.tokenizer.ReinterpretCurrentSlashAsRegularExpression()
	}
	e := p.expression(p.acceptContextHigherThan(TComma))
	return &YieldExpression{
		AssignmentExpression: e,
		hasStar:              hasStar,
	}, true
}

func (p *Parser) awaitExpression() (*AwaitExpression, bool) {
	if !p.inAsync || !p.isContextualKeyword("await") {
		return nil, false
	}
	p.tokenizer.Next()
	if p.tokenizer.CurrentToken.Type == TSlash {
		p.tokenizer.ReinterpretCurrentSlashAsRegularExpression()
	}
	e := p.expression(&acceptContext{precedence: 14})
	return &AwaitExpression{
		Expression: e,
	}, true
}

func (p *Parser) newExpression() (*NewExpression, bool) {
	t := p.tokenizer.CurrentToken
	start := p.tokenizer.CurrentStartIndex()

	previous := p.callExpressionForbidden
	p.callExpressionForbidden = true
	defer func() {
		p.callExpressionForbidden = previous
	}()

	if t.Type != TNew {
		return nil, false
	}
	p.tokenizer.Next()
	accept := p.acceptContext(TNew)
	expr := p.expression(accept)
	p.callExpressionForbidden = previous

	var typeArgs []tsTypeNode
	if p.allowTypes && p.typeInfo != nil {
		if wrappers := p.typeInfo.TypeWrappers[expr]; len(wrappers) > 0 && wrappers[len(wrappers)-1].Kind == tsWrapInstantiation {
			typeArgs = wrappers[len(wrappers)-1].TypeArgs
			if len(wrappers) == 1 {
				delete(p.typeInfo.TypeWrappers, expr)
			} else {
				p.typeInfo.TypeWrappers[expr] = wrappers[:len(wrappers)-1]
			}
		}
	}

	// can be called without parens, like: `new Date`
	var args Arguments
	if p.tokenizer.CurrentToken.Type == TLeftParen {
		args = p.arguments()
	}
	newExpr := &NewExpression{
		Callee:    expr,
		Arguments: args,
	}
	if p.typeInfo != nil {
		p.recordSpan(newExpr, start)
		if len(typeArgs) > 0 {
			p.typeInfo.CallTypeArgs[newExpr] = typeArgs
		}
	}
	return newExpr, true
}

// tryUnaryExpression accept unary token
// if token is not unary, return nil
func (p *Parser) tryUnaryExpression() (Expression, bool) {
	t := p.tokenizer.CurrentToken
	var operator UnaryOperator
	unaryMap := map[TokenType]UnaryOperator{
		TTypeof: UnaryOperatorTypeof,
		TPlus:   UnaryOperatorAddition,
		TMinus:  UnaryOperatorSubtraction,
		TNot:    UnaryOperatorLogicalNot,
		TTilde:  UnaryOperatorBitwiseNot,
	}
	if op, ok := unaryMap[t.Type]; ok {
		p.tokenizer.Next()
		operator = op
	} else {
		return nil, false
	}
	var accept *acceptContext
	if t.Type == TPlus {
		accept = p.acceptContextAlt(precAssocUnaryPlus)
	} else if t.Type == TMinus {
		accept = p.acceptContextAlt(precAssocUnaryMinus)
	} else {
		accept = p.acceptContext(t.Type)
	}
	expr := p.expression(accept)
	return &UnaryExpression{
		Operator: operator,
		Operand:  expr,
	}, true
}

func (p *Parser) metaProperty() (MetaProperty, bool) {
	newTarget, ok := p.newTarget()
	if ok {
		return newTarget, true
	}
	return nil, false
}

func (p *Parser) importMeta() *MetaPropertyImportMeta {
	p.tokenizer.MustMatch(TImport)
	p.tokenizer.MustMatch(TDot)
	p.tokenizer.MustMatch(TIdentifier)
	if !p.inModule {
		panic(p.earlyError("importMeta: not in module"))
	}
	return &MetaPropertyImportMeta{}
}

func (p *Parser) newTarget() (m *MetaPropertyNewTarget, ok bool) {
	t := p.tokenizer.CurrentToken
	if t.Type != TNew || p.tokenizer.NextToken.Type != TDot {
		return
	}
	p.tokenizer.store()
	p.tokenizer.MustMatch(TNew)
	p.tokenizer.MustMatch(TDot)
	identifier := p.tokenizer.CurrentToken
	if identifier.Value != "target" {
		p.tokenizer.restore()
		return
	}
	p.tokenizer.Next()
	p.tokenizer.popCachedState()
	return &MetaPropertyNewTarget{}, true
}

func (p *Parser) updateExpression(primaryExpression Expression) (*UpdateExpression, bool) {
	t := p.tokenizer.CurrentToken
	var operator UpdateOperator
	if op, ok := UpdateOperatorMap[t.Type]; ok {
		operator = op
	} else {
		return nil, false
	}
	p.tokenizer.Next()
	var expr Expression
	var updateType UpdateExpressionType
	if primaryExpression == nil {
		expr = p.expression(p.acceptContextAlt(precAssocPrefixIncrement))
		updateType = UpdateExpressionTypePrefix
	} else {
		expr = primaryExpression
		updateType = UpdateExpressionTypePostfix
	}

	if updateType == UpdateExpressionTypePrefix && !isSimpleAssignmentTarget(expr) {
		panic(p.earlyError("updateExpression: invalid assignment target for prefix"))
	}
	if updateType == UpdateExpressionTypePostfix && !isSimpleAssignmentTarget(expr) {
		panic(p.earlyError("updateExpression: invalid assignment target for postfix"))
	}

	return &UpdateExpression{
		Operator: operator,
		Type:     updateType,
		Operand:  expr,
	}, true
}

func isSimpleAssignmentTarget(expression Expression) bool {
	switch expression := expression.(type) {
	case *IdentifierReference, *MemberExpression, *SuperPropertyExpression, *SuperPropertyIdentifier:
		return true
	case *ParenthesizedExpression:
		return isSimpleAssignmentTarget(expression.Expression)
	case *ExpressionPrimary:
		return isSimpleAssignmentTarget(expression.PrimaryExpression)
	default:
		return false
	}
}

func (p *Parser) expression(accept *acceptContext) Expression {
	start := p.tokenizer.CurrentStartIndex()
	var expr Expression
	if unary, ok := p.tryUnaryExpression(); ok {
		expr = unary
	} else if meta, ok := p.metaProperty(); ok {
		expr = meta
	} else if update, ok := p.updateExpression(nil); ok {
		expr = update
	} else if super, ok := p.superProperty(); ok {
		expr = super
	} else if super, ok := p.superCall(); ok {
		expr = super
	} else if i, ok := p.importCall(); ok {
		expr = i
	} else if newExpression, ok := p.newExpression(); ok {
		expr = newExpression
	} else if yieldExpression, ok := p.yieldExpression(); ok {
		expr = yieldExpression
	} else if awaitExpression, ok := p.awaitExpression(); ok {
		expr = awaitExpression
	} else {
		expr = p.primaryExpression()
	}
	if p.typeInfo != nil {
		if _, exists := p.typeInfo.Spans[expr]; !exists {
			p.recordSpan(expr, start)
		}
	}

	for {
		nextToken := p.tokenizer.CurrentToken

		// Fix lexer ambiguity when a postfix `!` is followed by `/` (e.g. `a! / b / c`).
		if p.allowTypes && nextToken.Type == TRegularExpression && !p.followedByLineTerminator(p.tokenizer.PreviousToken) {
			p.tokenizer.ReinterpretCurrentRegExpAsSlash()
			nextToken = p.tokenizer.CurrentToken
		}

		// TypeScript postfix non-null assertion `expr!` (precedence 18, no line terminator).
		if p.allowTypes && nextToken.Type == TNot && !p.followedByLineTerminator(p.tokenizer.PreviousToken) {
			if accept.precedence > 18 {
				return expr
			}
			bangStart := nextToken.StartIndex
			p.tokenizer.Next()
			if p.typeInfo != nil {
				p.typeInfo.addWrapper(expr, tsExprWrapper{
					Kind: tsWrapNonNull,
					Span: tsSpan{Start: bangStart, End: p.tokenizer.PreviousToken.EndIndex},
				})
				p.recordSpan(expr, start)
			}
			continue
		}

		// TypeScript generic call / tagged template / instantiation `<TypeArgs>` (precedence 18),
		// checked before relational `<` (precedence 9) so `1 + fn<number>(2)` and `new Foo<T>(x)`
		// do not exit the Pratt loop early.
		if p.allowTypes && nextToken.Type == TLessThan && accept.precedence <= 18 {
			if nextExpr, ok := p.tryParseGenericCallOrInstantiation(expr); ok {
				expr = nextExpr
				p.recordSpan(expr, start)
				continue
			}
		}

		// TypeScript `expr as Type`, `expr as const`, `expr satisfies Type`
		// (relational precedence 9, left-associative, no line terminator before keyword).
		if p.allowTypes && nextToken.Type == TIdentifier &&
			(nextToken.Value == "as" || nextToken.Value == "satisfies") &&
			!p.followedByLineTerminator(p.tokenizer.PreviousToken) {
			if 9 <= accept.precedence {
				return expr
			}
			op := nextToken.Value
			opStart := nextToken.StartIndex
			p.tokenizer.Next()
			if op == "as" && p.tokenizer.CurrentToken.Type == TConst {
				p.tokenizer.Next()
				if p.typeInfo != nil {
					p.typeInfo.addWrapper(expr, tsExprWrapper{
						Kind: tsWrapAsConst,
						Span: tsSpan{Start: opStart, End: p.tokenizer.PreviousToken.EndIndex},
					})
					p.typeInfo.NonAssignableExpr[expr] = true
					p.recordSpan(expr, start)
				}
			} else {
				targetType := p.parseTSType()
				if p.typeInfo != nil {
					kind := tsWrapAs
					if op == "satisfies" {
						kind = tsWrapSatisfies
					}
					p.typeInfo.addWrapper(expr, tsExprWrapper{
						Kind: kind,
						Type: targetType,
						Span: tsSpan{Start: opStart, End: p.tokenizer.PreviousToken.EndIndex},
					})
					p.typeInfo.NonAssignableExpr[expr] = true
					p.recordSpan(expr, start)
				}
			}
			continue
		}

		newAcceptContext := p.acceptContext(nextToken.Type)
		if newAcceptContext.precedence < accept.precedence {
			return expr
		}
		if newAcceptContext.precedence == accept.precedence && newAcceptContext.associativity == associativeNone {
			return expr
		}
		if newAcceptContext.precedence == accept.precedence && newAcceptContext.associativity == associativeLeft {
			return expr
		}

		secondary := p.secondaryExpression(expr, newAcceptContext)
		if secondary == nil {
			return expr
		}
		expr = secondary
		p.recordSpan(expr, start)
	}
}

func (p *Parser) secondaryExpression(left Expression, accept *acceptContext) Expression {
	t := p.tokenizer.CurrentToken
	switch t.Type {
	case TQuestionDot:
		return p.optionalExpression(left)
	case TLeftParen:
		if p.callExpressionForbidden {
			return nil
		}
		if chain, ok := left.(*OptionalExpression); ok {
			chain.Properties = append(chain.Properties, &OptionalExpressionProperty{
				Arguments: p.arguments(),
				Call:      true,
			})
			return chain
		}
		return p.callExpression(left)
	case TTemplateHead, TNoSubstitutionTemplate:
		if _, optional := left.(*OptionalExpression); optional {
			panic(p.earlyError("optional chains cannot be used as tagged template tags"))
		}
		return &CallExpression{
			Callee:          left,
			TemplateLiteral: p.templateLiteral(true),
		}
	case TLeftBracket, TDot:
		if chain, ok := left.(*OptionalExpression); ok {
			member := p.memberExpression(left)
			property := &OptionalExpressionProperty{}
			switch memberProperty := member.Property.(type) {
			case *ASTPropertyExpression:
				property.Expression = memberProperty.Expression
			case *ASTPropertyIdentifier:
				property.Identifier = memberProperty.Identifier
			case *ASTPropertyPrivateIdentifier:
				property.PrivateIdentifier = memberProperty.Identifier
			default:
				panic("optional chain: unknown member property")
			}
			chain.Properties = append(chain.Properties, property)
			return chain
		}
		return p.memberExpression(left)
	case TPlusPlus, TMinusMinus:
		if p.followedByLineTerminator(p.tokenizer.PreviousToken) {
			return nil
		}
		update, ok := p.updateExpression(left)
		if !ok {
			panic("secondaryExpression: expected update expression")
		}
		return update
	case TLessThan,
		TLessThanEquals,
		TGreaterThan,
		TGreaterThanEquals,
		TInstanceof:
		return p.relationalExpression(left, accept)
	case TStrictEquals,
		TStrictNotEquals:
		return p.equalityExpression(left, accept)
	case TAmpersandAmpersand, TPipePipe, TQuestionQuestion:
		return p.logicalExpression(left, accept)
	case TQuestion:
		return p.conditionalExpression(left, accept)
	case TComma:
		return p.sequenceExpression(left)
	case TStar,
		TStarStar,
		TSlash,
		TPercent,
		TPlus,
		TMinus,
		TLeftShift,
		TRightShift,
		TUnsignedRightShift,
		TAmpersand,
		TCaret,
		TPipe:
		return p.binaryExpression(left, accept)
	case TEquals,
		TPlusEquals,
		TMinusEquals,
		TStarEquals,
		TStarStarEquals,
		TDivideEquals,
		TPercentEquals,
		TLeftShiftEquals,
		TRightShiftEquals,
		TUnsignedRightShiftEquals,
		TAmpersandEquals,
		TCaretEquals,
		TPipeEquals,
		TAmpersandAmpersandEquals,
		TPipePipeEquals,
		TQuestionQuestionEquals:
		return p.assignmentExpression(left, accept)
	case TNot, TTilde, TTypeof, TNew:
		if p.followedByLineTerminator(p.tokenizer.PreviousToken) {
			return nil
		}
		panic(p.parseFailure("unexpected token " + strconv.Quote(t.Value) + " after expression"))
	default:
		panic(p.parseFailure("unexpected token " + strconv.Quote(t.Value) + " after expression"))
	}
}

func (p *Parser) optionalExpression(left Expression) *OptionalExpression {
	p.tokenizer.MustMatch(TQuestionDot)
	property := &OptionalExpressionProperty{Optional: true}
	if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
		typeArgs := p.parseTSTypeArguments()
		property.Arguments = p.arguments()
		property.Call = true
		if p.typeInfo != nil {
			p.typeInfo.CallTypeArgs[property] = typeArgs
		}
	} else if p.tokenizer.CurrentToken.Type == TLeftParen {
		property.Arguments = p.arguments()
		property.Call = true
	} else if p.tokenizer.Match(TLeftBracket) {
		property.Expression = p.expression(p.acceptContextLowest())
		p.tokenizer.MustMatch(TRightBracket)
	} else {
		token := p.tokenizer.CurrentToken
		if token.Type == TPrivateIdentifier {
			property.PrivateIdentifier = PrivateIdentifierName(token.Value)
			p.tokenizer.Next()
		} else {
			if token.Type != TIdentifier {
				if _, isKeyword := keywordsMap[token.Value]; !isKeyword {
					panic(p.parseFailure("optional chain: expected property name"))
				}
			}
			property.Identifier = IdentifierName(token.Value)
			p.tokenizer.Next()
		}
	}
	if chain, ok := left.(*OptionalExpression); ok {
		chain.Properties = append(chain.Properties, property)
		return chain
	}
	return &OptionalExpression{
		Expr:       left,
		Properties: []*OptionalExpressionProperty{property},
	}
}

func (p *Parser) assignmentExpression(left Expression, accept *acceptContext) *AssignmentExpression {
	t := p.tokenizer.CurrentToken
	if p.allowTypes && p.typeInfo != nil && p.typeInfo.NonAssignableExpr[left] {
		panic(p.earlyError("invalid assignment target"))
	}
	validTarget := isSimpleAssignmentTarget(left)
	if t.Type == TEquals {
		switch left.(type) {
		case *PrimaryExpressionObjectLiteral, *ArrayLiteral:
			validTarget = true
		}
	}
	if !validTarget {
		panic(p.earlyError("invalid assignment target"))
	}
	p.tokenizer.Next()
	right := p.expression(accept)
	return &AssignmentExpression{
		Operator: operatorAssignmentMap[t.Type],
		Left:     &LeftHandSideExpression{left},
		Right:    right,
	}
}

func (p *Parser) binaryExpression(left Expression, accept *acceptContext) *ExpressionBinaryExpression {
	t := p.tokenizer.CurrentToken
	p.tokenizer.Next()
	right := p.expression(accept)
	return &ExpressionBinaryExpression{
		Operator: operatorBinaryMap[t.Type],
		Left:     left,
		Right:    right,
	}
}

func (p *Parser) sequenceExpression(left Expression) *ExpressionSequenceExpression {
	list := []Expression{left}
	for {
		t := p.tokenizer.CurrentToken
		if t.Type != TComma {
			break
		}
		p.tokenizer.Next()
		accept := p.acceptContextLowest()
		expr := p.expression(accept)
		list = append(list, expr)
	}
	return &ExpressionSequenceExpression{
		Expressions: list,
	}
}

func (p *Parser) conditionalExpression(left Expression, accept *acceptContext) *ConditionalExpression {
	p.tokenizer.MustMatch(TQuestion)
	consequent := p.expression(accept)
	p.tokenizer.MustMatch(TColon)
	alternate := p.expression(accept)
	return &ConditionalExpression{
		Test:       left,
		Consequent: consequent,
		Alternate:  alternate,
	}
}

func (p *Parser) logicalExpression(left Expression, accept *acceptContext) *ExpressionLogicalExpression {
	t := p.tokenizer.CurrentToken
	tokenTypes := []TokenType{
		TAmpersandAmpersand,
		TPipePipe,
		TQuestionQuestion,
	}
	if lo.Contains(tokenTypes, t.Type) {
		p.tokenizer.Next()
		right := p.expression(accept)
		return &ExpressionLogicalExpression{
			Operator: operatorLogicalMap[t.Type],
			Left:     left,
			Right:    right,
		}
	}
	panic("logicalExpression: unexpected token")
}

func (p *Parser) equalityExpression(left Expression, accept *acceptContext) *EqualityExpression {
	t := p.tokenizer.CurrentToken
	if t.Type == TStrictEquals || t.Type == TStrictNotEquals {
		p.tokenizer.Next()
		right := p.expression(accept)
		return &EqualityExpression{
			Operator: operatorEqualityMap[t.Type],
			Left:     left,
			Right:    right,
		}
	}
	panic("equalityExpression: unexpected token")
}

func (p *Parser) relationalExpression(left Expression, accept *acceptContext) *RelationalExpression {
	t := p.tokenizer.CurrentToken
	tokenTypes := []TokenType{
		TLessThan,
		TLessThanEquals,
		TGreaterThan,
		TGreaterThanEquals,
		TInstanceof,
	}
	if lo.Contains(tokenTypes, t.Type) {
		p.tokenizer.Next()
		right := p.expression(accept)
		return &RelationalExpression{
			Operator: operatorRelationMap[t.Type],
			Left:     left,
			Right:    right,
		}
	}
	panic("relationalExpression: unexpected token")
}

func (p *Parser) memberExpression(left Expression) *MemberExpression {
	token := p.tokenizer.CurrentToken
	var property ASTProperty
	if token.Type == TLeftBracket {
		p.tokenizer.Next()
		propertyExpression := p.expression(p.acceptContextLowest())
		p.tokenizer.MustMatch(TRightBracket)
		property = &ASTPropertyExpression{
			Expression: propertyExpression,
		}
	} else if token.Type == TDot {
		p.tokenizer.Next()
		identifier := p.tokenizer.CurrentToken
		if identifier.Type == TPrivateIdentifier {
			p.tokenizer.Next()
			property = &ASTPropertyPrivateIdentifier{
				Identifier: PrivateIdentifierName(identifier.Value),
			}
			return &MemberExpression{
				Member:   left,
				Property: property,
			}
		}
		if identifier.Type != TIdentifier {
			// keyword after dot is treated as identifier
			if _, ok := keywordsMap[identifier.Value]; !ok {
				panic(p.parseFailure("memberExpression: expected identifier"))
			}
		}
		p.tokenizer.Next()
		property = &ASTPropertyIdentifier{
			Identifier: IdentifierName(identifier.Value),
		}
	} else {
		panic("memberExpression: unexpected token")
	}

	return &MemberExpression{
		Member:   left,
		Property: property,
	}
}

func (p *Parser) superProperty() (sp SuperProperty, ok bool) {
	// super property access is only valid inside class method definitions;
	// the method-definition guard was previously inverted, rejecting super
	// inside methods while accepting it in field initializers.
	if !p.inClassBody || !p.inMethodDefinition {
		return
	}
	// Only consume `super` when it is followed by `.` or `[`; a `super(...)`
	// call belongs to superCall, so the consumption is rolled back otherwise.
	p.tokenizer.store()
	if !p.tokenizer.Match(TSuper) {
		p.tokenizer.restore()
		return
	}
	nextType := p.tokenizer.CurrentToken.Type
	if nextType != TDot && nextType != TLeftBracket {
		p.tokenizer.restore()
		return
	}
	p.tokenizer.popCachedState()
	switch nextType {
	case TDot:
		p.tokenizer.Next()
		identifier := p.tokenizer.CurrentToken
		p.tokenizer.Next()
		return &SuperPropertyIdentifier{
			IdentifierName: IdentifierName(identifier.Value),
		}, true
	default:
		// TLeftBracket: consume the bracket before the property expression.
		p.tokenizer.Next()
		expr := p.expression(p.acceptContextLowest())
		p.tokenizer.MustMatch(TRightBracket)
		return &SuperPropertyExpression{
			Expression: expr,
		}, true
	}
}

func (p *Parser) callExpression(left Expression) *CallExpression {
	args := p.arguments()
	return &CallExpression{
		Callee:    left,
		Arguments: args,
	}
}

func (p *Parser) arguments() Arguments {
	p.tokenizer.MustMatch(TLeftParen)
	var list Arguments
	for {
		t := p.tokenizer.CurrentToken
		if t.Type == TRightParen {
			break
		}
		var expr Expression
		if p.tokenizer.Match(TDotDotDot) {
			expr = &ArgumentSpreadElement{
				Spread: p.expression(p.acceptContextHigherThan(TComma)),
			}
		} else {
			expr = p.expression(p.acceptContextHigherThan(TComma))
		}
		p.tokenizer.Match(TComma)
		list = append(list, expr)
	}
	p.tokenizer.MustMatch(TRightParen)
	return list
}

func (p *Parser) arrowFunction() *ArrowFunction {
	startOffset := p.tokenizer.CurrentStartIndex()
	var typeParams []*tsTypeParamDecl
	var params *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
			typeParams = p.parseTSTypeParameters()
			p.tokenizer.MustMatch(TLeftParen)
			params, paramMetas, thisType = p.formalParametersTS(false)
			p.tokenizer.MustMatch(TRightParen)
		} else if p.tokenizer.Match(TLeftParen) {
			params, paramMetas, thisType = p.formalParametersTS(false)
			p.tokenizer.MustMatch(TRightParen)
		} else {
			paramStart := p.tokenizer.CurrentStartIndex()
			var items []FormalParametersItem
			bindingElement, ok := p.bindingElement()
			if !ok {
				panic(p.parseFailure("arrowFunction: expected bindingElement"))
			}
			items = append(items, &FormalParameter{
				BindingElement: bindingElement,
			})
			params = &FormalParameters{
				Items: items,
			}
			if p.allowTypes && bindingElement.SingleNameBinding != nil {
				paramMetas = []*tsParamMeta{{
					Name: string(bindingElement.SingleNameBinding.BindingIdentifier),
					Span: tsSpan{Start: paramStart, End: p.tokenizer.PreviousToken.EndIndex},
				}}
			}
		}
	})
	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		returnType = p.parseTSReturnType()
	}
	p.noLineTerminatorHere()
	p.tokenizer.MustMatch(TArrow)
	p.commitSpeculation()
	p.validateFormalParameters(params)
	var body *FunctionBody
	if p.tokenizer.Match(TLeftBrace) {
		body = p.functionBody(FunctionTypeNormal)
		p.tokenizer.MustMatch(TRightBrace)
	} else {
		var expression Expression
		p.withAsyncGeneratorScope(false, false, func() {
			expression = p.expression(p.acceptContext(TComma))
		})
		body = &FunctionBody{
			StatementList: StatementList{
				&StatementListItemStatement{
					Statement: &ReturnStatement{
						Expression: expression,
					},
				},
			},
		}
	}
	endIndex := p.tokenizer.PreviousToken.EndIndex
	arrow := &ArrowFunction{
		FormalParameters: params,
		Body:             body,
		SourceText:       p.SourceText[startOffset:endIndex],
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(arrow, startOffset, endIndex)
		p.typeInfo.Functions[arrow] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: startOffset, End: endIndex},
		}
	}
	return arrow
}

func (p *Parser) parenthesizedExpression() *ParenthesizedExpression {
	p.tokenizer.MustMatch(TLeftParen)
	expr := p.expression(p.acceptContextLowest())
	p.tokenizer.MustMatch(TRightParen)
	return &ParenthesizedExpression{
		Expression: expr,
	}
}

func (p *Parser) identifierReference() *IdentifierReference {
	t := p.tokenizer.CurrentToken
	if t.Type != TIdentifier {
		panic(p.parseFailure("identifierReference: expected identifier"))
	}
	p.checkContextualIdentifierAllowed(t.Value)
	name := t.Value
	start, end := t.StartIndex, t.EndIndex
	p.tokenizer.Next()
	ref := &IdentifierReference{
		Identifier: IdentifierName(name),
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(ref, start, end)
	}
	return ref
}

// Most AST declarations store the StringValue of BindingIdentifier directly
// as IdentifierName, so the parser returns that representation here.
func (p *Parser) bindingIdentifier() IdentifierName {
	t := p.tokenizer.CurrentToken
	if !isBindingIdentifierToken(t.Type) {
		panic(p.parseFailure("bindingIdentifier: expected identifier"))
	}
	p.checkContextualIdentifierAllowed(t.Value)
	name := t.Value
	p.tokenizer.Next()
	return IdentifierName(name)
}

func isBindingIdentifierToken(tokenType TokenType) bool {
	return tokenType == TIdentifier
}

func (p *Parser) primaryExpression() PrimaryExpression {
	t := p.tokenizer.CurrentToken
	switch t.Type {
	case TThis:
		p.tokenizer.Next()
		return &PrimaryExpressionThis{}
	case TLeftBracket:
		return p.arrayLiteral()
	case TLeftBrace:
		return p.objectLiteral()
	case TIdentifier:
		if t.Value == "async" && !p.hasLineTerminatorBetween(t, p.tokenizer.NextToken) {
			if p.tokenizer.NextToken.Type == TArrow {
				return p.arrowFunction()
			}
			if p.tokenizer.NextToken.Type == TFunction {
				if expression, ok := parserRecoverOk(p, p.asyncGeneratorExpression); ok {
					return expression
				}
				return p.asyncFunctionExpression()
			}
			if p.tokenizer.NextToken.Type == TLeftParen || p.tokenizer.NextToken.Type == TIdentifier ||
				(p.allowTypes && p.tokenizer.NextToken.Type == TLessThan) {
				if expression, ok := parserRecoverOk(p, p.asyncArrowFunction); ok {
					return expression
				}
			}
		}
		if p.tokenizer.NextToken.Type == TArrow {
			return p.arrowFunction()
		}
		return p.identifierReference()
	case TLessThan:
		if p.allowTypes {
			if arrow, ok := parserRecoverOk(p, p.arrowFunction); ok {
				return arrow
			}
			panic(p.earlyError("angle-bracket type assertions '<Type>expr' are not supported; use 'expr as Type' instead"))
		}
		return p.literal()
	case TLeftParen:
		if e, ok := parserRecoverOk(p, p.arrowFunction); ok {
			return e
		}
		return p.parenthesizedExpression()
	case TFunction:
		if p.tokenizer.NextToken.Type == TStar {
			return p.generatorExpression()
		}
		return p.functionExpression()
	case TRegularExpression:
		return p.regularExpressionLiteral()
	case TClass:
		return p.classExpression()
	case TTemplateHead, TNoSubstitutionTemplate:
		return p.templateLiteral(false)
	default:
		literal := p.literal()
		return literal
	}
}

func (p *Parser) templateLiteral(tagged bool) *TemplateLiteral {
	if p.tokenizer.CurrentToken.Type == TNoSubstitutionTemplate {
		text := p.tokenizer.CurrentToken.Value
		p.tokenizer.Next()
		literal := &TemplateLiteral{
			SourceText: text,
			Spans: []*TemplateSpan{
				{
					Text:       text,
					Expression: nil,
				},
			},
		}
		if _, valid := literal.Spans[0].TV(); !tagged && !valid {
			panic(p.earlyError("invalid escape sequence in untagged template"))
		}
		return literal
	}
	startIndex := p.tokenizer.CurrentStartIndex()
	templateHead := p.tokenizer.CurrentToken
	p.tokenizer.MustMatch(TTemplateHead)
	var spans []*TemplateSpan
	var expr Expression
	for {
		t := p.tokenizer.CurrentToken
		if t.Type == TTemplateTail {
			spans = append(spans, &TemplateSpan{
				Text:       t.Value,
				Expression: expr,
			})
			p.tokenizer.Next()
			break
		}
		if t.Type == TTemplateMiddle {
			spans = append(spans, &TemplateSpan{
				Text:       t.Value,
				Expression: expr,
			})
			p.tokenizer.Next()
			continue
		}
		expr = p.expression(p.acceptContextLowest())
	}
	sourceText := p.SourceText[startIndex:p.tokenizer.CurrentStartIndex()]
	literal := &TemplateLiteral{
		TemplateHead: &TemplateSpan{
			Text: templateHead.Value,
		},
		Spans:      spans,
		SourceText: sourceText,
	}
	if !tagged {
		if _, valid := literal.TemplateHead.TV(); !valid {
			panic(p.earlyError("invalid escape sequence in untagged template"))
		}
		for _, span := range literal.Spans {
			if _, valid := span.TV(); !valid {
				panic(p.earlyError("invalid escape sequence in untagged template"))
			}
		}
	}
	return literal
}

func (p *Parser) classExpression() *ClassExpression {
	startIndex := p.tokenizer.CurrentStartIndex()
	p.tokenizer.MustMatch(TClass)
	var identifier IdentifierName
	var classTail *ClassTail
	var meta *tsClassMeta
	if p.allowTypes {
		meta = &tsClassMeta{
			Members: make(map[any]*tsClassMemberMeta),
		}
	}
	if p.isContextualKeyword("extends") && p.tokenizer.NextToken.Type != TLeftBrace &&
		(!p.allowTypes || p.tokenizer.NextToken.Type != TLessThan) {
		if p.tokenizer.NextToken.Type == TIdentifier && p.tokenizer.NextToken.Value == "extends" {
			if tail, ok := parserRecoverOk(p, func() *ClassTail { return p.classTailTS(meta) }); ok {
				classTail = tail
			} else {
				identifier = p.bindingIdentifier()
				if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
					meta.TypeParams = p.parseTSTypeParameters()
				}
				classTail = p.classTailTS(meta)
			}
		} else {
			classTail = p.classTailTS(meta)
		}
	} else {
		if isBindingIdentifierToken(p.tokenizer.CurrentToken.Type) &&
			(!p.allowTypes || !p.isContextualKeyword("implements")) {
			identifier = p.bindingIdentifier()
		}
		if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
			meta.TypeParams = p.parseTSTypeParameters()
		}
		classTail = p.classTailTS(meta)
	}
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[startIndex:endIndex]
	expr := &ClassExpression{
		IdentifierName: identifier,
		ClassTail:      classTail,
		SourceText:     sourceText,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(expr, startIndex, endIndex)
		if meta != nil {
			meta.Name = string(identifier)
			meta.Span = tsSpan{Start: startIndex, End: endIndex}
			p.typeInfo.Classes[expr] = meta
		}
	}
	return expr
}

func (p *Parser) regularExpressionLiteral() *PrimaryExpressionRegularExpressionLiteral {
	t := p.tokenizer.CurrentToken
	p.tokenizer.MustMatch(TRegularExpression)
	var flags string
	if p.tokenizer.CurrentToken.Type == TIdentifier {
		flags = p.tokenizer.CurrentToken.Value
		p.tokenizer.Next()
	}
	return &PrimaryExpressionRegularExpressionLiteral{
		Pattern: t.Value,
		Flags:   flags,
	}
}

func (p *Parser) objectLiteral() *PrimaryExpressionObjectLiteral {
	p.tokenizer.MustMatch(TLeftBrace)
	list := p.propertyDefinitionList()
	p.tokenizer.MustMatch(TRightBrace)
	return &PrimaryExpressionObjectLiteral{
		PropertyList: list,
	}
}

func (p *Parser) propertyDefinitionList() *PropertyDefinitionList {
	var list []PropertyDefinition
	for {
		t := p.tokenizer.CurrentToken
		if t.Type == TRightBrace {
			break
		}
		if t.Type == TComma {
			p.tokenizer.Next()
			continue
		}
		prop := p.propertyDefinition()
		list = append(list, prop)
		if p.tokenizer.CurrentToken.Type == TComma {
			p.tokenizer.Next()
		}
	}
	return &PropertyDefinitionList{
		Items: list,
	}
}

func (p *Parser) propertyName() (PropertyName, bool) {
	var propertyName PropertyName
	t := p.tokenizer.CurrentToken
	switch t.Type {
	case TIdentifier:
		p.tokenizer.Next()
		propertyName = &PropertyNameLiteralIdentifier{
			Identifier: IdentifierName(t.Value),
		}
	case TString:
		stringLiteral := p.stringLiteral()
		propertyName = &PropertyNameLiteralString{
			StringLiteral: stringLiteral,
		}
	case TNumber, TBigInt:
		numberLiteral := p.numericLiteral()
		propertyName = &PropertyNameLiteralNumeric{
			NumericLiteral: numberLiteral,
		}
	case TLeftBracket:
		p.tokenizer.Next()
		computedPropertyName := p.expression(p.acceptContextLowest())
		propertyName = &ComputedPropertyName{
			Expression: computedPropertyName,
		}
		p.tokenizer.MustMatch(TRightBracket)
	default:
		if !lo.Contains(lo.Values(keywordsMap), t.Type) {
			return nil, false
		}
		p.tokenizer.Next()
		propertyName = &PropertyNameLiteralIdentifier{
			Identifier: IdentifierName(t.Value),
		}
	}
	return propertyName, true
}

func (p *Parser) classElementName() (PropertyName, bool) {
	token := p.tokenizer.CurrentToken
	if token.Type != TPrivateIdentifier {
		return p.propertyName()
	}
	if token.Value == "#constructor" {
		panic(p.earlyError("class element private name cannot be #constructor"))
	}
	p.tokenizer.Next()
	return &PropertyNamePrivateIdentifier{
		Identifier: PrivateIdentifierName(token.Value),
	}, true
}

func (p *Parser) methodDefinition(methodType MethodDefinitionType, privateNamesAllowed bool) *MethodDefinition {
	def, _, _ := p.methodDefinitionTS(methodType, privateNamesAllowed, tsClassMemberModifiers{}, p.tokenizer.CurrentStartIndex())
	return def
}

func (p *Parser) methodDefinitionTS(
	methodType MethodDefinitionType,
	privateNamesAllowed bool,
	mods tsClassMemberModifiers,
	elemStart int,
) (*MethodDefinition, *tsErasedClassMember, bool) {
	inMethodDefinition := p.inMethodDefinition
	inClassConstructor := p.inClassConstructor
	p.inMethodDefinition = true
	p.inClassConstructor = true
	defer func() {
		p.inMethodDefinition = inMethodDefinition
		p.inClassConstructor = inClassConstructor
	}()
	if methodType == MethodDefinitionTypeNil {
		if p.tokenizer.Match(TStar) {
			return p.methodDefinitionTS(MethodDefinitionTypeGenerator, privateNamesAllowed, mods, elemStart)
		}
	}
	var propertyName PropertyName
	var propNameStart, propNameEnd int
	var ok bool
	propNameStart = p.tokenizer.CurrentStartIndex()
	if privateNamesAllowed {
		propertyName, ok = p.classElementName()
	} else {
		propertyName, ok = p.propertyName()
	}
	if !ok {
		panic(p.parseFailure("methodDefinition: expected property name"))
	}
	propNameEnd = p.tokenizer.PreviousToken.EndIndex
	if methodType == MethodDefinitionTypeNil && ok {
		literal, isLit := propertyName.(LiteralPropertyName)
		curType := p.tokenizer.CurrentToken.Type
		isMethodStarter := curType == TLeftParen ||
			(p.allowTypes && (curType == TLessThan || curType == TQuestion))
		if !isMethodStarter && isLit {
			isGet := literal.LiteralString() == "get"
			isSet := literal.LiteralString() == "set"
			if literal.LiteralString() == "async" && !p.followedByLineTerminator(p.tokenizer.PreviousToken) {
				if p.tokenizer.Match(TStar) {
					return p.methodDefinitionTS(MethodDefinitionTypeAsyncGenerator, privateNamesAllowed, mods, elemStart)
				}
				return p.methodDefinitionTS(MethodDefinitionTypeAsync, privateNamesAllowed, mods, elemStart)
			}
			if isGet {
				return p.methodDefinitionTS(MethodDefinitionTypeGet, privateNamesAllowed, mods, elemStart)
			}
			if isSet {
				return p.methodDefinitionTS(MethodDefinitionTypeSet, privateNamesAllowed, mods, elemStart)
			}
		}
	}

	optional := false
	if p.allowTypes && privateNamesAllowed && p.tokenizer.Match(TQuestion) {
		optional = true
	}
	var typeParams []*tsTypeParamDecl
	if p.allowTypes && p.tokenizer.CurrentToken.Type == TLessThan {
		typeParams = p.parseTSTypeParameters()
	}
	p.tokenizer.MustMatch(TLeftParen)
	p.commitSpeculation()
	start := p.tokenizer.CurrentStartIndex()
	m := MethodDefinitionTypeMethod
	if methodType != MethodDefinitionTypeNil {
		m = methodType
	}
	methodFunctionType := FunctionTypeNormal
	switch m {
	case MethodDefinitionTypeGenerator:
		methodFunctionType = FunctionTypeGenerator
	case MethodDefinitionTypeAsync:
		methodFunctionType = FunctionTypeAsync
	case MethodDefinitionTypeAsyncGenerator:
		methodFunctionType = FunctionTypeAsyncGenerator
	}
	methodInAsync := methodFunctionType == FunctionTypeAsync || methodFunctionType == FunctionTypeAsyncGenerator
	methodInGenerator := methodFunctionType == FunctionTypeGenerator || methodFunctionType == FunctionTypeAsyncGenerator
	methodName := propertyNameDisplay(propertyName)
	isConstructor := privateNamesAllowed && !mods.isStatic && m == MethodDefinitionTypeMethod && methodName == "constructor"

	var formalParameters *FormalParameters
	var paramMetas []*tsParamMeta
	var thisType tsTypeNode
	p.withAsyncGeneratorScope(false, false, func() {
		formalParameters, paramMetas, thisType = p.formalParametersTS(isConstructor)
	})
	p.validateFormalParameters(formalParameters)
	p.validateContextualIdentifiersInParams(formalParameters, methodInAsync, methodInGenerator)
	p.tokenizer.MustMatch(TRightParen)

	var returnType tsTypeNode
	if p.allowTypes && p.tokenizer.Match(TColon) {
		if isConstructor {
			panic(p.earlyError("type annotation cannot appear on a constructor declaration"))
		}
		returnType = p.parseTSReturnType()
	}

	// Bodyless class method signature (overload, `abstract`, or `declare`).
	if p.allowTypes && privateNamesAllowed && p.tokenizer.CurrentToken.Type != TLeftBrace {
		p.automaticSemicolonInsertion()
		kind := tsMemberMethod
		if m == MethodDefinitionTypeGet {
			kind = tsMemberGetter
		} else if m == MethodDefinitionTypeSet {
			kind = tsMemberSetter
		}
		sig := &tsFunctionSignature{
			Name:        methodName,
			TypeParams:  typeParams,
			ThisType:    thisType,
			Params:      paramMetas,
			ReturnType:  returnType,
			IsAsync:     methodInAsync,
			IsGenerator: methodInGenerator,
			Span:        tsSpan{Start: elemStart, End: p.tokenizer.PreviousToken.EndIndex},
		}
		return nil, &tsErasedClassMember{
			Kind:          kind,
			Name:          methodName,
			Accessibility: mods.accessibility,
			IsStatic:      mods.isStatic,
			IsReadonly:    mods.isReadonly,
			IsOverride:    mods.isOverride,
			IsAbstract:    mods.isAbstract,
			IsDeclare:     mods.isDeclare,
			Optional:      optional,
			Signature:     sig,
			Span:          sig.Span,
		}, optional
	}

	if mods.isAbstract || mods.isDeclare {
		panic(p.earlyError("abstract or declare method cannot have an implementation"))
	}

	p.tokenizer.MustMatch(TLeftBrace)
	body := p.functionBody(methodFunctionType)
	p.tokenizer.MustMatch(TRightBrace)
	endIndex := p.tokenizer.PreviousToken.EndIndex
	sourceText := p.SourceText[start:endIndex]
	var funExpression *FunctionExpression
	if m == MethodDefinitionTypeMethod || m == MethodDefinitionTypeGet || m == MethodDefinitionTypeSet {
		funExpression = &FunctionExpression{
			Identifier:       "",
			FormalParameters: formalParameters,
			SourceText:       sourceText,
			Body:             body,
		}
	}
	var genExpression *GeneratorExpression
	if m == MethodDefinitionTypeGenerator {
		genExpression = &GeneratorExpression{
			IdentifierName:   "",
			FormalParameters: formalParameters,
			SourceText:       sourceText,
			Body:             body,
		}
	}
	var asyncExpression *AsyncFunctionExpression
	if m == MethodDefinitionTypeAsync {
		asyncExpression = &AsyncFunctionExpression{
			Identifier:       "",
			FormalParameters: formalParameters,
			SourceText:       sourceText,
			Body:             body,
		}
	}
	var asyncGenerator *PrimaryExpressionAsyncGeneratorExpression
	if m == MethodDefinitionTypeAsyncGenerator {
		asyncGenerator = &PrimaryExpressionAsyncGeneratorExpression{
			IdentifierName:   "",
			FormalParameters: formalParameters,
			SourceText:       sourceText,
			Body:             body,
		}
	}
	def := &MethodDefinition{
		Type:                     m,
		PropertyName:             propertyName,
		FunctionExpression:       funExpression,
		GeneratorExpression:      genExpression,
		AsyncFunctionExpression:  asyncExpression,
		AsyncGeneratorExpression: asyncGenerator,
	}
	if p.typeInfo != nil {
		p.typeInfo.recordSpan(def, elemStart, endIndex)
		p.typeInfo.recordNameSpan(def, propNameStart, propNameEnd)
		p.typeInfo.Functions[def] = &tsFunctionMeta{
			TypeParams: typeParams,
			ThisType:   thisType,
			Params:     paramMetas,
			ReturnType: returnType,
			Span:       tsSpan{Start: elemStart, End: endIndex},
		}
	}
	return def, nil, optional
}

func (p *Parser) propertyDefinition() PropertyDefinition {
	t := p.tokenizer.CurrentToken
	var propertyName PropertyName

	accept := p.acceptContextHigherThan(TComma)
	switch t.Type {
	case TDotDotDot:
		p.tokenizer.Next()
		expr := p.expression(accept)
		return &PropertyDefinitionSpread{
			Spread: expr,
		}
	default:
		if method, ok := parserRecoverOk(p, func() *MethodDefinition {
			return p.methodDefinition(MethodDefinitionTypeNil, false)
		}); ok {
			return &PropertyDefinitionMethodDefinition{
				method,
			}
		}
	}
	propStart := p.tokenizer.CurrentStartIndex()
	propertyName, ok := p.propertyName()
	if !ok {
		panic(p.parseFailure("object literal requires a property definition"))
	}

	if p.tokenizer.Match(TColon) {
		value := p.expression(accept)
		prop := &PropertyDefinitionNameAndExpression{
			Name:       propertyName,
			Expression: value,
		}
		p.recordSpan(prop, propStart)
		return prop
	} else {
		identifier, ok := propertyName.(*PropertyNameLiteralIdentifier)
		if !ok {
			panic(p.parseFailure("object literal property requires ':'"))
		}
		if _, isKeyword := keywordsMap[string(identifier.Identifier)]; isKeyword {
			panic(p.parseFailure("object literal shorthand property cannot be a reserved word"))
		}
		p.checkContextualIdentifierAllowed(string(identifier.Identifier))
		var initializer Expression
		if p.tokenizer.Match(TEquals) {
			initializer = p.expression(accept)
		}
		ref := &IdentifierReference{
			Identifier: identifier.Identifier,
		}
		prop := &PropertyDefinitionIdentifierReference{
			IdentifierReference: ref,
			Initializer:         initializer,
		}
		if p.typeInfo != nil {
			p.typeInfo.recordSpan(ref, propStart, propStart+len([]rune(identifier.Identifier)))
		}
		p.recordSpan(prop, propStart)
		return prop
	}
}

func (p *Parser) arrayLiteral() *ArrayLiteral {
	p.tokenizer.MustMatch(TLeftBracket)
	var list []ArrayElement
	accept := p.acceptContext(TComma)
	for {
		t := p.tokenizer.CurrentToken
		if t.Type == TRightBracket {
			p.tokenizer.Next()
			break
		}
		if p.tokenizer.Match(TComma) {
			list = append(list, &ArrayElementElision{})
		} else if p.tokenizer.Match(TDotDotDot) {
			expr := p.expression(accept)
			list = append(list, &ArrayElementSpread{
				Spread: expr,
			})
			p.tokenizer.Match(TComma)
		} else {
			expr := p.expression(accept)
			list = append(list, &ArrayElementExpression{
				Expression: expr,
			})
			p.tokenizer.Match(TComma)
		}
	}
	return &ArrayLiteral{
		ElementList: list,
	}
}

func (p *Parser) literal() Literal {
	t := p.tokenizer.CurrentToken
	switch t.Type {
	case TTrue, TFalse:
		defer p.tokenizer.Next()
		return &LiteralBoolean{
			Bool: t.Type == TTrue,
		}
	case TNull:
		defer p.tokenizer.Next()
		return &LiteralNull{}
	case TNumber, TBigInt:
		return p.numericLiteral()
	case TString:
		return p.stringLiteral()
	default:
		panic(p.parseFailure("unexpected token " + strconv.Quote(t.Value)))
	}
}

func (p *Parser) numericLiteral() *NumericLiteral {
	t := p.tokenizer.CurrentToken
	var numericType NumericType
	if t.Type == TBigInt {
		numericType = NumericTypeBigInt
	} else {
		numericType = NumericTypeNumber
	}
	p.tokenizer.Next()
	return &NumericLiteral{
		Value: t.Value,
		Type:  numericType,
	}
}

func (p *Parser) stringLiteral() *StringLiteral {
	t := p.tokenizer.CurrentToken
	if t.Type != TString {
		panic(p.parseFailure("stringLiteral: expected string"))
	}
	p.tokenizer.Next()
	return &StringLiteral{
		Value: t.Value,
	}
}

func (p *Parser) blockStatement() *BlockStatement {
	return &BlockStatement{
		Block: p.block(),
	}
}

func (p *Parser) block() *Block {
	p.tokenizer.MustMatch(TLeftBrace)
	decls := p.pushTSScope()
	defer p.popTSScope()
	list := p.statementList()
	p.tokenizer.MustMatch(TRightBrace)

	block := &Block{
		StatementList: list,
	}
	p.bindTSScope(block, decls)
	return block
}

func parserRecoverOk[T any](p *Parser, f func() T) (r T, ok bool) {
	p.tokenizer.store()
	p.speculation = append(p.speculation, false)
	defer func() {
		if recovered := recover(); recovered != nil {
			failure, parseError := recovered.(*parseFailure)
			committed := p.speculationCommitted()
			p.speculation = p.speculation[:len(p.speculation)-1]
			if !parseError {
				p.tokenizer.popCachedState()
				panic(recovered)
			}
			if committed || failure.committed {
				failure.committed = true
				p.tokenizer.popCachedState()
				panic(failure)
			}
			// fmt.Println("parser recovered from: ", pkg.GetFunctionName(f), r)
			p.tokenizer.restore()
			ok = false
		} else {
			p.speculation = p.speculation[:len(p.speculation)-1]
			p.tokenizer.popCachedState()
		}
	}()
	return f(), true
}
