package coldmoon

import (
	"fmt"
	"io"
)

// IRPass represents one modular optimization or specialization pass over IRFunction.
type IRPass interface {
	Name() string
	Run(fn *IRFunction) bool
}

// IRPipeline executes an ordered sequence of IRPass implementations.
type IRPipeline struct {
	Passes []IRPass
}

// DefaultIRPipeline returns the standard Tier-2 optimization pipeline.
func DefaultIRPipeline() *IRPipeline {
	return &IRPipeline{
		Passes: []IRPass{
			SROAPass{},
			ConstFoldPass{},
			TypeSpecPass{},
			DeadCodePass{},
		},
	}
}

// SROAPass performs Scalar Replacement of Aggregates on non-escaping
// IRNewObject values whose uses are exclusively constant-key IRInitProp,
// IRGetProp, and IRSetProp instructions. Each field is replaced with a
// dedicated scalar VReg, eliminating the heap allocation and enabling
// TypeSpecPass to unbox the fields into float64 registers.
type SROAPass struct{}

func (SROAPass) Name() string { return "sroa" }

func (SROAPass) Run(fn *IRFunction) bool {
	if fn == nil || len(fn.Blocks) == 0 {
		return false
	}
	// Step 1: Collect candidate VRegs defined strictly once by IRNewObject.
	defCount := make([]int, fn.NumRegs)
	isNewObj := make([]bool, fn.NumRegs)
	for _, blk := range fn.Blocks {
		if blk == nil {
			continue
		}
		for _, ins := range blk.Instrs {
			if ins.Dst != NoReg && ins.Op != IRSetProp && ins.Op != IRSetIndex {
				defCount[ins.Dst]++
				if ins.Op == IRNewObject {
					isNewObj[ins.Dst] = true
				}
			}
		}
	}
	// Reject candidates that escape or are reassigned/aliased via IRMove.
	candidate := make(map[VReg]bool)
	for r := 0; r < fn.NumRegs; r++ {
		if isNewObj[r] && defCount[r] == 1 {
			candidate[VReg(r)] = true
		}
	}
	if len(candidate) == 0 {
		return false
	}
	reject := func(r VReg) {
		if r != NoReg {
			delete(candidate, r)
		}
	}
	// Track IRMove aliases of candidates so `const o = {};` (which lowers
	// IRNewObject -> IRMove(localO, tmp)) also gets scalar-replaced!
	aliasOf := make(map[VReg]VReg)
	for _, blk := range fn.Blocks {
		if blk == nil {
			continue
		}
		for _, ins := range blk.Instrs {
			if ins.Op == IRMove && candidate[ins.Src1] && defCount[ins.Dst] == 1 && !isNewObj[ins.Dst] {
				aliasOf[ins.Dst] = ins.Src1
			}
		}
	}
	rootOf := func(r VReg) VReg {
		for {
			p, ok := aliasOf[r]
			if !ok {
				return r
			}
			r = p
		}
	}
	// Validate every use of candidates and their aliases.
	for _, blk := range fn.Blocks {
		if blk == nil {
			continue
		}
		for _, ins := range blk.Instrs {
			switch ins.Op {
			case IRNewObject:
				// defining site
			case IRMove:
				if _, isAlias := aliasOf[ins.Dst]; isAlias {
					continue
				}
				reject(rootOf(ins.Src1))
				reject(rootOf(ins.Dst))
			case IRInitProp:
				// Src1 is object, Src2 is value being stored (value escaping into field).
				reject(rootOf(ins.Src2))
				// Src1 is allowed only if it stays a candidate.
			case IRGetProp:
				// Src1 is object, allowed.
			case IRSetProp:
				// Src1 is object; Src2 (value stored) escapes.
				reject(rootOf(ins.Src2))
			default:
				reject(rootOf(ins.Src1))
				reject(rootOf(ins.Src2))
				for _, a := range ins.Args {
					reject(rootOf(a))
				}
			}
		}
	}
	if len(candidate) == 0 {
		return false
	}

	// Step 1b: Ensure every read field has an IRInitProp in B0 (avoids turning
	// reads of missing properties into zero-initialized float64 registers).
	type fieldKey struct {
		obj VReg
		idx int
	}
	initInB0 := make(map[fieldKey]bool)
	if fn.Blocks[0] != nil {
		for _, ins := range fn.Blocks[0].Instrs {
			if ins.Op == IRInitProp {
				if root := rootOf(ins.Src1); candidate[root] {
					initInB0[fieldKey{obj: root, idx: ins.Idx}] = true
				}
			}
		}
	}
	for _, blk := range fn.Blocks {
		if blk == nil {
			continue
		}
		for _, ins := range blk.Instrs {
			if ins.Op == IRGetProp || ins.Op == IRSetProp {
				if root := rootOf(ins.Src1); candidate[root] {
					if !initInB0[fieldKey{obj: root, idx: ins.Idx}] {
						delete(candidate, root)
					}
				}
			}
		}
	}
	if len(candidate) == 0 {
		return false
	}

	// Step 2: Allocate one scalar VReg per (candidateObj, propKeyIdx).
	fieldReg := make(map[fieldKey]VReg)
	getFieldReg := func(obj VReg, idx int) VReg {
		k := fieldKey{obj: obj, idx: idx}
		if r, ok := fieldReg[k]; ok {
			return r
		}
		r := fn.allocReg(IRTypeAny)
		fieldReg[k] = r
		return r
	}

	// Step 3: Rewrite instructions.
	changed := false
	for _, blk := range fn.Blocks {
		if blk == nil {
			continue
		}
		out := blk.Instrs[:0]
		for _, ins := range blk.Instrs {
			switch ins.Op {
			case IRNewObject:
				if candidate[ins.Dst] {
					changed = true
					continue
				}
			case IRMove:
				if root, isAlias := aliasOf[ins.Dst]; isAlias && candidate[root] {
					changed = true
					continue
				}
			case IRInitProp:
				if root := rootOf(ins.Src1); candidate[root] {
					fr := getFieldReg(root, ins.Idx)
					out = append(out, IRInstr{Op: IRMove, Dst: fr, Src1: ins.Src2, Src2: NoReg})
					changed = true
					continue
				}
			case IRGetProp:
				if root := rootOf(ins.Src1); candidate[root] {
					fr := getFieldReg(root, ins.Idx)
					out = append(out, IRInstr{Op: IRMove, Dst: ins.Dst, Src1: fr, Src2: NoReg})
					changed = true
					continue
				}
			case IRSetProp:
				if root := rootOf(ins.Src1); candidate[root] {
					fr := getFieldReg(root, ins.Idx)
					out = append(out, IRInstr{Op: IRMove, Dst: fr, Src1: ins.Src2, Src2: NoReg})
					if ins.Dst != NoReg && ins.Dst != ins.Src2 {
						out = append(out, IRInstr{Op: IRMove, Dst: ins.Dst, Src1: ins.Src2, Src2: NoReg})
					}
					changed = true
					continue
				}
			}
			out = append(out, ins)
		}
		blk.Instrs = out
	}
	return changed
}

