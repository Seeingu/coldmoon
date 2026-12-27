package std

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/Seeingu/coldmoon/coldmoon"
)

func argAt(args []coldmoon.Value, index int) coldmoon.Value {
	if index < 0 || index >= len(args) || args[index] == nil {
		return coldmoon.UndefinedValue
	}
	return args[index]
}

func isNullish(v coldmoon.Value) bool {
	return v == nil || v == coldmoon.UndefinedValue || v == coldmoon.NullValue
}

func requireString(realm *coldmoon.Realm, args []coldmoon.Value, index int, name string) (string, coldmoon.CompletionValue, bool) {
	v := argAt(args, index)
	if s, ok := v.(*coldmoon.StringValue); ok {
		return s.Data, coldmoon.CompletionValue{}, true
	}
	var co coldmoon.CompletionValue
	return "", co.ThrowTypeError(realm.Agent, fmt.Sprintf("%s must be a string", name)), false
}

func optString(realm *coldmoon.Realm, args []coldmoon.Value, index int, fallback string, name string) (string, coldmoon.CompletionValue, bool) {
	v := argAt(args, index)
	if isNullish(v) {
		return fallback, coldmoon.CompletionValue{}, true
	}
	if s, ok := v.(*coldmoon.StringValue); ok {
		return s.Data, coldmoon.CompletionValue{}, true
	}
	var co coldmoon.CompletionValue
	return "", co.ThrowTypeError(realm.Agent, fmt.Sprintf("%s must be a string", name)), false
}

func requireNumber(realm *coldmoon.Realm, args []coldmoon.Value, index int, name string) (float64, coldmoon.CompletionValue, bool) {
	v := argAt(args, index)
	if n, ok := v.(*coldmoon.NumberValue); ok {
		return float64(n.Data), coldmoon.CompletionValue{}, true
	}
	var co coldmoon.CompletionValue
	return 0, co.ThrowTypeError(realm.Agent, fmt.Sprintf("%s must be a number", name)), false
}

func optNumber(realm *coldmoon.Realm, args []coldmoon.Value, index int, fallback float64, name string) (float64, coldmoon.CompletionValue, bool) {
	v := argAt(args, index)
	if isNullish(v) {
		return fallback, coldmoon.CompletionValue{}, true
	}
	if n, ok := v.(*coldmoon.NumberValue); ok {
		return float64(n.Data), coldmoon.CompletionValue{}, true
	}
	var co coldmoon.CompletionValue
	return 0, co.ThrowTypeError(realm.Agent, fmt.Sprintf("%s must be a number", name)), false
}

func requireInt(realm *coldmoon.Realm, args []coldmoon.Value, index int, name string) (int, coldmoon.CompletionValue, bool) {
	f, errCo, ok := requireNumber(realm, args, index, name)
	if !ok {
		return 0, errCo, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) {
		var co coldmoon.CompletionValue
		return 0, co.ThrowRangeError(realm.Agent, fmt.Sprintf("%s must be a finite integer", name)), false
	}
	return int(math.Trunc(f)), coldmoon.CompletionValue{}, true
}

func optInt(realm *coldmoon.Realm, args []coldmoon.Value, index int, fallback int, name string) (int, coldmoon.CompletionValue, bool) {
	v := argAt(args, index)
	if isNullish(v) {
		return fallback, coldmoon.CompletionValue{}, true
	}
	return requireInt(realm, args, index, name)
}

func optBool(args []coldmoon.Value, index int, fallback bool) bool {
	v := argAt(args, index)
	if isNullish(v) {
		return fallback
	}
	return v.ToBoolean()
}

func requireBytes(realm *coldmoon.Realm, args []coldmoon.Value, index int, name string) ([]byte, coldmoon.CompletionValue, bool) {
	v := argAt(args, index)
	if b, ok := coldmoon.BytesFromValue(v); ok {
		return b, coldmoon.CompletionValue{}, true
	}
	var co coldmoon.CompletionValue
	return nil, co.ThrowTypeError(realm.Agent, fmt.Sprintf("%s must be a Uint8Array, TypedArray, DataView, or ArrayBuffer", name)), false
}

