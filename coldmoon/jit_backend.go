package coldmoon

import "math"

// CompiledCode is the executable artifact produced by a Tier-2 JITBackend.
// Execute returns ok=false to trigger a clean deoptimization bailout back to
// the Tier-1 bytecode VM.
type CompiledCode interface {
	Kind() string
	Execute(agent *Agent, fn *ECMAScriptFunction, bc *BytecodeFunc, thisArg Value, args []Value) (CompletionValue, bool)
}

// JITBackend compiles an optimized Tier-2 IRFunction into executable CompiledCode.
// Replacing the backend lets embedders experiment with native codegen or custom
// interpreters without touching the IR or frontend.
type JITBackend interface {
	Name() string
	Compile(ir *IRFunction, cfg EngineConfig) (CompiledCode, error)
}

// compileBytecodeToJIT lowers, optimizes, and compiles a hot BytecodeFunc.
func compileBytecodeToJIT(agent *Agent, bc *BytecodeFunc) {
	ir, err := LowerBytecodeToIR(bc)
	if err != nil {
		bc.JITDisabled = true
		return
	}
	pipeline := agent.JITPipeline()
	pipeline.Run(ir, agent.engineConfig.DumpIR)

	backend := agent.JITBackend()
	compiled, err := backend.Compile(ir, agent.engineConfig)
	if err != nil || compiled == nil {
		bc.JITDisabled = true
		return
	}
	bc.Compiled = compiled
	agent.engineStats.JITCompiled++
	if compiled.Kind() == "unboxed-f64" || compiled.Kind() == "native-arm64" {
		agent.engineStats.JITUnboxedCompiled++
	}
}

// PortableJITBackend is a pure-Go, cross-platform, race-safe Tier-2 backend
// featuring:
//   - "unboxed-f64": zero-allocation float64 register loop & direct self-recursion kernel
//   - "register-jit": flattened dual-representation 3-address register machine
type PortableJITBackend struct{}

// NewPortableJITBackend returns the default pure-Go Tier-2 backend.
func NewPortableJITBackend() JITBackend {
	return PortableJITBackend{}
}

func (PortableJITBackend) Name() string { return "portable-go" }

func (PortableJITBackend) Compile(ir *IRFunction, cfg EngineConfig) (CompiledCode, error) {
	if !cfg.DisableUnboxedJIT {
		if unboxed := tryCompileUnboxedF64(ir); unboxed != nil {
			return unboxed, nil
		}
	}
	return compileRegisterJIT(ir), nil
}

// ---------------------------------------------------------------------------
// Path A: Unboxed float64 numeric kernel ("unboxed-f64")
// ---------------------------------------------------------------------------

type uopKind uint8

const (
	uopConstNum uopKind = iota
	uopConstBool
	uopMove
	uopAdd
	uopSub
	uopMul
	uopDiv
	uopMod
	uopNeg
	uopBitAnd
	uopBitOr
	uopBitXor
	uopShl
	uopShr
	uopUShr
	uopLt
	uopLte
	uopGt
	uopGte
	uopEq
	uopNeq
	uopNot
	uopJump
	uopBrFalse
	uopBrTrue
	uopBrLt
	uopBrLte
	uopBrGt
	uopBrGte
	uopSelfCall
	uopReturn
)

type uop struct {
	op   uopKind
	dst  int
	src1 int
	src2 int
	num  float64
	tgt  int
	args []int
}

type unboxedNumericCode struct {
	numParams   int
	numRegs     int
	hasSelfCall bool
	selfName    string
	ops         []uop
}

func (u *unboxedNumericCode) Kind() string { return "unboxed-f64" }