// Run executes each pass in sequence, optionally dumping IR snapshots.
func (p *IRPipeline) Run(fn *IRFunction, dump io.Writer) {
	if dump != nil {
		fmt.Fprintf(dump, "-- before passes --\n%s", fn.Dump())
	}
	for _, pass := range p.Passes {
		changed := pass.Run(fn)
		if dump != nil && changed {
			fmt.Fprintf(dump, "-- after %s --\n%s", pass.Name(), fn.Dump())
		}
	}
	if dump != nil {
		fmt.Fprintf(dump, "-- final IR --\n%s", fn.Dump())
	}
}

// ConstFoldPass folds constant numeric arithmetic and simplifies constant branches.
type ConstFoldPass struct{}

func (ConstFoldPass) Name() string { return "const-fold" }

func (ConstFoldPass) Run(fn *IRFunction) bool {
	changed := false
	for _, blk := range fn.Blocks {
		if blk == nil {
			continue
		}
		constNum := make(map[VReg]float64)
		constBool := make(map[VReg]bool)
		// Count how many times a reg is assigned across the whole function before folding locally.
		for i := range blk.Instrs {
			ins := &blk.Instrs[i]
			switch ins.Op {
			case IRConstNum:
				constNum[ins.Dst] = ins.Num
			case IRConstBool:
				constBool[ins.Dst] = ins.Bool
			case IRMove:
				if v, ok := constNum[ins.Src1]; ok {
					constNum[ins.Dst] = v
				} else {
					delete(constNum, ins.Dst)
				}
				if v, ok := constBool[ins.Src1]; ok {
					constBool[ins.Dst] = v
				} else {
					delete(constBool, ins.Dst)
				}
			case IRAdd, IRAddNum, IRSub, IRSubNum, IRMul, IRMulNum, IRDiv, IRDivNum:
				l, ok1 := constNum[ins.Src1]
				r, ok2 := constNum[ins.Src2]
				if ok1 && ok2 {
					var res float64
					switch ins.Op {
					case IRAdd, IRAddNum:
						res = l + r
					case IRSub, IRSubNum:
						res = l - r
					case IRMul, IRMulNum:
						res = l * r
					case IRDiv, IRDivNum:
						res = l / r
					}
					*ins = IRInstr{Op: IRConstNum, Dst: ins.Dst, Src1: NoReg, Src2: NoReg, Num: res}
					fn.RegTypes[ins.Dst] = IRTypeNumber
					constNum[ins.Dst] = res
					delete(constBool, ins.Dst)
					changed = true
				} else if ins.Dst != NoReg {
					delete(constNum, ins.Dst)
					delete(constBool, ins.Dst)
				}
			case IRBranchIfFalse:
				if b, ok := constBool[ins.Src1]; ok {
					tgt := ins.Alt
					if !b {
						tgt = ins.Target
					}
					*ins = IRInstr{Op: IRJump, Dst: NoReg, Src1: NoReg, Src2: NoReg, Target: tgt}
					blk.Succs = []int{tgt}
					changed = true
				}
			case IRBranchIfTrue:
				if b, ok := constBool[ins.Src1]; ok {
					tgt := ins.Alt
					if b {
						tgt = ins.Target
					}
					*ins = IRInstr{Op: IRJump, Dst: NoReg, Src1: NoReg, Src2: NoReg, Target: tgt}
					blk.Succs = []int{tgt}
					changed = true
				}
			default:
				if ins.Dst != NoReg {
					delete(constNum, ins.Dst)
					delete(constBool, ins.Dst)
				}
			}
		}
	}
	return changed
}

