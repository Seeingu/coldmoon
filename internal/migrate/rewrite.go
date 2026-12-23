package migrate

import (
	"fmt"
	"strings"
)

type helperKind int

const (
	helperIsNil helperKind = iota
	helperEq
	helperForInKeys
	helperIn
	helperDelete
	helperDeleteOpt
	helperTypeof
	helperSetLength
)

type rewriter struct {
	src           string
	opts          Options
	an            *analyzer
	parser        *parser
	prefix        string
	stats         Stats
	helpersUsed   map[helperKind]bool
	doCounter     int
	out           strings.Builder
	cursor        int
	needsSemiWrap bool
}

func newRewriter(src string, opts Options, an *analyzer, p *parser) *rewriter {
	return &rewriter{
		src:         src,
		opts:        opts,
		an:          an,
		parser:      p,
		prefix:      an.prefix,
		helpersUsed: make(map[helperKind]bool),
	}
}

func (r *rewriter) helperName(h helperKind) string {
	r.helpersUsed[h] = true
	switch h {
	case helperIsNil:
		return r.prefix + "IsNil"
	case helperEq:
		return r.prefix + "Eq"
	case helperForInKeys:
		return r.prefix + "ForInKeys"
	case helperIn:
		return r.prefix + "In"
	case helperDelete:
		return r.prefix + "Delete"
	case helperDeleteOpt:
		return r.prefix + "DeleteOpt"
	case helperTypeof:
		return r.prefix + "Typeof"
	case helperSetLength:
		return r.prefix + "SetLength"
	}
	return ""
}

func (r *rewriter) rewrite(prog *Program) string {
	// Render program body into a temporary buffer so we know which helpers are used.
	var bodyBuf strings.Builder
	savedOut := r.out
	r.out = bodyBuf

	insertPos := r.parser.shebangEnd
	if r.parser.directiveEnd > insertPos {
		insertPos = r.parser.directiveEnd
	}
	r.copyTo(insertPos)
	prologue := r.out.String()
	r.out.Reset()

	// Emit hoisted program-level var declarations after helpers.
	var hoistLine string
	if prog.scope != nil && len(prog.scope.hoistedVars) > 0 {
		r.stats.VarHoisted += len(prog.scope.hoistedVars)
		hoistLine = "let " + strings.Join(prog.scope.hoistedVars, ", ") + ";\n"
	}

	for _, st := range prog.body {
		if st.nodeStart() < insertPos {
			continue
		}
		r.emitStmt(st, false)
	}
	r.copyTo(len(r.src))
	bodyStr := r.out.String()
	r.out = savedOut

	helpersStr := r.renderHelpers()
	var final strings.Builder
	final.WriteString(prologue)
	if helpersStr != "" {
		if len(prologue) > 0 && prologue[len(prologue)-1] != '\n' {
			final.WriteByte('\n')
		}
		final.WriteString(helpersStr)
	}
	if hoistLine != "" {
		if final.Len() > 0 && final.String()[final.Len()-1] != '\n' {
			final.WriteByte('\n')
		}
		final.WriteString(hoistLine)
	}
	final.WriteString(bodyStr)
	return final.String()
}

