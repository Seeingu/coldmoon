//go:build (darwin || linux) && arm64 && !race

package coldmoon

import "math"

//go:noescape
func jitFlushICache(addr, size uintptr)

//go:noescape
func jitCallArm64(codePtr uintptr, argsPtr *float64, stackPtr *uint64, depthLimit int64) (res float64, status int64)

// NewDefaultJITBackend returns the pure-Go zero-CGo ARM64 native JIT backend,
// falling back transparently to PortableJITBackend for unsupported IR or if
// W^X executable memory cannot be mapped.
func NewDefaultJITBackend() JITBackend {
	return &NativeARM64JITBackend{
		fallback: PortableJITBackend{},
	}
}

// NativeARM64JITBackend compiles unboxed float64 Tier-2 IR functions (including
// SROA-eliminated object loops, bitwise ops, comparisons, and direct
// self-recursion) straight to native ARM64 machine code with zero CGo.
type NativeARM64JITBackend struct {
	fallback PortableJITBackend
}

func (NativeARM64JITBackend) Name() string { return "native-arm64" }

func (n *NativeARM64JITBackend) Compile(ir *IRFunction, cfg EngineConfig) (CompiledCode, error) {
	if !cfg.DisableUnboxedJIT {
		if native := tryCompileNativeARM64(ir); native != nil {
			return native, nil
		}
	}
	return n.fallback.Compile(ir, cfg)
}

// Hardware float64 register allocation:
//
//	D0-D7   (8 caller-saved regs) -> VRegs 0..7
//	D16-D29 (14 caller-saved regs) -> VRegs 8..21
//	D30, D31 reserved as scratch registers for ToInt32 range checks & conversions.
var arm64DataRegs = [22]uint32{
	0, 1, 2, 3, 4, 5, 6, 7,
	16, 17, 18, 19, 20, 21, 22, 23, 24, 25, 26, 27, 28, 29,
}

const (
	armDScratch0 uint32 = 30
	armDScratch1 uint32 = 31
)

type nativeARM64Code struct {
	buf         *execCodeBuf
	numParams   int
	numRegs     int
	hasSelfCall bool
	selfName    string
	fallback    *unboxedNumericCode
}

func (c *nativeARM64Code) Kind() string { return "native-arm64" }

func (c *nativeARM64Code) Execute(agent *Agent, fn *ECMAScriptFunction, bc *BytecodeFunc, thisArg Value, args []Value) (CompletionValue, bool) {
	if len(args) < c.numParams {
		return CompletionValue{}, false
	}
	if c.hasSelfCall && c.selfName != "" {
		resolved, errVal := vmGetFree(agent, fn.Environment, c.selfName, nil)
		if errVal != nil {
			return CompletionValue{}, false
		}
		if ov, ok := resolved.(*ObjectValue); !ok || ov.Object != fn.Ref() {
			return CompletionValue{}, false
		}
	}
	var argBuf [16]float64
	for i := 0; i < c.numParams; i++ {
		nv, ok := args[i].(*NumberValue)
		if !ok {
			return CompletionValue{}, false
		}
		argBuf[i] = float64(nv.Data)
	}
	var stackPtr *uint64
	if c.hasSelfCall {
		// Pre-allocated flat frame stack for zero-Go-stack-growth recursion.
		// Frame size = (numRegs + 1) * 8 bytes (regs + saved LR).
		const defaultFrames = 512
		need := (c.numRegs + 1) * (maxVMCallDepth + 16)
		if !c.hasSelfCall {
			need = 1
		}
		_ = defaultFrames
		if len(agent.jitNativeStack) < need {
			agent.jitNativeStack = make([]uint64, need)
		}
		stackPtr = &agent.jitNativeStack[0]
	}
	res, status := jitCallArm64(c.buf.addr, &argBuf[0], stackPtr, maxVMCallDepth)
	switch status {
	case 0:
		return NewNumberValue(JSNumber(res)).ToCompletion(), true
	case 1:
		var co CompletionValue
		return co.ThrowRangeError(agent, "Maximum call stack size exceeded"), true
	default:
		// status == 2: exact ToInt32 slow-path (NaN/±Inf/out-of-range float) -> run portable kernel cleanly.
		if c.fallback != nil {
			return c.fallback.Execute(agent, fn, bc, thisArg, args)
		}
		return CompletionValue{}, false
	}
}

