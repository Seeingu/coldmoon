package migrate

import (
	"fmt"
	"strings"
)

type varDeclEntry struct {
	name      string
	declStart int
	declEnd   int
	stmtNode  node // *VarDeclStmt, *ForInStmt, *ForOfStmt
	inNested  bool
	inForInit *ForStmt
	inForIn   *ForInStmt
	inForOf   *ForOfStmt
}

type identRef struct {
	ident *IdentExpr
	scope *scopeInfo
}

type scopeInfo struct {
	parent       *scopeInfo
	isVarScope   bool
	isArrow      bool
	fnInfo       *funcInfo
	lexicalDecls map[string]bool
	varDecls     []*varDeclEntry
	varCounts    map[string]int
	funcDecls    map[string]bool
	paramNames   map[string]bool
	refs         []identRef
	hoistedVars  []string
	hoistedSet   map[string]bool
}

type funcInfo struct {
	usesArguments  bool
	expectedLength int
	hasDupParams   bool
	dupRenames     []*IdentPattern
}

type analyzer struct {
	src          string
	opts         Options
	strict       bool
	prefix       string
	warnings     []Warning
	usedIdents   map[string]bool
	dupCounter   int
	undefinedMut bool
	rootScope    *scopeInfo
	curScope     *scopeInfo
	curVarScope  *scopeInfo
	nestedDepth  int
}

func newAnalyzer(src string, opts Options, strict bool) *analyzer {
	return &analyzer{
		src:        src,
		opts:       opts,
		strict:     strict,
		usedIdents: make(map[string]bool),
	}
}

func newScope(parent *scopeInfo, isVarScope bool) *scopeInfo {
	return &scopeInfo{
		parent:       parent,
		isVarScope:   isVarScope,
		lexicalDecls: make(map[string]bool),
		varCounts:    make(map[string]int),
		funcDecls:    make(map[string]bool),
		paramNames:   make(map[string]bool),
		hoistedSet:   make(map[string]bool),
	}
}

func (a *analyzer) warn(code, msg, hint string, start, end int) {
	sp, line := spanForOffsets(a.src, start, end)
	a.warnings = append(a.warnings, Warning{
		Code:       code,
		Message:    msg,
		Source:     a.opts.SourceName,
		SourceLine: line,
		Hint:       hint,
		Span:       &sp,
	})
}

func (a *analyzer) analyze(prog *Program) {
	// Pass 1: collect all identifier names so we can pick a collision-free helper prefix.
	a.collectIdentsStmtList(prog.body)
	a.prefix = a.choosePrefix()

	// Pass 2: build scopes, detect duplicate params, var hoisting, arguments, and warnings.
	root := newScope(nil, true)
	prog.scope = root
	a.rootScope = root
	a.curScope = root
	a.curVarScope = root

	// Pre-collect top-level function declaration names for hoisting checks.
	for _, s := range prog.body {
		a.precollectHoistedFuncDecl(s, root)
	}
	for _, s := range prog.body {
		a.visitStmt(s)
	}
	a.finalizeVarScope(root)
}

func (a *analyzer) choosePrefix() string {
	candidates := []string{"__cm", "__cm1_", "__cm2_", "__cm3_", "__coldmoon_"}
	for _, p := range candidates {
		conflict := false
		for id := range a.usedIdents {
			if strings.HasPrefix(id, p) {
				conflict = true
				break
			}
		}
		if !conflict {
			return p
		}
	}
	return fmt.Sprintf("__cm_%d_", len(a.usedIdents))
}

func (a *analyzer) precollectHoistedFuncDecl(s stmt, target *scopeInfo) {
	switch st := s.(type) {
	case *FuncDecl:
		if st.id != nil {
			target.funcDecls[st.id.name] = true
		}
	case *ExportDecl:
		if st.declaration != nil {
			a.precollectHoistedFuncDecl(st.declaration, target)
		}
	}
}

