package coldmoon

import "errors"

var errCannotLowerToIR = errors.New("bytecode function cannot be lowered to Tier-2 IR")

// LowerBytecodeToIR lifts a flat stack-based BytecodeFunc into a basic-block
// 3-address typed register IRFunction, carrying over Tier-1 type feedback.
func LowerBytecodeToIR(bc *BytecodeFunc) (*IRFunction, error) {
	if bc == nil || bc.IsScript || bc.HasCapturedLocals || bc.HasRestParam || len(bc.TryTable) > 0 {
		return nil, errCannotLowerToIR
	}
	code := bc.Code
	if len(code) == 0 {
		return nil, errCannotLowerToIR
	}

	// Reject opcodes not yet lowered to Tier-2 IR so those functions stay fast on Tier-1 VM.
	for _, ins := range code {
		switch ins.Op {
		case OpForOfInit, OpForOfNext, OpForOfClose, OpCloneCell, OpGetCell, OpSetCell, OpInitCell,
			OpExp, OpPos, OpBitNot, OpInstanceof, OpTypeofFree, OpNew, OpEvalNode:
			return nil, errCannotLowerToIR
		}
	}

	// Step 1: Identify basic block leaders.
	leaders := make(map[int]bool)
	leaders[0] = true
	for pc, ins := range code {
		switch ins.Op {
		case OpJump:
			leaders[int(ins.A)] = true
			if pc+1 < len(code) {
				leaders[pc+1] = true
			}
		case OpJumpIfFalse, OpJumpIfTrue, OpJumpIfNullish, OpJumpIfNotNullish:
			leaders[int(ins.A)] = true
			if pc+1 < len(code) {
				leaders[pc+1] = true
			}
		case OpReturn, OpThrow:
			if pc+1 < len(code) {
				leaders[pc+1] = true
			}
		}
	}

	paramFB := append([]TypeFeedback(nil), bc.ParamFeedback...)
	for i := 0; i < len(paramFB) && i < len(bc.ParamStaticTypes); i++ {
		if paramFB[i] == FBNone {
			switch bc.ParamStaticTypes[i] {
			case IRTypeNumber:
				paramFB[i] = FBNumber
			case IRTypeBool:
				paramFB[i] = FBBool
			case IRTypeString:
				paramFB[i] = FBString
			}
		}
	}
	ir := &IRFunction{
		Name:          bc.Name,
		SourceBC:      bc,
		NumParams:     bc.NumParams,
		ParamFeedback: paramFB,
		SelfName:      bc.Name,
	}

	// Reserve one persistent VReg per bytecode local slot.
	localRegs := make([]VReg, bc.NumLocals)
	for i := 0; i < bc.NumLocals; i++ {
		initT := IRTypeAny
		if i < len(bc.LocalStaticTypes) {
			initT = bc.LocalStaticTypes[i]
		}
		localRegs[i] = ir.allocReg(initT)
	}

	// Create IRBlocks mapped by starting PC.
	pcToBlock := make(map[int]*IRBlock)
	var blockPCs []int
	for pc := 0; pc < len(code); pc++ {
		if leaders[pc] {
			blk := ir.newBlock()
			pcToBlock[pc] = blk
			blockPCs = append(blockPCs, pc)
		}
	}

	// Track stack-slot VRegs across block boundaries cleanly (conservative
	// shared stack VReg pool when a block has non-empty entry stack depth).
	var stackRegs []VReg
	ensureStackReg := func(depth int) VReg {
		for len(stackRegs) <= depth {
			stackRegs = append(stackRegs, ir.allocReg(IRTypeAny))
		}
		return stackRegs[depth]
	}

	// Entry parameter definitions in B0.
	entry := pcToBlock[0]
	for i := 0; i < bc.NumParams; i++ {
		entry.Instrs = append(entry.Instrs, IRInstr{
			Op:       IRParam,
			Dst:      localRegs[i],
			Src1:     NoReg,
			Src2:     NoReg,
			Idx:      i,
			Feedback: ir.ParamFeedback[i],
		})
	}

	// Track stack depth per block leader (simple forward pass matching compiler emission).
	entryDepth := make(map[int]int)
	entryDepth[0] = 0
	// Simple fixpoint propagation of stack depths across jump targets.
	changed := true
	for changed {
		changed = false
		for bi, startPC := range blockPCs {
			d, ok := entryDepth[startPC]
			if !ok {
				continue
			}
			endPC := len(code)
			if bi+1 < len(blockPCs) {
				endPC = blockPCs[bi+1]
			}
			cur := d
			terminated := false
			for pc := startPC; pc < endPC; pc++ {
				ins := code[pc]
				if ins.Op == OpJump {
					t := int(ins.A)
					if _, seen := entryDepth[t]; !seen {
						entryDepth[t] = cur
						changed = true
					}
					terminated = true
					break
				}
				if ins.Op == OpJumpIfFalse || ins.Op == OpJumpIfTrue || ins.Op == OpJumpIfNullish || ins.Op == OpJumpIfNotNullish {
					cur--
					t := int(ins.A)
					if _, seen := entryDepth[t]; !seen {
						entryDepth[t] = cur
						changed = true
					}
					if pc+1 < len(code) {
						if _, seen := entryDepth[pc+1]; !seen {
							entryDepth[pc+1] = cur
							changed = true
						}
					}
					terminated = true
					break
				}
				if ins.Op == OpReturn || ins.Op == OpThrow {
					terminated = true
					break
				}
				cur += stackDeltaForLower(ins)
			}
			if !terminated && endPC < len(code) {
				if _, seen := entryDepth[endPC]; !seen {
					entryDepth[endPC] = cur
					changed = true
				}
			}
		}
	}

	// Track which VReg came from `OpGetFree selfName` for direct self-recursion detection.
	for bi, startPC := range blockPCs {
		blk := pcToBlock[startPC]
		endPC := len(code)
		if bi+1 < len(blockPCs) {
			endPC = blockPCs[bi+1]
		}
		sp, reachable := entryDepth[startPC]
		if !reachable {
			continue
		}
		isSelfReg := make(map[VReg]bool)
		var stack []VReg
		for d := 0; d < sp; d++ {
			stack = append(stack, ensureStackReg(d))
		}
		push := func(r VReg) {
			stack = append(stack, r)
		}
		pop := func() VReg {
			top := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			return top
		}
		// Copy stack slot VRegs back to canonical stackRegs before jumping out with live stack.
		syncStack := func() {
			for d, r := range stack {
				canon := ensureStackReg(d)
				if r != canon {
					blk.Instrs = append(blk.Instrs, IRInstr{Op: IRMove, Dst: canon, Src1: r, Src2: NoReg})
					stack[d] = canon
				}
			}
		}

		// Copy any live stack entry aliasing localReg into a fresh temp before
		// mutating localReg (preserves postfix `while (i--)` and `a = (x = 1) + x`).
		detachLocal := func(reg VReg) {
			for d, r := range stack {
				if r == reg {
					tmp := ir.allocReg(IRTypeAny)
					blk.Instrs = append(blk.Instrs, IRInstr{Op: IRMove, Dst: tmp, Src1: reg, Src2: NoReg})
					stack[d] = tmp
				}
			}
		}

		terminated := false
		for pc := startPC; pc < endPC; pc++ {
			ins := code[pc]
			fb := bc.Feedback[pc]
			switch ins.Op {
			case OpConst:
				v := bc.Constants[ins.A]
				if n, ok := v.(*NumberValue); ok {
					dst := ir.allocReg(IRTypeNumber)
					blk.Instrs = append(blk.Instrs, IRInstr{Op: IRConstNum, Dst: dst, Src1: NoReg, Src2: NoReg, Num: float64(n.Data)})
					push(dst)
				} else if b, ok := v.(*BooleanValue); ok {
					dst := ir.allocReg(IRTypeBool)
					blk.Instrs = append(blk.Instrs, IRInstr{Op: IRConstBool, Dst: dst, Src1: NoReg, Src2: NoReg, Bool: b.Data})
					push(dst)
				} else {
					t := IRTypeAny
					if _, ok := v.(*StringValue); ok {
						t = IRTypeString
					}
					dst := ir.allocReg(t)
					blk.Instrs = append(blk.Instrs, IRInstr{Op: IRConstVal, Dst: dst, Src1: NoReg, Src2: NoReg, Val: v})
					push(dst)
				}
			case OpUndefined:
				dst := ir.allocReg(IRTypeNullish)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRConstVal, Dst: dst, Src1: NoReg, Src2: NoReg, Val: UndefinedValue})
				push(dst)
			case OpNull:
				dst := ir.allocReg(IRTypeNullish)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRConstVal, Dst: dst, Src1: NoReg, Src2: NoReg, Val: NullValue})
				push(dst)
			case OpTrue:
				dst := ir.allocReg(IRTypeBool)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRConstBool, Dst: dst, Src1: NoReg, Src2: NoReg, Bool: true})
				push(dst)
			case OpFalse:
				dst := ir.allocReg(IRTypeBool)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRConstBool, Dst: dst, Src1: NoReg, Src2: NoReg, Bool: false})
				push(dst)
			case OpThis:
				dst := ir.allocReg(IRTypeAny)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRConstVal, Dst: dst, Src1: NoReg, Src2: NoReg, Idx: -1}) // sentinel for this
				push(dst)
			case OpPop:
				pop()
			case OpDup:
				top := stack[len(stack)-1]
				push(top)

			case OpGetLocal:
				push(localRegs[ins.A])
			case OpSetLocal:
				val := stack[len(stack)-1]
				detachLocal(localRegs[ins.A])
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRMove, Dst: localRegs[ins.A], Src1: val, Src2: NoReg})
			case OpInitLocal:
				val := pop()
				detachLocal(localRegs[ins.A])
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRMove, Dst: localRegs[ins.A], Src1: val, Src2: NoReg})
			case OpIncLocal:
				detachLocal(localRegs[ins.A])
				one := ir.allocReg(IRTypeNumber)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRConstNum, Dst: one, Src1: NoReg, Src2: NoReg, Num: 1})
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRAdd, Dst: localRegs[ins.A], Src1: localRegs[ins.A], Src2: one, Feedback: fb})
			case OpDecLocal:
				detachLocal(localRegs[ins.A])
				one := ir.allocReg(IRTypeNumber)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRConstNum, Dst: one, Src1: NoReg, Src2: NoReg, Num: 1})
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRSub, Dst: localRegs[ins.A], Src1: localRegs[ins.A], Src2: one, Feedback: fb})

			case OpGetUpvalue:
				dst := ir.allocReg(IRTypeAny)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRGetUpvalue, Dst: dst, Src1: NoReg, Src2: NoReg, Idx: int(ins.A)})
				push(dst)
			case OpSetUpvalue:
				val := stack[len(stack)-1]
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRSetUpvalue, Dst: NoReg, Src1: val, Src2: NoReg, Idx: int(ins.A)})
			case OpGetFree:
				dst := ir.allocReg(IRTypeAny)
				name := bc.Names[ins.A]
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRGetFree, Dst: dst, Src1: NoReg, Src2: NoReg, Idx: int(ins.A)})
				if ir.SelfName != "" && name == ir.SelfName {
					isSelfReg[dst] = true
				}
				push(dst)
			case OpSetFree:
				val := stack[len(stack)-1]
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRSetFree, Dst: NoReg, Src1: val, Src2: NoReg, Idx: int(ins.A)})

			case OpAdd, OpSub, OpMul, OpDiv, OpMod, OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr:
				r := pop()
				l := pop()
				dst := ir.allocReg(IRTypeAny)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: bytecodeBinToIR(ins.Op), Dst: dst, Src1: l, Src2: r, Feedback: fb})
				push(dst)
			case OpStrictEq, OpStrictNeq, OpLt, OpLte, OpGt, OpGte:
				r := pop()
				l := pop()
				dst := ir.allocReg(IRTypeBool)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: bytecodeCmpToIR(ins.Op), Dst: dst, Src1: l, Src2: r, Feedback: fb})
				push(dst)
			case OpNeg:
				v := pop()
				dst := ir.allocReg(IRTypeAny)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRNeg, Dst: dst, Src1: v, Src2: NoReg, Feedback: fb})
				push(dst)
			case OpNot:
				v := pop()
				dst := ir.allocReg(IRTypeBool)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRNot, Dst: dst, Src1: v, Src2: NoReg})
				push(dst)
			case OpTypeof:
				v := pop()
				dst := ir.allocReg(IRTypeString)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRTypeof, Dst: dst, Src1: v, Src2: NoReg})
				push(dst)

			case OpJump:
				syncStack()
				tgt := pcToBlock[int(ins.A)].ID
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRJump, Dst: NoReg, Src1: NoReg, Src2: NoReg, Target: tgt})
				blk.Succs = append(blk.Succs, tgt)
				terminated = true
			case OpJumpIfFalse:
				cond := pop()
				syncStack()
				tgt := pcToBlock[int(ins.A)].ID
				alt := pcToBlock[pc+1].ID
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRBranchIfFalse, Dst: NoReg, Src1: cond, Src2: NoReg, Target: tgt, Alt: alt})
				blk.Succs = append(blk.Succs, tgt, alt)
				terminated = true
			case OpJumpIfTrue:
				cond := pop()
				syncStack()
				tgt := pcToBlock[int(ins.A)].ID
				alt := pcToBlock[pc+1].ID
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRBranchIfTrue, Dst: NoReg, Src1: cond, Src2: NoReg, Target: tgt, Alt: alt})
				blk.Succs = append(blk.Succs, tgt, alt)
				terminated = true
			case OpJumpIfNullish:
				cond := pop()
				syncStack()
				tgt := pcToBlock[int(ins.A)].ID
				alt := pcToBlock[pc+1].ID
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRBranchIfNullish, Dst: NoReg, Src1: cond, Src2: NoReg, Target: tgt, Alt: alt})
				blk.Succs = append(blk.Succs, tgt, alt)
				terminated = true
			case OpJumpIfNotNullish:
				cond := pop()
				syncStack()
				tgt := pcToBlock[int(ins.A)].ID
				alt := pcToBlock[pc+1].ID
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRBranchIfNotNullish, Dst: NoReg, Src1: cond, Src2: NoReg, Target: tgt, Alt: alt})
				blk.Succs = append(blk.Succs, tgt, alt)
				terminated = true
			case OpReturn:
				v := pop()
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRReturn, Dst: NoReg, Src1: v, Src2: NoReg})
				terminated = true
			case OpThrow:
				v := pop()
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRThrow, Dst: NoReg, Src1: v, Src2: NoReg})
				terminated = true

			case OpGetProp:
				obj := pop()
				dst := ir.allocReg(IRTypeAny)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRGetProp, Dst: dst, Src1: obj, Src2: NoReg, Idx: int(ins.A)})
				push(dst)
			case OpSetProp:
				val := pop()
				obj := pop()
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRSetProp, Dst: val, Src1: obj, Src2: val, Idx: int(ins.A)})
				push(val)
			case OpInitProp:
				val := pop()
				obj := stack[len(stack)-1]
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRInitProp, Dst: NoReg, Src1: obj, Src2: val, Idx: int(ins.A)})
			case OpGetIndex:
				key := pop()
				obj := pop()
				dst := ir.allocReg(IRTypeAny)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRGetIndex, Dst: dst, Src1: obj, Src2: key})
				push(dst)
			case OpSetIndex:
				val := pop()
				key := pop()
				obj := pop()
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRSetIndex, Dst: val, Src1: obj, Src2: key, Args: []VReg{val}})
				push(val)
			case OpNewArray:
				n := int(ins.A)
				args := make([]VReg, n)
				for i := n - 1; i >= 0; i-- {
					args[i] = pop()
				}
				dst := ir.allocReg(IRTypeAny)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRNewArray, Dst: dst, Src1: NoReg, Src2: NoReg, Args: args})
				push(dst)
			case OpNewObject:
				dst := ir.allocReg(IRTypeAny)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRNewObject, Dst: dst, Src1: NoReg, Src2: NoReg})
				push(dst)
			case OpClosure:
				dst := ir.allocReg(IRTypeAny)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRClosure, Dst: dst, Src1: NoReg, Src2: NoReg, Idx: int(ins.A)})
				push(dst)
			case OpCall:
				argc := int(ins.A)
				args := make([]VReg, argc)
				for i := argc - 1; i >= 0; i-- {
					args[i] = pop()
				}
				callee := pop()
				dst := ir.allocReg(IRTypeAny)
				op := IRCall
				// Mark candidate direct self-recursion when callee came from OpGetFree(selfName).
				idx := -1
				if isSelfReg[callee] && argc == ir.NumParams {
					idx = -2 // marker for self-call candidate in TypeSpecPass
				}
				blk.Instrs = append(blk.Instrs, IRInstr{Op: op, Dst: dst, Src1: callee, Src2: NoReg, Args: args, Idx: idx})
				push(dst)
			case OpCallMethod:
				argc := int(ins.A)
				args := make([]VReg, argc)
				for i := argc - 1; i >= 0; i-- {
					args[i] = pop()
				}
				callee := pop()
				recv := pop()
				dst := ir.allocReg(IRTypeAny)
				blk.Instrs = append(blk.Instrs, IRInstr{Op: IRCallMethod, Dst: dst, Src1: recv, Src2: callee, Args: args})
				push(dst)
			default:
				return nil, errCannotLowerToIR
			}
			if terminated {
				break
			}
		}
		if !terminated && endPC < len(code) {
			syncStack()
			tgt := pcToBlock[endPC].ID
			blk.Instrs = append(blk.Instrs, IRInstr{Op: IRJump, Dst: NoReg, Src1: NoReg, Src2: NoReg, Target: tgt})
			blk.Succs = append(blk.Succs, tgt)
		}
	}

	return ir, nil
}

