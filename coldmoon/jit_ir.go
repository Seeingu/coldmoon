package coldmoon

import (
	"fmt"
	"strings"
)

// IRType tracks static/speculated value types in the Tier-2 register IR.
type IRType uint8

const (
	IRTypeAny IRType = iota
	IRTypeNumber
	IRTypeBool
	IRTypeString
	IRTypeNullish
)

func (t IRType) String() string {
	switch t {
	case IRTypeNumber:
		return "f64"
	case IRTypeBool:
		return "bool"
	case IRTypeString:
		return "str"
	case IRTypeNullish:
		return "nil"
	default:
		return "any"
	}
}

// VReg identifies a virtual register in an IRFunction.
type VReg int

// NoReg indicates an instruction has no register operand in that slot.
const NoReg VReg = -1

// IROp identifies one 3-address Tier-2 IR operation.
type IROp uint8

const (
	// Data & constants
	IRParam IROp = iota
	IRConstNum
	IRConstBool
	IRConstVal
	IRMove

	// Speculative guards (trigger clean deoptimization to Tier-1 VM on failure)
	IRGuardNum

	// Generic ops
	IRAdd
	IRSub
	IRMul
	IRDiv
	IRMod
	IRBitAnd
	IRBitOr
	IRBitXor
	IRShl
	IRShr
	IRUShr
	IRNeg
	IRNot
	IRTypeof
	IRStrictEq
	IRStrictNeq
	IRLt
	IRLte
	IRGt
	IRGte

	// Specialized typed ops
	IRAddNum
	IRSubNum
	IRMulNum
	IRDivNum
	IRModNum
	IRNegNum
	IRBitAndNum
	IRBitOrNum
	IRBitXorNum
	IRShlNum
	IRShrNum
	IRUShrNum
	IRAddStr
	IRLtNum
	IRLteNum
	IRGtNum
	IRGteNum
	IREqNum
	IRNeqNum

	// Control flow
	IRJump
	IRBranchIfFalse
	IRBranchIfTrue
	IRBranchIfNullish
	IRBranchIfNotNullish
	IRBranchLtNum
	IRBranchLteNum
	IRBranchGtNum
	IRBranchGteNum
	IRReturn
	IRThrow

	// Calls & environment
	IRSelfCallNum
	IRCall
	IRCallMethod
	IRGetProp
	IRSetProp
	IRInitProp
	IRGetIndex
	IRSetIndex
	IRGetUpvalue
	IRSetUpvalue
	IRGetFree
	IRSetFree
	IRNewArray
	IRNewObject
	IRClosure
)