func (a *analyzer) finalizeVarScope(sc *scopeInfo) {
	// Mark names needing hoisting:
	// 1. Declared more than once in the var scope
	// 2. Declared inside a nested block/control statement
	// 3. Collides with a parameter or hoisted function decl in the same scope
	// 4. Referenced before declaration end (in this scope or descendant scopes)
	// 5. Declared in for(...) init and referenced outside that for statement
	needHoist := make(map[string]bool)
	for _, e := range sc.varDecls {
		if sc.varCounts[e.name] > 1 || e.inNested || sc.paramNames[e.name] || sc.funcDecls[e.name] {
			needHoist[e.name] = true
		}
	}

	// Build earliest declaration end per name and check refs.
	for _, e := range sc.varDecls {
		if needHoist[e.name] {
			continue
		}
		for _, ref := range sc.refs {
			if ref.ident.name != e.name {
				continue
			}
			if a.isShadowedBetween(ref.scope, sc, e.name) {
				continue
			}
			pos := ref.ident.start
			if pos < e.declEnd {
				needHoist[e.name] = true
				break
			}
			if e.inForInit != nil && (pos < e.inForInit.start || pos >= e.inForInit.end) {
				needHoist[e.name] = true
				break
			}
			if e.inForIn != nil && (pos < e.inForIn.start || pos >= e.inForIn.end) {
				needHoist[e.name] = true
				break
			}
			if e.inForOf != nil && (pos < e.inForOf.start || pos >= e.inForOf.end) {
				needHoist[e.name] = true
				break
			}
		}
	}

	// Record hoisted declaration list (excluding params and hoisted func decls,
	// because those already bind the name in the function scope).
	seen := make(map[string]bool)
	for _, e := range sc.varDecls {
		if !needHoist[e.name] {
			continue
		}
		sc.hoistedSet[e.name] = true
		switch sn := e.stmtNode.(type) {
		case *VarDeclStmt:
			sn.hoistAll = true
		case *ForInStmt:
			sn.hoistVar = true
		}
		if e.inForInit != nil {
			e.inForInit.varHoist = true
		}
		if !seen[e.name] && !sc.paramNames[e.name] && !sc.funcDecls[e.name] {
			seen[e.name] = true
			sc.hoistedVars = append(sc.hoistedVars, e.name)
		}
	}

	// If a VarDeclStmt has multiple declarators and hoistAll became true for one,
	// make sure ALL its declarators are added to hoistedVars (unless param/func).
	for _, e := range sc.varDecls {
		if vd, ok := e.stmtNode.(*VarDeclStmt); ok && vd.hoistAll {
			sc.hoistedSet[e.name] = true
			if !seen[e.name] && !sc.paramNames[e.name] && !sc.funcDecls[e.name] {
				seen[e.name] = true
				sc.hoistedVars = append(sc.hoistedVars, e.name)
			}
		}
	}
}

func (a *analyzer) isShadowedBetween(from, stop *scopeInfo, name string) bool {
	for s := from; s != nil && s != stop; s = s.parent {
		if s.lexicalDecls[name] || s.paramNames[name] {
			return true
		}
		if s.isVarScope {
			if s.varCounts[name] > 0 || s.funcDecls[name] {
				return true
			}
		}
	}
	return false
}

func (a *analyzer) addRefToVarScopes(id *IdentExpr) {
	if id.isPrivate {
		return
	}
	if id.name == "arguments" {
		// Check if shadowed before hitting a non-arrow function scope.
		for s := a.curScope; s != nil; s = s.parent {
			if s.lexicalDecls["arguments"] || s.paramNames["arguments"] {
				break
			}
			if s.isVarScope {
				if s.varCounts["arguments"] > 0 || s.funcDecls["arguments"] {
					break
				}
				if s.fnInfo != nil && !s.isArrow {
					s.fnInfo.usesArguments = true
					id.renameTo = a.prefix + "Args"
				}
				break
			}
		}
	}
	for s := a.curScope; s != nil; s = s.parent {
		if s.isVarScope {
			s.refs = append(s.refs, identRef{ident: id, scope: a.curScope})
		}
	}
}

