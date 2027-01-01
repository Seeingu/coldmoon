package coldmoon

import (
	"fmt"
	"strings"
)

// OpCode identifies one stack-based Tier-1 VM instruction.
type OpCode uint8

const (
	// Constants & literals
	OpConst OpCode = iota
	OpUndefined
	OpNull
	OpTrue
	OpFalse
	OpThis

	// Stack manipulation
	OpPop
	OpDup

	// Lexical slots, captured *Binding cells, upvalues, and free/global bindings
	OpGetLocal
	OpSetLocal
	OpInitLocal
	OpGetCell
	OpSetCell
	OpInitCell
	OpCloneCell
	OpGetUpvalue
	OpSetUpvalue
	OpGetFree
	OpSetFree
	OpTypeofFree

	// Arithmetic, bitwise, and unary ops
	OpAdd
	OpSub
	OpMul
	OpDiv
	OpMod
	OpExp
	OpBitAnd
	OpBitOr
	OpBitXor
	OpShl
	OpShr
	OpUShr
	OpNeg
	OpPos
	OpBitNot
	OpNot
	OpTypeof
	OpIncLocal
	OpDecLocal

	// Comparisons
	OpStrictEq
	OpStrictNeq
	OpLt
	OpLte
	OpGt
	OpGte
	OpInstanceof

	// Control flow
	OpJump
	OpJumpIfFalse
	OpJumpIfTrue
	OpJumpIfNullish
	OpJumpIfNotNullish
	OpReturn
	OpThrow

	// Objects, arrays, and property access
	OpNewArray
	OpNewObject
	OpGetProp
	OpSetProp
	OpInitProp
	OpGetIndex
	OpSetIndex

	// Functions & calls
	OpClosure
	OpCall
	OpCallMethod
	OpNew

	// Iteration
	OpForOfInit
	OpForOfNext
	OpForOfClose

	// Top-level script/module AST bridge (never emitted inside functions with
	// uncaptured VM locals).
	OpEvalNode
)

func (op OpCode) String() string {
	switch op {
	case OpConst:
		return "CONST"
	case OpUndefined:
		return "UNDEF"
	case OpNull:
		return "NULL"
	case OpTrue:
		return "TRUE"
	case OpFalse:
		return "FALSE"
	case OpThis:
		return "THIS"
	case OpPop:
		return "POP"
	case OpDup:
		return "DUP"
	case OpGetLocal:
		return "GET_LOCAL"
	case OpSetLocal:
		return "SET_LOCAL"
	case OpInitLocal:
		return "INIT_LOCAL"
	case OpGetCell:
		return "GET_CELL"
	case OpSetCell:
		return "SET_CELL"
	case OpInitCell:
		return "INIT_CELL"
	case OpCloneCell:
		return "CLONE_CELL"
	case OpGetUpvalue:
		return "GET_UPVAL"
	case OpSetUpvalue:
		return "SET_UPVAL"
	case OpGetFree:
		return "GET_FREE"
	case OpSetFree:
		return "SET_FREE"
	case OpTypeofFree:
		return "TYPEOF_FREE"
	case OpAdd:
		return "ADD"
	case OpSub:
		return "SUB"
	case OpMul:
		return "MUL"
	case OpDiv:
		return "DIV"
	case OpMod:
		return "MOD"
	case OpExp:
		return "EXP"
	case OpBitAnd:
		return "BIT_AND"
	case OpBitOr:
		return "BIT_OR"
	case OpBitXor:
		return "BIT_XOR"
	case OpShl:
		return "SHL"
	case OpShr:
		return "SHR"
	case OpUShr:
		return "USHR"
	case OpNeg:
		return "NEG"
	case OpPos:
		return "POS"
	case OpBitNot:
		return "BIT_NOT"
	case OpNot:
		return "NOT"
	case OpTypeof:
		return "TYPEOF"
	case OpIncLocal:
		return "INC_LOCAL"
	case OpDecLocal:
		return "DEC_LOCAL"
	case OpStrictEq:
		return "STRICT_EQ"
	case OpStrictNeq:
		return "STRICT_NEQ"
	case OpLt:
		return "LT"
	case OpLte:
		return "LTE"
	case OpGt:
		return "GT"
	case OpGte:
		return "GTE"
	case OpInstanceof:
		return "INSTANCEOF"
	case OpJump:
		return "JUMP"
	case OpJumpIfFalse:
		return "JUMP_IF_FALSE"
	case OpJumpIfTrue:
		return "JUMP_IF_TRUE"
	case OpJumpIfNullish:
		return "JUMP_IF_NULLISH"
	case OpJumpIfNotNullish:
		return "JUMP_IF_NOT_NULLISH"
	case OpReturn:
		return "RETURN"
	case OpThrow:
		return "THROW"
	case OpNewArray:
		return "NEW_ARRAY"
	case OpNewObject:
		return "NEW_OBJECT"
	case OpGetProp:
		return "GET_PROP"
	case OpSetProp:
		return "SET_PROP"
	case OpInitProp:
		return "INIT_PROP"
	case OpGetIndex:
		return "GET_INDEX"
	case OpSetIndex:
		return "SET_INDEX"
	case OpClosure:
		return "CLOSURE"
	case OpCall:
		return "CALL"
	case OpCallMethod:
		return "CALL_METHOD"
	case OpNew:
		return "NEW"
	case OpForOfInit:
		return "FOR_OF_INIT"
	case OpForOfNext:
		return "FOR_OF_NEXT"
	case OpForOfClose:
		return "FOR_OF_CLOSE"
	case OpEvalNode:
		return "EVAL_NODE"
	default:
		return fmt.Sprintf("OP(%d)", op)
	}
}