func (r *rewriter) renderHelpers() string {
	if len(r.helpersUsed) == 0 {
		return ""
	}
	p := r.prefix
	var b strings.Builder
	if r.helpersUsed[helperIsNil] {
		r.stats.HelpersInjected = append(r.stats.HelpersInjected, p+"IsNil")
		fmt.Fprintf(&b, "function %sIsNil(v) { return v === null || v === undefined; }\n", p)
	}
	if r.helpersUsed[helperTypeof] {
		r.stats.HelpersInjected = append(r.stats.HelpersInjected, p+"Typeof")
		fmt.Fprintf(&b, "function %sTypeof(t) { return t === \"null\" ? \"object\" : t; }\n", p)
	}
	if r.helpersUsed[helperEq] {
		r.stats.HelpersInjected = append(r.stats.HelpersInjected, p+"Eq")
		fmt.Fprintf(&b, "function %sToPrim(v) {\n", p)
		fmt.Fprintf(&b, "  if (v === null || v === undefined) return v;\n")
		fmt.Fprintf(&b, "  const t = typeof v;\n")
		fmt.Fprintf(&b, "  if (t !== \"object\" && t !== \"function\") return v;\n")
		fmt.Fprintf(&b, "  const ex = v[Symbol.toPrimitive];\n")
		fmt.Fprintf(&b, "  if (ex !== undefined && ex !== null) {\n")
		fmt.Fprintf(&b, "    const res = ex.call(v, \"default\");\n")
		fmt.Fprintf(&b, "    if (res === null || res === undefined || (typeof res !== \"object\" && typeof res !== \"function\")) return res;\n")
		fmt.Fprintf(&b, "    throw new TypeError(\"Cannot convert object to primitive value\");\n")
		fmt.Fprintf(&b, "  }\n")
		fmt.Fprintf(&b, "  for (const m of [\"valueOf\", \"toString\"]) {\n")
		fmt.Fprintf(&b, "    const fn = v[m];\n")
		fmt.Fprintf(&b, "    if (typeof fn === \"function\") {\n")
		fmt.Fprintf(&b, "      const res = fn.call(v);\n")
		fmt.Fprintf(&b, "      if (res === null || res === undefined || (typeof res !== \"object\" && typeof res !== \"function\")) return res;\n")
		fmt.Fprintf(&b, "    }\n")
		fmt.Fprintf(&b, "  }\n")
		fmt.Fprintf(&b, "  throw new TypeError(\"Cannot convert object to primitive value\");\n")
		fmt.Fprintf(&b, "}\n")
		fmt.Fprintf(&b, "function %sEq(a, b) {\n", p)
		fmt.Fprintf(&b, "  if (a === b) return true;\n")
		fmt.Fprintf(&b, "  if (a === null || a === undefined) return b === null || b === undefined;\n")
		fmt.Fprintf(&b, "  if (b === null || b === undefined) return false;\n")
		fmt.Fprintf(&b, "  let ta = typeof a, tb = typeof b;\n")
		fmt.Fprintf(&b, "  if (ta === tb) return false;\n")
		fmt.Fprintf(&b, "  if (ta === \"boolean\") { a = Number(a); ta = \"number\"; }\n")
		fmt.Fprintf(&b, "  if (tb === \"boolean\") { b = Number(b); tb = \"number\"; }\n")
		fmt.Fprintf(&b, "  if (ta === tb) return a === b;\n")
		fmt.Fprintf(&b, "  if (ta === \"number\" && tb === \"string\") return a === Number(b);\n")
		fmt.Fprintf(&b, "  if (ta === \"string\" && tb === \"number\") return Number(a) === b;\n")
		fmt.Fprintf(&b, "  if (ta === \"bigint\" && tb === \"string\") { try { return a === BigInt(b); } catch { return false; } }\n")
		fmt.Fprintf(&b, "  if (ta === \"string\" && tb === \"bigint\") { try { return BigInt(a) === b; } catch { return false; } }\n")
		fmt.Fprintf(&b, "  if ((ta === \"object\" || ta === \"function\") && tb !== \"object\" && tb !== \"function\") return %sEq(%sToPrim(a), b);\n", p, p)
		fmt.Fprintf(&b, "  if ((tb === \"object\" || tb === \"function\") && ta !== \"object\" && ta !== \"function\") return %sEq(a, %sToPrim(b));\n", p, p)
		fmt.Fprintf(&b, "  if (ta === \"bigint\" && tb === \"number\") { if (!Number.isFinite(b) || !Number.isInteger(b)) return false; return a === BigInt(b); }\n")
		fmt.Fprintf(&b, "  if (ta === \"number\" && tb === \"bigint\") { if (!Number.isFinite(a) || !Number.isInteger(a)) return false; return BigInt(a) === b; }\n")
		fmt.Fprintf(&b, "  return false;\n")
		fmt.Fprintf(&b, "}\n")
	}
	if r.helpersUsed[helperForInKeys] {
		r.stats.HelpersInjected = append(r.stats.HelpersInjected, p+"ForInKeys")
		fmt.Fprintf(&b, "function %sForInKeys(o) {\n", p)
		fmt.Fprintf(&b, "  if (o === null || o === undefined) return [];\n")
		fmt.Fprintf(&b, "  const seen = new Set();\n")
		fmt.Fprintf(&b, "  const out = [];\n")
		fmt.Fprintf(&b, "  let cur = Object(o);\n")
		fmt.Fprintf(&b, "  while (cur !== null) {\n")
		fmt.Fprintf(&b, "    for (const k of Object.getOwnPropertyNames(cur)) {\n")
		fmt.Fprintf(&b, "      if (!seen.has(k)) {\n")
		fmt.Fprintf(&b, "        seen.add(k);\n")
		fmt.Fprintf(&b, "        if (Object.prototype.propertyIsEnumerable.call(cur, k)) out.push(k);\n")
		fmt.Fprintf(&b, "      }\n")
		fmt.Fprintf(&b, "    }\n")
		fmt.Fprintf(&b, "    cur = Object.getPrototypeOf(cur);\n")
		fmt.Fprintf(&b, "  }\n")
		fmt.Fprintf(&b, "  return out;\n")
		fmt.Fprintf(&b, "}\n")
	}
	if r.helpersUsed[helperIn] {
		r.stats.HelpersInjected = append(r.stats.HelpersInjected, p+"In")
		fmt.Fprintf(&b, "function %sIn(k, o) { return Reflect.has(o, k); }\n", p)
	}
	if r.helpersUsed[helperDelete] {
		r.stats.HelpersInjected = append(r.stats.HelpersInjected, p+"Delete")
		fmt.Fprintf(&b, "function %sDelete(o, k) {\n", p)
		fmt.Fprintf(&b, "  if (o === null || o === undefined) throw new TypeError(\"Cannot convert undefined or null to object\");\n")
		fmt.Fprintf(&b, "  const t = typeof o;\n")
		fmt.Fprintf(&b, "  if (t !== \"object\" && t !== \"function\") return true;\n")
		fmt.Fprintf(&b, "  return Reflect.deleteProperty(o, k);\n")
		fmt.Fprintf(&b, "}\n")
	}
	if r.helpersUsed[helperDeleteOpt] {
		r.stats.HelpersInjected = append(r.stats.HelpersInjected, p+"DeleteOpt")
		fmt.Fprintf(&b, "function %sDeleteOpt(o, k) {\n", p)
		fmt.Fprintf(&b, "  if (o === null || o === undefined) return true;\n")
		fmt.Fprintf(&b, "  return %sDelete(o, k);\n", p)
		fmt.Fprintf(&b, "}\n")
	}
	if r.helpersUsed[helperSetLength] {
		r.stats.HelpersInjected = append(r.stats.HelpersInjected, p+"SetLength")
		fmt.Fprintf(&b, "function %sSetLength(fn, n) {\n", p)
		fmt.Fprintf(&b, "  Object.defineProperty(fn, \"length\", { value: n, configurable: true });\n")
		fmt.Fprintf(&b, "  return fn;\n")
		fmt.Fprintf(&b, "}\n")
	}
	return b.String()
}

