package coldmoon

import (
	"fmt"
	"path"
	"reflect"
	"sort"
	"strings"
)

// NavSymbolKind classifies a symbol returned by BuildNavIndex queries.
type NavSymbolKind string

const (
	NavSymbolFunction   NavSymbolKind = "function"
	NavSymbolClass      NavSymbolKind = "class"
	NavSymbolMethod     NavSymbolKind = "method"
	NavSymbolField      NavSymbolKind = "field"
	NavSymbolVariable   NavSymbolKind = "variable"
	NavSymbolParameter  NavSymbolKind = "parameter"
	NavSymbolInterface  NavSymbolKind = "interface"
	NavSymbolType       NavSymbolKind = "type"
	NavSymbolEnum       NavSymbolKind = "enum"
	NavSymbolEnumMember NavSymbolKind = "enum_member"
	NavSymbolImport     NavSymbolKind = "import"
)

// NavReferenceKind classifies how a reference touches its target symbol.
type NavReferenceKind string

const (
	NavRefDeclaration NavReferenceKind = "declaration"
	NavRefRead        NavReferenceKind = "read"
	NavRefWrite       NavReferenceKind = "write"
	NavRefCall        NavReferenceKind = "call"
	NavRefType        NavReferenceKind = "type"
	NavRefImport      NavReferenceKind = "import"
	NavRefExport      NavReferenceKind = "export"
)

// NavSymbol describes one declared symbol inside an indexed source.
type NavSymbol struct {
	ID         string        `json:"id"`
	Name       string        `json:"name"`
	Kind       NavSymbolKind `json:"kind"`
	Container  string        `json:"container,omitempty"`
	Source     string        `json:"source"`
	Span       SourceSpan    `json:"span"`
	Detail     string        `json:"detail,omitempty"`
	Exported   bool          `json:"exported,omitempty"`
	IsTypeOnly bool          `json:"isTypeOnly,omitempty"`
}

// NavReference describes one located occurrence of a symbol.
type NavReference struct {
	SymbolID   string           `json:"symbolId,omitempty"`
	Name       string           `json:"name"`
	Source     string           `json:"source"`
	Span       SourceSpan       `json:"span"`
	SourceLine string           `json:"sourceLine,omitempty"`
	Kind       NavReferenceKind `json:"kind"`
	Resolved   bool             `json:"resolved"`
}

// NavScope reports the exact file scope, filter, and truncation metadata for a
// semantic navigation query.
type NavScope struct {
	Files     int      `json:"files"`
	FilePaths []string `json:"filePaths,omitempty"`
	Mode      string   `json:"mode"`
	Filter    string   `json:"filter,omitempty"`
	Limit     int      `json:"limit"`
	Truncated bool     `json:"truncated"`
	Total     int      `json:"total"`
}

// NavSymbolsQuery filters and bounds a Symbols query.
type NavSymbolsQuery struct {
	Query        string
	Kind         NavSymbolKind
	File         string
	ExportedOnly bool
	Limit        int
}

// NavSymbolsResult holds filtered symbols plus scope and in-scope diagnostics.
type NavSymbolsResult struct {
	Scope       NavScope      `json:"scope"`
	Symbols     []NavSymbol   `json:"symbols"`
	Diagnostics []*Diagnostic `json:"diagnostics,omitempty"`
}

// NavPositionQuery targets a symbol either by (File, Line, Column) or by name.
type NavPositionQuery struct {
	File               string
	Line               int
	Column             int
	Symbol             string
	IncludeDeclaration bool
	Limit              int
}

// NavDefinitionResult holds resolved definitions for a target occurrence/name.
type NavDefinitionResult struct {
	Scope       NavScope      `json:"scope"`
	Target      *NavReference `json:"target,omitempty"`
	Definitions []NavSymbol   `json:"definitions"`
	Diagnostics []*Diagnostic `json:"diagnostics,omitempty"`
}

// NavReferencesResult holds located references for a resolved symbol.
type NavReferencesResult struct {
	Scope       NavScope       `json:"scope"`
	Symbol      *NavSymbol     `json:"symbol,omitempty"`
	References  []NavReference `json:"references"`
	Diagnostics []*Diagnostic  `json:"diagnostics,omitempty"`
}

const defaultNavLimit = 100

// NavIndex is a read-only semantic index built over an explicit set of Sources.
type NavIndex struct {
	files         []*navFile
	filesByName   map[string]*navFile
	externalFiles map[string]*navFile
	symbolsByID   map[string]*NavSymbol
	allSymbols    []NavSymbol
	allRefs       []NavReference
	Diagnostics   []*Diagnostic
}

type navImportBinding struct {
	localName       string
	moduleSpecifier string
	importedName    string // "" for namespace import, "default" for default import
	isNamespace     bool
	isTypeOnly      bool
	symbolID        string
	refIndex        int
	targetSymbolID  string
}

type navReexport struct {
	moduleSpecifier string
	exportName      string // "*" for star re-export
	importedName    string // "" for star re-export
	isTypeOnly      bool
}

type navFile struct {
	source        Source
	info          *tsTypeInfo
	symbols       []*NavSymbol
	refs          []NavReference
	exports       map[string]string // exportName -> symbolID
	typeExports   map[string]string // exportName -> symbolID
	imports       []navImportBinding
	reexports     []navReexport
	localExports  []navLocalExport
	defaultExport string
	defaultType   string
	topScope      *navLexScope
}

type navLocalExport struct {
	localName  string
	exportName string
	isTypeOnly bool
	refIndex   int
}

type navLexScope struct {
	parent    *navLexScope
	values    map[string]*NavSymbol
	types     map[string]*NavSymbol
	container string
}

func newNavLexScope(parent *navLexScope, container string) *navLexScope {
	return &navLexScope{
		parent:    parent,
		values:    make(map[string]*NavSymbol),
		types:     make(map[string]*NavSymbol),
		container: container,
	}
}

func (s *navLexScope) defineValue(sym *NavSymbol) {
	if sym == nil || sym.Name == "" {
		return
	}
	s.values[sym.Name] = sym
}

func (s *navLexScope) defineType(sym *NavSymbol) {
	if sym == nil || sym.Name == "" {
		return
	}
	s.types[sym.Name] = sym
}

func (s *navLexScope) lookupValue(name string) *NavSymbol {
	for cur := s; cur != nil; cur = cur.parent {
		if sym, ok := cur.values[name]; ok {
			return sym
		}
	}
	return nil
}

func (s *navLexScope) lookupType(name string) *NavSymbol {
	for cur := s; cur != nil; cur = cur.parent {
		if sym, ok := cur.types[name]; ok {
			return sym
		}
	}
	return nil
}

