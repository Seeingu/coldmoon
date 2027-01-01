package coldmoon

import (
	"errors"
	"fmt"
	"math/big"
)

// errUnsupportedAST signals that a function or script uses syntax not yet
// handled by the experimental bytecode compiler, allowing transparent fallback
// to EngineAST.
var errUnsupportedAST = errors.New("unsupported AST node for bytecode compiler")

type compileLocal struct {
	name     string
	slot     int
	mutable  bool
	captured bool
	depth    int
	isParam  bool
}

type compileLoop struct {
	labels         []string
	breakJumps     []int
	continueJumps  []int
	continueTarget int // -1 if patched later (e.g. for/while)
	isSwitch       bool
	tryDepth       int
	forLetCells    []int // slots requiring OpCloneCell before continue
	iterSlot       int   // >= 0 for for...of loops requiring OpForOfClose on early exit
}

func (l *compileLoop) hasLabel(label string) bool {
	for _, s := range l.labels {
		if s == label {
			return true
		}
	}
	return false
}

type compileScope struct {
	parent    *compileScope
	fn        *BytecodeFunc
	locals    []*compileLocal
	upvalues  []UpvalueDesc
	upvalMap  map[string]int
	depth     int
	loops     []*compileLoop
	isScript  bool
	hasError  error
	stackCurr int
	stackMax  int
}

func newCompileScope(parent *compileScope, name, sourceText string, isScript bool) *compileScope {
	bf := &BytecodeFunc{
		Name:       name,
		SourceText: sourceText,
		IsScript:   isScript,
	}
	return &compileScope{
		parent:   parent,
		fn:       bf,
		upvalMap: make(map[string]int),
		isScript: isScript,
	}
}

func (c *compileScope) emit(op OpCode, a, b int32) int {
	pc := len(c.fn.Code)
	c.fn.Code = append(c.fn.Code, Instruction{Op: op, A: a, B: b})
	c.adjustStack(op, a, b)
	return pc
}

func (c *compileScope) adjustStack(op OpCode, a, b int32) {
	delta := 0
	switch op {
	case OpConst, OpUndefined, OpNull, OpTrue, OpFalse, OpThis, OpDup,
		OpGetLocal, OpGetCell, OpGetUpvalue, OpGetFree, OpTypeofFree,
		OpClosure, OpForOfInit:
		delta = 1
	case OpPop, OpSetLocal, OpInitLocal, OpSetCell, OpInitCell, OpSetUpvalue, OpSetFree,
		OpJumpIfFalse, OpJumpIfTrue, OpJumpIfNullish, OpJumpIfNotNullish, OpReturn, OpThrow:
		delta = -1
	case OpAdd, OpSub, OpMul, OpDiv, OpMod, OpExp, OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr,
		OpStrictEq, OpStrictNeq, OpLt, OpLte, OpGt, OpGte, OpInstanceof, OpGetIndex:
		delta = -1
	case OpSetProp:
		delta = -1
	case OpInitProp:
		delta = -2
	case OpSetIndex:
		delta = -2
	case OpNewArray:
		delta = 1 - int(a)
	case OpNewObject:
		delta = 1
	case OpCall:
		delta = -int(a) // pops callee + a args, pushes 1 result
	case OpCallMethod:
		delta = -1 - int(a) // pops obj + method + a args, pushes 1 result
	case OpNew:
		delta = -int(a)
	case OpForOfNext:
		delta = 1
	}
	c.stackCurr += delta
	if c.stackCurr < 0 {
		c.stackCurr = 0
	}
	if c.stackCurr > c.stackMax {
		c.stackMax = c.stackCurr
	}
}

func (c *compileScope) emitJump(op OpCode) int {
	return c.emit(op, 0, 0)
}

func (c *compileScope) patchJump(pc int) {
	c.fn.Code[pc].A = int32(len(c.fn.Code))
}

func (c *compileScope) patchJumpTo(pc, target int) {
	c.fn.Code[pc].A = int32(target)
}

func (c *compileScope) addConst(v Value) int32 {
	// Reuse identical primitive constants for cleaner bytecode & IR folding.
	for i, existing := range c.fn.Constants {
		if existing == v {
			return int32(i)
		}
		if n1, ok := existing.(*NumberValue); ok {
			if n2, ok := v.(*NumberValue); ok && n1.Data == n2.Data && !(n1.Data == 0 && (1/n1.Data) != (1/n2.Data)) {
				return int32(i)
			}
		}
		if s1, ok := existing.(*StringValue); ok {
			if s2, ok := v.(*StringValue); ok && s1.Data == s2.Data {
				return int32(i)
			}
		}
	}
	idx := len(c.fn.Constants)
	c.fn.Constants = append(c.fn.Constants, v)
	return int32(idx)
}

func (c *compileScope) addPropKey(name string) int32 {
	for i, k := range c.fn.PropKeys {
		if k.Value == name {
			return int32(i)
		}
	}
	idx := len(c.fn.PropKeys)
	c.fn.PropKeys = append(c.fn.PropKeys, NewStringPropertyKey(name))
	return int32(idx)
}

func (c *compileScope) addName(name string) int32 {
	for i, n := range c.fn.Names {
		if n == name {
			return int32(i)
		}
	}
	idx := len(c.fn.Names)
	c.fn.Names = append(c.fn.Names, name)
	return int32(idx)
}

func (c *compileScope) declareLocal(name string, mutable bool, isParam bool) *compileLocal {
	slot := len(c.locals)
	loc := &compileLocal{
		name:    name,
		slot:    slot,
		mutable: mutable,
		depth:   c.depth,
		isParam: isParam,
	}
	c.locals = append(c.locals, loc)
	return loc
}

func (c *compileScope) resolveLocal(name string) *compileLocal {
	for i := len(c.locals) - 1; i >= 0; i-- {
		if c.locals[i].name == name {
			return c.locals[i]
		}
	}
	return nil
}

func (c *compileScope) resolveUpvalue(name string) (int, bool, bool) {
	if c.parent == nil {
		return 0, false, false
	}
	if idx, ok := c.upvalMap[name]; ok {
		return idx, c.upvalues[idx].Mutable, true
	}
	if loc := c.parent.resolveLocal(name); loc != nil {
		loc.captured = true
		idx := len(c.upvalues)
		c.upvalues = append(c.upvalues, UpvalueDesc{
			IsLocal: true,
			Index:   loc.slot,
			Name:    name,
			Mutable: loc.mutable,
		})
		c.upvalMap[name] = idx
		return idx, loc.mutable, true
	}
	if outerIdx, mutable, ok := c.parent.resolveUpvalue(name); ok {
		idx := len(c.upvalues)
		c.upvalues = append(c.upvalues, UpvalueDesc{
			IsLocal: false,
			Index:   outerIdx,
			Name:    name,
			Mutable: mutable,
		})
		c.upvalMap[name] = idx
		return idx, mutable, true
	}
	return 0, false, false
}