func (r *rewriter) copyTo(pos int) {
	if pos > r.cursor {
		if pos > len(r.src) {
			pos = len(r.src)
		}
		r.out.WriteString(r.src[r.cursor:pos])
		r.cursor = pos
	}
}

func (r *rewriter) renderNodeToString(fn func()) string {
	savedOut := r.out
	savedCursor := r.cursor
	var buf strings.Builder
	r.out = buf
	fn()
	result := r.out.String()
	r.out = savedOut
	r.cursor = savedCursor
	return result
}

func (r *rewriter) emitExprStr(e expr) string {
	return r.renderNodeToString(func() {
		r.cursor = e.nodeStart()
		r.emitExpr(e)
		r.copyTo(e.nodeEnd())
	})
}

func (r *rewriter) emitStmtStr(s stmt, soleBody bool) string {
	return r.renderNodeToString(func() {
		r.cursor = s.nodeStart()
		r.emitStmt(s, soleBody)
		r.copyTo(s.nodeEnd())
	})
}

func (r *rewriter) emitPatternStr(p pattern) string {
	return r.renderNodeToString(func() {
		r.cursor = p.nodeStart()
		r.emitPattern(p)
		r.copyTo(p.nodeEnd())
	})
}

func (r *rewriter) emitStmt(s stmt, soleBody bool) {
	if s == nil {
		return
	}
	switch st := s.(type) {
	case *BlockStmt:
		for _, inner := range st.body {
			r.emitStmt(inner, false)
		}
	case *VarDeclStmt:
		r.emitVarDeclStmt(st, soleBody, false)
	case *FuncDecl:
		r.emitFunction(st.params, st.paramsStart, st.paramsEnd, st.body, st.fnInfo, st.scope, st.id, st.start, st.end, true, false)
	case *ClassDecl:
		if st.superClass != nil {
			r.emitExpr(st.superClass)
		}
		r.emitClassBody(st.body)
	case *IfStmt:
		r.emitExpr(st.test)
		r.emitStmt(st.consequent, true)
		if st.alternate != nil {
			r.emitStmt(st.alternate, true)
		}
	case *ForStmt:
		if st.init != nil {
			if vd, ok := st.init.(*VarDeclStmt); ok {
				r.emitVarDeclStmt(vd, false, true)
			} else if ex, ok := st.init.(expr); ok {
				r.emitExpr(ex)
			}
		}
		if st.test != nil {
			r.emitExpr(st.test)
		}
		if st.update != nil {
			r.emitExpr(st.update)
		}
		r.emitStmt(st.body, true)
	case *ForInStmt:
		r.stats.ForInLoops++
		r.copyTo(st.start)
		var leftStr string
		if vd, ok := st.left.(*VarDeclStmt); ok {
			if vd.kind == "var" {
				r.stats.VarDeclarations++
				if st.hoistVar {
					leftStr = r.emitPatternStr(vd.declarations[0].id)
				} else {
					leftStr = "let " + r.emitPatternStr(vd.declarations[0].id)
				}
			} else {
				leftStr = vd.kind + " " + r.emitPatternStr(vd.declarations[0].id)
			}
		} else if ex, ok := st.left.(expr); ok {
			leftStr = r.emitExprStr(ex)
		}
		rightStr := r.emitExprStr(st.right)
		bodyStr := r.emitStmtStr(st.body, true)
		fmt.Fprintf(&r.out, "for (%s of %s(%s)) %s", leftStr, r.helperName(helperForInKeys), rightStr, bodyStr)
		r.cursor = st.end
	case *ForOfStmt:
		if vd, ok := st.left.(*VarDeclStmt); ok {
			r.emitVarDeclStmt(vd, false, true)
		} else if ex, ok := st.left.(expr); ok {
			r.emitExpr(ex)
		}
		r.emitExpr(st.right)
		r.emitStmt(st.body, true)
	case *WhileStmt:
		r.emitExpr(st.test)
		r.emitStmt(st.body, true)
	case *DoWhileStmt:
		r.stats.DoWhileLoops++
		r.copyTo(st.start)
		flag := fmt.Sprintf("%sDo%d", r.prefix, r.doCounter)
		r.doCounter++
		bodyStr := r.emitStmtStr(st.body, true)
		testStr := r.emitExprStr(st.test)
		fmt.Fprintf(&r.out, "for (let %s = true; %s || (%s); %s = false) %s", flag, flag, testStr, flag, bodyStr)
		r.cursor = st.end
	case *SwitchStmt:
		r.emitExpr(st.discriminant)
		for _, c := range st.cases {
			if c.test != nil {
				r.emitExpr(c.test)
			}
			for _, inner := range c.consequent {
				r.emitStmt(inner, false)
			}
		}
	case *TryStmt:
		r.emitStmt(st.block, false)
		if st.handler != nil {
			if st.handler.param != nil {
				r.emitPattern(st.handler.param)
			}
			r.emitStmt(st.handler.body, false)
		}
		if st.finalizer != nil {
			r.emitStmt(st.finalizer, false)
		}
	case *WithStmt:
		r.emitExpr(st.object)
		r.emitStmt(st.body, true)
	case *LabeledStmt:
		r.emitStmt(st.body, true)
	case *ReturnStmt:
		if st.argument != nil {
			r.emitExpr(st.argument)
		}
	case *ThrowStmt:
		r.emitExpr(st.argument)
	case *DebuggerStmt:
		r.stats.DebuggerStatements++
		r.copyTo(st.start)
		if soleBody {
			r.out.WriteString("; /* debugger */")
		} else {
			r.out.WriteString("/* debugger */")
		}
		r.cursor = st.end
	case *ExprStmt:
		r.emitExpr(st.expression)
	case *ExportDecl:
		if st.declaration != nil {
			r.emitStmt(st.declaration, false)
		}
	}
}