func (a *analyzer) recordPatternVarDecls(pat pattern, stmtNode node, inFor *ForStmt, inForIn *ForInStmt, inForOf *ForOfStmt) {
	switch p := pat.(type) {
	case *IdentPattern:
		a.curVarScope.varCounts[p.name]++
		a.curVarScope.varDecls = append(a.curVarScope.varDecls, &varDeclEntry{
			name:      p.name,
			declStart: p.start,
			declEnd:   p.end,
			stmtNode:  stmtNode,
			inNested:  a.nestedDepth > 0,
			inForInit: inFor,
			inForIn:   inForIn,
			inForOf:   inForOf,
		})
	case *ArrayPattern:
		for _, el := range p.elements {
			if el != nil {
				a.recordPatternVarDecls(el, stmtNode, inFor, inForIn, inForOf)
			}
		}
	case *ObjectPattern:
		for _, prop := range p.properties {
			a.recordPatternVarDecls(prop.value, stmtNode, inFor, inForIn, inForOf)
		}
	case *AssignPattern:
		a.recordPatternVarDecls(p.left, stmtNode, inFor, inForIn, inForOf)
	case *RestPattern:
		a.recordPatternVarDecls(p.argument, stmtNode, inFor, inForIn, inForOf)
	}
}

func (a *analyzer) recordPatternLexDecls(pat pattern, target map[string]bool) {
	switch p := pat.(type) {
	case *IdentPattern:
		target[p.name] = true
	case *ArrayPattern:
		for _, el := range p.elements {
			if el != nil {
				a.recordPatternLexDecls(el, target)
			}
		}
	case *ObjectPattern:
		for _, prop := range p.properties {
			a.recordPatternLexDecls(prop.value, target)
		}
	case *AssignPattern:
		a.recordPatternLexDecls(p.left, target)
	case *RestPattern:
		a.recordPatternLexDecls(p.argument, target)
	}
}

func (a *analyzer) analyzeParams(params []pattern, fi *funcInfo, sc *scopeInfo) {
	// ExpectedLength is count before first default or rest parameter.
	length := 0
	for _, p := range params {
		if _, isRest := p.(*RestPattern); isRest {
			break
		}
		if _, isDef := p.(*AssignPattern); isDef {
			break
		}
		length++
	}
	fi.expectedLength = length

	// Collect all parameter identifier bindings in source order to find duplicates.
	var bindings []*IdentPattern
	var collect func(pattern)
	collect = func(p pattern) {
		switch pt := p.(type) {
		case *IdentPattern:
			bindings = append(bindings, pt)
			sc.paramNames[pt.name] = true
		case *ArrayPattern:
			for _, el := range pt.elements {
				if el != nil {
					collect(el)
				}
			}
		case *ObjectPattern:
			for _, prop := range pt.properties {
				collect(prop.value)
			}
		case *AssignPattern:
			collect(pt.left)
		case *RestPattern:
			collect(pt.argument)
		}
	}
	for _, p := range params {
		collect(p)
	}

	// Keep the last occurrence of any duplicated parameter name, rename earlier ones.
	lastSeen := make(map[string]int)
	for i, b := range bindings {
		lastSeen[b.name] = i
	}
	for i, b := range bindings {
		if lastSeen[b.name] != i {
			b.renameTo = fmt.Sprintf("%sDup%d", a.prefix, a.dupCounter)
			a.dupCounter++
			fi.hasDupParams = true
			fi.dupRenames = append(fi.dupRenames, b)
		}
	}
}

