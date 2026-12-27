package std

import (
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"
	"time"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var timeExports = []string{
	"MILLISECOND",
	"SECOND",
	"MINUTE",
	"HOUR",
	"DAY",
	"now",
	"nowUnix",
	"nowNanos",
	"monotonic",
	"stopwatch",
	"sleep",
	"timeout",
	"parseDuration",
	"formatDuration",
	"formatISO",
	"parseISO",
	"format",
	"components",
}

func formatTimePattern(t time.Time, pattern string) string {
	switch strings.ToLower(pattern) {
	case "rfc3339":
		return t.Format(time.RFC3339)
	case "date":
		return t.Format("2006-01-02")
	case "time":
		return t.Format("15:04:05")
	case "datetime":
		return t.Format("2006-01-02 15:04:05")
	case "rfc1123":
		return t.Format(time.RFC1123)
	}
	var out strings.Builder
	for i := 0; i < len(pattern); i++ {
		if pattern[i] != '%' || i+1 >= len(pattern) {
			out.WriteByte(pattern[i])
			continue
		}
		i++
		switch pattern[i] {
		case 'Y':
			fmt.Fprintf(&out, "%04d", t.Year())
		case 'm':
			fmt.Fprintf(&out, "%02d", int(t.Month()))
		case 'd':
			fmt.Fprintf(&out, "%02d", t.Day())
		case 'H':
			fmt.Fprintf(&out, "%02d", t.Hour())
		case 'M':
			fmt.Fprintf(&out, "%02d", t.Minute())
		case 'S':
			fmt.Fprintf(&out, "%02d", t.Second())
		case 'L':
			fmt.Fprintf(&out, "%03d", t.Nanosecond()/1e6)
		case 'Z':
			zone, _ := t.Zone()
			out.WriteString(zone)
		case 'A':
			out.WriteString(t.Weekday().String())
		case 'a':
			out.WriteString(t.Weekday().String()[:3])
		case 'B':
			out.WriteString(t.Month().String())
		case 'b':
			out.WriteString(t.Month().String()[:3])
		case '%':
			out.WriteByte('%')
		default:
			out.WriteByte('%')
			out.WriteByte(pattern[i])
		}
	}
	return out.String()
}

func parseFlexibleDuration(s string) (time.Duration, error) {
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return 0, fmt.Errorf("empty duration string")
	}
	// Support "d" suffix (days) in addition to Go's time.ParseDuration units.
	if strings.Contains(trimmed, "d") {
		var total time.Duration
		neg := false
		if strings.HasPrefix(trimmed, "-") {
			neg = true
			trimmed = trimmed[1:]
		}
		dIdx := strings.IndexByte(trimmed, 'd')
		if dIdx > 0 {
			daysStr := trimmed[:dIdx]
			days, err := strconv.ParseFloat(daysStr, 64)
			if err != nil {
				return 0, err
			}
			total += time.Duration(days * float64(24*time.Hour))
			rest := strings.TrimSpace(trimmed[dIdx+1:])
			if rest != "" {
				rd, err := time.ParseDuration(rest)
				if err != nil {
					return 0, err
				}
				total += rd
			}
			if neg {
				total = -total
			}
			return total, nil
		}
	}
	return time.ParseDuration(trimmed)
}