func requireBytesOrString(realm *coldmoon.Realm, args []coldmoon.Value, index int, name string) ([]byte, coldmoon.CompletionValue, bool) {
	v := argAt(args, index)
	if s, ok := v.(*coldmoon.StringValue); ok {
		return []byte(s.Data), coldmoon.CompletionValue{}, true
	}
	if b, ok := coldmoon.BytesFromValue(v); ok {
		return b, coldmoon.CompletionValue{}, true
	}
	var co coldmoon.CompletionValue
	return nil, co.ThrowTypeError(realm.Agent, fmt.Sprintf("%s must be a string or Uint8Array", name)), false
}

func toStringSlice(realm *coldmoon.Realm, v coldmoon.Value, name string) ([]string, coldmoon.CompletionValue, bool) {
	if isNullish(v) {
		return nil, coldmoon.CompletionValue{}, true
	}
	obj, ok := v.GetObject()
	if !ok || !coldmoon.IsArray(v) {
		var co coldmoon.CompletionValue
		return nil, co.ThrowTypeError(realm.Agent, fmt.Sprintf("%s must be an array of strings", name)), false
	}
	lenCo := obj.LengthOfArrayLike()
	if lenCo.IsAbrupt() {
		return nil, coldmoon.CompletionFrom(coldmoon.CompletionValue{}, lenCo), false
	}
	n := int(lenCo.Data())
	out := make([]string, n)
	for i := 0; i < n; i++ {
		elem := obj.Get(coldmoon.NewIntegerIndexPropertyKey(coldmoon.JSInt(i)))
		out[i] = string(elem.ToString())
	}
	return out, coldmoon.CompletionValue{}, true
}

func toNumberSlice(realm *coldmoon.Realm, v coldmoon.Value, name string) ([]float64, coldmoon.CompletionValue, bool) {
	obj, ok := v.GetObject()
	if !ok || !coldmoon.IsArray(v) {
		var co coldmoon.CompletionValue
		return nil, co.ThrowTypeError(realm.Agent, fmt.Sprintf("%s must be an array of numbers", name)), false
	}
	lenCo := obj.LengthOfArrayLike()
	if lenCo.IsAbrupt() {
		return nil, coldmoon.CompletionFrom(coldmoon.CompletionValue{}, lenCo), false
	}
	n := int(lenCo.Data())
	out := make([]float64, n)
	for i := 0; i < n; i++ {
		elem := obj.Get(coldmoon.NewIntegerIndexPropertyKey(coldmoon.JSInt(i)))
		numVal, ok := elem.(*coldmoon.NumberValue)
		if !ok {
			numCo := elem.ToNumber(realm.Agent)
			if numCo.IsAbrupt() {
				return nil, coldmoon.CompletionFrom(coldmoon.CompletionValue{}, numCo), false
			}
			numVal = numCo.Data()
		}
		out[i] = float64(numVal.Data)
	}
	return out, coldmoon.CompletionValue{}, true
}

func newPlainObject(realm *coldmoon.Realm) coldmoon.ObjectType {
	return coldmoon.OrdinaryObjectCreate(realm.Agent, realm.Intrinsics.ObjectPrototype, nil)
}

func setProp(obj coldmoon.ObjectType, key string, value coldmoon.Value) {
	obj.CreateDataProperty(coldmoon.NewStringPropertyKey(key), value)
}

func setReadonlyProp(obj coldmoon.ObjectType, key string, value coldmoon.Value) {
	obj.DefinePropertyOrThrow(coldmoon.NewStringPropertyKey(key), &coldmoon.PropertyDescriptor{
		Value:           value,
		Writable:        false,
		WritableSet:     true,
		Enumerable:      true,
		EnumerableSet:   true,
		Configurable:    false,
		ConfigurableSet: true,
	})
}

func setMethod(realm *coldmoon.Realm, obj coldmoon.ObjectType, name string, length coldmoon.JSInt, fn coldmoon.BehaviorFn) {
	coldmoon.DefineBuiltinFunction(realm, coldmoon.CMString(name), obj, fn, length)
}