func (a *analyzer) visitStmt(s stmt) {
	if s == nil {
		return
	}
	switch st := s.(type) {
	case *BlockStmt:
		prev := a.curScope
		a.curScope = newScope(prev, false)
		a.nestedDepth++
		for _, inner := range st.body {
			a.visitStmt(inner)
		}
		a.nestedDepth--
		a.curScope = prev
	case *VarDeclStmt:
		if st.kind == "var" {
			for _, d := range st.declarations {
				a.recordPatternVarDecls(d.id, st, nil, nil, nil)
				if d.init != nil {
					a.visitExpr(d.init)
				}
			}
		} else {
			for _, d := range st.declarations {
				a.recordPatternLexDecls(d.id, a.curScope.lexicalDecls)
				if d.init != nil {
					a.visitExpr(d.init)
				}
			}
		}
	case *FuncDecl:
		if st.id != nil {
			a.curVarScope.funcDecls[st.id.name] = true
		}
		a.visitFunction(st.params, st.body, false, &st.fnInfo, &st.scope, st.id)
	case *ClassDecl:
		if st.id != nil {
			a.curScope.lexicalDecls[st.id.name] = true
		}
		if st.superClass != nil {
			a.visitExpr(st.superClass)
		}
		a.visitClassBody(st.body)
	case *IfStmt:
		a.visitExpr(st.test)
		a.nestedDepth++
		a.visitStmt(st.consequent)
		if st.alternate != nil {
			a.visitStmt(st.alternate)
		}
		a.nestedDepth--
	case *ForStmt:
		prev := a.curScope
		a.curScope = newScope(prev, false)
		a.nestedDepth++
		if st.init != nil {
			if vd, ok := st.init.(*VarDeclStmt); ok {
				if vd.kind == "var" {
					for _, d := range vd.declarations {
						a.recordPatternVarDecls(d.id, vd, st, nil, nil)
						if d.init != nil {
							a.visitExpr(d.init)
						}
					}
				} else {
					for _, d := range vd.declarations {
						a.recordPatternLexDecls(d.id, a.curScope.lexicalDecls)
						if d.init != nil {
							a.visitExpr(d.init)
						}
					}
				}
			} else if ex, ok := st.init.(expr); ok {
				a.visitExpr(ex)
			}
		}
		if st.test != nil {
			a.visitExpr(st.test)
		}
		if st.update != nil {
			a.visitExpr(st.update)
		}
		a.visitStmt(st.body)
		a.nestedDepth--
		a.curScope = prev
	case *ForInStmt:
		prev := a.curScope
		a.curScope = newScope(prev, false)
		a.nestedDepth++
		if vd, ok := st.left.(*VarDeclStmt); ok {
			if vd.kind == "var" {
				for _, d := range vd.declarations {
					a.recordPatternVarDecls(d.id, st, nil, st, nil)
					if d.init != nil {
						a.visitExpr(d.init)
					}
				}
			} else {
				for _, d := range vd.declarations {
					a.recordPatternLexDecls(d.id, a.curScope.lexicalDecls)
				}
			}
		} else if ex, ok := st.left.(expr); ok {
			a.visitExpr(ex)
		}
		a.visitExpr(st.right)
		a.visitStmt(st.body)
		a.nestedDepth--
		a.curScope = prev
	case *ForOfStmt:
		prev := a.curScope
		a.curScope = newScope(prev, false)
		a.nestedDepth++
		if vd, ok := st.left.(*VarDeclStmt); ok {
			if vd.kind == "var" {
				for _, d := range vd.declarations {
					a.recordPatternVarDecls(d.id, vd, nil, nil, st)
				}
			} else {
				for _, d := range vd.declarations {
					a.recordPatternLexDecls(d.id, a.curScope.lexicalDecls)
				}
			}
		} else if ex, ok := st.left.(expr); ok {
			a.visitExpr(ex)
		}
		a.visitExpr(st.right)
		a.visitStmt(st.body)
		a.nestedDepth--
		a.curScope = prev
	case *WhileStmt:
		a.visitExpr(st.test)
		a.nestedDepth++
		a.visitStmt(st.body)
		a.nestedDepth--
	case *DoWhileStmt:
		a.nestedDepth++
		a.visitStmt(st.body)
		a.nestedDepth--
		a.visitExpr(st.test)
	case *SwitchStmt:
		a.visitExpr(st.discriminant)
		prev := a.curScope
		a.curScope = newScope(prev, false)
		a.nestedDepth++
		for _, c := range st.cases {
			if c.test != nil {
				a.visitExpr(c.test)
			}
			for _, inner := range c.consequent {
				a.visitStmt(inner)
			}
		}
		a.nestedDepth--
		a.curScope = prev
	case *TryStmt:
		a.nestedDepth++
		a.visitStmt(st.block)
		if st.handler != nil {
			prev := a.curScope
			a.curScope = newScope(prev, false)
			if st.handler.param != nil {
				a.recordPatternLexDecls(st.handler.param, a.curScope.lexicalDecls)
			}
			for _, inner := range st.handler.body.body {
				a.visitStmt(inner)
			}
			a.curScope = prev
		}
		if st.finalizer != nil {
			a.visitStmt(st.finalizer)
		}
		a.nestedDepth--
	case *WithStmt:
		a.warn(WarnWithStatement, "'with' statements are removed in Coldmoon and cannot be automatically lowered", "Replace 'with (obj)' with explicit property accesses.", st.start, st.end)
		a.visitExpr(st.object)
		a.nestedDepth++
		a.visitStmt(st.body)
		a.nestedDepth--
	case *LabeledStmt:
		a.nestedDepth++
		a.visitStmt(st.body)
		a.nestedDepth--
	case *ReturnStmt:
		if st.argument != nil {
			a.visitExpr(st.argument)
		}
	case *ThrowStmt:
		a.visitExpr(st.argument)
	case *ExprStmt:
		a.visitExpr(st.expression)
	case *ExportDecl:
		if st.declaration != nil {
			a.visitStmt(st.declaration)
		}
	}
}