func (op IROp) String() string {
	switch op {
	case IRParam:
		return "param"
	case IRConstNum:
		return "const.f64"
	case IRConstBool:
		return "const.bool"
	case IRConstVal:
		return "const.val"
	case IRMove:
		return "mov"
	case IRGuardNum:
		return "guard.f64"
	case IRAdd:
		return "add"
	case IRSub:
		return "sub"
	case IRMul:
		return "mul"
	case IRDiv:
		return "div"
	case IRMod:
		return "mod"
	case IRBitAnd:
		return "band"
	case IRBitOr:
		return "bor"
	case IRBitXor:
		return "bxor"
	case IRShl:
		return "shl"
	case IRShr:
		return "shr"
	case IRUShr:
		return "ushr"
	case IRNeg:
		return "neg"
	case IRNot:
		return "not"
	case IRTypeof:
		return "typeof"
	case IRStrictEq:
		return "seq"
	case IRStrictNeq:
		return "sne"
	case IRLt:
		return "lt"
	case IRLte:
		return "lte"
	case IRGt:
		return "gt"
	case IRGte:
		return "gte"
	case IRAddNum:
		return "add.f64"
	case IRSubNum:
		return "sub.f64"
	case IRMulNum:
		return "mul.f64"
	case IRDivNum:
		return "div.f64"
	case IRModNum:
		return "mod.f64"
	case IRNegNum:
		return "neg.f64"
	case IRBitAndNum:
		return "band.i32"
	case IRBitOrNum:
		return "bor.i32"
	case IRBitXorNum:
		return "bxor.i32"
	case IRShlNum:
		return "shl.i32"
	case IRShrNum:
		return "shr.i32"
	case IRUShrNum:
		return "ushr.u32"
	case IRAddStr:
		return "add.str"
	case IRLtNum:
		return "lt.f64"
	case IRLteNum:
		return "lte.f64"
	case IRGtNum:
		return "gt.f64"
	case IRGteNum:
		return "gte.f64"
	case IREqNum:
		return "eq.f64"
	case IRNeqNum:
		return "neq.f64"
	case IRJump:
		return "jmp"
	case IRBranchIfFalse:
		return "br.false"
	case IRBranchIfTrue:
		return "br.true"
	case IRBranchIfNullish:
		return "br.nullish"
	case IRBranchIfNotNullish:
		return "br.notnullish"
	case IRBranchLtNum:
		return "br.lt.f64"
	case IRBranchLteNum:
		return "br.lte.f64"
	case IRBranchGtNum:
		return "br.gt.f64"
	case IRBranchGteNum:
		return "br.gte.f64"
	case IRReturn:
		return "ret"
	case IRThrow:
		return "throw"
	case IRSelfCallNum:
		return "selfcall.f64"
	case IRCall:
		return "call"
	case IRCallMethod:
		return "call.method"
	case IRGetProp:
		return "get.prop"
	case IRSetProp:
		return "set.prop"
	case IRInitProp:
		return "init.prop"
	case IRGetIndex:
		return "get.idx"
	case IRSetIndex:
		return "set.idx"
	case IRGetUpvalue:
		return "get.upval"
	case IRSetUpvalue:
		return "set.upval"
	case IRGetFree:
		return "get.free"
	case IRSetFree:
		return "set.free"
	case IRNewArray:
		return "new.arr"
	case IRNewObject:
		return "new.obj"
	case IRClosure:
		return "closure"
	default:
		return fmt.Sprintf("ir(%d)", op)
	}
}

func (op IROp) isTerminator() bool {
	switch op {
	case IRJump, IRBranchIfFalse, IRBranchIfTrue, IRBranchIfNullish, IRBranchIfNotNullish,
		IRBranchLtNum, IRBranchLteNum, IRBranchGtNum, IRBranchGteNum, IRReturn, IRThrow:
		return true
	}
	return false
}

func (op IROp) isPure() bool {
	switch op {
	case IRConstNum, IRConstBool, IRConstVal, IRMove,
		IRAddNum, IRSubNum, IRMulNum, IRDivNum, IRModNum, IRNegNum,
		IRBitAndNum, IRBitOrNum, IRBitXorNum, IRShlNum, IRShrNum, IRUShrNum,
		IRAddStr, IRLtNum, IRLteNum, IRGtNum, IRGteNum, IREqNum, IRNeqNum,
		IRNot, IRTypeof:
		return true
	}
	return false
}

// IRInstr is a single 3-address instruction inside an IRBlock.
type IRInstr struct {
	Op       IROp
	Dst      VReg
	Src1     VReg
	Src2     VReg
	Args     []VReg // call args or array elements
	Num      float64
	Bool     bool
	Val      Value
	Idx      int          // param/prop/name/upval/child/ic index
	Feedback TypeFeedback // carried over from Tier-1 VM
	Target   int          // jump/branch-taken block ID
	Alt      int          // branch-not-taken block ID
}

// IRBlock is a basic block in an IRFunction's control-flow graph.
type IRBlock struct {
	ID     int
	Instrs []IRInstr
	Succs  []int
}

// IRFunction is the Tier-2 intermediate representation of one BytecodeFunc.
type IRFunction struct {
	Name          string
	SourceBC      *BytecodeFunc
	NumParams     int
	NumRegs       int
	RegTypes      []IRType
	ParamFeedback []TypeFeedback
	Blocks        []*IRBlock
	SelfName      string
}

