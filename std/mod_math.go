package std

import (
	"math"
	"sort"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var mathExports = []string{
	"TAU",
	"PHI",
	"DEG_TO_RAD",
	"RAD_TO_DEG",
	"clamp",
	"lerp",
	"approxEqual",
	"gcd",
	"lcm",
	"factorial",
	"combinations",
	"permutations",
	"isPrime",
	"sum",
	"mean",
	"median",
	"mode",
	"variance",
	"stddev",
	"quantile",
	"range",
	"degToRad",
	"radToDeg",
}

func gcdInt64(a, b int64) int64 {
	if a < 0 {
		a = -a
	}
	if b < 0 {
		b = -b
	}
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

func buildMathModule(_ *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		return map[string]coldmoon.Value{
			"TAU":        coldmoon.NewNumberValue(coldmoon.JSNumber(2 * math.Pi)),
			"PHI":        coldmoon.NewNumberValue(coldmoon.JSNumber((1 + math.Sqrt(5)) / 2)),
			"DEG_TO_RAD": coldmoon.NewNumberValue(coldmoon.JSNumber(math.Pi / 180)),
			"RAD_TO_DEG": coldmoon.NewNumberValue(coldmoon.JSNumber(180 / math.Pi)),
			"clamp": fnVal(realm, "clamp", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				x, errCo, ok := requireNumber(realm, args, 0, "value")
				if !ok {
					return errCo
				}
				lo, errCo, ok := requireNumber(realm, args, 1, "min")
				if !ok {
					return errCo
				}
				hi, errCo, ok := requireNumber(realm, args, 2, "max")
				if !ok {
					return errCo
				}
				if lo > hi {
					return throwRangeError(realm, "min must be <= max")
				}
				if x < lo {
					return coldmoon.NewNumberValue(coldmoon.JSNumber(lo))
				}
				if x > hi {
					return coldmoon.NewNumberValue(coldmoon.JSNumber(hi))
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(x))
			}),
			"lerp": fnVal(realm, "lerp", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				a, errCo, ok := requireNumber(realm, args, 0, "a")
				if !ok {
					return errCo
				}
				b, errCo, ok := requireNumber(realm, args, 1, "b")
				if !ok {
					return errCo
				}
				t, errCo, ok := requireNumber(realm, args, 2, "t")
				if !ok {
					return errCo
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(a + (b-a)*t))
			}),
			"approxEqual": fnVal(realm, "approxEqual", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				a, errCo, ok := requireNumber(realm, args, 0, "a")
				if !ok {
					return errCo
				}
				b, errCo, ok := requireNumber(realm, args, 1, "b")
				if !ok {
					return errCo
				}
				eps, errCo, ok := optNumber(realm, args, 2, 1e-9, "epsilon")
				if !ok {
					return errCo
				}
				if math.IsNaN(a) && math.IsNaN(b) {
					return coldmoon.TrueValue
				}
				if math.Abs(a-b) <= eps {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"gcd": fnVal(realm, "gcd", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				a, errCo, ok := requireInt(realm, args, 0, "a")
				if !ok {
					return errCo
				}
				b, errCo, ok := requireInt(realm, args, 1, "b")
				if !ok {
					return errCo
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(gcdInt64(int64(a), int64(b))))
			}),
			"lcm": fnVal(realm, "lcm", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				a, errCo, ok := requireInt(realm, args, 0, "a")
				if !ok {
					return errCo
				}
				b, errCo, ok := requireInt(realm, args, 1, "b")
				if !ok {
					return errCo
				}
				if a == 0 || b == 0 {
					return coldmoon.NewNumberValue(0)
				}
				ia, ib := int64(a), int64(b)
				if ia < 0 {
					ia = -ia
				}
				if ib < 0 {
					ib = -ib
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber((ia / gcdInt64(ia, ib)) * ib))
			}),
			"factorial": fnVal(realm, "factorial", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				n, errCo, ok := requireInt(realm, args, 0, "n")
				if !ok {
					return errCo
				}
				if n < 0 {
					return throwRangeError(realm, "n must be non-negative")
				}
				res := 1.0
				for i := 2; i <= n; i++ {
					res *= float64(i)
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(res))
			}),
			"combinations": fnVal(realm, "combinations", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				n, errCo, ok := requireInt(realm, args, 0, "n")
				if !ok {
					return errCo
				}
				k, errCo, ok := requireInt(realm, args, 1, "k")
				if !ok {
					return errCo
				}
				if n < 0 || k < 0 || k > n {
					return coldmoon.NewNumberValue(0)
				}
				if k > n-k {
					k = n - k
				}
				res := 1.0
				for i := 1; i <= k; i++ {
					res = res * float64(n-k+i) / float64(i)
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(math.Round(res)))
			}),
			"permutations": fnVal(realm, "permutations", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				n, errCo, ok := requireInt(realm, args, 0, "n")
				if !ok {
					return errCo
				}
				k, errCo, ok := requireInt(realm, args, 1, "k")
				if !ok {
					return errCo
				}
				if n < 0 || k < 0 || k > n {
					return coldmoon.NewNumberValue(0)
				}
				res := 1.0
				for i := 0; i < k; i++ {
					res *= float64(n - i)
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(res))
			}),
			"isPrime": fnVal(realm, "isPrime", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				n, errCo, ok := requireInt(realm, args, 0, "n")
				if !ok {
					return errCo
				}
				if n < 2 {
					return coldmoon.FalseValue
				}
				if n == 2 || n == 3 {
					return coldmoon.TrueValue
				}
				if n%2 == 0 || n%3 == 0 {
					return coldmoon.FalseValue
				}
				for i := 5; i*i <= n; i += 6 {
					if n%i == 0 || n%(i+2) == 0 {
						return coldmoon.FalseValue
					}
				}
				return coldmoon.TrueValue
			}),
			"sum": fnVal(realm, "sum", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				nums, errCo, ok := toNumberSlice(realm, argAt(args, 0), "values")
				if !ok {
					return errCo
				}
				total := 0.0
				for _, x := range nums {
					total += x
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(total))
			}),
			"mean": fnVal(realm, "mean", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				nums, errCo, ok := toNumberSlice(realm, argAt(args, 0), "values")
				if !ok {
					return errCo
				}
				if len(nums) == 0 {
					return coldmoon.NewNumberValue(coldmoon.JSNumber(math.NaN()))
				}
				total := 0.0
				for _, x := range nums {
					total += x
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(total / float64(len(nums))))
			}),
			"median": fnVal(realm, "median", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				nums, errCo, ok := toNumberSlice(realm, argAt(args, 0), "values")
				if !ok {
					return errCo
				}
				if len(nums) == 0 {
					return coldmoon.NewNumberValue(coldmoon.JSNumber(math.NaN()))
				}
				sort.Float64s(nums)
				mid := len(nums) / 2
				if len(nums)%2 == 1 {
					return coldmoon.NewNumberValue(coldmoon.JSNumber(nums[mid]))
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber((nums[mid-1] + nums[mid]) / 2))
			}),
			"mode": fnVal(realm, "mode", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				nums, errCo, ok := toNumberSlice(realm, argAt(args, 0), "values")
				if !ok {
					return errCo
				}
				if len(nums) == 0 {
					return coldmoon.UndefinedValue
				}
				counts := make(map[float64]int, len(nums))
				bestVal := nums[0]
				bestCount := 0
				for _, x := range nums {
					counts[x]++
					if counts[x] > bestCount {
						bestCount = counts[x]
						bestVal = x
					}
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(bestVal))
			}),
			"variance": fnVal(realm, "variance", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				nums, errCo, ok := toNumberSlice(realm, argAt(args, 0), "values")
				if !ok {
					return errCo
				}
				sample := optBool(args, 1, false)
				if len(nums) == 0 || (sample && len(nums) < 2) {
					return coldmoon.NewNumberValue(coldmoon.JSNumber(math.NaN()))
				}
				total := 0.0
				for _, x := range nums {
					total += x
				}
				m := total / float64(len(nums))
				ss := 0.0
				for _, x := range nums {
					d := x - m
					ss += d * d
				}
				denom := float64(len(nums))
				if sample {
					denom--
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(ss / denom))
			}),
			"stddev": fnVal(realm, "stddev", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				nums, errCo, ok := toNumberSlice(realm, argAt(args, 0), "values")
				if !ok {
					return errCo
				}
				sample := optBool(args, 1, false)
				if len(nums) == 0 || (sample && len(nums) < 2) {
					return coldmoon.NewNumberValue(coldmoon.JSNumber(math.NaN()))
				}
				total := 0.0
				for _, x := range nums {
					total += x
				}
				m := total / float64(len(nums))
				ss := 0.0
				for _, x := range nums {
					d := x - m
					ss += d * d
				}
				denom := float64(len(nums))
				if sample {
					denom--
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(math.Sqrt(ss / denom)))
			}),
			"quantile": fnVal(realm, "quantile", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				nums, errCo, ok := toNumberSlice(realm, argAt(args, 0), "values")
				if !ok {
					return errCo
				}
				q, errCo, ok := requireNumber(realm, args, 1, "q")
				if !ok {
					return errCo
				}
				if q < 0 || q > 1 {
					return throwRangeError(realm, "q must be between 0 and 1")
				}
				if len(nums) == 0 {
					return coldmoon.NewNumberValue(coldmoon.JSNumber(math.NaN()))
				}
				sort.Float64s(nums)
				pos := q * float64(len(nums)-1)
				lo := int(math.Floor(pos))
				hi := int(math.Ceil(pos))
				if lo == hi {
					return coldmoon.NewNumberValue(coldmoon.JSNumber(nums[lo]))
				}
				frac := pos - float64(lo)
				return coldmoon.NewNumberValue(coldmoon.JSNumber(nums[lo] + frac*(nums[hi]-nums[lo])))
			}),
			"range": fnVal(realm, "range", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				nums, errCo, ok := toNumberSlice(realm, argAt(args, 0), "values")
				if !ok {
					return errCo
				}
				if len(nums) == 0 {
					return coldmoon.NewNumberValue(coldmoon.JSNumber(math.NaN()))
				}
				minV, maxV := nums[0], nums[0]
				for _, x := range nums[1:] {
					if x < minV {
						minV = x
					}
					if x > maxV {
						maxV = x
					}
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(maxV - minV))
			}),
			"degToRad": fnVal(realm, "degToRad", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				d, errCo, ok := requireNumber(realm, args, 0, "degrees")
				if !ok {
					return errCo
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(d * math.Pi / 180))
			}),
			"radToDeg": fnVal(realm, "radToDeg", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				r, errCo, ok := requireNumber(realm, args, 0, "radians")
				if !ok {
					return errCo
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(r * 180 / math.Pi))
			}),
		}, coldmoon.CompletionValue{}
	}
}
