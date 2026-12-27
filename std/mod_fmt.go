package std

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var fmtExports = []string{
	"sprintf",
	"format",
	"inspect",
}

func sprintfImpl(realm *coldmoon.Realm, template string, args []coldmoon.Value) string {
	var out strings.Builder
	argIdx := 0
	for i := 0; i < len(template); i++ {
		if template[i] != '%' || i+1 >= len(template) {
			out.WriteByte(template[i])
			continue
		}
		if template[i+1] == '%' {
			out.WriteByte('%')
			i++
			continue
		}
		j := i + 1
		// Parse flags: -, +, 0, #
		leftAlign := false
		showSign := false
		zeroPad := false
		sharp := false
		for j < len(template) {
			switch template[j] {
			case '-':
				leftAlign = true
			case '+':
				showSign = true
			case '0':
				zeroPad = true
			case '#':
				sharp = true
			default:
				goto widthParse
			}
			j++
		}
	widthParse:
		const maxFmtWidth = 1 << 16
		const maxFmtPrec = 1 << 10
		width := 0
		hasWidth := false
		for j < len(template) && template[j] >= '0' && template[j] <= '9' {
			hasWidth = true
			if width < maxFmtWidth {
				width = width*10 + int(template[j]-'0')
				if width > maxFmtWidth {
					width = maxFmtWidth
				}
			}
			j++
		}
		prec := -1
		if j < len(template) && template[j] == '.' {
			j++
			prec = 0
			for j < len(template) && template[j] >= '0' && template[j] <= '9' {
				if prec < maxFmtPrec {
					prec = prec*10 + int(template[j]-'0')
					if prec > maxFmtPrec {
						prec = maxFmtPrec
					}
				}
				j++
			}
		}
		if j >= len(template) {
			out.WriteString(template[i:])
			break
		}
		verb := template[j]
		if argIdx >= len(args) {
			out.WriteString(fmt.Sprintf("%%!%c(MISSING)", verb))
			i = j
			continue
		}
		val := args[argIdx]
		argIdx++
		formatted := formatVerb(realm, val, verb, sharp, showSign, prec)
		if hasWidth && len(formatted) < width {
			padCount := width - len(formatted)
			if leftAlign {
				formatted = formatted + strings.Repeat(" ", padCount)
			} else if zeroPad && (verb == 'd' || verb == 'i' || verb == 'f' || verb == 'x' || verb == 'X' || verb == 'o' || verb == 'b') {
				if len(formatted) > 0 && (formatted[0] == '-' || formatted[0] == '+') {
					formatted = formatted[:1] + strings.Repeat("0", padCount) + formatted[1:]
				} else {
					formatted = strings.Repeat("0", padCount) + formatted
				}
			} else {
				formatted = strings.Repeat(" ", padCount) + formatted
			}
		}
		out.WriteString(formatted)
		i = j
	}
	return out.String()
}

func valueAsFloat(realm *coldmoon.Realm, v coldmoon.Value) float64 {
	if n, ok := v.(*coldmoon.NumberValue); ok {
		return float64(n.Data)
	}
	co := v.ToNumber(realm.Agent)
	if co.IsAbrupt() || co.Data() == nil {
		return math.NaN()
	}
	return float64(co.Data().Data)
}

func formatVerb(realm *coldmoon.Realm, v coldmoon.Value, verb byte, sharp, showSign bool, prec int) string {
	switch verb {
	case 's':
		return formatValue(v)
	case 'd', 'i':
		f := valueAsFloat(realm, v)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return strconv.FormatFloat(f, 'f', -1, 64)
		}
		n := int64(math.Trunc(f))
		s := strconv.FormatInt(n, 10)
		if showSign && n >= 0 {
			return "+" + s
		}
		return s
	case 'f':
		f := valueAsFloat(realm, v)
		p := 6
		if prec >= 0 {
			p = prec
		}
		s := strconv.FormatFloat(f, 'f', p, 64)
		if showSign && !math.Signbit(f) && !math.IsNaN(f) {
			return "+" + s
		}
		return s
	case 'x', 'X':
		f := valueAsFloat(realm, v)
		n := int64(math.Trunc(f))
		spec := "%x"
		if verb == 'X' {
			spec = "%X"
		}
		return fmt.Sprintf(spec, n)
	case 'o':
		f := valueAsFloat(realm, v)
		return strconv.FormatInt(int64(math.Trunc(f)), 8)
	case 'b':
		f := valueAsFloat(realm, v)
		return strconv.FormatInt(int64(math.Trunc(f)), 2)
	case 't':
		if v.ToBoolean() {
			return "true"
		}
		return "false"
	case 'q':
		return strconv.Quote(formatValue(v))
	case 'j':
		gv, ok := valueToGoJSON(realm, v)
		if !ok {
			return formatValue(v)
		}
		b, err := json.Marshal(gv)
		if err != nil {
			return formatValue(v)
		}
		return string(b)
	case 'v':
		if sharp {
			return inspectValue(v, 4)
		}
		return formatValue(v)
	default:
		return formatValue(v)
	}
}

func buildFmtModule(_ *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		return map[string]coldmoon.Value{
			"sprintf": fnVal(realm, "sprintf", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				tmpl, errCo, ok := requireString(realm, args, 0, "format")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(sprintfImpl(realm, tmpl, args[1:]))
			}),
			"format": fnVal(realm, "format", 0, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				parts := make([]string, len(args))
				for i, a := range args {
					parts[i] = formatValue(a)
				}
				return coldmoon.NewStringValue(strings.Join(parts, " "))
			}),
			"inspect": fnVal(realm, "inspect", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				val := argAt(args, 0)
				depth := 4
				if opts, ok := getOptObj(argAt(args, 1)); ok {
					if d, has := getOptNumber(opts, "depth"); has {
						depth = max(0, int(d))
					}
				}
				return coldmoon.NewStringValue(inspectValue(val, depth))
			}),
		}, coldmoon.CompletionValue{}
	}
}