// BuildNavIndex parses the provided sources (retaining spans and TypeScript
// side-tables), runs static type checks for SyntaxTS sources, indexes symbols
// and lexical references, and links cross-file ESM imports/re-exports within
// the provided scope. Expected syntax and type failures are collected in
// Diagnostics while remaining files continue to be indexed.
func BuildNavIndex(sources []Source, realm *Realm) *NavIndex {
	idx := &NavIndex{
		filesByName:   make(map[string]*navFile, len(sources)),
		externalFiles: make(map[string]*navFile),
		symbolsByID:   make(map[string]*NavSymbol),
	}

	for _, src := range sources {
		nf := idx.indexSingleSource(src, realm)
		if nf == nil {
			continue
		}
		idx.files = append(idx.files, nf)
		norm := normalizeNavPath(src.Name)
		idx.filesByName[norm] = nf
		if src.Name != norm {
			idx.filesByName[src.Name] = nf
		}
	}

	idx.Diagnostics = dedupeNavDiagnostics(idx.Diagnostics)

	idx.linkCrossFile(realm)

	for _, nf := range idx.files {
		for _, sym := range nf.symbols {
			idx.symbolsByID[sym.ID] = sym
			idx.allSymbols = append(idx.allSymbols, *sym)
		}
		idx.allRefs = append(idx.allRefs, nf.refs...)
	}
	return idx
}

type navDiagKey struct {
	category  DiagnosticCategory
	source    string
	startLine int
	startCol  int
	endLine   int
	endCol    int
	errName   string
	message   string
}

func dedupeNavDiagnostics(diags []*Diagnostic) []*Diagnostic {
	if len(diags) <= 1 {
		return diags
	}
	seen := make(map[navDiagKey]bool, len(diags))
	out := make([]*Diagnostic, 0, len(diags))
	for _, d := range diags {
		if d == nil {
			continue
		}
		k := navDiagKey{
			category: d.Category,
			source:   d.SourceName,
			errName:  d.ErrorName,
			message:  d.Message,
		}
		if d.Span != nil {
			k.startLine = d.Span.Start.Line
			k.startCol = d.Span.Start.Column
			k.endLine = d.Span.End.Line
			k.endCol = d.Span.End.Column
		}
		if seen[k] {
			continue
		}
		seen[k] = true
		out = append(out, d)
	}
	return out
}

func applyNavLocalExports(nf *navFile) {
	for i := range nf.localExports {
		le := &nf.localExports[i]
		var sym *NavSymbol
		if le.isTypeOnly {
			sym = nf.topScope.lookupType(le.localName)
		} else {
			sym = nf.topScope.lookupValue(le.localName)
			if sym == nil {
				sym = nf.topScope.lookupType(le.localName)
			}
		}
		if sym != nil {
			sym.Exported = true
			if le.isTypeOnly {
				nf.typeExports[le.exportName] = sym.ID
			} else {
				nf.exports[le.exportName] = sym.ID
			}
			if le.refIndex >= 0 && le.refIndex < len(nf.refs) {
				nf.refs[le.refIndex].SymbolID = sym.ID
				nf.refs[le.refIndex].Resolved = true
			}
		}
	}
}

func (idx *NavIndex) indexSingleSource(src Source, realm *Realm) *navFile {
	var script *ScriptRecord
	var mod *SourceTextModule
	var parseErr *Diagnostic

	func() {
		defer func() {
			if rec := recover(); rec != nil {
				if pf, ok := rec.(*parseFailure); ok {
					parseErr = syntaxDiagnostic(src, pf)
				} else {
					panic(rec)
				}
			}
		}()
		hostDefined := HostDefined{
			FileName: src.Name,
			BaseDir:  src.BaseDir,
			Syntax:   src.Syntax,
		}
		if src.Kind == SourceModule {
			mod = parseModuleWithRetainTypes(src.Text, realm, hostDefined, true)
		} else {
			script = parseScript(src.Text, realm, &hostDefined, ParserContext{
				FileName:    src.Name,
				BaseDir:     src.BaseDir,
				Syntax:      src.Syntax,
				RetainTypes: true,
			})
		}
	}()

	if parseErr != nil {
		idx.Diagnostics = append(idx.Diagnostics, parseErr)
		return nil
	}

	// Collect static TypeScript diagnostics when in TS mode (skip cross-module
	// duplication errors gracefully; keep caller-facing diagnostics complete).
	if src.Syntax == SyntaxTS {
		if script != nil {
			diags, _ := checkTypeScriptScriptAll(src, script, realm)
			idx.Diagnostics = append(idx.Diagnostics, diags...)
		} else if mod != nil {
			diags := checkTypeScriptModuleAll(src, mod, realm)
			idx.Diagnostics = append(idx.Diagnostics, diags...)
		}
	}

	var info *tsTypeInfo
	if mod != nil {
		info = mod.TypeInfo
	} else if script != nil {
		info = script.TypeInfo
	}

	nf := &navFile{
		source:      src,
		info:        info,
		exports:     make(map[string]string),
		typeExports: make(map[string]string),
		topScope:    newNavLexScope(nil, ""),
	}

	w := &navWalker{
		file:    nf,
		info:    info,
		visited: make(map[uintptr]bool),
	}

	if mod != nil && mod.ECMAScriptCode != nil {
		w.walkModule(mod.ECMAScriptCode, nf.topScope)
	} else if script != nil && script.ECMAScriptCode != nil {
		w.hoistScopeDecls(script.ECMAScriptCode, nf.topScope, nil)
		w.walkStatementList(script.ECMAScriptCode.StatementList, nf.topScope)
	}

	applyNavLocalExports(nf)

	return nf
}

type navWalker struct {
	file    *navFile
	info    *tsTypeInfo
	visited map[uintptr]bool
}

func (w *navWalker) makeSpan(ts tsSpan) (SourceSpan, string) {
	startPos, line := sourcePosition(w.file.source.Text, ts.Start)
	endPos, _ := sourcePosition(w.file.source.Text, max(ts.End, ts.Start))
	return SourceSpan{Start: startPos, End: endPos}, line
}

func (w *navWalker) nameSpan(node any) (tsSpan, bool) {
	if w.info == nil || node == nil {
		return tsSpan{}, false
	}
	if ns, ok := w.info.nameSpanOf(node); ok {
		return ns, true
	}
	return w.info.spanOf(node)
}

func (w *navWalker) addSymbol(name string, kind NavSymbolKind, container string, rawSpan tsSpan, detail string, exported, typeOnly bool) *NavSymbol {
	if name == "" {
		return nil
	}
	span, line := w.makeSpan(rawSpan)
	id := fmt.Sprintf("%s#%d:%s:%s", w.file.source.Name, rawSpan.Start, kind, name)
	sym := &NavSymbol{
		ID:         id,
		Name:       name,
		Kind:       kind,
		Container:  container,
		Source:     w.file.source.Name,
		Span:       span,
		Detail:     detail,
		Exported:   exported,
		IsTypeOnly: typeOnly,
	}
	w.file.symbols = append(w.file.symbols, sym)
	w.file.refs = append(w.file.refs, NavReference{
		SymbolID:   id,
		Name:       name,
		Source:     w.file.source.Name,
		Span:       span,
		SourceLine: line,
		Kind:       NavRefDeclaration,
		Resolved:   true,
	})
	return sym
}

func (w *navWalker) addRef(name string, rawSpan tsSpan, kind NavReferenceKind, target *NavSymbol) int {
	span, line := w.makeSpan(rawSpan)
	ref := NavReference{
		Name:       name,
		Source:     w.file.source.Name,
		Span:       span,
		SourceLine: line,
		Kind:       kind,
	}
	if target != nil {
		ref.SymbolID = target.ID
		ref.Resolved = true
	}
	idx := len(w.file.refs)
	w.file.refs = append(w.file.refs, ref)
	return idx
}

