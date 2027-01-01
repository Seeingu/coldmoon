package coldmoon

import "math"

// vmValTag identifies the inline payload of a tagged Tier-1 VM stack/local slot.
type vmValTag uint8

const (
	vmTagEmpty vmValTag = iota // TDZ uninitialized local slot
	vmTagUndef
	vmTagNull
	vmTagBool
	vmTagNum
	vmTagBoxed
)

// vmVal is a value-type tagged union used on the Tier-1 VM operand stack and
// uncaptured local slots to eliminate heap boxing during arithmetic, bitwise,
// comparison, and loop execution.
type vmVal struct {
	tag vmValTag
	num float64
	val Value
}

func vmUndefVal() vmVal { return vmVal{tag: vmTagUndef} }
func vmNullVal() vmVal  { return vmVal{tag: vmTagNull} }
func vmBoolVal(b bool) vmVal {
	if b {
		return vmVal{tag: vmTagBool, num: 1}
	}
	return vmVal{tag: vmTagBool}
}
func vmNumVal(n float64) vmVal { return vmVal{tag: vmTagNum, num: n} }
func vmFromValue(v Value) vmVal {
	if v == nil {
		return vmVal{tag: vmTagEmpty}
	}
	switch x := v.(type) {
	case *NumberValue:
		return vmVal{tag: vmTagNum, num: float64(x.Data)}
	case *BooleanValue:
		if x.Data {
			return vmVal{tag: vmTagBool, num: 1}
		}
		return vmVal{tag: vmTagBool}
	case *undefinedValue:
		return vmVal{tag: vmTagUndef}
	case *nullValue:
		return vmVal{tag: vmTagNull}
	default:
		return vmVal{tag: vmTagBoxed, val: v}
	}
}

func (v vmVal) toValue() Value {
	switch v.tag {
	case vmTagNum:
		return NewNumberValue(JSNumber(v.num))
	case vmTagBool:
		if v.num != 0 {
			return TrueValue
		}
		return FalseValue
	case vmTagUndef:
		return UndefinedValue
	case vmTagNull:
		return NullValue
	case vmTagBoxed:
		return v.val
	default:
		return nil
	}
}

func (v vmVal) toBoolean() bool {
	switch v.tag {
	case vmTagNum:
		return v.num != 0 && !math.IsNaN(v.num)
	case vmTagBool:
		return v.num != 0
	case vmTagUndef, vmTagNull, vmTagEmpty:
		return false
	default:
		return v.val.ToBoolean()
	}
}

func (v vmVal) isNullish() bool {
	return v.tag == vmTagUndef || v.tag == vmTagNull
}

func (v vmVal) typeString() string {
	switch v.tag {
	case vmTagNum:
		return "number"
	case vmTagBool:
		return "boolean"
	case vmTagUndef:
		return "undefined"
	case vmTagNull:
		return "object"
	case vmTagBoxed:
		return v.val.TypeString()
	default:
		return "undefined"
	}
}

func vmNumBinOpRaw(op OpCode, l, r float64) float64 {
	switch op {
	case OpSub:
		return l - r
	case OpMul:
		return l * r
	case OpDiv:
		return l / r
	case OpMod:
		return math.Mod(l, r)
	case OpExp:
		return math.Pow(l, r)
	case OpBitAnd:
		return float64(jsFloatToInt32(l) & jsFloatToInt32(r))
	case OpBitOr:
		return float64(jsFloatToInt32(l) | jsFloatToInt32(r))
	case OpBitXor:
		return float64(jsFloatToInt32(l) ^ jsFloatToInt32(r))
	case OpShl:
		return float64(jsFloatToInt32(l) << (uint32(jsFloatToInt32(r)) & 31))
	case OpShr:
		return float64(jsFloatToInt32(l) >> (uint32(jsFloatToInt32(r)) & 31))
	case OpUShr:
		return float64(uint32(jsFloatToInt32(l)) >> (uint32(jsFloatToInt32(r)) & 31))
	default:
		panic("unreachable vmNumBinOpRaw")
	}
}

func vmStrictEq(l, r vmVal) bool {
	if l.tag == vmTagNum && r.tag == vmTagNum {
		return l.num == r.num
	}
	if l.tag != r.tag {
		return false
	}
	switch l.tag {
	case vmTagUndef, vmTagNull:
		return true
	case vmTagBool:
		return l.num == r.num
	default:
		return IsStrictlyEqual(l.val, r.val)
	}
}