func (c *compileScope) finalize() *BytecodeFunc {
	bf := c.fn
	bf.NumLocals = len(c.locals)
	bf.MaxStack = c.stackMax + 4
	bf.Upvalues = c.upvalues
	bf.LocalMutable = make([]bool, len(c.locals))
	bf.LocalCaptured = make([]bool, len(c.locals))
	bf.LocalNames = make([]string, len(c.locals))
	for i, l := range c.locals {
		bf.LocalMutable[i] = l.mutable
		bf.LocalCaptured[i] = l.captured
		bf.LocalNames[i] = l.name
		if l.captured {
			bf.HasCapturedLocals = true
		}
	}
	// If any local was marked captured after emission, patch Local <-> Cell opcodes!
	if bf.HasCapturedLocals {
		for i := range bf.Code {
			op := bf.Code[i].Op
			slot := int(bf.Code[i].A)
			if slot < 0 || slot >= len(bf.LocalCaptured) || !bf.LocalCaptured[slot] {
				continue
			}
			switch op {
			case OpGetLocal:
				bf.Code[i].Op = OpGetCell
			case OpSetLocal:
				bf.Code[i].Op = OpSetCell
			case OpInitLocal:
				bf.Code[i].Op = OpInitCell
			case OpIncLocal, OpDecLocal:
				// Handled lazily in executor by inspecting LocalCaptured? Keep simple:
				// vm_exec checks bf.LocalCaptured[slot] for IncLocal/DecLocal too.
			}
		}
	}
	for pc, ins := range bf.Code {
		switch ins.Op {
		case OpJump, OpJumpIfFalse, OpJumpIfTrue, OpJumpIfNullish, OpJumpIfNotNullish:
			if int(ins.A) < pc {
				bf.HasLoopOrCall = true
			}
		case OpGetFree:
			if bf.Name != "" && int(ins.A) >= 0 && int(ins.A) < len(bf.Names) && bf.Names[ins.A] == bf.Name {
				bf.HasLoopOrCall = true
			}
		case OpGetUpvalue:
			if bf.Name != "" && int(ins.A) >= 0 && int(ins.A) < len(bf.Upvalues) && bf.Upvalues[ins.A].Name == bf.Name {
				bf.HasLoopOrCall = true
			}
		}
		if bf.HasLoopOrCall {
			break
		}
	}
	bf.Feedback = make([]TypeFeedback, len(bf.Code))
	bf.ParamFeedback = make([]TypeFeedback, bf.NumParams)
	bf.PropICs = make([]PropIC, len(bf.Code))
	bf.BindingICs = make([]BindingIC, len(bf.Code))
	return bf
}

func (c *compileScope) emitGetVar(name string) {
	if loc := c.resolveLocal(name); loc != nil {
		c.emit(OpGetLocal, int32(loc.slot), 0)
		return
	}
	if idx, _, ok := c.resolveUpvalue(name); ok {
		c.emit(OpGetUpvalue, int32(idx), 0)
		return
	}
	c.emit(OpGetFree, c.addName(name), 0)
}

func (c *compileScope) emitSetVar(name string) {
	if loc := c.resolveLocal(name); loc != nil {
		c.emit(OpSetLocal, int32(loc.slot), 0)
		return
	}
	if idx, _, ok := c.resolveUpvalue(name); ok {
		c.emit(OpSetUpvalue, int32(idx), 0)
		return
	}
	c.emit(OpSetFree, c.addName(name), 0)
}

func (c *compileScope) pushBlock() {
	c.depth++
}

func (c *compileScope) popBlock() {
	targetDepth := c.depth
	c.depth--
	// Keep slots allocated in c.locals (so slot indices stay stable),
	// just hide names declared at the exiting block depth.
	for i := len(c.locals) - 1; i >= 0; i-- {
		if c.locals[i].depth >= targetDepth {
			c.locals[i].name = ""
		}
	}
}

func compileFunctionToBytecode(fn *ECMAScriptFunction, parent *compileScope) (*BytecodeFunc, error) {
	if fn.ECMAScriptCode == nil || fn.ECMAScriptCode.Type != FunctionTypeNormal {
		return nil, errUnsupportedAST
	}
	name := ""
	if desc := fn.Get(NewStringPropertyKey("name")); desc != nil {
		if s, ok := desc.(*StringValue); ok {
			name = s.Data
		}
	}
	bc, err := compileFunctionParts(name, fn.SourceText, fn.FormalParameters, fn.ECMAScriptCode, parent)
	if err != nil {
		return nil, err
	}
	applyTSFuncHints(bc, fn.ScriptOrModule, fn.ECMAScriptCode)
	return bc, nil
}

func typeInfoFromScriptOrModule(som ScriptOrModule) *tsTypeInfo {
	switch s := som.(type) {
	case *ScriptRecord:
		return s.TypeInfo
	case *SourceTextModule:
		return s.TypeInfo
	default:
		return nil
	}
}

func applyTSFuncHints(bc *BytecodeFunc, som ScriptOrModule, body *FunctionBody) {
	if bc == nil || body == nil {
		return
	}
	info := typeInfoFromScriptOrModule(som)
	if info == nil {
		return
	}
	hints := info.funcHintsOf(body)
	if hints == nil || !hints.StaticTyped {
		return
	}
	bc.StaticTyped = true
	bc.ReturnStaticType = hints.ReturnType
	if len(hints.ParamTypes) > 0 {
		bc.ParamStaticTypes = make([]IRType, bc.NumParams)
		for i := 0; i < bc.NumParams && i < len(hints.ParamTypes); i++ {
			bc.ParamStaticTypes[i] = hints.ParamTypes[i]
		}
	}
	if len(hints.LocalTypes) > 0 {
		bc.LocalStaticTypes = make([]IRType, bc.NumLocals)
		for i, name := range bc.LocalNames {
			if name != "" {
				bc.LocalStaticTypes[i] = hints.LocalTypes[name]
			}
		}
	}
}

func compileFunctionParts(name, sourceText string, formals *FormalParameters, body *FunctionBody, parent *compileScope) (*BytecodeFunc, error) {
	if body == nil || body.Type != FunctionTypeNormal {
		return nil, errUnsupportedAST
	}
	cs := newCompileScope(parent, name, sourceText, false)

	// Compile parameters.
	if formals != nil {
		for _, item := range formals.Items {
			switch p := item.(type) {
			case *FormalParameter:
				if p.BindingElement == nil || p.BindingElement.SingleNameBinding == nil {
					return nil, errUnsupportedAST
				}
				snb := p.BindingElement.SingleNameBinding
				if snb.Initializer != nil {
					return nil, errUnsupportedAST
				}
				cs.declareLocal(string(snb.BindingIdentifier), true, true)
				cs.fn.NumParams++
			case *FormalParameterFunctionRestParameter:
				if p.BindingRestElement == nil {
					return nil, errUnsupportedAST
				}
				bri, ok := p.BindingRestElement.(*BindingRestElementIdentifier)
				if !ok || bri.Identifier == "" {
					return nil, errUnsupportedAST
				}
				loc := cs.declareLocal(string(bri.Identifier), true, true)
				cs.fn.HasRestParam = true
				cs.fn.RestSlot = loc.slot
			default:
				return nil, errUnsupportedAST
			}
		}
	}

	// Pre-declare hoisted function declarations and top-level lexical bindings in this body.
	if err := cs.compileStatementList(body.StatementList, true); err != nil {
		return nil, err
	}
	// Implicit return undefined at end of function body.
	cs.emit(OpUndefined, 0, 0)
	cs.emit(OpReturn, 0, 0)
	return cs.finalize(), nil
}