func (w *navWalker) markVisited(node any) bool {
	if node == nil {
		return false
	}
	rv := reflect.ValueOf(node)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return true
	}
	ptr := rv.Pointer()
	if w.visited[ptr] {
		return false
	}
	w.visited[ptr] = true
	return true
}

func formatTSSignatureDetail(params []*tsParamMeta, ret tsTypeNode, isAsync, isGen bool) string {
	var parts []string
	if isAsync {
		parts = append(parts, "async ")
	}
	if isGen {
		parts = append(parts, "*")
	}
	formattedParams := make([]string, 0, len(params))
	for _, p := range params {
		s := p.Name
		if p.Rest {
			s = "..." + s
		}
		if p.Optional {
			s += "?"
		}
		if p.Type != nil {
			s += ": " + formatTSTypeNode(p.Type)
		}
		formattedParams = append(formattedParams, s)
	}
	sig := strings.Join(parts, "") + "(" + strings.Join(formattedParams, ", ") + ")"
	if ret != nil {
		sig += ": " + formatTSTypeNode(ret)
	}
	return sig
}

func (w *navWalker) fnDetail(node any, isAsync, isGen bool) string {
	var parts []string
	if isAsync {
		parts = append(parts, "async ")
	}
	if isGen {
		parts = append(parts, "*")
	}
	meta := (*tsFunctionMeta)(nil)
	if w.info != nil {
		meta = w.info.Functions[node]
	}
	if meta == nil {
		return strings.Join(parts, "") + "(...)"
	}
	return formatTSSignatureDetail(meta.Params, meta.ReturnType, isAsync, isGen)
}

func formatTSTypeNode(n tsTypeNode) string {
	if n == nil {
		return ""
	}
	switch t := n.(type) {
	case *tsKeywordType:
		return t.Kind
	case *tsLiteralType:
		switch t.Kind {
		case "string":
			return fmt.Sprintf("%q", t.StringVal)
		case "number":
			return fmt.Sprintf("%v", t.NumberVal)
		case "boolean":
			return fmt.Sprintf("%v", t.BoolVal)
		default:
			return t.BigIntVal
		}
	case *tsTypeReference:
		base := strings.Join(t.Name, ".")
		if len(t.TypeArgs) == 0 {
			return base
		}
		args := make([]string, len(t.TypeArgs))
		for i, a := range t.TypeArgs {
			args[i] = formatTSTypeNode(a)
		}
		return base + "<" + strings.Join(args, ", ") + ">"
	case *tsArrayType:
		return formatTSTypeNode(t.Element) + "[]"
	case *tsUnionType:
		parts := make([]string, len(t.Types))
		for i, u := range t.Types {
			parts[i] = formatTSTypeNode(u)
		}
		return strings.Join(parts, " | ")
	case *tsIntersectionType:
		parts := make([]string, len(t.Types))
		for i, u := range t.Types {
			parts[i] = formatTSTypeNode(u)
		}
		return strings.Join(parts, " & ")
	case *tsParenthesizedType:
		return "(" + formatTSTypeNode(t.Inner) + ")"
	case *tsTupleType:
		parts := make([]string, len(t.Elements))
		for i, el := range t.Elements {
			s := formatTSTypeNode(el.Type)
			if el.Label != "" {
				s = el.Label + ": " + s
			}
			if el.Rest {
				s = "..." + s
			}
			if el.Optional {
				s += "?"
			}
			parts[i] = s
		}
		return "[" + strings.Join(parts, ", ") + "]"
	default:
		return "type"
	}
}

func (w *navWalker) hoistScopeDecls(owner any, scope *navLexScope, exportedDefault map[string]bool) {
	if w.info == nil || owner == nil {
		return
	}
	decls, ok := w.info.ScopeDecls[owner]
	if !ok || decls == nil {
		return
	}
	for _, imp := range decls.TypeImports {
		for _, sp := range imp.Specifiers {
			ns, ok := w.info.nameSpanOf(sp)
			if !ok {
				ns = sp.Span
			}
			sym := w.addSymbol(sp.LocalName, NavSymbolImport, "", ns, "type from "+imp.ModuleSpecifier, false, true)
			if sym != nil {
				scope.defineType(sym)
				// Record import ref pointing to local import symbol (re-linked cross-file later).
				refIdx := len(w.file.refs) - 1
				if refIdx >= 0 {
					w.file.refs[refIdx].Kind = NavRefImport
				}
				w.file.imports = append(w.file.imports, navImportBinding{
					localName:       sp.LocalName,
					moduleSpecifier: imp.ModuleSpecifier,
					importedName:    sp.ImportedName,
					isNamespace:     sp.IsNamespace,
					isTypeOnly:      true,
					symbolID:        sym.ID,
					refIndex:        refIdx,
				})
			}
		}
	}
	for _, ta := range decls.TypeAliases {
		ns, ok := w.info.nameSpanOf(ta)
		if !ok {
			ns = ta.Span
		}
		detail := formatTSTypeNode(ta.Type)
		sym := w.addSymbol(ta.Name, NavSymbolType, "", ns, detail, ta.Exported || exportedDefault[ta.Name], true)
		if sym != nil {
			scope.defineType(sym)
			if ta.Exported {
				w.file.typeExports[ta.Name] = sym.ID
			}
			w.walkTSTypeRefs(ta.Type, scope)
		}
	}
	for _, iface := range decls.Interfaces {
		ns, ok := w.info.nameSpanOf(iface)
		if !ok {
			ns = iface.Span
		}
		sym := w.addSymbol(iface.Name, NavSymbolInterface, "", ns, "interface", iface.Exported || exportedDefault[iface.Name], true)
		if sym != nil {
			scope.defineType(sym)
			if iface.Exported {
				w.file.typeExports[iface.Name] = sym.ID
			}
			for _, ext := range iface.Extends {
				w.walkTSTypeRefs(ext, scope)
			}
		}
	}
	for _, en := range decls.Enums {
		if en.IsDeclare {
			ns, ok := w.info.nameSpanOf(en)
			if !ok {
				ns = en.Span
			}
			sym := w.addSymbol(en.Name, NavSymbolEnum, "", ns, "declare enum", en.Exported, false)
			if sym != nil {
				scope.defineValue(sym)
				scope.defineType(sym)
				if en.Exported {
					w.file.exports[en.Name] = sym.ID
					w.file.typeExports[en.Name] = sym.ID
				}
			}
		}
		for _, m := range en.Members {
			w.addSymbol(m.Name, NavSymbolEnumMember, en.Name, m.Span, "", en.Exported, false)
		}
	}
	for _, av := range decls.AmbientValues {
		ns, ok := w.info.nameSpanOf(av)
		if !ok {
			ns = av.Span
		}
		kind := NavSymbolVariable
		detail := formatTSTypeNode(av.Type)
		switch av.Kind {
		case tsAmbientFunction:
			kind = NavSymbolFunction
			if av.FunctionSig != nil {
				detail = formatTSSignatureDetail(av.FunctionSig.Params, av.FunctionSig.ReturnType, av.FunctionSig.IsAsync, av.FunctionSig.IsGenerator)
			} else {
				detail = "declare function"
			}
		case tsAmbientClass:
			kind = NavSymbolClass
			detail = "declare class"
		}
		sym := w.addSymbol(av.Name, kind, "", ns, detail, av.Exported, false)
		if sym != nil {
			scope.defineValue(sym)
			if kind == NavSymbolClass {
				scope.defineType(sym)
			}
			if av.Exported {
				w.file.exports[av.Name] = sym.ID
			}
		}
	}
	for _, exp := range decls.TypeExports {
		if exp.ModuleSpecifier != "" {
			if exp.Star {
				w.file.reexports = append(w.file.reexports, navReexport{
					moduleSpecifier: exp.ModuleSpecifier,
					exportName:      "*",
					isTypeOnly:      true,
				})
			} else {
				for _, sp := range exp.Specifiers {
					w.file.reexports = append(w.file.reexports, navReexport{
						moduleSpecifier: exp.ModuleSpecifier,
						exportName:      sp.ExportName,
						importedName:    sp.LocalName,
						isTypeOnly:      true,
					})
				}
			}
		} else {
			for _, sp := range exp.Specifiers {
				w.file.localExports = append(w.file.localExports, navLocalExport{
					localName:  sp.LocalName,
					exportName: sp.ExportName,
					isTypeOnly: true,
					refIndex:   -1,
				})
			}
		}
	}
}