// Instruction is a fixed-size, readable bytecode instruction.
type Instruction struct {
	Op OpCode
	A  int32
	B  int32
}

// TryHandler describes one protected PC range in a BytecodeFunc.
type TryHandler struct {
	StartPC     int
	EndPC       int
	TargetPC    int // CatchPC (or FinallyPC if no catch)
	StackDepth  int
	IsIterClose bool
	IterSlot    int
}

// UpvalueDesc tells OpClosure how to capture one outer binding.
type UpvalueDesc struct {
	IsLocal bool // true: capture current frame's cell[Index]; false: forward upvalues[Index]
	Index   int
	Name    string
	Mutable bool
}

// TypeFeedback records observed runtime types at a bytecode PC.
type TypeFeedback uint8

const (
	FBNone TypeFeedback = iota
	FBNumber
	FBString
	FBBool
	FBAny
)

func (fb TypeFeedback) merge(observed TypeFeedback) TypeFeedback {
	if fb == FBNone {
		return observed
	}
	if fb == observed {
		return fb
	}
	return FBAny
}

// PropICEntry caches one (shapeID -> slotIdx) mapping for fast shape-based
// own data property access.
type PropICEntry struct {
	shapeID uint32
	slotIdx int
}

// PropIC stores a polymorphic inline cache (up to 4 shapes) for ordinary own
// data property access.
type PropIC struct {
	entries [4]PropICEntry
	count   uint8
}

func (ic *PropIC) lookup(shapeID uint32) (int, bool) {
	if ic == nil || shapeID == 0 {
		return 0, false
	}
	for i := uint8(0); i < ic.count; i++ {
		if ic.entries[i].shapeID == shapeID {
			return ic.entries[i].slotIdx, true
		}
	}
	return 0, false
}

func (ic *PropIC) record(shapeID uint32, slotIdx int) {
	if ic == nil || shapeID == 0 {
		return
	}
	for i := uint8(0); i < ic.count; i++ {
		if ic.entries[i].shapeID == shapeID {
			ic.entries[i].slotIdx = slotIdx
			return
		}
	}
	if ic.count < uint8(len(ic.entries)) {
		ic.entries[ic.count] = PropICEntry{shapeID: shapeID, slotIdx: slotIdx}
		ic.count++
	}
}

// BindingIC caches a resolved outer/free *Binding lookup.
type BindingIC struct {
	env     EnvironmentRecord
	binding *Binding
	valid   bool
}