func compileScriptToBytecode(script *ScriptRecord) (*BytecodeFunc, error) {
	if script == nil || script.ECMAScriptCode == nil {
		return nil, errUnsupportedAST
	}
	// Top-level declarations are already instantiated in lexicalEnv by
	// ScriptRecord.evaluateInCurrentContext; script body resolves them via OpGetFree/OpSetFree.
	cs := newCompileScope(nil, "<script>", "", true)
	items := script.ECMAScriptCode.StatementList
	if len(items) == 0 {
		cs.emit(OpUndefined, 0, 0)
		cs.emit(OpReturn, 0, 0)
		return cs.finalize(), nil
	}
	// Keep completion value of the last expression statement when possible.
	for i, item := range items {
		isLast := i == len(items)-1
		if isLast {
			if stItem, ok := item.(*StatementListItemStatement); ok {
				if se, ok := stItem.Statement.(*StatementExpression); ok {
					if err := cs.compileExpr(se.Expression); err != nil {
						return nil, err
					}
					cs.emit(OpReturn, 0, 0)
					return cs.finalize(), nil
				}
			}
		}
		if err := cs.compileScriptItem(item); err != nil {
			return nil, err
		}
	}
	cs.emit(OpUndefined, 0, 0)
	cs.emit(OpReturn, 0, 0)
	return cs.finalize(), nil
}

func (c *compileScope) compileScriptItem(item StatementListItem) error {
	switch it := item.(type) {
	case *StatementListItemDeclaration:
		switch d := it.Declaration.(type) {
		case *LexicalDeclaration:
			return c.compileLexicalInitToFree(d)
		case *DeclarationHoistableFunction:
			// Already hoisted by evaluateInCurrentContext.
			return nil
		default:
			c.emitEvalNode(it)
			return nil
		}
	case *StatementListItemStatement:
		savedPC := len(c.fn.Code)
		savedStack := c.stackCurr
		savedEvalNodes := len(c.fn.EvalNodes)
		if err := c.compileStmt(it.Statement); err == errUnsupportedAST {
			c.fn.Code = c.fn.Code[:savedPC]
			c.stackCurr = savedStack
			c.fn.EvalNodes = c.fn.EvalNodes[:savedEvalNodes]
			c.emitEvalNode(it.Statement)
			return nil
		} else {
			return err
		}
	default:
		c.emitEvalNode(item)
		return nil
	}
}

func (c *compileScope) emitEvalNode(node ASTNode) {
	idx := int32(len(c.fn.EvalNodes))
	c.fn.EvalNodes = append(c.fn.EvalNodes, node)
	c.emit(OpEvalNode, idx, 0)
}

func compileModuleToBytecode(mod *SourceTextModule) (*BytecodeFunc, error) {
	if mod == nil || mod.ECMAScriptCode == nil {
		return nil, errUnsupportedAST
	}
	cs := newCompileScope(nil, "<module>", "", true)
	for _, item := range mod.ECMAScriptCode.ModuleItemList {
		switch mi := item.(type) {
		case *ModuleItemImportDeclaration:
			// Imports are resolved & linked into ModuleEnvironment before ExecuteModule.
		case *ModuleItemStatementListItem:
			if err := cs.compileScriptItem(mi.StatementListItem); err != nil {
				return nil, err
			}
		case *ModuleItemExportDeclaration:
			cs.emitEvalNode(mi)
		default:
			return nil, errUnsupportedAST
		}
	}
	cs.emit(OpUndefined, 0, 0)
	cs.emit(OpReturn, 0, 0)
	return cs.finalize(), nil
}

func (c *compileScope) compileLexicalInitToFree(d *LexicalDeclaration) error {
	for _, b := range d.BindingList.Items {
		if b.BindingPattern != nil {
			c.emitEvalNode(&StatementListItemDeclaration{Declaration: d})
			return nil
		}
	}
	savedPC := len(c.fn.Code)
	savedStack := c.stackCurr
	for _, b := range d.BindingList.Items {
		if b.Initializer != nil {
			if err := c.compileExprNamed(b.Initializer, string(b.Identifier)); err != nil {
				if err == errUnsupportedAST {
					c.fn.Code = c.fn.Code[:savedPC]
					c.stackCurr = savedStack
					c.emitEvalNode(&StatementListItemDeclaration{Declaration: d})
					return nil
				}
				return err
			}
		} else {
			c.emit(OpUndefined, 0, 0)
		}
		// Initialize in the top-level lexical environment via OpSetFree (initialized flag handled by caller).
		c.emit(OpSetFree, c.addName(string(b.Identifier)), 1) // B=1 means init
		c.emit(OpPop, 0, 0)
	}
	return nil
}

func (c *compileScope) compileStatementList(list StatementList, isFunctionBody bool) error {
	// Pass 1: declare all lexicals and hoisted function declarations in this block.
	var hoistedFns []*FunctionDeclaration
	for _, item := range list {
		declItem, ok := item.(*StatementListItemDeclaration)
		if !ok {
			continue
		}
		switch d := declItem.Declaration.(type) {
		case *LexicalDeclaration:
			mutable := !d.IsConstantDeclaration()
			for _, b := range d.BindingList.Items {
				if b.BindingPattern != nil {
					return errUnsupportedAST
				}
				c.declareLocal(string(b.Identifier), mutable, false)
			}
		case *DeclarationHoistableFunction:
			fd := d.FunctionDeclaration
			if fd != nil && fd.Identifier != "" {
				c.declareLocal(string(fd.Identifier), true, false)
				hoistedFns = append(hoistedFns, fd)
			}
		default:
			return errUnsupportedAST
		}
	}
	// Emit hoisted function closures right at block entry.
	for _, fd := range hoistedFns {
		childIdx, err := c.compileChildFunc(string(fd.Identifier), fd.SourceText, fd.FormalParameters, fd.Body, false)
		if err != nil {
			return err
		}
		loc := c.resolveLocal(string(fd.Identifier))
		c.emit(OpClosure, childIdx, 0)
		c.emit(OpInitLocal, int32(loc.slot), 0)
	}
	_ = isFunctionBody

	// Pass 2: compile statements and lexical initializers in source order.
	for _, item := range list {
		switch it := item.(type) {
		case *StatementListItemDeclaration:
			switch d := it.Declaration.(type) {
			case *LexicalDeclaration:
				for _, b := range d.BindingList.Items {
					loc := c.resolveLocal(string(b.Identifier))
					if b.Initializer != nil {
						if err := c.compileExprNamed(b.Initializer, string(b.Identifier)); err != nil {
							return err
						}
					} else {
						c.emit(OpUndefined, 0, 0)
					}
					c.emit(OpInitLocal, int32(loc.slot), 0)
				}
			case *DeclarationHoistableFunction:
				// Already hoisted above.
			default:
				return errUnsupportedAST
			}
		case *StatementListItemStatement:
			if err := c.compileStmt(it.Statement); err != nil {
				return err
			}
		default:
			return errUnsupportedAST
		}
	}
	return nil
}