func (w *navWalker) walkTSTypeRefs(n tsTypeNode, scope *navLexScope) {
	if n == nil {
		return
	}
	switch t := n.(type) {
	case *tsTypeReference:
		if len(t.Name) > 0 {
			name := t.Name[0]
			target := scope.lookupType(name)
			if target == nil {
				target = scope.lookupValue(name)
			}
			end := t.Span.Start + len([]rune(name))
			w.addRef(name, tsSpan{Start: t.Span.Start, End: end}, NavRefType, target)
		}
		for _, a := range t.TypeArgs {
			w.walkTSTypeRefs(a, scope)
		}
	case *tsArrayType:
		w.walkTSTypeRefs(t.Element, scope)
	case *tsUnionType:
		for _, u := range t.Types {
			w.walkTSTypeRefs(u, scope)
		}
	case *tsIntersectionType:
		for _, u := range t.Types {
			w.walkTSTypeRefs(u, scope)
		}
	case *tsParenthesizedType:
		w.walkTSTypeRefs(t.Inner, scope)
	case *tsTupleType:
		for _, el := range t.Elements {
			w.walkTSTypeRefs(el.Type, scope)
		}
	}
}

func (w *navWalker) walkModule(mod *Module, scope *navLexScope) {
	// Pass 1: register imports and top-level hoisted function/class/variable names.
	exportedNames := make(map[string]bool)
	for _, item := range mod.ModuleItemList {
		switch mi := item.(type) {
		case *ModuleItemImportDeclaration:
			w.registerImport(mi.ImportDeclaration, scope)
		case *ModuleItemExportDeclaration:
			if mi.Declaration != nil {
				w.preRegisterDecl(mi.Declaration, scope, true, false)
			} else if mi.DefaultHoistableDeclaration != nil {
				w.preRegisterHoistable(mi.DefaultHoistableDeclaration, scope, true, true)
			} else if mi.DefaultClassDeclaration != nil {
				w.preRegisterClass(mi.DefaultClassDeclaration, scope, true, true)
			} else if mi.ExportFrom != nil {
				w.registerExportFrom(mi.ExportFrom)
			} else if mi.NamedExports != nil && mi.NamedExports.ExportsList != nil {
				for _, sp := range mi.NamedExports.ExportsList.Items {
					local := sp.Name.StringValue()
					expName := local
					if sp.Alias != nil {
						expName = sp.Alias.StringValue()
					}
					ns, _ := w.nameSpan(sp)
					refIdx := w.addRef(local, ns, NavRefExport, nil)
					w.file.localExports = append(w.file.localExports, navLocalExport{
						localName:  local,
						exportName: expName,
						refIndex:   refIdx,
					})
				}
			}
		case *ModuleItemStatementListItem:
			if sd, ok := mi.StatementListItem.(*StatementListItemDeclaration); ok {
				w.preRegisterDecl(sd.Declaration, scope, false, false)
			}
		}
	}

	w.hoistScopeDecls(mod, scope, exportedNames)

	// Pass 2: walk bodies and statements.
	for _, item := range mod.ModuleItemList {
		switch mi := item.(type) {
		case *ModuleItemExportDeclaration:
			if mi.Declaration != nil {
				w.walkDecl(mi.Declaration, scope, true)
			} else if mi.DefaultHoistableDeclaration != nil {
				w.walkHoistable(mi.DefaultHoistableDeclaration, scope, true)
			} else if mi.DefaultClassDeclaration != nil {
				w.walkClass(mi.DefaultClassDeclaration, scope, true)
			} else if mi.DefaultExpression != nil {
				w.walkAny(mi.DefaultExpression, scope)
			}
		case *ModuleItemStatementListItem:
			w.walkStatementListItem(mi.StatementListItem, scope)
		}
	}
}

func (w *navWalker) registerImport(decl *ImportDeclaration, scope *navLexScope) {
	if decl == nil || decl.ImportClause == nil || decl.ModuleSpecifier == nil {
		return
	}
	spec := decl.ModuleSpecifier.Value
	clause := decl.ImportClause
	declSpan, _ := w.info.spanOf(decl)
	if clause.ImportedDefaultBinding != "" {
		name := string(clause.ImportedDefaultBinding)
		sym := w.addSymbol(name, NavSymbolImport, "", declSpan, "default from "+spec, false, false)
		if sym != nil {
			scope.defineValue(sym)
			scope.defineType(sym)
			refIdx := len(w.file.refs) - 1
			if refIdx >= 0 {
				w.file.refs[refIdx].Kind = NavRefImport
			}
			w.file.imports = append(w.file.imports, navImportBinding{
				localName:       name,
				moduleSpecifier: spec,
				importedName:    "default",
				symbolID:        sym.ID,
				refIndex:        refIdx,
			})
		}
	}
	if clause.NamespaceImport != "" {
		name := string(clause.NamespaceImport)
		sym := w.addSymbol(name, NavSymbolImport, "", declSpan, "* from "+spec, false, false)
		if sym != nil {
			scope.defineValue(sym)
			refIdx := len(w.file.refs) - 1
			if refIdx >= 0 {
				w.file.refs[refIdx].Kind = NavRefImport
			}
			w.file.imports = append(w.file.imports, navImportBinding{
				localName:       name,
				moduleSpecifier: spec,
				isNamespace:     true,
				symbolID:        sym.ID,
				refIndex:        refIdx,
			})
		}
	}
	if clause.NamedImports != nil {
		for _, item := range clause.NamedImports.Items {
			local := string(item.ImportedBinding)
			imported := local
			if item.ModuleExportName != nil {
				imported = item.ModuleExportName.StringValue()
			}
			ns, ok := w.info.nameSpanOf(item)
			if !ok {
				ns = declSpan
			}
			sym := w.addSymbol(local, NavSymbolImport, "", ns, "from "+spec, false, false)
			if sym != nil {
				scope.defineValue(sym)
				scope.defineType(sym)
				refIdx := len(w.file.refs) - 1
				if refIdx >= 0 {
					w.file.refs[refIdx].Kind = NavRefImport
				}
				w.file.imports = append(w.file.imports, navImportBinding{
					localName:       local,
					moduleSpecifier: spec,
					importedName:    imported,
					symbolID:        sym.ID,
					refIndex:        refIdx,
				})
			}
		}
	}
}