func (a *analyzer) visitFunction(params []pattern, body *BlockStmt, isArrow bool, outInfo **funcInfo, outScope **scopeInfo, id *IdentExpr) {
	sc := newScope(a.curScope, !isArrow)
	sc.isArrow = isArrow
	fi := &funcInfo{}
	sc.fnInfo = fi
	*outInfo = fi
	*outScope = sc

	prevScope := a.curScope
	prevVar := a.curVarScope
	prevNested := a.nestedDepth
	a.curScope = sc
	if !isArrow {
		a.curVarScope = sc
		a.nestedDepth = 0
	}

	if id != nil && !isArrow {
		sc.lexicalDecls[id.name] = true
	}
	a.analyzeParams(params, fi, sc)
	for _, p := range params {
		a.visitPatternDefaults(p)
	}
	if body != nil {
		for _, inner := range body.body {
			a.precollectHoistedFuncDecl(inner, sc)
		}
		for _, inner := range body.body {
			a.visitStmt(inner)
		}
	}
	if !isArrow {
		a.finalizeVarScope(sc)
	}

	a.curScope = prevScope
	a.curVarScope = prevVar
	a.nestedDepth = prevNested
}

func (a *analyzer) visitPatternDefaults(p pattern) {
	switch pt := p.(type) {
	case *AssignPattern:
		a.visitPatternDefaults(pt.left)
		a.visitExpr(pt.right)
	case *ArrayPattern:
		for _, el := range pt.elements {
			if el != nil {
				a.visitPatternDefaults(el)
			}
		}
	case *ObjectPattern:
		for _, prop := range pt.properties {
			if prop.isComputed && prop.key != nil {
				a.visitExpr(prop.key)
			}
			a.visitPatternDefaults(prop.value)
		}
	case *RestPattern:
		a.visitPatternDefaults(pt.argument)
	}
}

func (a *analyzer) visitClassBody(cb *ClassBody) {
	if cb == nil {
		return
	}
	for _, el := range cb.elements {
		if el.isBlock && el.block != nil {
			a.visitStmt(el.block)
			continue
		}
		if el.isComputed && el.key != nil {
			a.visitExpr(el.key)
		}
		if el.value != nil {
			a.visitExpr(el.value)
		}
	}
}