func (c *compileScope) compileChildFunc(name, sourceText string, formals *FormalParameters, body *FunctionBody, isArrow bool) (int32, error) {
	childBC, err := compileFunctionParts(name, sourceText, formals, body, c)
	if err != nil {
		return 0, err
	}
	idx := len(c.fn.Children)
	c.fn.Children = append(c.fn.Children, childBC)
	thisMode := functionCreateThisModeNonLexical
	if isArrow {
		thisMode = functionCreateThisModeLexical
	}
	c.fn.ChildAST = append(c.fn.ChildAST, childFuncAST{
		params:     formals,
		body:       body,
		sourceText: sourceText,
		thisMode:   thisMode,
		isArrow:    isArrow,
		name:       name,
	})
	return int32(idx), nil
}

func (c *compileScope) compileStmt(s Statement) error {
	return c.compileStmtWithLabels(s, nil)
}

func (c *compileScope) compileStmtWithLabels(s Statement, labels []string) error {
	if s == nil {
		return nil
	}
	switch st := s.(type) {
	case *StatementEmpty:
		return nil
	case *BlockStatement:
		c.pushBlock()
		err := c.compileStatementList(st.Block.StatementList, false)
		c.popBlock()
		return err
	case *StatementExpression:
		if err := c.compileExpr(st.Expression); err != nil {
			return err
		}
		c.emit(OpPop, 0, 0)
		return nil
	case *IfStatement:
		if err := c.compileExpr(st.Condition); err != nil {
			return err
		}
		elseJump := c.emitJump(OpJumpIfFalse)
		if err := c.compileStmt(st.Consequent); err != nil {
			return err
		}
		if st.Alternate != nil {
			endJump := c.emitJump(OpJump)
			c.patchJump(elseJump)
			if err := c.compileStmt(st.Alternate); err != nil {
				return err
			}
			c.patchJump(endJump)
		} else {
			c.patchJump(elseJump)
		}
		return nil
	case *BreakableStatement:
		if st.IterationStatement != nil {
			return c.compileIteration(st.IterationStatement, labels)
		}
		if st.SwitchStatement != nil {
			return c.compileSwitch(st.SwitchStatement, labels)
		}
		return errUnsupportedAST
	case *WhileStatement:
		return c.compileWhile(st, labels)
	case *ForStatement:
		return c.compileFor(st, labels)
	case *ForOfStatement:
		return c.compileForOf(st, labels)
	case *LabelledStatement:
		return c.compileStmtWithLabels(st.Item, append(labels, string(st.Label)))
	case *BreakStatement:
		return c.compileBreak(string(st.Label))
	case *StatementContinue:
		return c.compileContinue(string(st.Label))
	case *ReturnStatement:
		for i := len(c.loops) - 1; i >= 0; i-- {
			if c.loops[i].iterSlot >= 0 {
				c.emit(OpForOfClose, int32(c.loops[i].iterSlot), 0)
			}
		}
		if st.Expression != nil {
			if err := c.compileExpr(st.Expression); err != nil {
				return err
			}
		} else {
			c.emit(OpUndefined, 0, 0)
		}
		c.emit(OpReturn, 0, 0)
		return nil
	case *ThrowStatement:
		if err := c.compileExpr(st.Expression); err != nil {
			return err
		}
		c.emit(OpThrow, 0, 0)
		return nil
	case *TryStatement:
		return c.compileTry(st)
	default:
		return errUnsupportedAST
	}
}

func (c *compileScope) compileIteration(it IterationStatement, labels []string) error {
	switch st := it.(type) {
	case *WhileStatement:
		return c.compileWhile(st, labels)
	case *ForStatement:
		return c.compileFor(st, labels)
	case *ForOfStatement:
		return c.compileForOf(st, labels)
	default:
		return errUnsupportedAST
	}
}

func (c *compileScope) pushLoop(labels []string, isSwitch bool) *compileLoop {
	l := &compileLoop{
		labels:         labels,
		continueTarget: -1,
		isSwitch:       isSwitch,
		iterSlot:       -1,
	}
	c.loops = append(c.loops, l)
	return l
}

func (c *compileScope) popLoop(l *compileLoop) {
	c.loops = c.loops[:len(c.loops)-1]
	for _, pc := range l.breakJumps {
		c.patchJump(pc)
	}
}

func (c *compileScope) compileBreak(label string) error {
	for i := len(c.loops) - 1; i >= 0; i-- {
		l := c.loops[i]
		if label == "" || l.hasLabel(label) {
			for j := len(c.loops) - 1; j >= i; j-- {
				if c.loops[j].iterSlot >= 0 {
					c.emit(OpForOfClose, int32(c.loops[j].iterSlot), 0)
				}
			}
			pc := c.emitJump(OpJump)
			l.breakJumps = append(l.breakJumps, pc)
			return nil
		}
	}
	return errUnsupportedAST
}

func (c *compileScope) compileContinue(label string) error {
	for i := len(c.loops) - 1; i >= 0; i-- {
		l := c.loops[i]
		if l.isSwitch {
			continue
		}
		if label == "" || l.hasLabel(label) {
			if l.continueTarget >= 0 {
				c.emit(OpJump, int32(l.continueTarget), 0)
			} else {
				pc := c.emitJump(OpJump)
				l.continueJumps = append(l.continueJumps, pc)
			}
			return nil
		}
	}
	return errUnsupportedAST
}

func (c *compileScope) compileWhile(st *WhileStatement, labels []string) error {
	loopStart := len(c.fn.Code)
	l := c.pushLoop(labels, false)
	l.continueTarget = loopStart

	if err := c.compileExpr(st.Condition); err != nil {
		return err
	}
	exitJump := c.emitJump(OpJumpIfFalse)
	if err := c.compileStmt(st.Body); err != nil {
		return err
	}
	c.emit(OpJump, int32(loopStart), 0)
	c.patchJump(exitJump)
	c.popLoop(l)
	return nil
}