func (r *rewriter) emitVarDeclStmt(vd *VarDeclStmt, soleBody, forInit bool) {
	if vd.kind != "var" {
		for _, d := range vd.declarations {
			r.emitPattern(d.id)
			if d.init != nil {
				r.emitExpr(d.init)
			}
		}
		return
	}
	r.stats.VarDeclarations++
	if !vd.hoistAll {
		r.copyTo(vd.start)
		r.out.WriteString("let")
		r.cursor = vd.kindEnd
		for _, d := range vd.declarations {
			r.emitPattern(d.id)
			if d.init != nil {
				r.emitExpr(d.init)
			}
		}
		return
	}

	// Hoisted var declaration: lower initialized declarators to assignments.
	r.copyTo(vd.start)
	var assigns []string
	for _, d := range vd.declarations {
		if d.init == nil {
			continue
		}
		patStr := r.emitPatternStr(d.id)
		initStr := r.emitExprStr(d.init)
		if _, isObj := d.id.(*ObjectPattern); isObj {
			assigns = append(assigns, "("+patStr+" = "+initStr+")")
		} else {
			assigns = append(assigns, patStr+" = "+initStr)
		}
	}
	if len(assigns) == 0 {
		if forInit {
			// Empty initializer inside for(; ...).
		} else if soleBody {
			r.out.WriteByte(';')
		} else if vd.end > vd.start && r.src[vd.end-1] == ';' {
			r.out.WriteByte(';')
		}
	} else {
		r.out.WriteString(strings.Join(assigns, ", "))
		if !forInit && vd.end > vd.start && r.src[vd.end-1] == ';' {
			r.out.WriteByte(';')
		}
	}
	r.cursor = vd.end
}