func (a *analyzer) visitExpr(e expr) {
	if e == nil {
		return
	}
	switch ex := e.(type) {
	case *IdentExpr:
		a.addRefToVarScopes(ex)
	case *TemplateExpr:
		for _, sub := range ex.expressions {
			a.visitExpr(sub)
		}
	case *ArrayExpr:
		for _, el := range ex.elements {
			if el != nil {
				a.visitExpr(el)
			}
		}
	case *ObjectExpr:
		for _, prop := range ex.properties {
			if prop.isSpread {
				a.visitExpr(prop.value)
				continue
			}
			if prop.isComputed && prop.key != nil {
				a.visitExpr(prop.key)
			}
			if prop.isShorthand {
				a.visitExpr(prop.value)
			} else if prop.value != nil {
				a.visitExpr(prop.value)
			}
		}
	case *FuncExpr:
		a.visitFunction(ex.params, ex.body, false, &ex.fnInfo, &ex.scope, ex.id)
	case *ArrowExpr:
		sc := newScope(a.curScope, false)
		sc.isArrow = true
		fi := &funcInfo{}
		ex.scope = sc
		prevScope := a.curScope
		a.curScope = sc
		a.analyzeParams(ex.params, fi, sc)
		for _, p := range ex.params {
			a.visitPatternDefaults(p)
		}
		if blk, ok := ex.body.(*BlockStmt); ok {
			for _, inner := range blk.body {
				a.visitStmt(inner)
			}
		} else if bodyEx, ok := ex.body.(expr); ok {
			a.visitExpr(bodyEx)
		}
		a.curScope = prevScope
	case *ClassExpr:
		prev := a.curScope
		if ex.id != nil {
			a.curScope = newScope(prev, false)
			a.curScope.lexicalDecls[ex.id.name] = true
		}
		if ex.superClass != nil {
			a.visitExpr(ex.superClass)
		}
		a.visitClassBody(ex.body)
		a.curScope = prev
	case *ParenExpr:
		a.visitExpr(ex.expression)
	case *MemberExpr:
		a.visitExpr(ex.object)
		if ex.computed {
			a.visitExpr(ex.property)
		}
	case *CallExpr:
		// Detect Function('return this')() and new Function('return this')().
		if !ex.isNew && len(ex.args) == 0 {
			if inner, ok := ex.callee.(*CallExpr); ok && isFunctionReturnThisCall(inner) {
				ex.replaceWith = "globalThis"
				return
			}
		}
		if isFunctionReturnThisCall(ex) {
			// Wait for parent call to handle Function('return this')()
		} else if id, ok := ex.callee.(*IdentExpr); ok {
			if id.name == "eval" && !a.isBoundInScope("eval") {
				a.warn(WarnEvalCall, "'eval' is removed in Coldmoon", "Refactor dynamic code evaluation to static code or a safe parser.", ex.start, ex.end)
			} else if id.name == "Function" && !a.isBoundInScope("Function") {
				a.warn(WarnDynamicFunction, "Dynamic Function(...) constructor may fail in Coldmoon if it relies on legacy syntax like 'with' or 'var'", "Review the generated function body for Coldmoon compatibility.", ex.start, ex.end)
			}
		}
		a.visitExpr(ex.callee)
		for _, arg := range ex.args {
			a.visitExpr(arg)
		}
	case *TaggedTemplateExpr:
		a.visitExpr(ex.tag)
		a.visitExpr(ex.quasi)
	case *UnaryExpr:
		if ex.operator == "delete" {
			if _, ok := unwrapParens(ex.argument).(*IdentExpr); ok {
				a.warn(WarnUnsupportedDelete, "'delete' on an unqualified identifier is invalid in strict mode / Coldmoon", "Remove the delete or use Reflect.deleteProperty on an object.", ex.start, ex.end)
			}
		}
		a.visitExpr(ex.argument)
	case *UpdateExpr:
		a.visitExpr(ex.argument)
	case *BinaryExpr:
		// Skip typeof compat wrapper when directly compared against a safe tag.
		if ex.operator == "==" || ex.operator == "!=" || ex.operator == "===" || ex.operator == "!==" {
			if u, ok := unwrapParens(ex.left).(*UnaryExpr); ok && u.operator == "typeof" {
				if lit, ok := unwrapParens(ex.right).(*LiteralExpr); ok && lit.kind == litString {
					if s, ok := unquoteSimpleString(lit.raw); ok && isSafeTypeofTag(s) {
						u.skipCompat = true
					}
				}
			}
			if u, ok := unwrapParens(ex.right).(*UnaryExpr); ok && u.operator == "typeof" {
				if lit, ok := unwrapParens(ex.left).(*LiteralExpr); ok && lit.kind == litString {
					if s, ok := unquoteSimpleString(lit.raw); ok && isSafeTypeofTag(s) {
						u.skipCompat = true
					}
				}
			}
		}
		a.visitExpr(ex.left)
		a.visitExpr(ex.right)
	case *AssignExpr:
		if id, ok := ex.left.(*IdentExpr); ok && id.name == "undefined" {
			a.undefinedMut = true
		}
		a.visitAssignLeft(ex.left)
		a.visitExpr(ex.right)
	case *ConditionalExpr:
		a.visitExpr(ex.test)
		a.visitExpr(ex.consequent)
		a.visitExpr(ex.alternate)
	case *SequenceExpr:
		for _, sub := range ex.expressions {
			a.visitExpr(sub)
		}
	case *YieldExpr:
		if ex.argument != nil {
			a.visitExpr(ex.argument)
		}
	case *SpreadExpr:
		a.visitExpr(ex.argument)
	}
}

func (a *analyzer) visitAssignLeft(left node) {
	if ex, ok := left.(expr); ok {
		a.visitExpr(ex)
	} else if pat, ok := left.(pattern); ok {
		a.visitPatternDefaults(pat)
	}
}