func (c *compileScope) compileFor(st *ForStatement, labels []string) error {
	c.pushBlock()
	var forLexLocals []*compileLocal
	if st.Initializer != nil {
		switch init := st.Initializer.(type) {
		case *ForStatementInitializerLexicalDeclaration:
			d := init.LexicalDeclaration
			mutable := !d.IsConstantDeclaration()
			for _, b := range d.BindingList.Items {
				if b.BindingPattern != nil {
					return errUnsupportedAST
				}
				loc := c.declareLocal(string(b.Identifier), mutable, false)
				forLexLocals = append(forLexLocals, loc)
				if b.Initializer != nil {
					if err := c.compileExpr(b.Initializer); err != nil {
						return err
					}
				} else {
					c.emit(OpUndefined, 0, 0)
				}
				c.emit(OpInitLocal, int32(loc.slot), 0)
			}
		case Expression:
			if err := c.compileExpr(init); err != nil {
				return err
			}
			c.emit(OpPop, 0, 0)
		default:
			return errUnsupportedAST
		}
	}

	condStart := len(c.fn.Code)
	var exitJump = -1
	if st.Condition != nil {
		if err := c.compileExpr(st.Condition); err != nil {
			return err
		}
		exitJump = c.emitJump(OpJumpIfFalse)
	}

	l := c.pushLoop(labels, false)
	childrenBefore := len(c.fn.Children)
	if err := c.compileStmt(st.Body); err != nil {
		return err
	}

	incStart := len(c.fn.Code)
	for _, pc := range l.continueJumps {
		c.patchJumpTo(pc, incStart)
	}
	// Per-iteration cell cloning for `for (let i = ...)` captured by closures.
	if len(c.fn.Children) > childrenBefore {
		for _, loc := range forLexLocals {
			if loc.captured {
				c.emit(OpCloneCell, int32(loc.slot), 0)
			}
		}
	}
	if st.Increment != nil {
		if err := c.compileExpr(st.Increment); err != nil {
			return err
		}
		c.emit(OpPop, 0, 0)
	}
	c.emit(OpJump, int32(condStart), 0)
	if exitJump >= 0 {
		c.patchJump(exitJump)
	}
	c.popLoop(l)
	c.popBlock()
	return nil
}

func (c *compileScope) compileForOf(st *ForOfStatement, labels []string) error {
	if st.IsAwait {
		return errUnsupportedAST
	}
	c.pushBlock()
	if err := c.compileExpr(st.Expression); err != nil {
		return err
	}
	// Stack: [iterable] -> OpForOfInit -> [iterator]
	c.emit(OpForOfInit, 0, 0)
	iterSlot := c.declareLocal("", true, false).slot
	c.emit(OpInitLocal, int32(iterSlot), 0)

	var targetName string
	var targetLocal *compileLocal
	if st.Initializer.ForDeclaration != nil {
		fd := st.Initializer.ForDeclaration
		if fd.ForBinding == nil || fd.ForBinding.BindingPattern != nil {
			return errUnsupportedAST
		}
		targetName = string(fd.ForBinding.BindingIdentifier)
		targetLocal = c.declareLocal(targetName, fd.LetOrConst != LetOrConstConst, false)
	} else if st.Initializer.LeftHandSideExpression != nil {
		id, ok := unwrapIdentRef(st.Initializer.LeftHandSideExpression)
		if !ok {
			return errUnsupportedAST
		}
		targetName = string(id.Identifier)
	} else {
		return errUnsupportedAST
	}

	loopStart := len(c.fn.Code)
	l := c.pushLoop(labels, false)
	l.continueTarget = loopStart
	l.iterSlot = iterSlot

	c.emit(OpGetLocal, int32(iterSlot), 0)
	c.emit(OpForOfNext, 0, 0) // pushes value if !done, jumps to exit if done -> Wait: use B=exitPC
	exitPC := len(c.fn.Code) - 1
	if targetLocal != nil {
		c.emit(OpInitLocal, int32(targetLocal.slot), 0)
	} else {
		c.emitSetVar(targetName)
		c.emit(OpPop, 0, 0)
	}
	bodyStart := len(c.fn.Code)
	if err := c.compileStmt(st.Body); err != nil {
		return err
	}
	bodyEnd := len(c.fn.Code)
	c.fn.TryTable = append(c.fn.TryTable, TryHandler{
		StartPC:     bodyStart,
		EndPC:       bodyEnd,
		IsIterClose: true,
		IterSlot:    iterSlot,
	})
	c.emit(OpJump, int32(loopStart), 0)
	c.fn.Code[exitPC].B = int32(len(c.fn.Code))
	c.popLoop(l)
	c.popBlock()
	return nil
}

func (c *compileScope) compileSwitch(st *SwitchStatement, labels []string) error {
	if err := c.compileExpr(st.Expression); err != nil {
		return err
	}
	discSlot := c.declareLocal("", false, false).slot
	c.emit(OpInitLocal, int32(discSlot), 0)

	cb := st.CaseBlock
	l := c.pushLoop(labels, true)
	c.pushBlock()

	// Pre-collect case test jumps.
	totalBefore := len(cb.CaseClauses)
	totalAfter := len(cb.CaseClausesAfterDefault)
	testJumps := make([]int, totalBefore+totalAfter)
	for i, cc := range cb.CaseClauses {
		c.emit(OpGetLocal, int32(discSlot), 0)
		if err := c.compileExpr(cc.Expression); err != nil {
			return err
		}
		c.emit(OpStrictEq, 0, 0)
		testJumps[i] = c.emitJump(OpJumpIfTrue)
	}
	for i, cc := range cb.CaseClausesAfterDefault {
		c.emit(OpGetLocal, int32(discSlot), 0)
		if err := c.compileExpr(cc.Expression); err != nil {
			return err
		}
		c.emit(OpStrictEq, 0, 0)
		testJumps[totalBefore+i] = c.emitJump(OpJumpIfTrue)
	}
	defaultJump := c.emitJump(OpJump)

	for i, cc := range cb.CaseClauses {
		c.patchJump(testJumps[i])
		if err := c.compileStatementList(cc.StatementList, false); err != nil {
			return err
		}
	}
	if cb.DefaultClause != nil {
		c.patchJump(defaultJump)
		if err := c.compileStatementList(cb.DefaultClause.StatementList, false); err != nil {
			return err
		}
	}
	for i, cc := range cb.CaseClausesAfterDefault {
		c.patchJump(testJumps[totalBefore+i])
		if err := c.compileStatementList(cc.StatementList, false); err != nil {
			return err
		}
	}
	if cb.DefaultClause == nil {
		c.patchJump(defaultJump)
	}
	c.popBlock()
	c.popLoop(l)
	return nil
}