func (r *rewriter) emitFunction(
	params []pattern,
	paramsStart, paramsEnd int,
	body *BlockStmt,
	fi *funcInfo,
	sc *scopeInfo,
	id *IdentExpr,
	fnStart, fnEnd int,
	isDecl, isMethod bool,
) {
	needArgs := fi != nil && fi.usesArguments
	needLen := needArgs && fi.expectedLength > 0 && !isMethod
	if needArgs {
		r.stats.ArgumentsFunctions++
	}
	if fi != nil && fi.hasDupParams {
		r.stats.DuplicateParams += len(fi.dupRenames)
	}

	wrapExprLen := needLen && !isDecl
	if wrapExprLen {
		r.copyTo(fnStart)
		fmt.Fprintf(&r.out, "%s(", r.helperName(helperSetLength))
	}

	argsName := r.prefix + "Args"
	var preamble []string

	if needArgs {
		r.copyTo(paramsStart)
		fmt.Fprintf(&r.out, "(...%s)", argsName)
		r.cursor = paramsEnd
		if len(params) > 0 {
			var pStrs []string
			for _, p := range params {
				pStrs = append(pStrs, r.emitPatternStr(p))
			}
			preamble = append(preamble, "let ["+strings.Join(pStrs, ", ")+"] = "+argsName+";")
		}
	} else {
		for _, p := range params {
			r.emitPattern(p)
		}
	}

	if sc != nil && len(sc.hoistedVars) > 0 {
		r.stats.VarHoisted += len(sc.hoistedVars)
		preamble = append(preamble, "let "+strings.Join(sc.hoistedVars, ", ")+";")
	}

	if body != nil {
		// Insert preamble right after the opening '{'.
		openBrace := body.start + 1
		r.copyTo(openBrace)
		if len(preamble) > 0 {
			r.out.WriteByte(' ')
			r.out.WriteString(strings.Join(preamble, " "))
			r.out.WriteByte(' ')
		}
		for _, inner := range body.body {
			r.emitStmt(inner, false)
		}
		r.copyTo(body.end)
	}

	if wrapExprLen {
		fmt.Fprintf(&r.out, ", %d)", fi.expectedLength)
	} else if needLen && isDecl && id != nil {
		fmt.Fprintf(&r.out, "\n%s(%s, %d);", r.helperName(helperSetLength), id.name, fi.expectedLength)
	}
}