func buildTimeModule(ctx *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		nowMs := func() float64 {
			return float64(realm.Agent.Scheduler.Now().UnixMilli())
		}
		monoMs := func() float64 {
			return float64(realm.Agent.Scheduler.Now().Sub(ctx.startTime)) / float64(time.Millisecond)
		}

		return map[string]coldmoon.Value{
			"MILLISECOND": coldmoon.NewNumberValue(1),
			"SECOND":      coldmoon.NewNumberValue(1000),
			"MINUTE":      coldmoon.NewNumberValue(60 * 1000),
			"HOUR":        coldmoon.NewNumberValue(60 * 60 * 1000),
			"DAY":         coldmoon.NewNumberValue(24 * 60 * 60 * 1000),
			"now": fnVal(realm, "now", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return coldmoon.NewNumberValue(coldmoon.JSNumber(nowMs()))
			}),
			"nowUnix": fnVal(realm, "nowUnix", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return coldmoon.NewNumberValue(coldmoon.JSNumber(realm.Agent.Scheduler.Now().Unix()))
			}),
			"nowNanos": fnVal(realm, "nowNanos", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				ns := realm.Agent.Scheduler.Now().UnixNano()
				return coldmoon.NewBigIntValue(big.NewInt(ns))
			}),
			"monotonic": fnVal(realm, "monotonic", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				return coldmoon.NewNumberValue(coldmoon.JSNumber(monoMs()))
			}),
			"stopwatch": fnVal(realm, "stopwatch", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				start := realm.Agent.Scheduler.Now()
				obj := newPlainObject(realm)
				setMethod(realm, obj, "elapsedMs", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
					d := realm.Agent.Scheduler.Now().Sub(start)
					return coldmoon.NewNumberValue(coldmoon.JSNumber(float64(d) / float64(time.Millisecond)))
				})
				setMethod(realm, obj, "elapsed", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
					return coldmoon.NewStringValue(realm.Agent.Scheduler.Now().Sub(start).String())
				})
				setMethod(realm, obj, "reset", 0, func(_ coldmoon.Value, _ []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
					start = realm.Agent.Scheduler.Now()
					return coldmoon.UndefinedValue
				})
				return obj.ToValue()
			}),
			"sleep": fnVal(realm, "sleep", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				ms, errCo, ok := requireNumber(realm, args, 0, "ms")
				if !ok {
					return errCo
				}
				if math.IsNaN(ms) || ms < 0 {
					ms = 0
				}
				cap := coldmoon.NewPromiseCapability(realm.Agent, realm.Intrinsics.Promise.ToValue())
				delay := time.Duration(ms * float64(time.Millisecond))
				realm.Agent.Scheduler.ScheduleTimer(delay, func() coldmoon.CompletionValue {
					cap.Resolve.Call(coldmoon.UndefinedValue, []coldmoon.Value{coldmoon.UndefinedValue})
					return coldmoon.UndefinedValue.ToCompletion()
				})
				return cap.Promise.ToValue()
			}),
			"timeout": fnVal(realm, "timeout", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				target := argAt(args, 0)
				ms, errCo, ok := requireNumber(realm, args, 1, "ms")
				if !ok {
					return errCo
				}
				msg, errCo, ok := optString(realm, args, 2, fmt.Sprintf("operation timed out after %gms", ms), "message")
				if !ok {
					return errCo
				}
				if math.IsNaN(ms) || ms < 0 {
					ms = 0
				}
				cap := coldmoon.NewPromiseCapability(realm.Agent, realm.Intrinsics.Promise.ToValue())
				settled := false
				delay := time.Duration(ms * float64(time.Millisecond))
				timerID := realm.Agent.Scheduler.ScheduleTimer(delay, func() coldmoon.CompletionValue {
					if settled {
						return coldmoon.UndefinedValue.ToCompletion()
					}
					settled = true
					errVal := newCodedError(realm, "TimeoutError", "ETIMEDOUT", msg, nil)
					cap.Reject.Call(coldmoon.UndefinedValue, []coldmoon.Value{errVal})
					return coldmoon.UndefinedValue.ToCompletion()
				})

				promiseObj := coldmoon.PromiseResolve(realm.Agent, realm.Intrinsics.Promise, target)
				onFulfilled := coldmoon.NewBuiltinFunction(realm, "", 1, func(_ coldmoon.Value, cbArgs []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
					if settled {
						return coldmoon.UndefinedValue
					}
					settled = true
					realm.Agent.Scheduler.CancelTimer(timerID)
					cap.Resolve.Call(coldmoon.UndefinedValue, []coldmoon.Value{argAt(cbArgs, 0)})
					return coldmoon.UndefinedValue
				})
				onRejected := coldmoon.NewBuiltinFunction(realm, "", 1, func(_ coldmoon.Value, cbArgs []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
					if settled {
						return coldmoon.UndefinedValue
					}
					settled = true
					realm.Agent.Scheduler.CancelTimer(timerID)
					cap.Reject.Call(coldmoon.UndefinedValue, []coldmoon.Value{argAt(cbArgs, 0)})
					return coldmoon.UndefinedValue
				})
				coldmoon.PerformPromiseThen(realm.Agent, promiseObj, onFulfilled.ToValue(), onRejected.ToValue(), nil)
				return cap.Promise.ToValue()
			}),
			"parseDuration": fnVal(realm, "parseDuration", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "duration")
				if !ok {
					return errCo
				}
				d, err := parseFlexibleDuration(s)
				if err != nil {
					return throwError(realm, "invalid duration: "+err.Error())
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(float64(d) / float64(time.Millisecond)))
			}),
			"formatDuration": fnVal(realm, "formatDuration", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				ms, errCo, ok := requireNumber(realm, args, 0, "ms")
				if !ok {
					return errCo
				}
				d := time.Duration(ms * float64(time.Millisecond))
				return coldmoon.NewStringValue(d.String())
			}),
			"formatISO": fnVal(realm, "formatISO", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				ms, errCo, ok := optNumber(realm, args, 0, nowMs(), "ms")
				if !ok {
					return errCo
				}
				t := time.UnixMilli(int64(ms)).UTC()
				return coldmoon.NewStringValue(t.Format("2006-01-02T15:04:05.000Z"))
			}),
			"parseISO": fnVal(realm, "parseISO", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "iso")
				if !ok {
					return errCo
				}
				layouts := []string{
					time.RFC3339Nano,
					time.RFC3339,
					"2006-01-02 15:04:05",
					"2006-01-02",
				}
				for _, layout := range layouts {
					if t, err := time.Parse(layout, s); err == nil {
						return coldmoon.NewNumberValue(coldmoon.JSNumber(float64(t.UnixNano()) / 1e6))
					}
				}
				return throwError(realm, fmt.Sprintf("invalid ISO timestamp %q", s))
			}),
			"format": fnVal(realm, "format", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				ms, errCo, ok := requireNumber(realm, args, 0, "ms")
				if !ok {
					return errCo
				}
				pattern, errCo, ok := requireString(realm, args, 1, "pattern")
				if !ok {
					return errCo
				}
				utc := optBool(args, 2, true)
				t := time.UnixMilli(int64(ms))
				if utc {
					t = t.UTC()
				}
				return coldmoon.NewStringValue(formatTimePattern(t, pattern))
			}),
			"components": fnVal(realm, "components", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				ms, errCo, ok := optNumber(realm, args, 0, nowMs(), "ms")
				if !ok {
					return errCo
				}
				utc := optBool(args, 1, true)
				t := time.UnixMilli(int64(ms))
				if utc {
					t = t.UTC()
				}
				obj := newPlainObject(realm)
				setProp(obj, "year", coldmoon.NewNumberValue(coldmoon.JSNumber(t.Year())))
				setProp(obj, "month", coldmoon.NewNumberValue(coldmoon.JSNumber(int(t.Month()))))
				setProp(obj, "day", coldmoon.NewNumberValue(coldmoon.JSNumber(t.Day())))
				setProp(obj, "hour", coldmoon.NewNumberValue(coldmoon.JSNumber(t.Hour())))
				setProp(obj, "minute", coldmoon.NewNumberValue(coldmoon.JSNumber(t.Minute())))
				setProp(obj, "second", coldmoon.NewNumberValue(coldmoon.JSNumber(t.Second())))
				setProp(obj, "millisecond", coldmoon.NewNumberValue(coldmoon.JSNumber(t.Nanosecond()/1e6)))
				setProp(obj, "weekday", coldmoon.NewNumberValue(coldmoon.JSNumber(int(t.Weekday()))))
				setProp(obj, "yearDay", coldmoon.NewNumberValue(coldmoon.JSNumber(t.YearDay())))
				return obj.ToValue()
			}),
		}, coldmoon.CompletionValue{}
	}
}