func stackDeltaForLower(ins Instruction) int {
	switch ins.Op {
	case OpConst, OpUndefined, OpNull, OpTrue, OpFalse, OpThis, OpDup,
		OpGetLocal, OpGetUpvalue, OpGetFree, OpClosure, OpNewObject:
		return 1
	case OpPop, OpInitLocal, OpSetUpvalue, OpSetFree:
		return -1
	case OpAdd, OpSub, OpMul, OpDiv, OpMod, OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr,
		OpStrictEq, OpStrictNeq, OpLt, OpLte, OpGt, OpGte, OpGetIndex, OpSetProp, OpInitProp:
		return -1
	case OpSetIndex:
		return -2
	case OpNewArray:
		return 1 - int(ins.A)
	case OpCall:
		return -int(ins.A)
	case OpCallMethod:
		return -1 - int(ins.A)
	default:
		return 0
	}
}

func bytecodeBinToIR(op OpCode) IROp {
	switch op {
	case OpAdd:
		return IRAdd
	case OpSub:
		return IRSub
	case OpMul:
		return IRMul
	case OpDiv:
		return IRDiv
	case OpMod:
		return IRMod
	case OpBitAnd:
		return IRBitAnd
	case OpBitOr:
		return IRBitOr
	case OpBitXor:
		return IRBitXor
	case OpShl:
		return IRShl
	case OpShr:
		return IRShr
	case OpUShr:
		return IRUShr
	default:
		return IRAdd
	}
}

func bytecodeCmpToIR(op OpCode) IROp {
	switch op {
	case OpStrictEq:
		return IRStrictEq
	case OpStrictNeq:
		return IRStrictNeq
	case OpLt:
		return IRLt
	case OpLte:
		return IRLte
	case OpGt:
		return IRGt
	case OpGte:
		return IRGte
	default:
		return IRStrictEq
	}
}