func (c *compileScope) compileTry(st *TryStatement) error {
	// Keep try/finally simple and spec-safe: compile try/catch directly; fall
	// back to AST when a finally block is present so break/return/throw inside
	// finally preserve exact completion priority.
	if st.FinallyBlock != nil {
		return errUnsupportedAST
	}
	if st.Catch == nil {
		c.pushBlock()
		err := c.compileStatementList(st.TryBlock.StatementList, false)
		c.popBlock()
		return err
	}
	if st.Catch.CatchParameter != nil && st.Catch.CatchParameter.Pattern != nil {
		return errUnsupportedAST
	}

	startPC := len(c.fn.Code)
	savedStack := c.stackCurr
	c.pushBlock()
	if err := c.compileStatementList(st.TryBlock.StatementList, false); err != nil {
		return err
	}
	c.popBlock()
	endPC := len(c.fn.Code)
	afterJump := c.emitJump(OpJump)

	catchPC := len(c.fn.Code)
	c.fn.TryTable = append(c.fn.TryTable, TryHandler{
		StartPC:    startPC,
		EndPC:      endPC,
		TargetPC:   catchPC,
		StackDepth: savedStack,
	})
	c.stackCurr = savedStack + 1 // thrown value pushed by handler

	c.pushBlock()
	if st.Catch.CatchParameter != nil && st.Catch.CatchParameter.Identifier != nil {
		loc := c.declareLocal(string(st.Catch.CatchParameter.Identifier.identifier), true, false)
		c.emit(OpInitLocal, int32(loc.slot), 0)
	} else {
		c.emit(OpPop, 0, 0)
	}
	if err := c.compileStatementList(st.Catch.CatchBlock.StatementList, false); err != nil {
		return err
	}
	c.popBlock()
	c.patchJump(afterJump)
	return nil
}

// Expressions

func (c *compileScope) compileExpr(e Expression) error {
	if e == nil {
		c.emit(OpUndefined, 0, 0)
		return nil
	}
	switch ex := e.(type) {
	case *ExpressionPrimary:
		return c.compileExpr(ex.PrimaryExpression)
	case *ParenthesizedExpression:
		return c.compileExpr(ex.Expression)
	case *LeftHandSideExpression:
		return c.compileExpr(ex.Expression)
	case *NumericLiteral:
		if ex.Type == NumericTypeBigInt {
			bi := big.NewInt(0)
			if _, ok := bi.SetString(ex.Value, 10); !ok {
				return errUnsupportedAST
			}
			c.emit(OpConst, c.addConst(NewBigIntValue(bi)), 0)
			return nil
		}
		v, err := ex.NumericValue()
		if err != nil {
			return errUnsupportedAST
		}
		c.emit(OpConst, c.addConst(v), 0)
		return nil
	case *StringLiteral:
		c.emit(OpConst, c.addConst(NewStringValue(ex.Value)), 0)
		return nil
	case *LiteralBoolean:
		if ex.Bool {
			c.emit(OpTrue, 0, 0)
		} else {
			c.emit(OpFalse, 0, 0)
		}
		return nil
	case *LiteralNull:
		c.emit(OpNull, 0, 0)
		return nil
	case *PrimaryExpressionThis:
		c.emit(OpThis, 0, 0)
		return nil
	case *IdentifierReference:
		c.emitGetVar(string(ex.Identifier))
		return nil
	case *ArrayLiteral:
		for _, el := range ex.ElementList {
			switch item := el.(type) {
			case *ArrayElementExpression:
				if err := c.compileExpr(item.Expression); err != nil {
					return err
				}
			case *ArrayElementElision:
				return errUnsupportedAST
			default:
				return errUnsupportedAST
			}
		}
		c.emit(OpNewArray, int32(len(ex.ElementList)), 0)
		return nil
	case *PrimaryExpressionObjectLiteral:
		c.emit(OpNewObject, 0, 0)
		for _, item := range ex.PropertyList.Items {
			switch prop := item.(type) {
			case *PropertyDefinitionIdentifierReference:
				name := string(prop.IdentifierReference.Identifier)
				if prop.Initializer != nil {
					if err := c.compileExpr(prop.Initializer); err != nil {
						return err
					}
				} else {
					c.emitGetVar(name)
				}
				c.emit(OpInitProp, c.addPropKey(name), 0)
			case *PropertyDefinitionNameAndExpression:
				switch pk := prop.Name.(type) {
				case *PropertyNameLiteralIdentifier:
					if err := c.compileExpr(prop.Expression); err != nil {
						return err
					}
					c.emit(OpInitProp, c.addPropKey(string(pk.Identifier)), 0)
				case *PropertyNameLiteralString:
					if err := c.compileExpr(prop.Expression); err != nil {
						return err
					}
					c.emit(OpInitProp, c.addPropKey(pk.StringLiteral.Value), 0)
				default:
					return errUnsupportedAST
				}
			default:
				return errUnsupportedAST
			}
		}
		return nil
	case *FunctionExpression:
		idx, err := c.compileChildFunc(string(ex.Identifier), ex.SourceText, ex.FormalParameters, ex.Body, false)
		if err != nil {
			return err
		}
		c.emit(OpClosure, idx, 0)
		return nil
	case *ArrowFunction:
		idx, err := c.compileChildFunc("", ex.SourceText, ex.FormalParameters, ex.Body, true)
		if err != nil {
			return err
		}
		c.emit(OpClosure, idx, 0)
		return nil
	case *MemberExpression:
		if err := c.compileExpr(ex.Member); err != nil {
			return err
		}
		switch prop := ex.Property.(type) {
		case *ASTPropertyIdentifier:
			c.emit(OpGetProp, c.addPropKey(string(prop.Identifier)), 0)
			return nil
		case *ASTPropertyExpression:
			if err := c.compileExpr(prop.Expression); err != nil {
				return err
			}
			c.emit(OpGetIndex, 0, 0)
			return nil
		default:
			return errUnsupportedAST
		}
	case *OptionalExpression:
		return c.compileOptional(ex)
	case *CallExpression:
		return c.compileCall(ex)
	case *NewExpression:
		return c.compileNew(ex)
	case *ExpressionBinaryExpression:
		return c.compileBinary(ex)
	case *EqualityExpression:
		if err := c.compileExpr(ex.Left); err != nil {
			return err
		}
		if err := c.compileExpr(ex.Right); err != nil {
			return err
		}
		if ex.Operator == EqualityOperatorStrictEqual {
			c.emit(OpStrictEq, 0, 0)
		} else {
			c.emit(OpStrictNeq, 0, 0)
		}
		return nil
	case *RelationalExpression:
		if err := c.compileExpr(ex.Left); err != nil {
			return err
		}
		if err := c.compileExpr(ex.Right); err != nil {
			return err
		}
		switch ex.Operator {
		case RelationalOperatorLessThan:
			c.emit(OpLt, 0, 0)
		case RelationalOperatorLessThanOrEqual:
			c.emit(OpLte, 0, 0)
		case RelationalOperatorGreaterThan:
			c.emit(OpGt, 0, 0)
		case RelationalOperatorGreaterThanOrEqual:
			c.emit(OpGte, 0, 0)
		case RelationalOperatorInstanceof:
			c.emit(OpInstanceof, 0, 0)
		default:
			return errUnsupportedAST
		}
		return nil
	case *ExpressionLogicalExpression:
		return c.compileLogical(ex)
	case *ConditionalExpression:
		if err := c.compileExpr(ex.Test); err != nil {
			return err
		}
		elseJump := c.emitJump(OpJumpIfFalse)
		if err := c.compileExpr(ex.Consequent); err != nil {
			return err
		}
		endJump := c.emitJump(OpJump)
		c.patchJump(elseJump)
		if err := c.compileExpr(ex.Alternate); err != nil {
			return err
		}
		c.patchJump(endJump)
		return nil
	case *UnaryExpression:
		if ex.Operator == UnaryOperatorTypeof {
			if id, ok := unwrapIdentRef(ex.Operand); ok {
				name := string(id.Identifier)
				if loc := c.resolveLocal(name); loc != nil {
					c.emit(OpGetLocal, int32(loc.slot), 0)
					c.emit(OpTypeof, 0, 0)
					return nil
				}
				if idx, _, ok := c.resolveUpvalue(name); ok {
					c.emit(OpGetUpvalue, int32(idx), 0)
					c.emit(OpTypeof, 0, 0)
					return nil
				}
				c.emit(OpTypeofFree, c.addName(name), 0)
				return nil
			}
		}
		if err := c.compileExpr(ex.Operand); err != nil {
			return err
		}
		switch ex.Operator {
		case UnaryOperatorTypeof:
			c.emit(OpTypeof, 0, 0)
		case UnaryOperatorAddition:
			c.emit(OpPos, 0, 0)
		case UnaryOperatorSubtraction:
			c.emit(OpNeg, 0, 0)
		case UnaryOperatorLogicalNot:
			c.emit(OpNot, 0, 0)
		case UnaryOperatorBitwiseNot:
			c.emit(OpBitNot, 0, 0)
		default:
			return errUnsupportedAST
		}
		return nil
	case *UpdateExpression:
		return c.compileUpdate(ex)
	case *AssignmentExpression:
		return c.compileAssign(ex)
	case *ExpressionSequenceExpression:
		for i, item := range ex.Expressions {
			if err := c.compileExpr(item); err != nil {
				return err
			}
			if i < len(ex.Expressions)-1 {
				c.emit(OpPop, 0, 0)
			}
		}
		return nil
	case *TemplateLiteral:
		return c.compileTemplate(ex)
	default:
		return errUnsupportedAST
	}
}