func (r *rewriter) emitClassBody(cb *ClassBody) {
	if cb == nil {
		return
	}
	for _, el := range cb.elements {
		if el.isBlock && el.block != nil {
			r.emitStmt(el.block, false)
			continue
		}
		if el.isComputed && el.key != nil {
			r.emitExpr(el.key)
		}
		if el.value != nil {
			r.emitExpr(el.value)
		}
	}
}

func (r *rewriter) emitPattern(p pattern) {
	if p == nil {
		return
	}
	switch pt := p.(type) {
	case *IdentPattern:
		if pt.renameTo != "" {
			r.copyTo(pt.start)
			r.out.WriteString(pt.renameTo)
			r.cursor = pt.end
		}
	case *ArrayPattern:
		for _, el := range pt.elements {
			r.emitPattern(el)
		}
	case *ObjectPattern:
		for _, prop := range pt.properties {
			if prop.isComputed && prop.key != nil {
				r.emitExpr(prop.key)
			}
			r.emitPattern(prop.value)
		}
	case *AssignPattern:
		r.emitPattern(pt.left)
		r.emitExpr(pt.right)
	case *RestPattern:
		r.emitPattern(pt.argument)
	}
}

func (r *rewriter) emitExpr(e expr) {
	if e == nil {
		return
	}
	switch ex := e.(type) {
	case *IdentExpr:
		if ex.renameTo != "" {
			r.copyTo(ex.start)
			r.out.WriteString(ex.renameTo)
			r.cursor = ex.end
		}
	case *LiteralExpr:
		if ex.normalized != "" {
			r.copyTo(ex.start)
			r.out.WriteString(ex.normalized)
			r.cursor = ex.end
			if ex.octalLiteral {
				r.stats.OctalLiterals++
			}
			if ex.octalEscapeCount > 0 {
				r.stats.OctalStringEscapes += ex.octalEscapeCount
			}
		}
	case *TemplateExpr:
		for _, sub := range ex.expressions {
			r.emitExpr(sub)
		}
	case *ArrayExpr:
		for _, el := range ex.elements {
			if el != nil {
				r.emitExpr(el)
			}
		}
	case *ObjectExpr:
		if !ex.hasProto {
			for _, prop := range ex.properties {
				if prop.isSpread {
					r.emitExpr(prop.value)
					continue
				}
				if prop.isComputed && prop.key != nil {
					r.emitExpr(prop.key)
				}
				r.emitExpr(prop.value)
			}
			return
		}
		r.stats.ProtoLiterals++
		r.copyTo(ex.start)
		var protoExpr string
		var rest []string
		for _, prop := range ex.properties {
			if prop.isProto {
				protoExpr = r.emitExprStr(prop.value)
				continue
			}
			rest = append(rest, r.renderNodeToString(func() {
				r.cursor = prop.start
				if prop.isSpread {
					r.emitExpr(prop.value)
				} else {
					if prop.isComputed && prop.key != nil {
						r.emitExpr(prop.key)
					}
					r.emitExpr(prop.value)
				}
				r.copyTo(prop.end)
			}))
		}
		fmt.Fprintf(&r.out, "Object.setPrototypeOf({ %s }, %s)", strings.Join(rest, ", "), protoExpr)
		r.cursor = ex.end
	case *FuncExpr:
		r.emitFunction(ex.params, ex.paramsStart, ex.paramsEnd, ex.body, ex.fnInfo, ex.scope, ex.id, ex.start, ex.end, false, ex.isMethod)
	case *ArrowExpr:
		for _, p := range ex.params {
			r.emitPattern(p)
		}
		if blk, ok := ex.body.(*BlockStmt); ok {
			r.emitStmt(blk, false)
		} else if bodyEx, ok := ex.body.(expr); ok {
			r.emitExpr(bodyEx)
		}
	case *ClassExpr:
		if ex.superClass != nil {
			r.emitExpr(ex.superClass)
		}
		r.emitClassBody(ex.body)
	case *ParenExpr:
		r.emitExpr(ex.expression)
	case *MemberExpr:
		r.emitExpr(ex.object)
		if ex.computed {
			r.emitExpr(ex.property)
		}
	case *CallExpr:
		if ex.replaceWith != "" {
			r.stats.FunctionReturnThis++
			r.copyTo(ex.start)
			r.out.WriteString(ex.replaceWith)
			r.cursor = ex.end
			return
		}
		r.emitExpr(ex.callee)
		for _, arg := range ex.args {
			r.emitExpr(arg)
		}
	case *TaggedTemplateExpr:
		r.emitExpr(ex.tag)
		r.emitExpr(ex.quasi)
	case *UnaryExpr:
		r.emitUnary(ex)
	case *UpdateExpr:
		r.emitExpr(ex.argument)
	case *BinaryExpr:
		r.emitBinary(ex)
	case *AssignExpr:
		if ex2, ok := ex.left.(expr); ok {
			r.emitExpr(ex2)
		} else if p, ok := ex.left.(pattern); ok {
			r.emitPattern(p)
		}
		r.emitExpr(ex.right)
	case *ConditionalExpr:
		r.emitExpr(ex.test)
		r.emitExpr(ex.consequent)
		r.emitExpr(ex.alternate)
	case *SequenceExpr:
		for _, sub := range ex.expressions {
			r.emitExpr(sub)
		}
	case *YieldExpr:
		if ex.argument != nil {
			r.emitExpr(ex.argument)
		}
	case *SpreadExpr:
		r.emitExpr(ex.argument)
	}
}