func (a *analyzer) isBoundInScope(name string) bool {
	for s := a.curScope; s != nil; s = s.parent {
		if s.lexicalDecls[name] || s.paramNames[name] || s.varCounts[name] > 0 || s.funcDecls[name] {
			return true
		}
	}
	return false
}

func isFunctionReturnThisCall(ce *CallExpr) bool {
	id, ok := ce.callee.(*IdentExpr)
	if !ok || id.name != "Function" || len(ce.args) != 1 {
		return false
	}
	lit, ok := unwrapParens(ce.args[0]).(*LiteralExpr)
	if !ok || lit.kind != litString {
		return false
	}
	u, ok := unquoteSimpleString(lit.raw)
	return ok && isReturnThisBody(u)
}

func unwrapParens(e expr) expr {
	for {
		p, ok := e.(*ParenExpr)
		if !ok {
			return e
		}
		e = p.expression
	}
}

func isSafeTypeofTag(tag string) bool {
	switch tag {
	case "undefined", "boolean", "number", "string", "symbol", "bigint", "function":
		return true
	}
	return false
}

// Identifier collector for collision-free prefix selection.

func (a *analyzer) collectIdentsStmtList(list []stmt) {
	for _, s := range list {
		a.collectIdentsStmt(s)
	}
}

func (a *analyzer) collectIdentsStmt(s stmt) {
	if s == nil {
		return
	}
	switch st := s.(type) {
	case *BlockStmt:
		a.collectIdentsStmtList(st.body)
	case *VarDeclStmt:
		for _, d := range st.declarations {
			a.collectIdentsPattern(d.id)
			a.collectIdentsExpr(d.init)
		}
	case *FuncDecl:
		if st.id != nil {
			a.usedIdents[st.id.name] = true
		}
		for _, p := range st.params {
			a.collectIdentsPattern(p)
		}
		if st.body != nil {
			a.collectIdentsStmtList(st.body.body)
		}
	case *ClassDecl:
		if st.id != nil {
			a.usedIdents[st.id.name] = true
		}
		a.collectIdentsExpr(st.superClass)
		a.collectIdentsClassBody(st.body)
	case *IfStmt:
		a.collectIdentsExpr(st.test)
		a.collectIdentsStmt(st.consequent)
		a.collectIdentsStmt(st.alternate)
	case *ForStmt:
		if vd, ok := st.init.(*VarDeclStmt); ok {
			a.collectIdentsStmt(vd)
		} else if ex, ok := st.init.(expr); ok {
			a.collectIdentsExpr(ex)
		}
		a.collectIdentsExpr(st.test)
		a.collectIdentsExpr(st.update)
		a.collectIdentsStmt(st.body)
	case *ForInStmt:
		if vd, ok := st.left.(*VarDeclStmt); ok {
			a.collectIdentsStmt(vd)
		} else if ex, ok := st.left.(expr); ok {
			a.collectIdentsExpr(ex)
		}
		a.collectIdentsExpr(st.right)
		a.collectIdentsStmt(st.body)
	case *ForOfStmt:
		if vd, ok := st.left.(*VarDeclStmt); ok {
			a.collectIdentsStmt(vd)
		} else if ex, ok := st.left.(expr); ok {
			a.collectIdentsExpr(ex)
		}
		a.collectIdentsExpr(st.right)
		a.collectIdentsStmt(st.body)
	case *WhileStmt:
		a.collectIdentsExpr(st.test)
		a.collectIdentsStmt(st.body)
	case *DoWhileStmt:
		a.collectIdentsStmt(st.body)
		a.collectIdentsExpr(st.test)
	case *SwitchStmt:
		a.collectIdentsExpr(st.discriminant)
		for _, c := range st.cases {
			a.collectIdentsExpr(c.test)
			a.collectIdentsStmtList(c.consequent)
		}
	case *TryStmt:
		if st.block != nil {
			a.collectIdentsStmtList(st.block.body)
		}
		if st.handler != nil {
			a.collectIdentsPattern(st.handler.param)
			a.collectIdentsStmtList(st.handler.body.body)
		}
		if st.finalizer != nil {
			a.collectIdentsStmtList(st.finalizer.body)
		}
	case *WithStmt:
		a.collectIdentsExpr(st.object)
		a.collectIdentsStmt(st.body)
	case *LabeledStmt:
		a.collectIdentsStmt(st.body)
	case *ReturnStmt:
		a.collectIdentsExpr(st.argument)
	case *ThrowStmt:
		a.collectIdentsExpr(st.argument)
	case *ExprStmt:
		a.collectIdentsExpr(st.expression)
	case *ExportDecl:
		a.collectIdentsStmt(st.declaration)
	}
}