func (c *compileScope) compileTemplate(t *TemplateLiteral) error {
	if t.astNoSubstitution() {
		v, ok := t.Spans[0].TV()
		if !ok {
			return errUnsupportedAST
		}
		c.emit(OpConst, c.addConst(v.ToValue()), 0)
		return nil
	}
	head, ok := t.TemplateHead.TV()
	if !ok {
		return errUnsupportedAST
	}
	c.emit(OpConst, c.addConst(head.ToValue()), 0)
	if t.TemplateHead.Expression != nil {
		if err := c.compileExpr(t.TemplateHead.Expression); err != nil {
			return err
		}
		c.emit(OpAdd, 0, 0)
	}
	for _, span := range t.Spans {
		if span.Expression != nil {
			if err := c.compileExpr(span.Expression); err != nil {
				return err
			}
			c.emit(OpAdd, 0, 0)
		}
		tv, ok := span.TV()
		if !ok {
			return errUnsupportedAST
		}
		c.emit(OpConst, c.addConst(tv.ToValue()), 0)
		c.emit(OpAdd, 0, 0)
	}
	return nil
}

func (c *compileScope) compileOptional(o *OptionalExpression) error {
	if err := c.compileExpr(o.Expr); err != nil {
		return err
	}
	var shortJumps []int
	for _, prop := range o.Properties {
		if prop.Optional {
			c.emit(OpDup, 0, 0)
			shortJumps = append(shortJumps, c.emitJump(OpJumpIfNullish))
		}
		switch {
		case prop.astIsIdentifier():
			c.emit(OpGetProp, c.addPropKey(string(prop.Identifier)), 0)
		case prop.astIsExpression():
			if err := c.compileExpr(prop.Expression); err != nil {
				return err
			}
			c.emit(OpGetIndex, 0, 0)
		default:
			return errUnsupportedAST
		}
	}
	endJump := c.emitJump(OpJump)
	for _, pc := range shortJumps {
		c.patchJump(pc)
	}
	c.emit(OpPop, 0, 0)
	c.emit(OpUndefined, 0, 0)
	c.patchJump(endJump)
	return nil
}

func (c *compileScope) compileCall(ce *CallExpression) error {
	if ce.TemplateLiteral != nil {
		return errUnsupportedAST
	}
	for _, arg := range ce.Arguments {
		if _, isSpread := arg.(*ArgumentSpreadElement); isSpread {
			return errUnsupportedAST
		}
	}
	// Specialize obj.prop(args...) and obj[expr](args...) -> OpCallMethod so `this` binds to obj directly.
	if mem := unwrapMemberExpr(ce.Callee); mem != nil {
		switch prop := mem.Property.(type) {
		case *ASTPropertyIdentifier:
			if err := c.compileExpr(mem.Member); err != nil {
				return err
			}
			c.emit(OpDup, 0, 0)
			c.emit(OpGetProp, c.addPropKey(string(prop.Identifier)), 0)
			for _, arg := range ce.Arguments {
				if err := c.compileExpr(arg); err != nil {
					return err
				}
			}
			c.emit(OpCallMethod, int32(len(ce.Arguments)), 0)
			return nil
		case *ASTPropertyExpression:
			if err := c.compileExpr(mem.Member); err != nil {
				return err
			}
			c.emit(OpDup, 0, 0)
			if err := c.compileExpr(prop.Expression); err != nil {
				return err
			}
			c.emit(OpGetIndex, 0, 0)
			for _, arg := range ce.Arguments {
				if err := c.compileExpr(arg); err != nil {
					return err
				}
			}
			c.emit(OpCallMethod, int32(len(ce.Arguments)), 0)
			return nil
		}
	}
	if err := c.compileExpr(ce.Callee); err != nil {
		return err
	}
	for _, arg := range ce.Arguments {
		if err := c.compileExpr(arg); err != nil {
			return err
		}
	}
	c.emit(OpCall, int32(len(ce.Arguments)), 0)
	return nil
}

func (c *compileScope) compileNew(ne *NewExpression) error {
	for _, arg := range ne.Arguments {
		if _, isSpread := arg.(*ArgumentSpreadElement); isSpread {
			return errUnsupportedAST
		}
	}
	if err := c.compileExpr(ne.Callee); err != nil {
		return err
	}
	for _, arg := range ne.Arguments {
		if err := c.compileExpr(arg); err != nil {
			return err
		}
	}
	c.emit(OpNew, int32(len(ne.Arguments)), 0)
	return nil
}

func (c *compileScope) compileBinary(b *ExpressionBinaryExpression) error {
	if err := c.compileExpr(b.Left); err != nil {
		return err
	}
	if err := c.compileExpr(b.Right); err != nil {
		return err
	}
	return c.emitBinaryOp(b.Operator)
}