func fnVal(realm *coldmoon.Realm, name string, length coldmoon.JSInt, fn coldmoon.BehaviorFn) coldmoon.Value {
	return coldmoon.NewBuiltinFunction(realm, name, length, fn).ToValue()
}

func newStringArray(realm *coldmoon.Realm, items []string) coldmoon.Value {
	vals := make([]coldmoon.Value, len(items))
	for i, s := range items {
		vals[i] = coldmoon.NewStringValue(s)
	}
	return coldmoon.CreateArrayFromList(realm.Agent, vals).ToValue()
}

func newUint8Array(realm *coldmoon.Realm, data []byte) coldmoon.Value {
	return coldmoon.NewUint8ArrayFromBytes(realm, data).ToValue()
}

func getOptObj(v coldmoon.Value) (coldmoon.ObjectType, bool) {
	if isNullish(v) {
		return nil, false
	}
	return v.GetObject()
}

func getOptString(obj coldmoon.ObjectType, key string) (string, bool) {
	if obj == nil {
		return "", false
	}
	pk := coldmoon.NewStringPropertyKey(key)
	if !obj.HasProperty(pk) {
		return "", false
	}
	v := obj.Get(pk)
	if isNullish(v) {
		return "", false
	}
	return string(v.ToString()), true
}

func getOptBool(obj coldmoon.ObjectType, key string) (bool, bool) {
	if obj == nil {
		return false, false
	}
	pk := coldmoon.NewStringPropertyKey(key)
	if !obj.HasProperty(pk) {
		return false, false
	}
	v := obj.Get(pk)
	if isNullish(v) {
		return false, false
	}
	return v.ToBoolean(), true
}

func getOptNumber(obj coldmoon.ObjectType, key string) (float64, bool) {
	if obj == nil {
		return 0, false
	}
	pk := coldmoon.NewStringPropertyKey(key)
	if !obj.HasProperty(pk) {
		return 0, false
	}
	v := obj.Get(pk)
	if isNullish(v) {
		return 0, false
	}
	if n, ok := v.(*coldmoon.NumberValue); ok {
		return float64(n.Data), true
	}
	return 0, false
}

func throwError(realm *coldmoon.Realm, msg string) coldmoon.CompletionValue {
	return coldmoon.ThrowCompletion(newCodedError(realm, "Error", "", msg, nil))
}

func throwTypeError(realm *coldmoon.Realm, msg string) coldmoon.CompletionValue {
	var co coldmoon.CompletionValue
	return co.ThrowTypeError(realm.Agent, msg)
}

func throwRangeError(realm *coldmoon.Realm, msg string) coldmoon.CompletionValue {
	var co coldmoon.CompletionValue
	return co.ThrowRangeError(realm.Agent, msg)
}

func newCodedError(realm *coldmoon.Realm, name, code, msg string, extras map[string]coldmoon.Value) coldmoon.Value {
	errObj := realm.Intrinsics.ErrorConstructor.Construct([]coldmoon.Value{coldmoon.NewStringValue(msg)}, nil).Data()
	setProp(errObj, "name", coldmoon.NewStringValue(name))
	if code != "" {
		setProp(errObj, "code", coldmoon.NewStringValue(code))
	}
	for k, v := range extras {
		setProp(errObj, k, v)
	}
	return errObj.ToValue()
}

func throwCodedError(realm *coldmoon.Realm, name, code, msg string, extras map[string]coldmoon.Value) coldmoon.CompletionValue {
	return coldmoon.ThrowCompletion(newCodedError(realm, name, code, msg, extras))
}

func makeAsyncPromise(
	realm *coldmoon.Realm,
	work func() (any, error),
	finish func(realm *coldmoon.Realm, res any, err error) (coldmoon.Value, coldmoon.Value),
) coldmoon.Value {
	cap := coldmoon.NewPromiseCapability(realm.Agent, realm.Intrinsics.Promise.ToValue())
	realm.Agent.Scheduler.StartTask(func() {
		res, err := work()
		realm.Agent.Scheduler.EnqueuePromiseJob(&coldmoon.Job{
			Fun: func(any) coldmoon.Value {
				val, rej := finish(realm, res, err)
				if rej != nil {
					cap.Reject.Call(coldmoon.UndefinedValue, []coldmoon.Value{rej})
				} else {
					if val == nil {
						val = coldmoon.UndefinedValue
					}
					cap.Resolve.Call(coldmoon.UndefinedValue, []coldmoon.Value{val})
				}
				return coldmoon.UndefinedValue
			},
		}, realm)
	})
	return cap.Promise.ToValue()
}