func (w *navWalker) registerExportFrom(ef *ExportFrom) {
	if ef == nil || ef.ExportFromClause == nil || ef.ModuleSpecifier == nil {
		return
	}
	spec := ef.ModuleSpecifier.Value
	clause := ef.ExportFromClause
	if clause.Star {
		w.file.reexports = append(w.file.reexports, navReexport{
			moduleSpecifier: spec,
			exportName:      "*",
		})
	} else if clause.NamedExports != nil && clause.NamedExports.ExportsList != nil {
		for _, sp := range clause.NamedExports.ExportsList.Items {
			imp := sp.Name.StringValue()
			exp := imp
			if sp.Alias != nil {
				exp = sp.Alias.StringValue()
			}
			w.file.reexports = append(w.file.reexports, navReexport{
				moduleSpecifier: spec,
				exportName:      exp,
				importedName:    imp,
			})
		}
	}
}

func (w *navWalker) preRegisterDecl(d Declaration, scope *navLexScope, exported, isDefault bool) {
	switch decl := d.(type) {
	case DeclarationHoistable:
		w.preRegisterHoistable(decl, scope, exported, isDefault)
	case *ClassDeclaration:
		w.preRegisterClass(decl, scope, exported, isDefault)
	case *LexicalDeclaration:
		if decl.BindingList == nil {
			return
		}
		for _, b := range decl.BindingList.Items {
			if b.Identifier != "" {
				name := string(b.Identifier)
				if _, exists := scope.values[name]; exists {
					continue
				}
				ns, _ := w.nameSpan(b)
				kind := NavSymbolVariable
				detail := ""
				if _, isEnum := b.Initializer.(*EnumExpression); isEnum {
					kind = NavSymbolEnum
				}
				if w.info != nil {
					if bm := w.info.Bindings[b]; bm != nil && bm.Type != nil {
						detail = formatTSTypeNode(bm.Type)
					}
				}
				sym := w.addSymbol(name, kind, scope.container, ns, detail, exported, false)
				if sym != nil {
					scope.defineValue(sym)
					if kind == NavSymbolEnum {
						scope.defineType(sym)
					}
					if exported {
						w.file.exports[name] = sym.ID
					}
				}
			}
		}
	}
}

func (w *navWalker) preRegisterHoistable(h DeclarationHoistable, scope *navLexScope, exported, isDefault bool) {
	var name string
	var node any
	var isAsync, isGen bool
	switch d := h.(type) {
	case *DeclarationHoistableFunction:
		if d.FunctionDeclaration != nil {
			name = string(d.FunctionDeclaration.Identifier)
			node = d.FunctionDeclaration
		}
	case *DeclarationHoistableAsyncFunction:
		if d.AsyncFunctionDeclaration != nil {
			name = string(d.AsyncFunctionDeclaration.Identifier)
			node = d.AsyncFunctionDeclaration
			isAsync = true
		}
	case *DeclarationHoistableGenerator:
		if d.GeneratorDeclaration != nil {
			name = string(d.GeneratorDeclaration.Identifier)
			node = d.GeneratorDeclaration
			isGen = true
		}
	case *DeclarationHoistableAsyncGenerator:
		if d.AsyncGeneratorDeclaration != nil {
			name = string(d.AsyncGeneratorDeclaration.Identifier)
			node = d.AsyncGeneratorDeclaration
			isAsync = true
			isGen = true
		}
	}
	if name == "" {
		return
	}
	if _, exists := scope.values[name]; exists {
		return
	}
	ns, _ := w.nameSpan(node)
	sym := w.addSymbol(name, NavSymbolFunction, scope.container, ns, w.fnDetail(node, isAsync, isGen), exported, false)
	if sym != nil {
		scope.defineValue(sym)
		if exported {
			w.file.exports[name] = sym.ID
			if isDefault {
				w.file.defaultExport = sym.ID
			}
		}
	}
}

func (w *navWalker) preRegisterClass(cls *ClassDeclaration, scope *navLexScope, exported, isDefault bool) {
	if cls == nil || cls.IdentifierName == "" {
		return
	}
	name := string(cls.IdentifierName)
	if _, exists := scope.values[name]; exists {
		return
	}
	ns, _ := w.nameSpan(cls)
	sym := w.addSymbol(name, NavSymbolClass, scope.container, ns, "class", exported, false)
	if sym != nil {
		scope.defineValue(sym)
		scope.defineType(sym)
		if exported {
			w.file.exports[name] = sym.ID
			w.file.typeExports[name] = sym.ID
			if isDefault {
				w.file.defaultExport = sym.ID
			}
		}
	}
}

func (w *navWalker) walkStatementList(list StatementList, scope *navLexScope) {
	// Pre-register direct declarations inside this block scope so forward calls resolve cleanly.
	for _, item := range list {
		if sd, ok := item.(*StatementListItemDeclaration); ok {
			w.preRegisterDecl(sd.Declaration, scope, false, false)
		}
	}
	for _, item := range list {
		w.walkStatementListItem(item, scope)
	}
}

func (w *navWalker) walkStatementListItem(item StatementListItem, scope *navLexScope) {
	if item == nil {
		return
	}
	switch it := item.(type) {
	case *StatementListItemDeclaration:
		w.walkDecl(it.Declaration, scope, false)
	case *StatementListItemStatement:
		w.walkAny(it.Statement, scope)
	}
}

func (w *navWalker) walkDecl(d Declaration, scope *navLexScope, exported bool) {
	if d == nil {
		return
	}
	switch decl := d.(type) {
	case DeclarationHoistable:
		w.walkHoistable(decl, scope, exported)
	case *ClassDeclaration:
		w.walkClass(decl, scope, exported)
	case *LexicalDeclaration:
		if decl.BindingList == nil {
			return
		}
		for _, b := range decl.BindingList.Items {
			if b.Initializer != nil {
				w.walkAny(b.Initializer, scope)
			}
			if w.info != nil {
				if bm := w.info.Bindings[b]; bm != nil && bm.Type != nil {
					w.walkTSTypeRefs(bm.Type, scope)
				}
			}
		}
	}
}