func (fn *IRFunction) allocReg(t IRType) VReg {
	r := VReg(fn.NumRegs)
	fn.NumRegs++
	fn.RegTypes = append(fn.RegTypes, t)
	return r
}

func (fn *IRFunction) newBlock() *IRBlock {
	b := &IRBlock{ID: len(fn.Blocks)}
	fn.Blocks = append(fn.Blocks, b)
	return b
}

// Dump returns a human-readable representation of the IR CFG.
func (fn *IRFunction) Dump() string {
	var b strings.Builder
	name := fn.Name
	if name == "" {
		name = "<anonymous>"
	}
	fmt.Fprintf(&b, "== IRFunction %s (params=%d regs=%d blocks=%d) ==\n",
		name, fn.NumParams, fn.NumRegs, len(fn.Blocks))
	for _, blk := range fn.Blocks {
		if blk == nil {
			continue
		}
		fmt.Fprintf(&b, "B%d:\n", blk.ID)
		for _, ins := range blk.Instrs {
			fmt.Fprintf(&b, "  %s\n", formatIRInstr(ins, fn.RegTypes))
		}
	}
	return b.String()
}

func formatIRInstr(ins IRInstr, types []IRType) string {
	regName := func(r VReg) string {
		if r == NoReg {
			return "_"
		}
		if int(r) < len(types) && types[r] != IRTypeAny {
			return fmt.Sprintf("r%d:%s", r, types[r])
		}
		return fmt.Sprintf("r%d", r)
	}
	var dst string
	if ins.Dst != NoReg {
		dst = regName(ins.Dst) + " = "
	}
	switch ins.Op {
	case IRConstNum:
		return fmt.Sprintf("%s%s %g", dst, ins.Op, ins.Num)
	case IRConstBool:
		return fmt.Sprintf("%s%s %v", dst, ins.Op, ins.Bool)
	case IRConstVal:
		return fmt.Sprintf("%s%s %s", dst, ins.Op, formatConstForDump(ins.Val))
	case IRParam:
		return fmt.Sprintf("%s%s %d", dst, ins.Op, ins.Idx)
	case IRJump:
		return fmt.Sprintf("jmp B%d", ins.Target)
	case IRBranchIfFalse, IRBranchIfTrue, IRBranchIfNullish, IRBranchIfNotNullish:
		return fmt.Sprintf("%s %s, B%d, B%d", ins.Op, regName(ins.Src1), ins.Target, ins.Alt)
	case IRBranchLtNum, IRBranchLteNum, IRBranchGtNum, IRBranchGteNum:
		return fmt.Sprintf("%s %s, %s, B%d, B%d", ins.Op, regName(ins.Src1), regName(ins.Src2), ins.Target, ins.Alt)
	case IRReturn:
		return fmt.Sprintf("ret %s", regName(ins.Src1))
	case IRThrow:
		return fmt.Sprintf("throw %s", regName(ins.Src1))
	case IRGuardNum:
		return fmt.Sprintf("guard.f64 %s", regName(ins.Src1))
	case IRSelfCallNum, IRCall, IRCallMethod, IRNewArray:
		args := make([]string, len(ins.Args))
		for i, a := range ins.Args {
			args[i] = regName(a)
		}
		return fmt.Sprintf("%s%s %s(%s)", dst, ins.Op, regName(ins.Src1), strings.Join(args, ", "))
	default:
		if ins.Src2 != NoReg {
			return fmt.Sprintf("%s%s %s, %s", dst, ins.Op, regName(ins.Src1), regName(ins.Src2))
		}
		if ins.Src1 != NoReg {
			return fmt.Sprintf("%s%s %s", dst, ins.Op, regName(ins.Src1))
		}
		return fmt.Sprintf("%s%s #%d", dst, ins.Op, ins.Idx)
	}
}
