//go:build (darwin || linux) && arm64 && !race

#include "textflag.h"

// func jitFlushICache(addr, size uintptr)
// Flushes data cache lines to PoU and invalidates instruction cache lines on
// ARM64 using architectural EL0 cache maintenance (64-byte conservative step).
TEXT ·jitFlushICache(SB), NOSPLIT, $0-16
	MOVD	addr+0(FP), R0
	MOVD	size+8(FP), R1
	ADD	R0, R1, R1       // end = addr + size
	BIC	$63, R0, R2      // align start down to 64B cache line
dc_loop:
	CMP	R1, R2
	BGE	dc_done
	WORD	$0xD50B7B22      // DC CVAU, X2
	ADD	$64, R2, R2
	B	dc_loop
dc_done:
	WORD	$0xD5033B9F      // DSB ISH
	BIC	$63, R0, R2
ic_loop:
	CMP	R1, R2
	BGE	ic_done
	WORD	$0xD50B7522      // IC IVAU, X2
	ADD	$64, R2, R2
	B	ic_loop
ic_done:
	WORD	$0xD5033B9F      // DSB ISH
	WORD	$0xD5033FDF      // ISB
	RET

// func jitCallArm64(codePtr uintptr, argsPtr *float64, stackPtr *uint64, depthLimit int64) (res float64, status int64)
// ABI into generated ARM64 JIT code:
//   R0  = argsPtr (*float64)
//   R19 = stackPtr (*uint64 flat recursion frame buffer)
//   R20 = depthLimit (int64)
//   Return: D0 = result float64, R0 = status (0=ok, 1=overflow, 2=deopt)
// Generated code NEVER touches R28 (Go g), R18 (Darwin platform), or Go SP.
// Note: 0(RSP) is reserved by Go's ARM64 ABI for the saved LR of this frame.
TEXT ·jitCallArm64(SB), NOSPLIT, $168-48
	// Save callee-saved GP registers and FP/LR starting at 8(RSP).
	MOVD	R19, 8(RSP)
	MOVD	R20, 16(RSP)
	MOVD	R21, 24(RSP)
	MOVD	R22, 32(RSP)
	MOVD	R23, 40(RSP)
	MOVD	R24, 48(RSP)
	MOVD	R25, 56(RSP)
	MOVD	R26, 64(RSP)
	MOVD	R27, 72(RSP)
	MOVD	R29, 80(RSP)
	MOVD	R30, 88(RSP)
	// Save callee-saved SIMD/FP registers D8-D15.
	FMOVD	F8, 96(RSP)
	FMOVD	F9, 104(RSP)
	FMOVD	F10, 112(RSP)
	FMOVD	F11, 120(RSP)
	FMOVD	F12, 128(RSP)
	FMOVD	F13, 136(RSP)
	FMOVD	F14, 144(RSP)
	FMOVD	F15, 152(RSP)

	// Load arguments for generated code.
	MOVD	codePtr+0(FP), R16
	MOVD	argsPtr+8(FP), R0
	MOVD	stackPtr+16(FP), R19
	MOVD	depthLimit+24(FP), R20

	// Call generated machine code.
	BL	(R16)

	// Store return values before restoring callee-saved regs.
	FMOVD	F0, res+32(FP)
	MOVD	R0, status+40(FP)

	// Restore callee-saved SIMD/FP registers.
	FMOVD	96(RSP), F8
	FMOVD	104(RSP), F9
	FMOVD	112(RSP), F10
	FMOVD	120(RSP), F11
	FMOVD	128(RSP), F12
	FMOVD	136(RSP), F13
	FMOVD	144(RSP), F14
	FMOVD	152(RSP), F15
	// Restore callee-saved GP registers.
	MOVD	8(RSP), R19
	MOVD	16(RSP), R20
	MOVD	24(RSP), R21
	MOVD	32(RSP), R22
	MOVD	40(RSP), R23
	MOVD	48(RSP), R24
	MOVD	56(RSP), R25
	MOVD	64(RSP), R26
	MOVD	72(RSP), R27
	MOVD	80(RSP), R29
	MOVD	88(RSP), R30
	RET