func (w *navWalker) walkHoistable(h DeclarationHoistable, scope *navLexScope, exported bool) {
	switch d := h.(type) {
	case *DeclarationHoistableFunction:
		if d.FunctionDeclaration != nil {
			w.walkFuncBody(string(d.FunctionDeclaration.Identifier), d.FunctionDeclaration.FormalParameters, d.FunctionDeclaration.Body, d.FunctionDeclaration, scope)
		}
	case *DeclarationHoistableAsyncFunction:
		if d.AsyncFunctionDeclaration != nil {
			w.walkFuncBody(string(d.AsyncFunctionDeclaration.Identifier), d.AsyncFunctionDeclaration.FormalParameters, d.AsyncFunctionDeclaration.Body, d.AsyncFunctionDeclaration, scope)
		}
	case *DeclarationHoistableGenerator:
		if d.GeneratorDeclaration != nil {
			w.walkFuncBody(string(d.GeneratorDeclaration.Identifier), d.GeneratorDeclaration.FormalParameters, d.GeneratorDeclaration.Body, d.GeneratorDeclaration, scope)
		}
	case *DeclarationHoistableAsyncGenerator:
		if d.AsyncGeneratorDeclaration != nil {
			w.walkFuncBody(string(d.AsyncGeneratorDeclaration.Identifier), d.AsyncGeneratorDeclaration.FormalParameters, d.AsyncGeneratorDeclaration.Body, d.AsyncGeneratorDeclaration, scope)
		}
	}
}

func (w *navWalker) walkFuncBody(container string, params *FormalParameters, body *FunctionBody, metaOwner any, parent *navLexScope) {
	fnScope := newNavLexScope(parent, container)
	if w.info != nil && metaOwner != nil {
		if fm := w.info.Functions[metaOwner]; fm != nil {
			for _, pm := range fm.Params {
				detail := formatTSTypeNode(pm.Type)
				if sym := w.addSymbol(pm.Name, NavSymbolParameter, container, pm.Span, detail, false, false); sym != nil {
					fnScope.defineValue(sym)
				}
				w.walkTSTypeRefs(pm.Type, fnScope)
			}
			w.walkTSTypeRefs(fm.ReturnType, fnScope)
		}
	} else if params != nil {
		for _, item := range params.Items {
			w.walkAny(item, fnScope)
		}
	}
	if body != nil {
		w.hoistScopeDecls(body, fnScope, nil)
		w.walkStatementList(body.StatementList, fnScope)
	}
}

func (w *navWalker) walkClass(cls *ClassDeclaration, parent *navLexScope, exported bool) {
	if cls == nil || cls.ClassTail == nil {
		return
	}
	name := string(cls.IdentifierName)
	clsScope := newNavLexScope(parent, name)
	if cls.ClassTail.ClassHeritage != nil {
		w.walkAny(cls.ClassTail.ClassHeritage, parent)
	}
	if cls.ClassTail.ClassBody != nil && cls.ClassTail.ClassBody.ClassElementList != nil {
		for _, el := range cls.ClassTail.ClassBody.ClassElementList.Items {
			switch e := el.(type) {
			case *ClassElementMethodDefinition:
				if e.MethodDefinition != nil {
					mName := propertyNameDisplay(e.MethodDefinition.PropertyName)
					ns, ok := w.nameSpan(e.MethodDefinition)
					if !ok {
						ns, _ = w.nameSpan(e)
					}
					w.addSymbol(mName, NavSymbolMethod, name, ns, w.fnDetail(e.MethodDefinition, e.MethodDefinition.AsyncFunctionExpression != nil, e.MethodDefinition.GeneratorExpression != nil), false, false)
					if fe := e.MethodDefinition.FunctionExpression; fe != nil {
						w.walkFuncBody(mName, fe.FormalParameters, fe.Body, e.MethodDefinition, clsScope)
					} else if ae := e.MethodDefinition.AsyncFunctionExpression; ae != nil {
						w.walkFuncBody(mName, ae.FormalParameters, ae.Body, e.MethodDefinition, clsScope)
					} else if ge := e.MethodDefinition.GeneratorExpression; ge != nil {
						w.walkFuncBody(mName, ge.FormalParameters, ge.Body, e.MethodDefinition, clsScope)
					} else if age := e.MethodDefinition.AsyncGeneratorExpression; age != nil {
						w.walkFuncBody(mName, age.FormalParameters, age.Body, e.MethodDefinition, clsScope)
					}
				}
			case *ClassElementFieldDefinition:
				if e.FieldDefinition != nil {
					fName := propertyNameDisplay(e.FieldDefinition.PropertyName)
					ns, ok := w.nameSpan(e.FieldDefinition)
					if !ok {
						ns, _ = w.nameSpan(e)
					}
					w.addSymbol(fName, NavSymbolField, name, ns, "", false, false)
					if e.FieldDefinition.Initializer != nil {
						w.walkAny(e.FieldDefinition.Initializer, clsScope)
					}
				}
			}
		}
	}
}

func (w *navWalker) walkAny(node any, scope *navLexScope) {
	if node == nil {
		return
	}
	rv := reflect.ValueOf(node)
	if rv.Kind() == reflect.Pointer && rv.IsNil() {
		return
	}
	if !w.markVisited(node) {
		return
	}
	switch n := node.(type) {
	case *IdentifierReference:
		if n != nil {
			sp, _ := w.info.spanOf(n)
			w.addRef(string(n.Identifier), sp, NavRefRead, scope.lookupValue(string(n.Identifier)))
		}
		return
	case *PropertyDefinitionIdentifierReference:
		if n != nil && n.IdentifierReference != nil {
			sp, _ := w.info.spanOf(n.IdentifierReference)
			w.addRef(string(n.IdentifierReference.Identifier), sp, NavRefRead, scope.lookupValue(string(n.IdentifierReference.Identifier)))
			if n.Initializer != nil {
				w.walkAny(n.Initializer, scope)
			}
		}
		return
	case *AssignmentExpression:
		if n.Left != nil {
			if id, ok := n.Left.Expression.(*IdentifierReference); ok && id != nil {
				sp, _ := w.info.spanOf(id)
				w.addRef(string(id.Identifier), sp, NavRefWrite, scope.lookupValue(string(id.Identifier)))
				w.walkAny(n.Right, scope)
				return
			}
		}
	case *CallExpression:
		if id, ok := n.Callee.(*IdentifierReference); ok && id != nil {
			sp, _ := w.info.spanOf(id)
			w.addRef(string(id.Identifier), sp, NavRefCall, scope.lookupValue(string(id.Identifier)))
			for _, a := range n.Arguments {
				w.walkAny(a, scope)
			}
			return
		}
	case *NewExpression:
		if id, ok := n.Callee.(*IdentifierReference); ok && id != nil {
			sp, _ := w.info.spanOf(id)
			w.addRef(string(id.Identifier), sp, NavRefCall, scope.lookupValue(string(id.Identifier)))
			for _, a := range n.Arguments {
				w.walkAny(a, scope)
			}
			return
		}
	case *BlockStatement:
		if n.Block != nil {
			child := newNavLexScope(scope, scope.container)
			w.hoistScopeDecls(n.Block, child, nil)
			w.walkStatementList(n.Block.StatementList, child)
		}
		return
	case *FunctionDeclaration:
		w.walkFuncBody(string(n.Identifier), n.FormalParameters, n.Body, n, scope)
		return
	case *FunctionExpression:
		w.walkFuncBody(string(n.Identifier), n.FormalParameters, n.Body, n, scope)
		return
	case *AsyncFunctionExpression:
		w.walkFuncBody(string(n.Identifier), n.FormalParameters, n.Body, n, scope)
		return
	case *GeneratorExpression:
		w.walkFuncBody(string(n.IdentifierName), n.FormalParameters, n.Body, n, scope)
		return
	case *PrimaryExpressionAsyncGeneratorExpression:
		w.walkFuncBody(string(n.IdentifierName), n.FormalParameters, n.Body, n, scope)
		return
	case *ArrowFunction:
		w.walkFuncBody(scope.container, n.FormalParameters, n.Body, n, scope)
		return
	case *AsyncArrowFunction:
		w.walkFuncBody(scope.container, n.FormalParameters, n.Body, n, scope)
		return
	case *ClassDeclaration:
		w.preRegisterClass(n, scope, false, false)
		w.walkClass(n, scope, false)
		return
	case *LexicalDeclaration:
		w.preRegisterDecl(n, scope, false, false)
		w.walkDecl(n, scope, false)
		return
	}

	// Generic reflection fallback for expression/statement wrappers.
	rv = reflect.ValueOf(node)
	for rv.Kind() == reflect.Pointer || rv.Kind() == reflect.Interface {
		if rv.IsNil() {
			return
		}
		rv = rv.Elem()
	}
	switch rv.Kind() {
	case reflect.Struct:
		for i := 0; i < rv.NumField(); i++ {
			f := rv.Field(i)
			if !f.CanInterface() {
				continue
			}
			// Skip raw source text / primitive fields quickly.
			switch f.Kind() {
			case reflect.Pointer, reflect.Interface, reflect.Slice, reflect.Struct:
				w.walkAny(f.Interface(), scope)
			}
		}
	case reflect.Slice:
		for i := 0; i < rv.Len(); i++ {
			el := rv.Index(i)
			if el.CanInterface() {
				w.walkAny(el.Interface(), scope)
			}
		}
	}
}