func (c *compileScope) emitBinaryOp(op BinaryOperator) error {
	switch op {
	case BinaryOperatorAddition:
		c.emit(OpAdd, 0, 0)
	case BinaryOperatorSubtraction:
		c.emit(OpSub, 0, 0)
	case BinaryOperatorMultiplication:
		c.emit(OpMul, 0, 0)
	case BinaryOperatorDivision:
		c.emit(OpDiv, 0, 0)
	case BinaryOperatorRemainder:
		c.emit(OpMod, 0, 0)
	case BinaryOperatorExponentiation:
		c.emit(OpExp, 0, 0)
	case BinaryOperatorBitwiseAnd:
		c.emit(OpBitAnd, 0, 0)
	case BinaryOperatorBitwiseOr:
		c.emit(OpBitOr, 0, 0)
	case BinaryOperatorBitwiseXor:
		c.emit(OpBitXor, 0, 0)
	case BinaryOperatorLeftShift:
		c.emit(OpShl, 0, 0)
	case BinaryOperatorRightShift:
		c.emit(OpShr, 0, 0)
	case BinaryOperatorUnsignedRightShift:
		c.emit(OpUShr, 0, 0)
	default:
		return errUnsupportedAST
	}
	return nil
}

func (c *compileScope) compileLogical(l *ExpressionLogicalExpression) error {
	if err := c.compileExpr(l.Left); err != nil {
		return err
	}
	c.emit(OpDup, 0, 0)
	var jumpPC int
	switch l.Operator {
	case LogicalOperatorAnd:
		jumpPC = c.emitJump(OpJumpIfFalse)
	case LogicalOperatorOr:
		jumpPC = c.emitJump(OpJumpIfTrue)
	case LogicalOperatorNullishCoalescing:
		jumpPC = c.emitJump(OpJumpIfNotNullish)
	default:
		return errUnsupportedAST
	}
	c.emit(OpPop, 0, 0)
	if err := c.compileExpr(l.Right); err != nil {
		return err
	}
	c.patchJump(jumpPC)
	return nil
}

func (c *compileScope) compileUpdate(u *UpdateExpression) error {
	op := OpIncLocal
	binOp := OpAdd
	if u.Operator == UpdateOperatorDecrement {
		op = OpDecLocal
		binOp = OpSub
	}
	if id, ok := unwrapIdentRef(u.Operand); ok {
		name := string(id.Identifier)
		if loc := c.resolveLocal(name); loc != nil && loc.mutable && !loc.captured {
			if u.isPrefix() {
				c.emit(op, int32(loc.slot), 0)
				c.emit(OpGetLocal, int32(loc.slot), 0)
			} else {
				c.emit(OpGetLocal, int32(loc.slot), 0)
				c.emit(op, int32(loc.slot), 0)
			}
			return nil
		}
		if u.isPrefix() {
			c.emitGetVar(name)
			c.emit(OpConst, c.addConst(NewNumberValue(1)), 0)
			c.emit(binOp, 0, 0)
			c.emitSetVar(name)
		} else {
			c.emitGetVar(name)
			c.emit(OpDup, 0, 0)
			c.emit(OpConst, c.addConst(NewNumberValue(1)), 0)
			c.emit(binOp, 0, 0)
			c.emitSetVar(name)
			c.emit(OpPop, 0, 0)
		}
		return nil
	}
	return errUnsupportedAST
}

func (c *compileScope) compileExprNamed(e Expression, inferredName string) error {
	if inferredName != "" {
		unwrapped := e
		for {
			switch ex := unwrapped.(type) {
			case *ExpressionPrimary:
				unwrapped = ex.PrimaryExpression
			case *ParenthesizedExpression:
				unwrapped = ex.Expression
			default:
				goto done
			}
		}
	done:
		switch ex := unwrapped.(type) {
		case *FunctionExpression:
			if ex.Identifier == "" {
				idx, err := c.compileChildFunc(inferredName, ex.SourceText, ex.FormalParameters, ex.Body, false)
				if err != nil {
					return err
				}
				c.emit(OpClosure, idx, 0)
				return nil
			}
		case *ArrowFunction:
			idx, err := c.compileChildFunc(inferredName, ex.SourceText, ex.FormalParameters, ex.Body, true)
			if err != nil {
				return err
			}
			c.emit(OpClosure, idx, 0)
			return nil
		}
	}
	return c.compileExpr(e)
}

func (c *compileScope) compileAssign(a *AssignmentExpression) error {
	// Identifier assignment
	if id, ok := unwrapIdentRef(a.Left.Expression); ok {
		name := string(id.Identifier)
		switch a.Operator {
		case AssignmentOperatorAssign:
			if err := c.compileExprNamed(a.Right, name); err != nil {
				return err
			}
			c.emitSetVar(name)
			return nil
		case AssignmentOperatorAnd, AssignmentOperatorOr, AssignmentOperatorNullishCoalescing:
			c.emitGetVar(name)
			c.emit(OpDup, 0, 0)
			var j int
			switch a.Operator {
			case AssignmentOperatorAnd:
				j = c.emitJump(OpJumpIfFalse)
			case AssignmentOperatorOr:
				j = c.emitJump(OpJumpIfTrue)
			case AssignmentOperatorNullishCoalescing:
				j = c.emitJump(OpJumpIfNotNullish)
			}
			c.emit(OpPop, 0, 0)
			if err := c.compileExprNamed(a.Right, name); err != nil {
				return err
			}
			c.emitSetVar(name)
			c.patchJump(j)
			return nil
		default:
			c.emitGetVar(name)
			if err := c.compileExpr(a.Right); err != nil {
				return err
			}
			if err := c.emitBinaryOp(a.Operator.ToBinaryOperator()); err != nil {
				return err
			}
			c.emitSetVar(name)
			return nil
		}
	}

	// Member property/index assignment (obj.prop = val, arr[i] = val)
	if mem := unwrapMemberExpr(a.Left.Expression); mem != nil {
		if a.Operator != AssignmentOperatorAssign {
			return errUnsupportedAST
		}
		if err := c.compileExpr(mem.Member); err != nil {
			return err
		}
		switch prop := mem.Property.(type) {
		case *ASTPropertyIdentifier:
			if err := c.compileExpr(a.Right); err != nil {
				return err
			}
			c.emit(OpSetProp, c.addPropKey(string(prop.Identifier)), 0)
			return nil
		case *ASTPropertyExpression:
			if err := c.compileExpr(prop.Expression); err != nil {
				return err
			}
			if err := c.compileExpr(a.Right); err != nil {
				return err
			}
			c.emit(OpSetIndex, 0, 0)
			return nil
		}
	}
	return errUnsupportedAST
}

func unwrapExpr(e Expression) Expression {
	for {
		switch x := e.(type) {
		case *ExpressionPrimary:
			e = x.PrimaryExpression
		case *ParenthesizedExpression:
			e = x.Expression
		case *LeftHandSideExpression:
			e = x.Expression
		default:
			return e
		}
	}
}

func unwrapIdentRef(e Expression) (*IdentifierReference, bool) {
	id, ok := unwrapExpr(e).(*IdentifierReference)
	return id, ok
}

func unwrapMemberExpr(e Expression) *MemberExpression {
	m, _ := unwrapExpr(e).(*MemberExpression)
	return m
}

// Keep unused import check happy if fmt is used later.
var _ = fmt.Sprintf
