//go:build (darwin || linux) && arm64 && !race

package coldmoon

import (
	"encoding/binary"
	"math"
)

// ARM64 condition codes (Armv8-A manual Table C1-1).
const (
	armCondEQ uint32 = 0x0 // Z == 1
	armCondNE uint32 = 0x1 // Z == 0
	armCondPL uint32 = 0x5 // N == 0          (after FCMP: !(a < b), true for NaN)
	armCondHI uint32 = 0x8 // C == 1 && Z==0  (after FCMP: !(a <= b), true for NaN)
	armCondLT uint32 = 0xB // N != V          (after FCMP: !(a >= b), true for NaN)
	armCondLE uint32 = 0xD // Z==1 || N != V  (after FCMP: !(a > b), true for NaN)
)

// ARM64 general-purpose scratch registers (NEVER R18, R28, or SP).
const (
	armX0  uint32 = 0
	armX9  uint32 = 9
	armX10 uint32 = 10
	armX11 uint32 = 11
	armX19 uint32 = 19 // flat recursion stack pointer
	armX20 uint32 = 20 // depthLimit
	armX30 uint32 = 30 // LR
	armXZR uint32 = 31
)

// arm64Asm is a tiny pure-Go ARM64 instruction emitter with label and literal
// pool patching.
type arm64Asm struct {
	code     []byte
	labels   map[int]int // labelID -> byte offset
	patches  []arm64BranchPatch
	litPool  []uint64
	litMap   map[uint64]int // float64 bits -> pool index
	litPatch []arm64LitPatch
}

type arm64BranchPatch struct {
	offset  int
	labelID int
	isCond  bool
	isCall  bool
	cond    uint32
}

type arm64LitPatch struct {
	offset int
	litIdx int
	dreg   uint32
}

func newArm64Asm() *arm64Asm {
	return &arm64Asm{
		code:   make([]byte, 0, 256),
		labels: make(map[int]int),
		litMap: make(map[uint64]int),
	}
}

func (a *arm64Asm) emit(ins uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], ins)
	a.code = append(a.code, b[:]...)
}

func (a *arm64Asm) pc() int { return len(a.code) }

func (a *arm64Asm) bindLabel(id int) {
	a.labels[id] = len(a.code)
}

func (a *arm64Asm) addLiteral(f float64) int {
	bits := math.Float64bits(f)
	if idx, ok := a.litMap[bits]; ok {
		return idx
	}
	idx := len(a.litPool)
	a.litPool = append(a.litPool, bits)
	a.litMap[bits] = idx
	return idx
}

func (a *arm64Asm) ldrLitD(dreg uint32, f float64) {
	idx := a.addLiteral(f)
	a.litPatch = append(a.litPatch, arm64LitPatch{offset: len(a.code), litIdx: idx, dreg: dreg})
	a.emit(0x5C000000 | dreg) // LDR Dd, #imm19 (patched in finalize)
}

func (a *arm64Asm) b(labelID int) {
	a.patches = append(a.patches, arm64BranchPatch{offset: len(a.code), labelID: labelID})
	a.emit(0x14000000)
}

func (a *arm64Asm) bl(labelID int) {
	a.patches = append(a.patches, arm64BranchPatch{offset: len(a.code), labelID: labelID, isCall: true})
	a.emit(0x94000000)
}

func (a *arm64Asm) bCond(cond uint32, labelID int) {
	a.patches = append(a.patches, arm64BranchPatch{offset: len(a.code), labelID: labelID, isCond: true, cond: cond})
	a.emit(0x54000000 | cond)
}

func (a *arm64Asm) ret() { a.emit(0xD65F03C0) }

// Scalar FP instructions (double-precision).
func (a *arm64Asm) fmovD(rd, rn uint32)     { a.emit(0x1E604000 | (rn << 5) | rd) }
func (a *arm64Asm) fnegD(rd, rn uint32)     { a.emit(0x1E614000 | (rn << 5) | rd) }
func (a *arm64Asm) faddD(rd, rn, rm uint32) { a.emit(0x1E602800 | (rm << 16) | (rn << 5) | rd) }
func (a *arm64Asm) fsubD(rd, rn, rm uint32) { a.emit(0x1E603800 | (rm << 16) | (rn << 5) | rd) }
func (a *arm64Asm) fmulD(rd, rn, rm uint32) { a.emit(0x1E600800 | (rm << 16) | (rn << 5) | rd) }
func (a *arm64Asm) fdivD(rd, rn, rm uint32) { a.emit(0x1E601800 | (rm << 16) | (rn << 5) | rd) }
func (a *arm64Asm) fcmpD(rn, rm uint32)     { a.emit(0x1E602000 | (rm << 16) | (rn << 5)) }
func (a *arm64Asm) fcmpZeroD(rn uint32)     { a.emit(0x1E602008 | (rn << 5)) }
func (a *arm64Asm) fcvtzsWD(wd, dn uint32)  { a.emit(0x1E780000 | (dn << 5) | wd) }
func (a *arm64Asm) scvtfDW(dd, wn uint32)   { a.emit(0x1E620000 | (wn << 5) | dd) }
func (a *arm64Asm) ucvtfDW(dd, wn uint32)   { a.emit(0x1E630000 | (wn << 5) | dd) }
func (a *arm64Asm) csetW(wd, cond uint32)   { a.emit(0x1A9F07E0 | ((cond ^ 1) << 12) | wd) }
func (a *arm64Asm) fmovZeroD(dd uint32)     { a.emit(0x9E670000 | (armXZR << 5) | dd) } // FMOV Dd, XZR (+0.0)