func tryCompileNativeARM64(ir *IRFunction) *nativeARM64Code {
	if ir == nil || len(ir.Blocks) == 0 || ir.NumParams > 16 {
		return nil
	}
	// Reuse unboxed-f64 legality check by ensuring portable kernel succeeds.
	portable := tryCompileUnboxedF64(ir)
	if portable == nil {
		return nil
	}

	// Compact virtual registers actually referenced by portable.ops into
	// hardware D-regs (keeps SROA-expanded functions well within 22 regs!).
	vregToSlot := make(map[int]int, portable.numRegs)
	nextSlot := 0
	assignSlot := func(r int) {
		if r < 0 {
			return
		}
		if _, ok := vregToSlot[r]; !ok {
			vregToSlot[r] = nextSlot
			nextSlot++
		}
	}
	for p := 0; p < ir.NumParams; p++ {
		assignSlot(p)
	}
	for _, op := range portable.ops {
		switch op.op {
		case uopConstNum, uopConstBool, uopMove,
			uopAdd, uopSub, uopMul, uopDiv, uopNeg,
			uopBitAnd, uopBitOr, uopBitXor, uopShl, uopShr, uopUShr,
			uopLt, uopLte, uopGt, uopGte, uopEq, uopNeq, uopNot,
			uopJump, uopBrFalse, uopBrTrue, uopBrLt, uopBrLte, uopBrGt, uopBrGte,
			uopSelfCall, uopReturn:
		default:
			// uopMod etc. transparently use portable unboxed-f64 fallback.
			return nil
		}
		assignSlot(op.dst)
		assignSlot(op.src1)
		assignSlot(op.src2)
		for _, a := range op.args {
			assignSlot(a)
		}
	}
	if nextSlot > len(arm64DataRegs) {
		return nil
	}
	numSlots := nextSlot

	a := newArm64Asm()
	const (
		lblEntry    = -1
		lblOverflow = -2
		lblDeopt    = -3
		lblFuncBody = -4
	)

	// Entry stub: load parameters from [X0 + i*8] into D[0..numParams-1], then jump to lblFuncBody.
	a.bindLabel(lblEntry)
	for p := 0; p < ir.NumParams; p++ {
		a.ldrD(arm64DataRegs[p], armX0, uint32(p))
	}
	a.b(lblFuncBody)

	// Recursive body entry (called via BL from IRSELF_CALL; params already in D0..D[numParams-1]).
	a.bindLabel(lblFuncBody)
	hasBitwise := false
	hasSelfCall := false
	for _, op := range portable.ops {
		switch op.op {
		case uopBitAnd, uopBitOr, uopBitXor, uopShl, uopShr, uopUShr:
			hasBitwise = true
		case uopSelfCall:
			hasSelfCall = true
		}
	}

	// Pre-load int32 range bounds into scratch if needed — actually load per check or reserve via literal pool.
	_ = hasBitwise
	emitToInt32 := func(wd, dn uint32) {
		// Check dn <= 2147483647.0 (HI catches both > max and NaN!).
		a.ldrLitD(armDScratch0, 2147483647.0)
		a.fcmpD(dn, armDScratch0)
		a.bCond(armCondHI, lblDeopt)
		// Check dn >= -2147483648.0 (LT catches < min and NaN).
		a.ldrLitD(armDScratch0, -2147483648.0)
		a.fcmpD(dn, armDScratch0)
		a.bCond(armCondLT, lblDeopt)
		a.fcvtzsWD(wd, dn)
	}

	// Check if an instruction target lands on PC index i.
	targets := make(map[int]bool)
	for _, op := range portable.ops {
		switch op.op {
		case uopJump, uopBrFalse, uopBrTrue, uopBrLt, uopBrLte, uopBrGt, uopBrGte:
			targets[op.tgt] = true
		}
	}

	for pc, op := range portable.ops {
		if targets[pc] {
			a.bindLabel(pc)
		}
		dst := uint32(0)
		if op.dst >= 0 {
			dst = arm64DataRegs[vregToSlot[op.dst]]
		}
		s1 := uint32(0)
		if op.src1 >= 0 {
			s1 = arm64DataRegs[vregToSlot[op.src1]]
		}
		s2 := uint32(0)
		if op.src2 >= 0 {
			s2 = arm64DataRegs[vregToSlot[op.src2]]
		}

		switch op.op {
		case uopConstNum, uopConstBool:
			if op.num == 0 && !math.Signbit(op.num) {
				a.fmovZeroD(dst)
			} else {
				a.ldrLitD(dst, op.num)
			}
		case uopMove:
			if dst != s1 {
				a.fmovD(dst, s1)
			}
		case uopAdd:
			a.faddD(dst, s1, s2)
		case uopSub:
			a.fsubD(dst, s1, s2)
		case uopMul:
			a.fmulD(dst, s1, s2)
		case uopDiv:
			a.fdivD(dst, s1, s2)
		case uopNeg:
			a.fnegD(dst, s1)
		case uopBitAnd, uopBitOr, uopBitXor, uopShl, uopShr, uopUShr:
			emitToInt32(armX9, s1)
			emitToInt32(armX10, s2)
			switch op.op {
			case uopBitAnd:
				a.andW(armX9, armX9, armX10)
				a.scvtfDW(dst, armX9)
			case uopBitOr:
				a.orrW(armX9, armX9, armX10)
				a.scvtfDW(dst, armX9)
			case uopBitXor:
				a.eorW(armX9, armX9, armX10)
				a.scvtfDW(dst, armX9)
			case uopShl:
				a.lslvW(armX9, armX9, armX10)
				a.scvtfDW(dst, armX9)
			case uopShr:
				a.asrvW(armX9, armX9, armX10)
				a.scvtfDW(dst, armX9)
			case uopUShr:
				a.lsrvW(armX9, armX9, armX10)
				a.ucvtfDW(dst, armX9)
			}
		case uopLt, uopLte, uopGt, uopGte, uopEq, uopNeq:
			a.fcmpD(s1, s2)
			var cond uint32
			switch op.op {
			case uopLt:
				cond = 0x4 // MI: N==1
			case uopLte:
				cond = 0x9 // LS: !(C==1 && Z==0) -> wait: for NaN, C=1,Z=0 -> LS=false! Exact!
			case uopGt:
				cond = 0xC // GT: Z==0 && N==V -> for NaN, N=0,V=1 -> false! Exact!
			case uopGte:
				cond = 0xA // GE: N==V -> for NaN, N=0,V=1 -> false! Exact!
			case uopEq:
				cond = armCondEQ
			case uopNeq:
				cond = armCondNE
			}
			a.csetW(armX9, cond)
			a.ucvtfDW(dst, armX9)
		case uopNot:
			a.fcmpZeroD(s1)
			// !x is true if x == 0 or x is NaN (EQ or VS).
			a.csetW(armX9, armCondEQ)
			a.csetW(armX10, 0x6) // VS (V==1, NaN)
			a.orrW(armX9, armX9, armX10)
			a.ucvtfDW(dst, armX9)
		case uopJump:
			a.b(op.tgt)
		case uopBrFalse:
			// Branch if s1 == 0 || isnan(s1)
			a.fcmpZeroD(s1)
			a.bCond(armCondEQ, op.tgt)
			a.bCond(0x6, op.tgt) // VS
		case uopBrTrue:
			// Branch if s1 != 0 && !isnan(s1) -> skip if EQ or VS
			a.fcmpZeroD(s1)
			skipLbl := 1000000 + pc
			a.bCond(armCondEQ, skipLbl)
			a.bCond(0x6, skipLbl)
			a.b(op.tgt)
			a.bindLabel(skipLbl)
		case uopBrLt:
			a.fcmpD(s1, s2)
			a.bCond(armCondPL, op.tgt) // !(s1 < s2)
		case uopBrLte:
			a.fcmpD(s1, s2)
			a.bCond(armCondHI, op.tgt) // !(s1 <= s2)
		case uopBrGt:
			a.fcmpD(s1, s2)
			a.bCond(armCondLE, op.tgt) // !(s1 > s2)
		case uopBrGte:
			a.fcmpD(s1, s2)
			a.bCond(armCondLT, op.tgt) // !(s1 >= s2)
		case uopSelfCall:
			// Decrement depth limit; return status=1 if < 0.
			a.subsXImm(armX20, armX20, 1)
			a.bCond(armCondLT, lblOverflow)
			// Save LR + live registers [0..numSlots-1] onto flat frame buffer R19.
			frameBytes := uint32((numSlots + 1) * 8)
			a.strX(armX30, armX19, 0)
			for r := 0; r < numSlots; r++ {
				a.strD(arm64DataRegs[r], armX19, uint32(r+1))
			}
			// Load args from saved frame slots so parallel arg swaps never clobber!
			for i, argVReg := range op.args {
				a.ldrD(arm64DataRegs[i], armX19, uint32(vregToSlot[argVReg]+1))
			}
			a.addXImm(armX19, armX19, frameBytes)
			a.bl(lblFuncBody)
			// Check callee status in R0 (if != 0, propagate overflow/deopt).
			okLbl := 2000000 + pc
			a.emit(0xF100001F | (armX0 << 5)) // CMP X0, #0
			a.bCond(armCondEQ, okLbl)
			// Unwind frame and return callee status.
			a.subXImm(armX19, armX19, frameBytes)
			a.ldrX(armX30, armX19, 0)
			a.addXImm(armX20, armX20, 1)
			a.ret()

			a.bindLabel(okLbl)
			// Save return value (D0) into scratch D31, restore frame, put result into dst!
			a.fmovD(armDScratch1, 0)
			a.subXImm(armX19, armX19, frameBytes)
			a.ldrX(armX30, armX19, 0)
			for r := 0; r < numSlots; r++ {
				a.ldrD(arm64DataRegs[r], armX19, uint32(r+1))
			}
			a.addXImm(armX20, armX20, 1)
			a.fmovD(dst, armDScratch1)
		case uopReturn:
			if s1 != 0 {
				a.fmovD(0, s1)
			}
			a.movzX(armX0, 0) // status = 0 (ok)
			a.ret()
		}
	}

	// Shared overflow epilogue (status = 1 -> RangeError).
	a.bindLabel(lblOverflow)
	a.movzX(armX0, 1)
	a.ret()

	// Shared deopt epilogue (status = 2 -> exact portable fallback).
	a.bindLabel(lblDeopt)
	a.movzX(armX0, 2)
	a.ret()

	code, ok := a.finalize()
	if !ok {
		return nil
	}
	buf, err := allocExecCode(code)
	if err != nil {
		return nil
	}
	return &nativeARM64Code{
		buf:         buf,
		numParams:   ir.NumParams,
		numRegs:     ir.NumRegs,
		hasSelfCall: hasSelfCall,
		selfName:    ir.SelfName,
		fallback:    portable,
	}
}