func (r *rewriter) emitUnary(ex *UnaryExpr) {
	switch ex.operator {
	case "void":
		r.stats.VoidOperators++
		r.copyTo(ex.start)
		inner := unwrapParens(ex.argument)
		if isSimplePureExpr(inner) {
			r.out.WriteString("undefined")
		} else {
			argStr := r.emitExprStr(ex.argument)
			fmt.Fprintf(&r.out, "((%s), undefined)", argStr)
		}
		r.cursor = ex.end
	case "delete":
		r.stats.DeleteOperators++
		r.copyTo(ex.start)
		inner := unwrapParens(ex.argument)
		if mem, ok := inner.(*MemberExpr); ok {
			objStr := r.emitExprStr(mem.object)
			var keyStr string
			if mem.computed {
				keyStr = r.emitExprStr(mem.property)
			} else if id, ok := mem.property.(*IdentExpr); ok {
				keyStr = strconvQuotePropName(id.name)
			}
			helper := helperDelete
			if mem.optional {
				helper = helperDeleteOpt
			}
			fmt.Fprintf(&r.out, "%s(%s, %s)", r.helperName(helper), objStr, keyStr)
		} else if _, ok := inner.(*IdentExpr); ok {
			r.out.WriteString("false")
		} else {
			argStr := r.emitExprStr(ex.argument)
			fmt.Fprintf(&r.out, "((%s), true)", argStr)
		}
		r.cursor = ex.end
	case "typeof":
		if r.opts.TypeofNull == TypeofNullCompat && !ex.skipCompat {
			r.stats.TypeofCompat++
			r.copyTo(ex.start)
			argStr := r.emitExprStr(ex.argument)
			fmt.Fprintf(&r.out, "%s(typeof %s)", r.helperName(helperTypeof), argStr)
			r.cursor = ex.end
			return
		}
		r.emitExpr(ex.argument)
	default:
		r.emitExpr(ex.argument)
	}
}