// TypeSpecPass propagates known/speculated types, inserts IRGuardNum guards
// driven by Tier-1 feedback, specializes arithmetic/comparison ops, fuses
// compare+branch instructions, and recognizes numeric self-recursion.
type TypeSpecPass struct{}

func (TypeSpecPass) Name() string { return "type-spec" }

func (TypeSpecPass) Run(fn *IRFunction) bool {
	changed := false
	types := fn.RegTypes

	// Step 1: Insert parameter guards at the start of B0 for parameters with FBNumber feedback.
	if len(fn.Blocks) > 0 && fn.Blocks[0] != nil {
		b0 := fn.Blocks[0]
		var guards []IRInstr
		guarded := make(map[VReg]bool)
		for _, ins := range b0.Instrs {
			if ins.Op == IRParam && ins.Idx < len(fn.ParamFeedback) && fn.ParamFeedback[ins.Idx] == FBNumber {
				if types[ins.Dst] != IRTypeNumber {
					types[ins.Dst] = IRTypeNumber
					changed = true
				}
				guarded[ins.Dst] = true
				guards = append(guards, IRInstr{Op: IRGuardNum, Dst: NoReg, Src1: ins.Dst, Src2: NoReg})
			}
		}
		if len(guards) > 0 {
			// Place guards right after the leading IRParam block.
			insertAt := 0
			for insertAt < len(b0.Instrs) && b0.Instrs[insertAt].Op == IRParam {
				insertAt++
			}
			// Avoid duplicating guards on repeated pipeline runs.
			alreadyGuarded := insertAt < len(b0.Instrs) && b0.Instrs[insertAt].Op == IRGuardNum
			if !alreadyGuarded {
				newInstrs := make([]IRInstr, 0, len(b0.Instrs)+len(guards))
				newInstrs = append(newInstrs, b0.Instrs[:insertAt]...)
				newInstrs = append(newInstrs, guards...)
				newInstrs = append(newInstrs, b0.Instrs[insertAt:]...)
				b0.Instrs = newInstrs
			}
		}
	}

	// Step 2: Fixpoint type propagation & instruction specialization.
	// Track whether a register can ever hold a non-numeric value so we don't
	// over-specialize loop-carried registers. Zero-warmup numeric loops like
	// `let i = 0; for (; i < n; i++)` derive numericness from their initializers
	// and operands even when runtime feedback is still FBNone.
	assignedNonNum := make([]bool, len(types))
	for _, blk := range fn.Blocks {
		if blk == nil {
			continue
		}
		for _, ins := range blk.Instrs {
			if ins.Dst == NoReg {
				continue
			}
			switch ins.Op {
			case IRConstNum, IRAddNum, IRSubNum, IRMulNum, IRDivNum, IRModNum, IRNegNum,
				IRBitAndNum, IRBitOrNum, IRBitXorNum, IRShlNum, IRShrNum, IRUShrNum, IRSelfCallNum:
			case IRParam:
				if ins.Idx >= len(fn.ParamFeedback) || fn.ParamFeedback[ins.Idx] != FBNumber {
					assignedNonNum[ins.Dst] = true
				}
			case IRAdd, IRSub, IRMul, IRDiv, IRMod, IRNeg, IRBitAnd, IRBitOr, IRBitXor, IRShl, IRShr, IRUShr:
				// Resolved in the fixpoint below: numeric if operands are numeric (or feedback is FBNumber).
				if ins.Feedback == FBAny || ins.Feedback == FBString || ins.Feedback == FBBool {
					assignedNonNum[ins.Dst] = true
				}
			case IRMove:
				// Checked during propagation.
			default:
				assignedNonNum[ins.Dst] = true
			}
		}
	}
	// Propagate assignedNonNum through IRMove and arithmetic ops (must-be-numeric fixpoint).
	for iter := 0; iter < 8; iter++ {
		dirty := false
		for _, blk := range fn.Blocks {
			if blk == nil {
				continue
			}
			for _, ins := range blk.Instrs {
				if ins.Dst == NoReg || assignedNonNum[ins.Dst] {
					continue
				}
				switch ins.Op {
				case IRMove, IRNeg:
					if ins.Src1 != NoReg && assignedNonNum[ins.Src1] {
						assignedNonNum[ins.Dst] = true
						dirty = true
					}
				case IRAdd, IRSub, IRMul, IRDiv, IRMod, IRBitAnd, IRBitOr, IRBitXor, IRShl, IRShr, IRUShr:
					if (ins.Src1 != NoReg && assignedNonNum[ins.Src1]) || (ins.Src2 != NoReg && assignedNonNum[ins.Src2]) {
						if ins.Feedback != FBNumber && types[ins.Dst] != IRTypeNumber {
							assignedNonNum[ins.Dst] = true
							dirty = true
						}
					}
				}
			}
		}
		if !dirty {
			break
		}
	}

	for iter := 0; iter < 8; iter++ {
		roundChanged := false
		for _, blk := range fn.Blocks {
			if blk == nil {
				continue
			}
			for i := range blk.Instrs {
				ins := &blk.Instrs[i]
				switch ins.Op {
				case IRMove:
					if types[ins.Src1] == IRTypeNumber && !assignedNonNum[ins.Dst] && types[ins.Dst] != IRTypeNumber {
						types[ins.Dst] = IRTypeNumber
						roundChanged = true
					} else if types[ins.Src1] == IRTypeString && types[ins.Dst] == IRTypeAny {
						types[ins.Dst] = IRTypeString
						roundChanged = true
					}
				case IRAdd:
					if (types[ins.Src1] == IRTypeNumber && types[ins.Src2] == IRTypeNumber) ||
						(ins.Feedback == FBNumber && !assignedNonNum[ins.Dst]) {
						if types[ins.Src1] == IRTypeNumber && types[ins.Src2] == IRTypeNumber {
							ins.Op = IRAddNum
							types[ins.Dst] = IRTypeNumber
							roundChanged = true
						}
					} else if types[ins.Src1] == IRTypeString && types[ins.Src2] == IRTypeString {
						ins.Op = IRAddStr
						types[ins.Dst] = IRTypeString
						roundChanged = true
					}
				case IRSub, IRMul, IRDiv, IRMod, IRBitAnd, IRBitOr, IRBitXor, IRShl, IRShr, IRUShr:
					if types[ins.Src1] == IRTypeNumber && types[ins.Src2] == IRTypeNumber {
						ins.Op = specializeNumBinOp(ins.Op)
						types[ins.Dst] = IRTypeNumber
						roundChanged = true
					}
				case IRNeg:
					if types[ins.Src1] == IRTypeNumber {
						ins.Op = IRNegNum
						types[ins.Dst] = IRTypeNumber
						roundChanged = true
					}
				case IRLt, IRLte, IRGt, IRGte, IRStrictEq, IRStrictNeq:
					if types[ins.Src1] == IRTypeNumber && types[ins.Src2] == IRTypeNumber {
						ins.Op = specializeNumCmpOp(ins.Op)
						types[ins.Dst] = IRTypeBool
						roundChanged = true
					}
				case IRCall:
					if ins.Idx == -2 && len(ins.Args) == fn.NumParams {
						allNum := true
						for p := 0; p < fn.NumParams; p++ {
							if p >= len(fn.ParamFeedback) || fn.ParamFeedback[p] != FBNumber || types[ins.Args[p]] != IRTypeNumber {
								allNum = false
								break
							}
						}
						if allNum {
							ins.Op = IRSelfCallNum
							ins.Src1 = NoReg
							types[ins.Dst] = IRTypeNumber
							roundChanged = true
						}
					}
				}
			}
		}
		if roundChanged {
			changed = true
		} else {
			break
		}
	}

	// Step 3: Fuse single-use numeric compare + IRBranchIfFalse into IRBranch*Num.
	useCount := countVRegUses(fn)
	for _, blk := range fn.Blocks {
		if blk == nil || len(blk.Instrs) < 2 {
			continue
		}
		last := &blk.Instrs[len(blk.Instrs)-1]
		prev := &blk.Instrs[len(blk.Instrs)-2]
		if last.Op == IRBranchIfFalse && prev.Dst == last.Src1 && useCount[prev.Dst] == 1 {
			var fused IROp
			switch prev.Op {
			case IRLtNum:
				fused = IRBranchLtNum
			case IRLteNum:
				fused = IRBranchLteNum
			case IRGtNum:
				fused = IRBranchGtNum
			case IRGteNum:
				fused = IRBranchGteNum
			}
			if fused != 0 {
				*last = IRInstr{
					Op:     fused,
					Dst:    NoReg,
					Src1:   prev.Src1,
					Src2:   prev.Src2,
					Target: last.Target,
					Alt:    last.Alt,
				}
				blk.Instrs = append(blk.Instrs[:len(blk.Instrs)-2], *last)
				changed = true
			}
		}
	}

	return changed
}