// 32-bit integer ALU (for ECMAScript int32 bitwise ops).
func (a *arm64Asm) andW(rd, rn, rm uint32)  { a.emit(0x0A000000 | (rm << 16) | (rn << 5) | rd) }
func (a *arm64Asm) orrW(rd, rn, rm uint32)  { a.emit(0x2A000000 | (rm << 16) | (rn << 5) | rd) }
func (a *arm64Asm) eorW(rd, rn, rm uint32)  { a.emit(0x4A000000 | (rm << 16) | (rn << 5) | rd) }
func (a *arm64Asm) lslvW(rd, rn, rm uint32) { a.emit(0x1AC02000 | (rm << 16) | (rn << 5) | rd) }
func (a *arm64Asm) lsrvW(rd, rn, rm uint32) { a.emit(0x1AC02400 | (rm << 16) | (rn << 5) | rd) }
func (a *arm64Asm) asrvW(rd, rn, rm uint32) { a.emit(0x1AC02800 | (rm << 16) | (rn << 5) | rd) }

// 64-bit GP instructions (status, stack frame pointer, depth counter).
func (a *arm64Asm) movzX(rd uint32, imm16 uint16) { a.emit(0xD2800000 | (uint32(imm16) << 5) | rd) }
func (a *arm64Asm) addXImm(rd, rn uint32, imm12 uint32) {
	a.emit(0x91000000 | ((imm12 & 0xFFF) << 10) | (rn << 5) | rd)
}
func (a *arm64Asm) subXImm(rd, rn uint32, imm12 uint32) {
	a.emit(0xD1000000 | ((imm12 & 0xFFF) << 10) | (rn << 5) | rd)
}
func (a *arm64Asm) subsXImm(rd, rn uint32, imm12 uint32) {
	a.emit(0xF1000000 | ((imm12 & 0xFFF) << 10) | (rn << 5) | rd)
}
func (a *arm64Asm) ldrD(dt, xn uint32, immScaled uint32) {
	a.emit(0xFD400000 | ((immScaled & 0xFFF) << 10) | (xn << 5) | dt)
}
func (a *arm64Asm) strD(dt, xn uint32, immScaled uint32) {
	a.emit(0xFD000000 | ((immScaled & 0xFFF) << 10) | (xn << 5) | dt)
}
func (a *arm64Asm) ldrX(xt, xn uint32, immScaled uint32) {
	a.emit(0xF9400000 | ((immScaled & 0xFFF) << 10) | (xn << 5) | xt)
}
func (a *arm64Asm) strX(xt, xn uint32, immScaled uint32) {
	a.emit(0xF9000000 | ((immScaled & 0xFFF) << 10) | (xn << 5) | xt)
}

func (a *arm64Asm) finalize() ([]byte, bool) {
	// Align literal pool to 8 bytes.
	for len(a.code)%8 != 0 {
		a.emit(0xD503201F) // NOP
	}
	poolBase := len(a.code)
	for _, bits := range a.litPool {
		var b [8]byte
		binary.LittleEndian.PutUint64(b[:], bits)
		a.code = append(a.code, b[:]...)
	}
	// Patch literal loads (PC-relative signed imm19 in 4-byte units).
	for _, p := range a.litPatch {
		target := poolBase + p.litIdx*8
		delta := (target - p.offset) >> 2
		if delta < -(1<<18) || delta >= (1<<18) {
			return nil, false
		}
		ins := uint32(0x5C000000) | ((uint32(delta) & 0x7FFFF) << 5) | p.dreg
		binary.LittleEndian.PutUint32(a.code[p.offset:], ins)
	}
	// Patch branch instructions.
	for _, p := range a.patches {
		target, ok := a.labels[p.labelID]
		if !ok {
			return nil, false
		}
		delta := (target - p.offset) >> 2
		var ins uint32
		if p.isCond {
			if delta < -(1<<18) || delta >= (1<<18) {
				return nil, false
			}
			ins = 0x54000000 | ((uint32(delta) & 0x7FFFF) << 5) | p.cond
		} else {
			if delta < -(1<<25) || delta >= (1<<25) {
				return nil, false
			}
			op := uint32(0x14000000)
			if p.isCall {
				op = 0x94000000
			}
			ins = op | (uint32(delta) & 0x03FFFFFF)
		}
		binary.LittleEndian.PutUint32(a.code[p.offset:], ins)
	}
	return a.code, true
}