func (r *rewriter) emitBinary(ex *BinaryExpr) {
	switch ex.operator {
	case "in":
		r.stats.InOperators++
		r.copyTo(ex.start)
		leftStr := r.emitExprStr(ex.left)
		rightStr := r.emitExprStr(ex.right)
		if isPureOperand(ex.left) && isPureOperand(ex.right) {
			fmt.Fprintf(&r.out, "Reflect.has(%s, %s)", rightStr, leftStr)
		} else {
			fmt.Fprintf(&r.out, "%s(%s, %s)", r.helperName(helperIn), leftStr, rightStr)
		}
		r.cursor = ex.end
	case "==", "!=":
		neg := ex.operator == "!="
		// Specialization 1: x == null / null == x / x == undefined / undefined == x
		if other, ok := matchNilComparison(ex.left, ex.right, !r.an.undefinedMut); ok {
			r.stats.LooseEqualitySpecialized++
			r.copyTo(ex.start)
			otherStr := r.emitExprStr(other)
			if _, isID := unwrapParens(other).(*IdentExpr); isID {
				if neg {
					fmt.Fprintf(&r.out, "(%s !== null && %s !== undefined)", otherStr, otherStr)
				} else {
					fmt.Fprintf(&r.out, "(%s === null || %s === undefined)", otherStr, otherStr)
				}
			} else {
				if neg {
					fmt.Fprintf(&r.out, "!%s(%s)", r.helperName(helperIsNil), otherStr)
				} else {
					fmt.Fprintf(&r.out, "%s(%s)", r.helperName(helperIsNil), otherStr)
				}
			}
			r.cursor = ex.end
			return
		}
		// Specialization 2: typeof x == 'tag' / 'tag' == typeof x
		if u, tag, isSafe, ok := matchTypeofComparison(ex.left, ex.right); ok {
			r.stats.LooseEqualitySpecialized++
			r.copyTo(ex.start)
			argStr := r.emitExprStr(u.argument)
			op := "==="
			if neg {
				op = "!=="
			}
			if r.opts.TypeofNull == TypeofNullCompat && !isSafe {
				r.stats.TypeofCompat++
				fmt.Fprintf(&r.out, "%s(typeof %s) %s %s", r.helperName(helperTypeof), argStr, op, tag)
			} else {
				fmt.Fprintf(&r.out, "typeof %s %s %s", argStr, op, tag)
			}
			r.cursor = ex.end
			return
		}
		r.stats.LooseEquality++
		if r.opts.LooseEquality == LooseEqualityStrict {
			r.emitExpr(ex.left)
			r.copyTo(ex.opStart)
			if neg {
				r.out.WriteString("!==")
			} else {
				r.out.WriteString("===")
			}
			r.cursor = ex.opEnd
			r.emitExpr(ex.right)
			return
		}
		r.copyTo(ex.start)
		leftStr := r.emitExprStr(ex.left)
		rightStr := r.emitExprStr(ex.right)
		if neg {
			fmt.Fprintf(&r.out, "(!%s(%s, %s))", r.helperName(helperEq), leftStr, rightStr)
		} else {
			fmt.Fprintf(&r.out, "%s(%s, %s)", r.helperName(helperEq), leftStr, rightStr)
		}
		r.cursor = ex.end
	default:
		r.emitExpr(ex.left)
		r.emitExpr(ex.right)
	}
}

func matchNilComparison(left, right expr, allowUndef bool) (expr, bool) {
	if isNullOrUndef(right, allowUndef) {
		return left, true
	}
	if isNullOrUndef(left, allowUndef) {
		return right, true
	}
	return nil, false
}

func isNullOrUndef(e expr, allowUndef bool) bool {
	e = unwrapParens(e)
	if lit, ok := e.(*LiteralExpr); ok && lit.kind == litNull {
		return true
	}
	if allowUndef {
		if id, ok := e.(*IdentExpr); ok && id.name == "undefined" {
			return true
		}
	}
	return false
}

func matchTypeofComparison(left, right expr) (*UnaryExpr, string, bool, bool) {
	if u, ok := unwrapParens(left).(*UnaryExpr); ok && u.operator == "typeof" {
		if lit, ok := unwrapParens(right).(*LiteralExpr); ok && lit.kind == litString {
			if s, ok := unquoteSimpleString(lit.raw); ok {
				return u, lit.raw, isSafeTypeofTag(s), true
			}
		}
	}
	if u, ok := unwrapParens(right).(*UnaryExpr); ok && u.operator == "typeof" {
		if lit, ok := unwrapParens(left).(*LiteralExpr); ok && lit.kind == litString {
			if s, ok := unquoteSimpleString(lit.raw); ok {
				return u, lit.raw, isSafeTypeofTag(s), true
			}
		}
	}
	return nil, "", false, false
}

func isPureOperand(e expr) bool {
	switch ex := unwrapParens(e).(type) {
	case *IdentExpr, *LiteralExpr:
		return true
	case *MemberExpr:
		return !ex.computed && !ex.optional && isPureOperand(ex.object)
	}
	return false
}

func isSimplePureExpr(e expr) bool {
	switch ex := e.(type) {
	case *LiteralExpr:
		return true
	case *IdentExpr:
		return ex.name == "undefined"
	}
	return false
}