func (a *analyzer) collectIdentsClassBody(cb *ClassBody) {
	if cb == nil {
		return
	}
	for _, el := range cb.elements {
		if el.block != nil {
			a.collectIdentsStmtList(el.block.body)
		}
		a.collectIdentsExpr(el.key)
		a.collectIdentsExpr(el.value)
	}
}

func (a *analyzer) collectIdentsPattern(p pattern) {
	if p == nil {
		return
	}
	switch pt := p.(type) {
	case *IdentPattern:
		a.usedIdents[pt.name] = true
	case *ArrayPattern:
		for _, el := range pt.elements {
			a.collectIdentsPattern(el)
		}
	case *ObjectPattern:
		for _, prop := range pt.properties {
			a.collectIdentsExpr(prop.key)
			a.collectIdentsPattern(prop.value)
		}
	case *AssignPattern:
		a.collectIdentsPattern(pt.left)
		a.collectIdentsExpr(pt.right)
	case *RestPattern:
		a.collectIdentsPattern(pt.argument)
	}
}

func (a *analyzer) collectIdentsExpr(e expr) {
	if e == nil {
		return
	}
	switch ex := e.(type) {
	case *IdentExpr:
		a.usedIdents[ex.name] = true
	case *TemplateExpr:
		for _, sub := range ex.expressions {
			a.collectIdentsExpr(sub)
		}
	case *ArrayExpr:
		for _, el := range ex.elements {
			a.collectIdentsExpr(el)
		}
	case *ObjectExpr:
		for _, prop := range ex.properties {
			a.collectIdentsExpr(prop.key)
			a.collectIdentsExpr(prop.value)
		}
	case *FuncExpr:
		if ex.id != nil {
			a.usedIdents[ex.id.name] = true
		}
		for _, p := range ex.params {
			a.collectIdentsPattern(p)
		}
		if ex.body != nil {
			a.collectIdentsStmtList(ex.body.body)
		}
	case *ArrowExpr:
		for _, p := range ex.params {
			a.collectIdentsPattern(p)
		}
		if blk, ok := ex.body.(*BlockStmt); ok {
			a.collectIdentsStmtList(blk.body)
		} else if bodyEx, ok := ex.body.(expr); ok {
			a.collectIdentsExpr(bodyEx)
		}
	case *ClassExpr:
		if ex.id != nil {
			a.usedIdents[ex.id.name] = true
		}
		a.collectIdentsExpr(ex.superClass)
		a.collectIdentsClassBody(ex.body)
	case *ParenExpr:
		a.collectIdentsExpr(ex.expression)
	case *MemberExpr:
		a.collectIdentsExpr(ex.object)
		a.collectIdentsExpr(ex.property)
	case *CallExpr:
		a.collectIdentsExpr(ex.callee)
		for _, arg := range ex.args {
			a.collectIdentsExpr(arg)
		}
	case *TaggedTemplateExpr:
		a.collectIdentsExpr(ex.tag)
		a.collectIdentsExpr(ex.quasi)
	case *UnaryExpr:
		a.collectIdentsExpr(ex.argument)
	case *UpdateExpr:
		a.collectIdentsExpr(ex.argument)
	case *BinaryExpr:
		a.collectIdentsExpr(ex.left)
		a.collectIdentsExpr(ex.right)
	case *AssignExpr:
		if ex2, ok := ex.left.(expr); ok {
			a.collectIdentsExpr(ex2)
		} else if p, ok := ex.left.(pattern); ok {
			a.collectIdentsPattern(p)
		}
		a.collectIdentsExpr(ex.right)
	case *ConditionalExpr:
		a.collectIdentsExpr(ex.test)
		a.collectIdentsExpr(ex.consequent)
		a.collectIdentsExpr(ex.alternate)
	case *SequenceExpr:
		for _, sub := range ex.expressions {
			a.collectIdentsExpr(sub)
		}
	case *YieldExpr:
		a.collectIdentsExpr(ex.argument)
	case *SpreadExpr:
		a.collectIdentsExpr(ex.argument)
	}
}