func (idx *NavIndex) linkCrossFile(realm *Realm) {
	for _, nf := range idx.files {
		for i := range nf.imports {
			imp := &nf.imports[i]
			targetFile := idx.resolveModuleFile(nf.source, imp.moduleSpecifier, realm)
			if targetFile == nil {
				continue
			}
			targetID := resolveExportedSymbolID(targetFile, imp.importedName, imp.isTypeOnly, idx, realm, make(map[string]bool))
			if targetID == "" {
				continue
			}
			imp.targetSymbolID = targetID
			if imp.refIndex >= 0 && imp.refIndex < len(nf.refs) {
				nf.refs[imp.refIndex].SymbolID = targetID
				nf.refs[imp.refIndex].Resolved = true
			}
			// Retarget in-file usages bound to the local import symbol to the canonical exported symbol.
			for r := range nf.refs {
				if r == imp.refIndex {
					continue
				}
				if nf.refs[r].SymbolID == imp.symbolID {
					nf.refs[r].SymbolID = targetID
					nf.refs[r].Resolved = true
				}
			}
		}
	}
}

func resolveExportedSymbolID(nf *navFile, name string, typeOnly bool, idx *NavIndex, realm *Realm, seen map[string]bool) string {
	if nf == nil || seen[nf.source.Name] {
		return ""
	}
	seen[nf.source.Name] = true
	if name == "default" {
		if typeOnly && nf.defaultType != "" {
			return nf.defaultType
		}
		if nf.defaultExport != "" {
			return nf.defaultExport
		}
	}
	if typeOnly {
		if id, ok := nf.typeExports[name]; ok {
			return id
		}
	}
	if id, ok := nf.exports[name]; ok {
		return id
	}
	if id, ok := nf.typeExports[name]; ok {
		return id
	}
	for _, re := range nf.reexports {
		if re.exportName == name || re.exportName == "*" {
			target := idx.resolveModuleFile(nf.source, re.moduleSpecifier, realm)
			if target == nil {
				continue
			}
			lookup := name
			if re.exportName == name && re.importedName != "" {
				lookup = re.importedName
			}
			if id := resolveExportedSymbolID(target, lookup, typeOnly || re.isTypeOnly, idx, realm, seen); id != "" {
				return id
			}
		}
	}
	return ""
}

func (idx *NavIndex) resolveModuleFile(from Source, specifier string, realm *Realm) *navFile {
	if !strings.HasPrefix(specifier, "./") && !strings.HasPrefix(specifier, "../") {
		if realm != nil && realm.Agent != nil && realm.Agent.HostHooks.HostLoadModule != nil {
			return idx.loadExternalModule(from, specifier, realm)
		}
		return nil
	}
	base := from.BaseDir
	if base == "" {
		base = path.Dir(normalizeNavPath(from.Name))
	} else {
		base = normalizeNavPath(base)
	}
	candidate := path.Clean(path.Join(base, specifier))
	if nf, ok := idx.filesByName[candidate]; ok {
		return nf
	}
	// TypeScript .js/.mjs -> .ts/.mts sibling fallback.
	if strings.HasSuffix(candidate, ".js") {
		if nf, ok := idx.filesByName[strings.TrimSuffix(candidate, ".js")+".ts"]; ok {
			return nf
		}
	} else if strings.HasSuffix(candidate, ".mjs") {
		if nf, ok := idx.filesByName[strings.TrimSuffix(candidate, ".mjs")+".mts"]; ok {
			return nf
		}
	}
	return nil
}

func (idx *NavIndex) loadExternalModule(from Source, specifier string, realm *Realm) *navFile {
	loader := realm.Agent.HostHooks.HostLoadModule
	referrer := ImportedModuleReferrer{Realm: realm}
	hostDef := HostDefined{
		FileName: from.Name,
		BaseDir:  from.BaseDir,
		Syntax:   from.Syntax,
	}
	resolution, err := loader.Resolve(referrer, specifier, hostDef)
	if err != nil {
		return nil
	}
	if cached, ok := idx.externalFiles[resolution.Identity]; ok {
		return cached
	}
	text, err := loader.Load(resolution)
	if err != nil {
		idx.externalFiles[resolution.Identity] = nil
		return nil
	}

	extSyntax := resolution.HostDefined.Syntax
	if extSyntax != SyntaxTS && (SyntaxModeForPath(resolution.HostDefined.FileName) == SyntaxTS || SyntaxModeForPath(resolution.Identity) == SyntaxTS) {
		extSyntax = SyntaxTS
	}
	extHost := resolution.HostDefined
	extHost.Syntax = extSyntax
	var mod *SourceTextModule
	var failed bool
	func() {
		defer func() {
			if rec := recover(); rec != nil {
				if _, ok := rec.(*parseFailure); ok {
					failed = true
				} else {
					panic(rec)
				}
			}
		}()
		mod = parseModuleWithRetainTypes(text, realm, extHost, true)
	}()
	if failed || mod == nil || mod.ECMAScriptCode == nil {
		idx.externalFiles[resolution.Identity] = nil
		return nil
	}

	nf := &navFile{
		source: Source{
			Text:    text,
			Name:    resolution.Identity,
			BaseDir: resolution.HostDefined.BaseDir,
			Kind:    SourceModule,
			Syntax:  extSyntax,
		},
		info:        mod.TypeInfo,
		exports:     make(map[string]string),
		typeExports: make(map[string]string),
		topScope:    newNavLexScope(nil, ""),
	}
	w := &navWalker{
		file:    nf,
		info:    mod.TypeInfo,
		visited: make(map[uintptr]bool),
	}
	w.walkModule(mod.ECMAScriptCode, nf.topScope)
	applyNavLocalExports(nf)

	// Cache external module and register its symbols for definition/reference
	// lookups without adding it to idx.files, idx.allSymbols, or idx.allRefs.
	idx.externalFiles[resolution.Identity] = nf
	for _, sym := range nf.symbols {
		idx.symbolsByID[sym.ID] = sym
	}
	return nf
}