func specializeNumBinOp(op IROp) IROp {
	switch op {
	case IRAdd:
		return IRAddNum
	case IRSub:
		return IRSubNum
	case IRMul:
		return IRMulNum
	case IRDiv:
		return IRDivNum
	case IRMod:
		return IRModNum
	case IRBitAnd:
		return IRBitAndNum
	case IRBitOr:
		return IRBitOrNum
	case IRBitXor:
		return IRBitXorNum
	case IRShl:
		return IRShlNum
	case IRShr:
		return IRShrNum
	case IRUShr:
		return IRUShrNum
	default:
		return op
	}
}

func specializeNumCmpOp(op IROp) IROp {
	switch op {
	case IRLt:
		return IRLtNum
	case IRLte:
		return IRLteNum
	case IRGt:
		return IRGtNum
	case IRGte:
		return IRGteNum
	case IRStrictEq:
		return IREqNum
	case IRStrictNeq:
		return IRNeqNum
	default:
		return op
	}
}

// DeadCodePass removes unreachable basic blocks and unused pure instructions.
type DeadCodePass struct{}

func (DeadCodePass) Name() string { return "dce" }

func (DeadCodePass) Run(fn *IRFunction) bool {
	changed := false
	// Prune unreachable blocks via DFS from B0.
	reachable := make([]bool, len(fn.Blocks))
	var visit func(id int)
	visit = func(id int) {
		if id < 0 || id >= len(fn.Blocks) || reachable[id] || fn.Blocks[id] == nil {
			return
		}
		reachable[id] = true
		for _, s := range fn.Blocks[id].Succs {
			visit(s)
		}
	}
	visit(0)
	for i := range fn.Blocks {
		if fn.Blocks[i] != nil && !reachable[i] {
			fn.Blocks[i] = nil
			changed = true
		}
	}

	// Remove pure instructions whose Dst is never used.
	uses := countVRegUses(fn)
	for _, blk := range fn.Blocks {
		if blk == nil {
			continue
		}
		out := blk.Instrs[:0]
		for _, ins := range blk.Instrs {
			if ins.Op.isPure() && ins.Dst != NoReg && uses[ins.Dst] == 0 {
				changed = true
				continue
			}
			out = append(out, ins)
		}
		blk.Instrs = out
	}
	return changed
}

func countVRegUses(fn *IRFunction) []int {
	uses := make([]int, fn.NumRegs)
	add := func(r VReg) {
		if r >= 0 && int(r) < len(uses) {
			uses[r]++
		}
	}
	for _, blk := range fn.Blocks {
		if blk == nil {
			continue
		}
		for _, ins := range blk.Instrs {
			add(ins.Src1)
			add(ins.Src2)
			for _, a := range ins.Args {
				add(a)
			}
		}
	}
	return uses
}