// formatValue returns the plain-text representation of a JS value for std:io
// and std:fmt without depending on package runtime.
func formatValue(v coldmoon.Value) string {
	if v == nil || v == coldmoon.UndefinedValue {
		return "undefined"
	}
	if v == coldmoon.NullValue {
		return "null"
	}
	if s, ok := v.(*coldmoon.StringValue); ok {
		return s.Data
	}
	if obj, ok := v.GetObject(); ok {
		return obj.String()
	}
	return string(v.ToString())
}

// inspectValue produces a readable, cycle-safe structural representation of v.
func inspectValue(v coldmoon.Value, maxDepth int) string {
	seen := make(map[coldmoon.ObjectType]bool)
	return inspectValueInner(v, 0, maxDepth, seen)
}

func inspectValueInner(v coldmoon.Value, depth, maxDepth int, seen map[coldmoon.ObjectType]bool) string {
	if v == nil || v == coldmoon.UndefinedValue {
		return "undefined"
	}
	if v == coldmoon.NullValue {
		return "null"
	}
	switch val := v.(type) {
	case *coldmoon.StringValue:
		return strconv.Quote(val.Data)
	case *coldmoon.NumberValue:
		return string(val.ToString())
	case *coldmoon.BooleanValue:
		if val.Data {
			return "true"
		}
		return "false"
	case *coldmoon.BigIntValue:
		return val.String()
	case *coldmoon.SymbolValue:
		return val.String()
	}
	obj, ok := v.GetObject()
	if !ok {
		return string(v.ToString())
	}
	if seen[obj] {
		return "[Circular]"
	}
	if coldmoon.IsCallable(v) {
		nameVal := obj.Get(coldmoon.NewStringPropertyKey("name"))
		name := ""
		if s, ok := nameVal.(*coldmoon.StringValue); ok {
			name = s.Data
		}
		if name != "" {
			return fmt.Sprintf("[Function: %s]", name)
		}
		return "[Function (anonymous)]"
	}
	if b, ok := coldmoon.BytesFromValue(v); ok {
		limit := min(len(b), 32)
		parts := make([]string, limit)
		for i := 0; i < limit; i++ {
			parts[i] = strconv.Itoa(int(b[i]))
		}
		suffix := ""
		if len(b) > limit {
			suffix = fmt.Sprintf(", ... %d more bytes", len(b)-limit)
		}
		return fmt.Sprintf("Uint8Array(%d) [ %s%s ]", len(b), strings.Join(parts, ", "), suffix)
	}
	if depth >= maxDepth {
		if coldmoon.IsArray(v) {
			return "[Array]"
		}
		return "[Object]"
	}
	seen[obj] = true
	defer delete(seen, obj)

	if coldmoon.IsArray(v) {
		lenCo := obj.LengthOfArrayLike()
		if lenCo.IsAbrupt() {
			return "[Array]"
		}
		n := int(lenCo.Data())
		parts := make([]string, 0, n)
		for i := 0; i < n; i++ {
			el := obj.Get(coldmoon.NewIntegerIndexPropertyKey(coldmoon.JSInt(i)))
			parts = append(parts, inspectValueInner(el, depth+1, maxDepth, seen))
		}
		return "[ " + strings.Join(parts, ", ") + " ]"
	}
	if errObj, ok := obj.(*coldmoon.ErrorObject); ok {
		name := errObj.Name
		if name == "" {
			name = "Error"
		}
		if errObj.Message != "" {
			return name + ": " + errObj.Message
		}
		return name
	}

	keys := coldmoon.InternalOwnPropertyKeys(obj)
	parts := make([]string, 0, len(keys))
	for _, key := range keys {
		sk, ok := key.(coldmoon.StringPropertyKey)
		if !ok {
			continue
		}
		desc := coldmoon.OrdinaryGetOwnProperty(obj, key)
		if desc == nil || !desc.Enumerable {
			continue
		}
		propVal := obj.Get(sk)
		parts = append(parts, fmt.Sprintf("%s: %s", sk.Value, inspectValueInner(propVal, depth+1, maxDepth, seen)))
	}
	if len(parts) == 0 {
		return "{}"
	}
	return "{ " + strings.Join(parts, ", ") + " }"
}