func normalizeNavPath(p string) string {
	return path.Clean(strings.ReplaceAll(p, "\\", "/"))
}

func effectiveNavLimit(limit int) int {
	if limit <= 0 {
		return defaultNavLimit
	}
	return limit
}

func (idx *NavIndex) filePaths() []string {
	paths := make([]string, 0, len(idx.files))
	for _, nf := range idx.files {
		paths = append(paths, nf.source.Name)
	}
	sort.Strings(paths)
	return paths
}

// Symbols returns indexed symbols matching the requested filters and limit.
func (idx *NavIndex) Symbols(q NavSymbolsQuery) NavSymbolsResult {
	limit := effectiveNavLimit(q.Limit)
	queryLower := strings.ToLower(strings.TrimSpace(q.Query))
	fileFilter := ""
	if q.File != "" {
		fileFilter = normalizeNavPath(q.File)
	}

	var matched []NavSymbol
	for _, sym := range idx.allSymbols {
		if queryLower != "" && !strings.Contains(strings.ToLower(sym.Name), queryLower) {
			continue
		}
		if q.Kind != "" && sym.Kind != q.Kind {
			continue
		}
		if q.ExportedOnly && !sym.Exported {
			continue
		}
		if fileFilter != "" && normalizeNavPath(sym.Source) != fileFilter {
			continue
		}
		matched = append(matched, sym)
	}
	sort.Slice(matched, func(i, j int) bool {
		if matched[i].Source != matched[j].Source {
			return matched[i].Source < matched[j].Source
		}
		if matched[i].Span.Start.Line != matched[j].Span.Start.Line {
			return matched[i].Span.Start.Line < matched[j].Span.Start.Line
		}
		if matched[i].Span.Start.Column != matched[j].Span.Start.Column {
			return matched[i].Span.Start.Column < matched[j].Span.Start.Column
		}
		return matched[i].Name < matched[j].Name
	})

	total := len(matched)
	truncated := false
	if len(matched) > limit {
		matched = matched[:limit]
		truncated = true
	}
	return NavSymbolsResult{
		Scope: NavScope{
			Files:     len(idx.files),
			FilePaths: idx.filePaths(),
			Mode:      "symbols",
			Filter:    q.Query,
			Limit:     limit,
			Truncated: truncated,
			Total:     total,
		},
		Symbols:     matched,
		Diagnostics: idx.Diagnostics,
	}
}

func (idx *NavIndex) resolveTarget(q NavPositionQuery) (*NavReference, *NavSymbol) {
	if q.File != "" && q.Line > 0 && q.Column > 0 {
		targetFile := normalizeNavPath(q.File)
		var best *NavReference
		for i := range idx.allRefs {
			ref := &idx.allRefs[i]
			if normalizeNavPath(ref.Source) != targetFile {
				continue
			}
			if spanContains(ref.Span, q.Line, q.Column) {
				if best == nil || spanWidth(ref.Span) < spanWidth(best.Span) {
					best = ref
				}
			}
		}
		if best != nil {
			sym := idx.symbolsByID[best.SymbolID]
			return best, sym
		}
	}
	if q.Symbol != "" {
		fileFilter := ""
		if q.File != "" {
			fileFilter = normalizeNavPath(q.File)
		}
		// Prefer exported non-import declarations when matching by symbol name.
		var fallback *NavSymbol
		for i := range idx.allSymbols {
			sym := &idx.allSymbols[i]
			if sym.Name != q.Symbol {
				continue
			}
			if fileFilter != "" && normalizeNavPath(sym.Source) != fileFilter {
				continue
			}
			if sym.Kind != NavSymbolImport && sym.Exported {
				return nil, sym
			}
			if sym.Kind != NavSymbolImport && fallback == nil {
				fallback = sym
			} else if fallback == nil {
				fallback = sym
			}
		}
		if fallback != nil {
			return nil, fallback
		}
	}
	return nil, nil
}

func spanContains(sp SourceSpan, line, col int) bool {
	if line < sp.Start.Line || line > sp.End.Line {
		return false
	}
	if line == sp.Start.Line && col < sp.Start.Column {
		return false
	}
	if line == sp.End.Line && col > max(sp.End.Column, sp.Start.Column) {
		return false
	}
	return true
}

func spanWidth(sp SourceSpan) int {
	return max(sp.End.Offset-sp.Start.Offset, 0)
}

// Definition resolves the canonical definition(s) for a position or symbol name.
func (idx *NavIndex) Definition(q NavPositionQuery) NavDefinitionResult {
	limit := effectiveNavLimit(q.Limit)
	ref, sym := idx.resolveTarget(q)
	var defs []NavSymbol
	if sym != nil {
		defs = append(defs, *sym)
	}
	total := len(defs)
	truncated := false
	if len(defs) > limit {
		defs = defs[:limit]
		truncated = true
	}
	return NavDefinitionResult{
		Scope: NavScope{
			Files:     len(idx.files),
			FilePaths: idx.filePaths(),
			Mode:      "def",
			Filter:    q.Symbol,
			Limit:     limit,
			Truncated: truncated,
			Total:     total,
		},
		Target:      ref,
		Definitions: defs,
		Diagnostics: idx.Diagnostics,
	}
}

// References returns all located references to a symbol across indexed files.
func (idx *NavIndex) References(q NavPositionQuery) NavReferencesResult {
	limit := effectiveNavLimit(q.Limit)
	_, sym := idx.resolveTarget(q)
	var refs []NavReference
	if sym != nil {
		for _, r := range idx.allRefs {
			if r.SymbolID != sym.ID {
				continue
			}
			if !q.IncludeDeclaration && r.Kind == NavRefDeclaration {
				continue
			}
			refs = append(refs, r)
		}
	}
	sort.Slice(refs, func(i, j int) bool {
		if refs[i].Source != refs[j].Source {
			return refs[i].Source < refs[j].Source
		}
		if refs[i].Span.Start.Line != refs[j].Span.Start.Line {
			return refs[i].Span.Start.Line < refs[j].Span.Start.Line
		}
		return refs[i].Span.Start.Column < refs[j].Span.Start.Column
	})

	total := len(refs)
	truncated := false
	if len(refs) > limit {
		refs = refs[:limit]
		truncated = true
	}
	return NavReferencesResult{
		Scope: NavScope{
			Files:     len(idx.files),
			FilePaths: idx.filePaths(),
			Mode:      "refs",
			Filter:    q.Symbol,
			Limit:     limit,
			Truncated: truncated,
			Total:     total,
		},
		Symbol:      sym,
		References:  refs,
		Diagnostics: idx.Diagnostics,
	}
}