// BytecodeFunc is the compiled Tier-1 representation of a function or script.
type BytecodeFunc struct {
	Name              string
	SourceText        string
	IsScript          bool
	NumParams         int
	HasRestParam      bool
	RestSlot          int
	NumLocals         int
	MaxStack          int
	HasCapturedLocals bool
	LocalMutable      []bool
	LocalCaptured     []bool
	LocalNames        []string
	Upvalues          []UpvalueDesc
	Constants         []Value
	PropKeys          []StringPropertyKey
	Names             []string
	Children          []*BytecodeFunc
	ChildAST          []childFuncAST
	EvalNodes         []ASTNode
	Code              []Instruction
	TryTable          []TryHandler

	// Runtime profiling & caches (Tier 1 -> Tier 2).
	Feedback      []TypeFeedback
	ParamFeedback []TypeFeedback
	PropICs       []PropIC
	BindingICs    []BindingIC

	// Type-directed static type hints (from tsTypeInfo when compiled from SyntaxTS).
	StaticTyped      bool
	HasLoopOrCall    bool
	ParamStaticTypes []IRType
	LocalStaticTypes []IRType
	ReturnStaticType IRType

	// Tier-2 JIT state.
	CallCount   int
	DeoptCount  int
	JITDisabled bool
	Compiled    CompiledCode
}

type childFuncAST struct {
	params     *FormalParameters
	body       *FunctionBody
	sourceText string
	thisMode   functionCreateThisMode
	isArrow    bool
	name       string
}

// Disassemble returns a human-readable listing of the bytecode function.
func (fn *BytecodeFunc) Disassemble() string {
	var b strings.Builder
	name := fn.Name
	if name == "" {
		name = "<anonymous>"
	}
	fmt.Fprintf(&b, "== BytecodeFunc %s (params=%d locals=%d maxStack=%d upvalues=%d) ==\n",
		name, fn.NumParams, fn.NumLocals, fn.MaxStack, len(fn.Upvalues))
	if len(fn.Constants) > 0 {
		fmt.Fprintf(&b, "constants:\n")
		for i, c := range fn.Constants {
			fmt.Fprintf(&b, "  [%d] %s\n", i, formatConstForDump(c))
		}
	}
	if len(fn.Upvalues) > 0 {
		fmt.Fprintf(&b, "upvalues:\n")
		for i, u := range fn.Upvalues {
			kind := "upval"
			if u.IsLocal {
				kind = "local"
			}
			fmt.Fprintf(&b, "  [%d] %s %s[%d]\n", i, u.Name, kind, u.Index)
		}
	}
	for pc, ins := range fn.Code {
		extra := ""
		switch ins.Op {
		case OpConst:
			if int(ins.A) < len(fn.Constants) {
				extra = " ; " + formatConstForDump(fn.Constants[ins.A])
			}
		case OpGetFree, OpSetFree, OpTypeofFree:
			if int(ins.A) < len(fn.Names) {
				extra = " ; " + fn.Names[ins.A]
			}
		case OpGetProp, OpSetProp, OpInitProp:
			if int(ins.A) < len(fn.PropKeys) {
				extra = " ; ." + fn.PropKeys[ins.A].Value
			}
		case OpGetLocal, OpSetLocal, OpInitLocal, OpGetCell, OpSetCell, OpInitCell, OpCloneCell, OpIncLocal, OpDecLocal:
			if int(ins.A) < len(fn.LocalNames) && fn.LocalNames[ins.A] != "" {
				extra = " ; " + fn.LocalNames[ins.A]
			}
		case OpClosure:
			if int(ins.A) < len(fn.Children) && fn.Children[ins.A] != nil {
				cn := fn.Children[ins.A].Name
				if cn == "" {
					cn = "<anonymous>"
				}
				extra = " ; fn " + cn
			}
		}
		fmt.Fprintf(&b, "%04d  %-20s %d, %d%s\n", pc, ins.Op.String(), ins.A, ins.B, extra)
	}
	if len(fn.TryTable) > 0 {
		fmt.Fprintf(&b, "tryHandlers:\n")
		for _, h := range fn.TryTable {
			fmt.Fprintf(&b, "  [%04d..%04d) -> %04d (sp=%d)\n", h.StartPC, h.EndPC, h.TargetPC, h.StackDepth)
		}
	}
	return b.String()
}

func formatConstForDump(v Value) string {
	if v == nil {
		return "<nil>"
	}
	if s, ok := v.(*StringValue); ok {
		return fmt.Sprintf("%q", s.Data)
	}
	return v.String()
}