func tryCompileUnboxedF64(ir *IRFunction) *unboxedNumericCode {
	if ir == nil || len(ir.Blocks) == 0 || ir.Blocks[0] == nil {
		return nil
	}
	// Every instruction must fit inside the pure unboxed float64/bool subset.
	// Note: bools are represented as 0.0 (false) / 1.0 (true).
	var blockStart = make([]int, len(ir.Blocks))
	uses := countVRegUses(ir)
	var ops []uop
	type patchEntry struct {
		opIdx int
		blkID int
	}
	var patches []patchEntry

	var hasSelfCall bool
	for bi, blk := range ir.Blocks {
		if blk == nil {
			blockStart[bi] = -1
			continue
		}
		blockStart[bi] = len(ops)
		for _, ins := range blk.Instrs {
			switch ins.Op {
			case IRParam, IRGuardNum:
				// Entry guards check all params are *NumberValue before starting.
				continue
			case IRGetFree:
				// Skip dead self-reference load left after IRSelfCallNum specialization.
				if ir.SelfName != "" && ir.SourceBC != nil && ins.Idx < len(ir.SourceBC.Names) && ir.SourceBC.Names[ins.Idx] == ir.SelfName && uses[ins.Dst] == 0 {
					continue
				}
				return nil
			case IRConstNum:
				ops = append(ops, uop{op: uopConstNum, dst: int(ins.Dst), num: ins.Num})
			case IRConstBool:
				var n float64
				if ins.Bool {
					n = 1
				}
				ops = append(ops, uop{op: uopConstBool, dst: int(ins.Dst), num: n})
			case IRMove:
				ops = append(ops, uop{op: uopMove, dst: int(ins.Dst), src1: int(ins.Src1)})
			case IRAddNum:
				ops = append(ops, uop{op: uopAdd, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRSubNum:
				ops = append(ops, uop{op: uopSub, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRMulNum:
				ops = append(ops, uop{op: uopMul, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRDivNum:
				ops = append(ops, uop{op: uopDiv, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRModNum:
				ops = append(ops, uop{op: uopMod, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRNegNum:
				ops = append(ops, uop{op: uopNeg, dst: int(ins.Dst), src1: int(ins.Src1)})
			case IRBitAndNum:
				ops = append(ops, uop{op: uopBitAnd, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRBitOrNum:
				ops = append(ops, uop{op: uopBitOr, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRBitXorNum:
				ops = append(ops, uop{op: uopBitXor, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRShlNum:
				ops = append(ops, uop{op: uopShl, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRShrNum:
				ops = append(ops, uop{op: uopShr, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRUShrNum:
				ops = append(ops, uop{op: uopUShr, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRLtNum:
				ops = append(ops, uop{op: uopLt, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRLteNum:
				ops = append(ops, uop{op: uopLte, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRGtNum:
				ops = append(ops, uop{op: uopGt, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRGteNum:
				ops = append(ops, uop{op: uopGte, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IREqNum:
				ops = append(ops, uop{op: uopEq, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRNeqNum:
				ops = append(ops, uop{op: uopNeq, dst: int(ins.Dst), src1: int(ins.Src1), src2: int(ins.Src2)})
			case IRNot:
				ops = append(ops, uop{op: uopNot, dst: int(ins.Dst), src1: int(ins.Src1)})
			case IRJump:
				patches = append(patches, patchEntry{len(ops), ins.Target})
				ops = append(ops, uop{op: uopJump})
			case IRBranchIfFalse:
				patches = append(patches, patchEntry{len(ops), ins.Target})
				ops = append(ops, uop{op: uopBrFalse, src1: int(ins.Src1)})
				patches = append(patches, patchEntry{len(ops), ins.Alt})
				ops = append(ops, uop{op: uopJump})
			case IRBranchIfTrue:
				patches = append(patches, patchEntry{len(ops), ins.Target})
				ops = append(ops, uop{op: uopBrTrue, src1: int(ins.Src1)})
				patches = append(patches, patchEntry{len(ops), ins.Alt})
				ops = append(ops, uop{op: uopJump})
			case IRBranchLtNum, IRBranchLteNum, IRBranchGtNum, IRBranchGteNum:
				var kind uopKind
				switch ins.Op {
				case IRBranchLtNum:
					kind = uopBrLt
				case IRBranchLteNum:
					kind = uopBrLte
				case IRBranchGtNum:
					kind = uopBrGt
				case IRBranchGteNum:
					kind = uopBrGte
				}
				patches = append(patches, patchEntry{len(ops), ins.Target})
				ops = append(ops, uop{op: kind, src1: int(ins.Src1), src2: int(ins.Src2)})
				patches = append(patches, patchEntry{len(ops), ins.Alt})
				ops = append(ops, uop{op: uopJump})
			case IRSelfCallNum:
				hasSelfCall = true
				args := make([]int, len(ins.Args))
				for i, a := range ins.Args {
					args[i] = int(a)
				}
				ops = append(ops, uop{op: uopSelfCall, dst: int(ins.Dst), args: args})
			case IRReturn:
				if ir.RegTypes[ins.Src1] != IRTypeNumber {
					return nil
				}
				ops = append(ops, uop{op: uopReturn, src1: int(ins.Src1)})
			default:
				return nil
			}
		}
	}

	// Patch block IDs to direct PC indices, dropping redundant fallthrough jumps.
	for _, p := range patches {
		if p.blkID < 0 || p.blkID >= len(blockStart) || blockStart[p.blkID] < 0 {
			return nil
		}
		ops[p.opIdx].tgt = blockStart[p.blkID]
	}

	// Ensure every parameter has numeric feedback so entry guards are valid.
	for p := 0; p < ir.NumParams; p++ {
		if p >= len(ir.ParamFeedback) || ir.ParamFeedback[p] != FBNumber {
			return nil
		}
	}
	return &unboxedNumericCode{
		numParams:   ir.NumParams,
		numRegs:     ir.NumRegs,
		hasSelfCall: hasSelfCall,
		selfName:    ir.SelfName,
		ops:         ops,
	}
}

func (u *unboxedNumericCode) Execute(agent *Agent, fn *ECMAScriptFunction, bc *BytecodeFunc, thisArg Value, args []Value) (CompletionValue, bool) {
	if len(args) < u.numParams {
		return CompletionValue{}, false
	}
	if u.hasSelfCall && u.selfName != "" {
		resolved, errVal := vmGetFree(agent, fn.Environment, u.selfName, nil)
		if errVal != nil {
			return CompletionValue{}, false
		}
		if ov, ok := resolved.(*ObjectValue); !ok || ov.Object != fn.Ref() {
			return CompletionValue{}, false
		}
	}
	base := agent.jitF64Base
	needed := base + u.numRegs
	if len(agent.jitF64Stack) < needed {
		newCap := needed * 2
		if newCap < 256 {
			newCap = 256
		}
		grown := make([]float64, newCap)
		copy(grown, agent.jitF64Stack)
		agent.jitF64Stack = grown
	}
	stack := agent.jitF64Stack
	for i := 0; i < u.numParams; i++ {
		nv, ok := args[i].(*NumberValue)
		if !ok {
			return CompletionValue{}, false
		}
		stack[base+i] = float64(nv.Data)
	}
	agent.jitF64Base = needed
	defer func() {
		agent.jitF64Base = base
	}()
	res, ok := u.execF64(&agent.jitF64Stack, base, 0)
	if !ok {
		var co CompletionValue
		return co.ThrowRangeError(agent, "Maximum call stack size exceeded"), true
	}
	return NewNumberValue(JSNumber(res)).ToCompletion(), true
}

func (u *unboxedNumericCode) execF64(stackPtr *[]float64, base, depth int) (float64, bool) {
	if depth > maxVMCallDepth {
		return 0, false
	}
	stack := *stackPtr
	regs := stack[base : base+u.numRegs]
	ops := u.ops
	pc := 0
	for pc < len(ops) {
		ins := ops[pc]
		pc++
		switch ins.op {
		case uopConstNum, uopConstBool:
			regs[ins.dst] = ins.num
		case uopMove:
			regs[ins.dst] = regs[ins.src1]
		case uopAdd:
			regs[ins.dst] = regs[ins.src1] + regs[ins.src2]
		case uopSub:
			regs[ins.dst] = regs[ins.src1] - regs[ins.src2]
		case uopMul:
			regs[ins.dst] = regs[ins.src1] * regs[ins.src2]
		case uopDiv:
			regs[ins.dst] = regs[ins.src1] / regs[ins.src2]
		case uopMod:
			regs[ins.dst] = math.Mod(regs[ins.src1], regs[ins.src2])
		case uopNeg:
			regs[ins.dst] = -regs[ins.src1]
		case uopBitAnd:
			regs[ins.dst] = float64(jsFloatToInt32(regs[ins.src1]) & jsFloatToInt32(regs[ins.src2]))
		case uopBitOr:
			regs[ins.dst] = float64(jsFloatToInt32(regs[ins.src1]) | jsFloatToInt32(regs[ins.src2]))
		case uopBitXor:
			regs[ins.dst] = float64(jsFloatToInt32(regs[ins.src1]) ^ jsFloatToInt32(regs[ins.src2]))
		case uopShl:
			regs[ins.dst] = float64(jsFloatToInt32(regs[ins.src1]) << (uint32(jsFloatToInt32(regs[ins.src2])) & 31))
		case uopShr:
			regs[ins.dst] = float64(jsFloatToInt32(regs[ins.src1]) >> (uint32(jsFloatToInt32(regs[ins.src2])) & 31))
		case uopUShr:
			regs[ins.dst] = float64(uint32(jsFloatToInt32(regs[ins.src1])) >> (uint32(jsFloatToInt32(regs[ins.src2])) & 31))
		case uopLt:
			if regs[ins.src1] < regs[ins.src2] {
				regs[ins.dst] = 1
			} else {
				regs[ins.dst] = 0
			}
		case uopLte:
			if regs[ins.src1] <= regs[ins.src2] {
				regs[ins.dst] = 1
			} else {
				regs[ins.dst] = 0
			}
		case uopGt:
			if regs[ins.src1] > regs[ins.src2] {
				regs[ins.dst] = 1
			} else {
				regs[ins.dst] = 0
			}
		case uopGte:
			if regs[ins.src1] >= regs[ins.src2] {
				regs[ins.dst] = 1
			} else {
				regs[ins.dst] = 0
			}
		case uopEq:
			if regs[ins.src1] == regs[ins.src2] {
				regs[ins.dst] = 1
			} else {
				regs[ins.dst] = 0
			}
		case uopNeq:
			if regs[ins.src1] != regs[ins.src2] {
				regs[ins.dst] = 1
			} else {
				regs[ins.dst] = 0
			}
		case uopNot:
			if regs[ins.src1] == 0 || math.IsNaN(regs[ins.src1]) {
				regs[ins.dst] = 1
			} else {
				regs[ins.dst] = 0
			}
		case uopJump:
			pc = ins.tgt
		case uopBrFalse:
			if regs[ins.src1] == 0 || math.IsNaN(regs[ins.src1]) {
				pc = ins.tgt
			}
		case uopBrTrue:
			if regs[ins.src1] != 0 && !math.IsNaN(regs[ins.src1]) {
				pc = ins.tgt
			}
		case uopBrLt:
			if !(regs[ins.src1] < regs[ins.src2]) {
				pc = ins.tgt
			}
		case uopBrLte:
			if !(regs[ins.src1] <= regs[ins.src2]) {
				pc = ins.tgt
			}
		case uopBrGt:
			if !(regs[ins.src1] > regs[ins.src2]) {
				pc = ins.tgt
			}
		case uopBrGte:
			if !(regs[ins.src1] >= regs[ins.src2]) {
				pc = ins.tgt
			}
		case uopSelfCall:
			nextBase := base + u.numRegs
			if nextBase+u.numRegs > len(stack) {
				grown := make([]float64, len(stack)*2+u.numRegs)
				copy(grown, stack)
				*stackPtr = grown
				stack = grown
				regs = stack[base : base+u.numRegs]
			}
			subRegs := stack[nextBase : nextBase+u.numRegs]
			for i, a := range ins.args {
				subRegs[i] = regs[a]
			}
			subRes, ok := u.execF64(stackPtr, nextBase, depth+1)
			if !ok {
				return 0, false
			}
			stack = *stackPtr
			regs = stack[base : base+u.numRegs]
			regs[ins.dst] = subRes
		case uopReturn:
			return regs[ins.src1], true
		}
	}
	return math.NaN(), true
}

// ---------------------------------------------------------------------------
// Path B: Dual-representation 3-address register JIT ("register-jit")
// ---------------------------------------------------------------------------

type regKind uint8

const (
	regKindVal regKind = iota
	regKindNum
	regKindBool
)

type jitReg struct {
	kind regKind
	num  float64
	b    bool
	val  Value
}

func (r *jitReg) setNum(n float64) {
	r.kind = regKindNum
	r.num = n
	r.val = nil
}

func (r *jitReg) setBool(b bool) {
	r.kind = regKindBool
	r.b = b
	r.val = nil
}

func (r *jitReg) setVal(v Value) {
	if nv, ok := v.(*NumberValue); ok {
		r.kind = regKindNum
		r.num = float64(nv.Data)
		r.val = v
		return
	}
	if bv, ok := v.(*BooleanValue); ok {
		r.kind = regKindBool
		r.b = bv.Data
		r.val = v
		return
	}
	r.kind = regKindVal
	r.val = v
}

func (r *jitReg) asValue() Value {
	if r.val != nil {
		return r.val
	}
	switch r.kind {
	case regKindNum:
		r.val = NewNumberValue(JSNumber(r.num))
		return r.val
	case regKindBool:
		r.val = NewBooleanValue(r.b)
		return r.val
	default:
		return UndefinedValue
	}
}

func (r *jitReg) asBool() bool {
	switch r.kind {
	case regKindBool:
		return r.b
	case regKindNum:
		return r.num != 0 && !math.IsNaN(r.num)
	default:
		if r.val == nil {
			return false
		}
		return r.val.ToBoolean()
	}
}

type regOp struct {
	IRInstr
	tgtPC int
	altPC int
}

type registerJITCode struct {
	numParams int
	numRegs   int
	ops       []regOp
}

func (r *registerJITCode) Kind() string { return "register-jit" }

func compileRegisterJIT(ir *IRFunction) *registerJITCode {
	blockStart := make([]int, len(ir.Blocks))
	var ops []regOp
	for bi, blk := range ir.Blocks {
		if blk == nil {
			blockStart[bi] = -1
			continue
		}
		blockStart[bi] = len(ops)
		for _, ins := range blk.Instrs {
			ops = append(ops, regOp{IRInstr: ins})
		}
	}
	for i := range ops {
		ins := &ops[i]
		if ins.Target >= 0 && ins.Target < len(blockStart) {
			ins.tgtPC = blockStart[ins.Target]
		}
		if ins.Alt >= 0 && ins.Alt < len(blockStart) {
			ins.altPC = blockStart[ins.Alt]
		}
	}
	return &registerJITCode{
		numParams: ir.NumParams,
		numRegs:   ir.NumRegs,
		ops:       ops,
	}
}

func (rj *registerJITCode) Execute(agent *Agent, fn *ECMAScriptFunction, bc *BytecodeFunc, thisArg Value, args []Value) (co CompletionValue, ok bool) {
	var regBuf [32]jitReg
	var regs []jitReg
	if rj.numRegs <= len(regBuf) {
		regs = regBuf[:rj.numRegs]
	} else {
		regs = make([]jitReg, rj.numRegs)
	}

	defer func() {
		if r := recover(); r != nil {
			if val, isVal := r.(Value); isVal {
				co = CompletionValue{t: CompletionTypeThrow, err: val}
				ok = true
			} else {
				panic(r)
			}
		}
	}()

	var vmHelper *VM
	getVM := func() *VM {
		if vmHelper == nil {
			vmHelper = NewVM2(agent)
		}
		return vmHelper
	}

	ops := rj.ops
	pc := 0
	for pc < len(ops) {
		ins := ops[pc]
		pc++
		switch ins.Op {
		case IRParam:
			if ins.Idx < len(args) && args[ins.Idx] != nil {
				regs[ins.Dst].setVal(args[ins.Idx])
			} else {
				regs[ins.Dst].setVal(UndefinedValue)
			}
		case IRGuardNum:
			if regs[ins.Src1].kind != regKindNum {
				return CompletionValue{}, false // clean deoptimization!
			}
		case IRConstNum:
			regs[ins.Dst].setNum(ins.Num)
		case IRConstBool:
			regs[ins.Dst].setBool(ins.Bool)
		case IRConstVal:
			if ins.Idx == -1 {
				regs[ins.Dst].setVal(thisArg)
			} else {
				regs[ins.Dst].setVal(ins.Val)
			}
		case IRMove:
			regs[ins.Dst] = regs[ins.Src1]

		case IRAddNum:
			regs[ins.Dst].setNum(regs[ins.Src1].num + regs[ins.Src2].num)
		case IRSubNum:
			regs[ins.Dst].setNum(regs[ins.Src1].num - regs[ins.Src2].num)
		case IRMulNum:
			regs[ins.Dst].setNum(regs[ins.Src1].num * regs[ins.Src2].num)
		case IRDivNum:
			regs[ins.Dst].setNum(regs[ins.Src1].num / regs[ins.Src2].num)
		case IRModNum:
			regs[ins.Dst].setNum(math.Mod(regs[ins.Src1].num, regs[ins.Src2].num))
		case IRNegNum:
			regs[ins.Dst].setNum(-regs[ins.Src1].num)
		case IRBitAndNum:
			regs[ins.Dst].setNum(float64(jsFloatToInt32(regs[ins.Src1].num) & jsFloatToInt32(regs[ins.Src2].num)))
		case IRBitOrNum:
			regs[ins.Dst].setNum(float64(jsFloatToInt32(regs[ins.Src1].num) | jsFloatToInt32(regs[ins.Src2].num)))
		case IRBitXorNum:
			regs[ins.Dst].setNum(float64(jsFloatToInt32(regs[ins.Src1].num) ^ jsFloatToInt32(regs[ins.Src2].num)))
		case IRShlNum:
			regs[ins.Dst].setNum(float64(jsFloatToInt32(regs[ins.Src1].num) << (uint32(jsFloatToInt32(regs[ins.Src2].num)) & 31)))
		case IRShrNum:
			regs[ins.Dst].setNum(float64(jsFloatToInt32(regs[ins.Src1].num) >> (uint32(jsFloatToInt32(regs[ins.Src2].num)) & 31)))
		case IRUShrNum:
			regs[ins.Dst].setNum(float64(uint32(jsFloatToInt32(regs[ins.Src1].num)) >> (uint32(jsFloatToInt32(regs[ins.Src2].num)) & 31)))
		case IRAddStr:
			regs[ins.Dst].setVal(NewStringValue(regs[ins.Src1].asValue().(*StringValue).Data + regs[ins.Src2].asValue().(*StringValue).Data))

		case IRLtNum:
			regs[ins.Dst].setBool(regs[ins.Src1].num < regs[ins.Src2].num)
		case IRLteNum:
			regs[ins.Dst].setBool(regs[ins.Src1].num <= regs[ins.Src2].num)
		case IRGtNum:
			regs[ins.Dst].setBool(regs[ins.Src1].num > regs[ins.Src2].num)
		case IRGteNum:
			regs[ins.Dst].setBool(regs[ins.Src1].num >= regs[ins.Src2].num)
		case IREqNum:
			regs[ins.Dst].setBool(regs[ins.Src1].num == regs[ins.Src2].num)
		case IRNeqNum:
			regs[ins.Dst].setBool(regs[ins.Src1].num != regs[ins.Src2].num)

		case IRAdd:
			if regs[ins.Src1].kind == regKindNum && regs[ins.Src2].kind == regKindNum {
				regs[ins.Dst].setNum(regs[ins.Src1].num + regs[ins.Src2].num)
				continue
			}
			l, r := regs[ins.Src1].asValue(), regs[ins.Src2].asValue()
			if ls, ok1 := l.(*StringValue); ok1 {
				if rs, ok2 := r.(*StringValue); ok2 {
					regs[ins.Dst].setVal(NewStringValue(ls.Data + rs.Data))
					continue
				}
			}
			res := getVM().ApplyStringOrNumericBinaryOperator(l, r, BinaryOperatorAddition)
			if res.IsAbrupt() {
				return res, true
			}
			regs[ins.Dst].setVal(res.value)
		case IRSub, IRMul, IRDiv, IRMod, IRBitAnd, IRBitOr, IRBitXor, IRShl, IRShr, IRUShr:
			if regs[ins.Src1].kind == regKindNum && regs[ins.Src2].kind == regKindNum {
				switch ins.Op {
				case IRSub:
					regs[ins.Dst].setNum(regs[ins.Src1].num - regs[ins.Src2].num)
				case IRMul:
					regs[ins.Dst].setNum(regs[ins.Src1].num * regs[ins.Src2].num)
				case IRDiv:
					regs[ins.Dst].setNum(regs[ins.Src1].num / regs[ins.Src2].num)
				case IRMod:
					regs[ins.Dst].setNum(math.Mod(regs[ins.Src1].num, regs[ins.Src2].num))
				case IRBitAnd:
					regs[ins.Dst].setNum(float64(jsFloatToInt32(regs[ins.Src1].num) & jsFloatToInt32(regs[ins.Src2].num)))
				case IRBitOr:
					regs[ins.Dst].setNum(float64(jsFloatToInt32(regs[ins.Src1].num) | jsFloatToInt32(regs[ins.Src2].num)))
				case IRBitXor:
					regs[ins.Dst].setNum(float64(jsFloatToInt32(regs[ins.Src1].num) ^ jsFloatToInt32(regs[ins.Src2].num)))
				case IRShl:
					regs[ins.Dst].setNum(float64(jsFloatToInt32(regs[ins.Src1].num) << (uint32(jsFloatToInt32(regs[ins.Src2].num)) & 31)))
				case IRShr:
					regs[ins.Dst].setNum(float64(jsFloatToInt32(regs[ins.Src1].num) >> (uint32(jsFloatToInt32(regs[ins.Src2].num)) & 31)))
				case IRUShr:
					regs[ins.Dst].setNum(float64(uint32(jsFloatToInt32(regs[ins.Src1].num)) >> (uint32(jsFloatToInt32(regs[ins.Src2].num)) & 31)))
				}
				continue
			}
			res := getVM().ApplyStringOrNumericBinaryOperator(regs[ins.Src1].asValue(), regs[ins.Src2].asValue(), irToBinaryOp(ins.Op))
			if res.IsAbrupt() {
				return res, true
			}
			regs[ins.Dst].setVal(res.value)
		case IRNeg:
			if regs[ins.Src1].kind == regKindNum {
				regs[ins.Dst].setNum(-regs[ins.Src1].num)
				continue
			}
			num := ToNumeric(agent, regs[ins.Src1].asValue())
			if num.IsAbrupt() {
				return num, true
			}
			if n, isN := num.value.(*NumberValue); isN {
				regs[ins.Dst].setNum(-float64(n.Data))
			} else {
				regs[ins.Dst].setVal(num.value.(*BigIntValue).UnaryMinus())
			}
		case IRNot:
			regs[ins.Dst].setBool(!regs[ins.Src1].asBool())
		case IRTypeof:
			regs[ins.Dst].setVal(NewStringValue(regs[ins.Src1].asValue().TypeString()))
		case IRStrictEq:
			if regs[ins.Src1].kind == regKindNum && regs[ins.Src2].kind == regKindNum {
				regs[ins.Dst].setBool(regs[ins.Src1].num == regs[ins.Src2].num)
			} else {
				regs[ins.Dst].setBool(IsStrictlyEqual(regs[ins.Src1].asValue(), regs[ins.Src2].asValue()))
			}
		case IRStrictNeq:
			if regs[ins.Src1].kind == regKindNum && regs[ins.Src2].kind == regKindNum {
				regs[ins.Dst].setBool(regs[ins.Src1].num != regs[ins.Src2].num)
			} else {
				regs[ins.Dst].setBool(!IsStrictlyEqual(regs[ins.Src1].asValue(), regs[ins.Src2].asValue()))
			}
		case IRLt, IRLte, IRGt, IRGte:
			if regs[ins.Src1].kind == regKindNum && regs[ins.Src2].kind == regKindNum {
				switch ins.Op {
				case IRLt:
					regs[ins.Dst].setBool(regs[ins.Src1].num < regs[ins.Src2].num)
				case IRLte:
					regs[ins.Dst].setBool(regs[ins.Src1].num <= regs[ins.Src2].num)
				case IRGt:
					regs[ins.Dst].setBool(regs[ins.Src1].num > regs[ins.Src2].num)
				case IRGte:
					regs[ins.Dst].setBool(regs[ins.Src1].num >= regs[ins.Src2].num)
				}
				continue
			}
			l, r := regs[ins.Src1].asValue(), regs[ins.Src2].asValue()
			var lt CompletionValue
			switch ins.Op {
			case IRLt:
				lt = IsLessThan(agent, l, r, IsLessThanOrderLeftFirst)
			case IRLte:
				lt = IsLessThan(agent, r, l, IsLessThanOrderRightFirst)
			case IRGt:
				lt = IsLessThan(agent, r, l, IsLessThanOrderRightFirst)
			case IRGte:
				lt = IsLessThan(agent, l, r, IsLessThanOrderLeftFirst)
			}
			if lt.IsAbrupt() {
				return lt, true
			}
			if ins.Op == IRLt || ins.Op == IRGt {
				regs[ins.Dst].setBool(lt.value == TrueValue)
			} else {
				regs[ins.Dst].setBool(lt.value == FalseValue)
			}

		case IRJump:
			pc = ins.tgtPC
		case IRBranchIfFalse:
			if !regs[ins.Src1].asBool() {
				pc = ins.tgtPC
			} else {
				pc = ins.altPC
			}
		case IRBranchIfTrue:
			if regs[ins.Src1].asBool() {
				pc = ins.tgtPC
			} else {
				pc = ins.altPC
			}
		case IRBranchIfNullish:
			if IsUndefinedOrNull(regs[ins.Src1].asValue()) {
				pc = ins.tgtPC
			} else {
				pc = ins.altPC
			}
		case IRBranchIfNotNullish:
			if !IsUndefinedOrNull(regs[ins.Src1].asValue()) {
				pc = ins.tgtPC
			} else {
				pc = ins.altPC
			}
		case IRBranchLtNum:
			if !(regs[ins.Src1].num < regs[ins.Src2].num) {
				pc = ins.tgtPC
			} else {
				pc = ins.altPC
			}
		case IRBranchLteNum:
			if !(regs[ins.Src1].num <= regs[ins.Src2].num) {
				pc = ins.tgtPC
			} else {
				pc = ins.altPC
			}
		case IRBranchGtNum:
			if !(regs[ins.Src1].num > regs[ins.Src2].num) {
				pc = ins.tgtPC
			} else {
				pc = ins.altPC
			}
		case IRBranchGteNum:
			if !(regs[ins.Src1].num >= regs[ins.Src2].num) {
				pc = ins.tgtPC
			} else {
				pc = ins.altPC
			}

		case IRReturn:
			return CompletionValue{value: regs[ins.Src1].asValue()}, true
		case IRThrow:
			return CompletionValue{t: CompletionTypeThrow, err: regs[ins.Src1].asValue()}, true

		case IRGetProp:
			objVal := regs[ins.Src1].asValue()
			key := bc.PropKeys[ins.Idx]
			if ov, ok := objVal.(*ObjectValue); ok {
				if arr, ok := ov.Object.(*ArrayObject); ok && arr.isPacked && key.Value == "length" {
					regs[ins.Dst].setNum(float64(len(arr.packed)))
					continue
				}
			}
			val, errVal := vmGetProp(agent, objVal, key, nil)
			if errVal != nil {
				return CompletionValue{t: CompletionTypeThrow, err: errVal}, true
			}
			regs[ins.Dst].setVal(val)
		case IRSetProp:
			v := regs[ins.Src2].asValue()
			if errVal := vmSetProp(agent, regs[ins.Src1].asValue(), bc.PropKeys[ins.Idx], v, nil); errVal != nil {
				return CompletionValue{t: CompletionTypeThrow, err: errVal}, true
			}
			regs[ins.Dst].setVal(v)
		case IRInitProp:
			v := regs[ins.Src2].asValue()
			MustGetObject(regs[ins.Src1].asValue()).CreateDataPropertyOrThrow(bc.PropKeys[ins.Idx], v)
		case IRGetIndex:
			if regs[ins.Src2].kind == regKindNum && regs[ins.Src1].kind == regKindVal {
				if ov, ok := regs[ins.Src1].val.(*ObjectValue); ok {
					if arr, ok := ov.Object.(*ArrayObject); ok && arr.isPacked {
						idx := int(regs[ins.Src2].num)
						if idx >= 0 && float64(idx) == regs[ins.Src2].num && idx < len(arr.packed) {
							regs[ins.Dst].setNum(arr.packed[idx])
							continue
						}
					}
				}
			}
			val, errVal := vmGetIndex(agent, regs[ins.Src1].asValue(), regs[ins.Src2].asValue())
			if errVal != nil {
				return CompletionValue{t: CompletionTypeThrow, err: errVal}, true
			}
			regs[ins.Dst].setVal(val)
		case IRSetIndex:
			v := regs[ins.Args[0]].asValue()
			if errVal := vmSetIndex(agent, regs[ins.Src1].asValue(), regs[ins.Src2].asValue(), v); errVal != nil {
				return CompletionValue{t: CompletionTypeThrow, err: errVal}, true
			}
			regs[ins.Dst].setVal(v)
		case IRGetUpvalue:
			if ins.Idx < len(fn.vmUpvalues) && fn.vmUpvalues[ins.Idx] != nil {
				b := fn.vmUpvalues[ins.Idx]
				if b.Value == nil {
					return CompletionValue{t: CompletionTypeThrow, err: agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")}, true
				}
				regs[ins.Dst].setVal(b.Value)
			} else {
				val, errVal := vmGetFree(agent, fn.Environment, bc.Upvalues[ins.Idx].Name, nil)
				if errVal != nil {
					return CompletionValue{t: CompletionTypeThrow, err: errVal}, true
				}
				regs[ins.Dst].setVal(val)
			}
		case IRSetUpvalue:
			v := regs[ins.Src1].asValue()
			if ins.Idx < len(fn.vmUpvalues) && fn.vmUpvalues[ins.Idx] != nil {
				b := fn.vmUpvalues[ins.Idx]
				if b.Value == nil {
					return CompletionValue{t: CompletionTypeThrow, err: agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")}, true
				}
				if !b.Mutable {
					return CompletionValue{t: CompletionTypeThrow, err: agent.ThrowTypeError("Assignment to constant variable")}, true
				}
				b.Value = v
			} else if errVal := vmSetFree(agent, fn.Environment, bc.Upvalues[ins.Idx].Name, v, false, nil); errVal != nil {
				return CompletionValue{t: CompletionTypeThrow, err: errVal}, true
			}
		case IRGetFree:
			val, errVal := vmGetFree(agent, fn.Environment, bc.Names[ins.Idx], nil)
			if errVal != nil {
				return CompletionValue{t: CompletionTypeThrow, err: errVal}, true
			}
			regs[ins.Dst].setVal(val)
		case IRSetFree:
			if errVal := vmSetFree(agent, fn.Environment, bc.Names[ins.Idx], regs[ins.Src1].asValue(), false, nil); errVal != nil {
				return CompletionValue{t: CompletionTypeThrow, err: errVal}, true
			}
		case IRNewArray:
			elems := make([]Value, len(ins.Args))
			for i, a := range ins.Args {
				elems[i] = regs[a].asValue()
			}
			regs[ins.Dst].setVal(CreateArrayFromList(agent, elems).ToValue())
		case IRNewObject:
			regs[ins.Dst].setVal(OrdinaryObjectCreate(agent, agent.CurrentRealm().Intrinsics.ObjectPrototype, nil).ToValue())
		case IRClosure:
			childBC := bc.Children[ins.Idx]
			meta := bc.ChildAST[ins.Idx]
			realm := agent.CurrentRealm()
			closure := OrdinaryFunctionCreate(
				agent,
				realm.Intrinsics.FunctionPrototype,
				meta.sourceText,
				meta.params,
				meta.body,
				meta.thisMode,
				fn.Environment,
				nil,
			)
			if !meta.isArrow {
				MakeConstructor(closure, true, nil)
			}
			if meta.name != "" {
				SetFunctionName(closure, NewStringPropertyKey(meta.name), "")
			}
			closure.vmBytecode = childBC
			closure.vmCompileChecked = true
			if len(childBC.Upvalues) > 0 {
				uvs := make([]*Binding, len(childBC.Upvalues))
				for i, u := range childBC.Upvalues {
					if !u.IsLocal && u.Index < len(fn.vmUpvalues) {
						uvs[i] = fn.vmUpvalues[u.Index]
					}
				}
				closure.vmUpvalues = uvs
			}
			regs[ins.Dst].setVal(closure.ToValue())
		case IRSelfCallNum:
			callArgs := make([]Value, len(ins.Args))
			for i, a := range ins.Args {
				callArgs[i] = regs[a].asValue()
			}
			res := vmCall(agent, fn.ToValue(), UndefinedValue, callArgs)
			if res.IsAbrupt() {
				return res, true
			}
			regs[ins.Dst].setVal(res.value)
		case IRCall:
			callArgs := make([]Value, len(ins.Args))
			for i, a := range ins.Args {
				callArgs[i] = regs[a].asValue()
			}
			res := vmCall(agent, regs[ins.Src1].asValue(), UndefinedValue, callArgs)
			if res.IsAbrupt() {
				return res, true
			}
			regs[ins.Dst].setVal(res.value)
		case IRCallMethod:
			callArgs := make([]Value, len(ins.Args))
			for i, a := range ins.Args {
				callArgs[i] = regs[a].asValue()
			}
			res := vmCall(agent, regs[ins.Src2].asValue(), regs[ins.Src1].asValue(), callArgs)
			if res.IsAbrupt() {
				return res, true
			}
			regs[ins.Dst].setVal(res.value)
		}
	}
	return UndefinedValue.ToCompletion(), true
}

func irToBinaryOp(op IROp) BinaryOperator {
	switch op {
	case IRAdd:
		return BinaryOperatorAddition
	case IRSub:
		return BinaryOperatorSubtraction
	case IRMul:
		return BinaryOperatorMultiplication
	case IRDiv:
		return BinaryOperatorDivision
	case IRMod:
		return BinaryOperatorRemainder
	case IRBitAnd:
		return BinaryOperatorBitwiseAnd
	case IRBitOr:
		return BinaryOperatorBitwiseOr
	case IRBitXor:
		return BinaryOperatorBitwiseXor
	case IRShl:
		return BinaryOperatorLeftShift
	case IRShr:
		return BinaryOperatorRightShift
	case IRUShr:
		return BinaryOperatorUnsignedRightShift
	default:
		return BinaryOperatorAddition
	}
}