// valueToGoJSON converts a Coldmoon value to a Go value suitable for json.Marshal.
func valueToGoJSON(realm *coldmoon.Realm, v coldmoon.Value) (any, bool) {
	seen := make(map[coldmoon.ObjectType]bool)
	return valueToGoJSONInner(realm, v, seen)
}

func valueToGoJSONInner(realm *coldmoon.Realm, v coldmoon.Value, seen map[coldmoon.ObjectType]bool) (any, bool) {
	if v == nil || v == coldmoon.UndefinedValue || v == coldmoon.NullValue {
		return nil, true
	}
	switch val := v.(type) {
	case *coldmoon.BooleanValue:
		return val.Data, true
	case *coldmoon.NumberValue:
		f := float64(val.Data)
		if math.IsNaN(f) || math.IsInf(f, 0) {
			return nil, true
		}
		return f, true
	case *coldmoon.StringValue:
		return val.Data, true
	}
	obj, ok := v.GetObject()
	if !ok {
		return nil, false
	}
	if seen[obj] {
		return nil, false
	}
	seen[obj] = true
	defer delete(seen, obj)

	if coldmoon.IsArray(v) {
		lenCo := obj.LengthOfArrayLike()
		if lenCo.IsAbrupt() {
			return nil, false
		}
		n := int(lenCo.Data())
		out := make([]any, n)
		for i := 0; i < n; i++ {
			el := obj.Get(coldmoon.NewIntegerIndexPropertyKey(coldmoon.JSInt(i)))
			gv, ok := valueToGoJSONInner(realm, el, seen)
			if !ok {
				return nil, false
			}
			out[i] = gv
		}
		return out, true
	}
	out := make(map[string]any)
	for _, key := range coldmoon.InternalOwnPropertyKeys(obj) {
		sk, ok := key.(coldmoon.StringPropertyKey)
		if !ok {
			continue
		}
		desc := coldmoon.OrdinaryGetOwnProperty(obj, key)
		if desc == nil || !desc.Enumerable {
			continue
		}
		propVal := obj.Get(sk)
		if propVal == coldmoon.UndefinedValue || coldmoon.IsCallable(propVal) {
			continue
		}
		gv, ok := valueToGoJSONInner(realm, propVal, seen)
		if !ok {
			return nil, false
		}
		out[sk.Value] = gv
	}
	return out, true
}

// goJSONToValue converts a decoded JSON Go value into a Coldmoon value.
func goJSONToValue(realm *coldmoon.Realm, v any) coldmoon.Value {
	switch val := v.(type) {
	case nil:
		return coldmoon.NullValue
	case bool:
		if val {
			return coldmoon.TrueValue
		}
		return coldmoon.FalseValue
	case float64:
		return coldmoon.NewNumberValue(coldmoon.JSNumber(val))
	case json.Number:
		f, _ := val.Float64()
		return coldmoon.NewNumberValue(coldmoon.JSNumber(f))
	case string:
		return coldmoon.NewStringValue(val)
	case []any:
		items := make([]coldmoon.Value, len(val))
		for i, el := range val {
			items[i] = goJSONToValue(realm, el)
		}
		return coldmoon.CreateArrayFromList(realm.Agent, items).ToValue()
	case map[string]any:
		obj := newPlainObject(realm)
		for k, mv := range val {
			setProp(obj, k, goJSONToValue(realm, mv))
		}
		return obj.ToValue()
	default:
		return coldmoon.UndefinedValue
	}
}
