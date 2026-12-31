package coldmoon

import "strings"

// tsTypeEnv is a lexically scoped environment mapping value names and type
// names to their semantic types.
type tsTypeEnv struct {
	parent *tsTypeEnv
	values map[string]*tsValueBinding
	types  map[string]tsType
}

type tsValueBinding struct {
	Type  tsType
	Const bool
}

func newTSTypeEnv(parent *tsTypeEnv) *tsTypeEnv {
	return &tsTypeEnv{
		parent: parent,
		values: make(map[string]*tsValueBinding),
		types:  make(map[string]tsType),
	}
}

func (e *tsTypeEnv) defineValue(name string, t tsType, isConst bool) {
	e.values[name] = &tsValueBinding{Type: t, Const: isConst}
}

func (e *tsTypeEnv) lookupValue(name string) (*tsValueBinding, bool) {
	for cur := e; cur != nil; cur = cur.parent {
		if b, ok := cur.values[name]; ok {
			return b, true
		}
	}
	return nil, false
}

func (e *tsTypeEnv) defineType(name string, t tsType) {
	e.types[name] = t
}

func (e *tsTypeEnv) lookupType(name string) (tsType, bool) {
	for cur := e; cur != nil; cur = cur.parent {
		if t, ok := cur.types[name]; ok {
			return t, true
		}
	}
	return nil, false
}

func (e *tsTypeEnv) cloneShallow() *tsTypeEnv {
	c := newTSTypeEnv(e.parent)
	for k, v := range e.values {
		cp := *v
		c.values[k] = &cp
	}
	for k, v := range e.types {
		c.types[k] = v
	}
	return c
}

func (e *tsTypeEnv) overrideValueType(name string, narrowed tsType) {
	if existing, ok := e.lookupValue(name); ok {
		e.values[name] = &tsValueBinding{Type: narrowed, Const: existing.Const}
		return
	}
	e.values[name] = &tsValueBinding{Type: narrowed}
}

// MARK: - Built-in Container & Utility Type Constructors

func makePromiseType(inner tsType) *tsObject {
	if inner == nil {
		inner = tsAny
	}
	obj := newTSObject("Promise")
	obj.BuiltinKind = "Promise"
	obj.TypeArgs = []tsType{inner}

	tpR1 := &tsTypeParam{ID: -1001, Name: "TResult1", Default: inner}
	tpR2 := &tsTypeParam{ID: -1002, Name: "TResult2", Default: tsNever}
	onFulfilled := makeUnion(newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: inner}},
		ReturnType: makeUnion(tpR1, makePromiseLikeShallow(tpR1)),
	}), tsNull, tsUndefined)
	onRejected := makeUnion(newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "reason", Type: tsAny}},
		ReturnType: makeUnion(tpR2, makePromiseLikeShallow(tpR2)),
	}), tsNull, tsUndefined)
	obj.setProp(&tsProp{
		Name: "then",
		Type: newTSFunctionType(&tsSignature{
			TypeParams: []*tsTypeParam{tpR1, tpR2},
			Params: []*tsSigParam{
				{Name: "onfulfilled", Type: onFulfilled, Optional: true},
				{Name: "onrejected", Type: onRejected, Optional: true},
			},
			ReturnType: makePromiseLikeShallow(makeUnion(tpR1, tpR2)),
		}),
	})
	tpCatch := &tsTypeParam{ID: -1003, Name: "TResult", Default: tsNever}
	obj.setProp(&tsProp{
		Name: "catch",
		Type: newTSFunctionType(&tsSignature{
			TypeParams: []*tsTypeParam{tpCatch},
			Params: []*tsSigParam{{
				Name: "onrejected",
				Type: makeUnion(newTSFunctionType(&tsSignature{
					Params:     []*tsSigParam{{Name: "reason", Type: tsAny}},
					ReturnType: makeUnion(tpCatch, makePromiseLikeShallow(tpCatch)),
				}), tsNull, tsUndefined),
				Optional: true,
			}},
			ReturnType: makePromiseLikeShallow(makeUnion(inner, tpCatch)),
		}),
	})
	obj.setProp(&tsProp{
		Name: "finally",
		Type: newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{{
				Name:     "onfinally",
				Type:     makeUnion(newTSFunctionType(&tsSignature{ReturnType: tsVoid}), tsNull, tsUndefined),
				Optional: true,
			}},
			ReturnType: obj,
		}),
	})
	return obj
}

func makePromiseLikeShallow(inner tsType) *tsObject {
	obj := newTSObject("Promise")
	obj.BuiltinKind = "Promise"
	obj.TypeArgs = []tsType{inner}
	return obj
}

func makeWeakMapType(keyT, valT tsType) *tsObject {
	if keyT == nil {
		keyT = tsAny
	}
	if valT == nil {
		valT = tsAny
	}
	obj := newTSObject("WeakMap")
	obj.BuiltinKind = "WeakMap"
	obj.TypeArgs = []tsType{keyT, valT}
	obj.setProp(&tsProp{Name: "get", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "key", Type: keyT}},
		ReturnType: makeUnion(valT, tsUndefined),
	})})
	obj.setProp(&tsProp{Name: "set", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "key", Type: keyT}, {Name: "value", Type: valT}},
		ReturnType: obj,
	})})
	obj.setProp(&tsProp{Name: "has", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "key", Type: keyT}},
		ReturnType: tsBoolean,
	})})
	obj.setProp(&tsProp{Name: "delete", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "key", Type: keyT}},
		ReturnType: tsBoolean,
	})})
	return obj
}

func makeWeakSetType(elemT tsType) *tsObject {
	if elemT == nil {
		elemT = tsAny
	}
	obj := newTSObject("WeakSet")
	obj.BuiltinKind = "WeakSet"
	obj.TypeArgs = []tsType{elemT}
	obj.setProp(&tsProp{Name: "add", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: elemT}},
		ReturnType: obj,
	})})
	obj.setProp(&tsProp{Name: "has", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: elemT}},
		ReturnType: tsBoolean,
	})})
	obj.setProp(&tsProp{Name: "delete", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: elemT}},
		ReturnType: tsBoolean,
	})})
	return obj
}

func makeWeakRefType(targetT tsType) *tsObject {
	if targetT == nil {
		targetT = tsAny
	}
	obj := newTSObject("WeakRef")
	obj.BuiltinKind = "WeakRef"
	obj.TypeArgs = []tsType{targetT}
	obj.setProp(&tsProp{Name: "deref", Type: newTSFunctionType(&tsSignature{
		ReturnType: makeUnion(targetT, tsUndefined),
	})})
	return obj
}

func makeMapType(keyT, valT tsType) *tsObject {
	if keyT == nil {
		keyT = tsAny
	}
	if valT == nil {
		valT = tsAny
	}
	obj := newTSObject("Map")
	obj.BuiltinKind = "Map"
	obj.TypeArgs = []tsType{keyT, valT}
	obj.setProp(&tsProp{Name: "size", Type: tsNumber, Readonly: true})
	obj.setProp(&tsProp{Name: "get", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "key", Type: keyT}},
		ReturnType: makeUnion(valT, tsUndefined),
	})})
	obj.setProp(&tsProp{Name: "set", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "key", Type: keyT}, {Name: "value", Type: valT}},
		ReturnType: obj,
	})})
	obj.setProp(&tsProp{Name: "has", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "key", Type: keyT}},
		ReturnType: tsBoolean,
	})})
	obj.setProp(&tsProp{Name: "delete", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "key", Type: keyT}},
		ReturnType: tsBoolean,
	})})
	obj.setProp(&tsProp{Name: "clear", Type: newTSFunctionType(&tsSignature{ReturnType: tsVoid})})
	obj.setProp(&tsProp{Name: "keys", Type: newTSFunctionType(&tsSignature{ReturnType: makeIterableType(keyT)})})
	obj.setProp(&tsProp{Name: "values", Type: newTSFunctionType(&tsSignature{ReturnType: makeIterableType(valT)})})
	obj.setProp(&tsProp{Name: "entries", Type: newTSFunctionType(&tsSignature{
		ReturnType: makeIterableType(&tsTuple{Elements: []tsTupleElem{{Type: keyT}, {Type: valT}}}),
	})})
	obj.setProp(&tsProp{Name: "forEach", Type: newTSFunctionType(&tsSignature{
		Params: []*tsSigParam{{Name: "callbackfn", Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "value", Type: valT}, {Name: "key", Type: keyT}, {Name: "map", Type: obj}},
			ReturnType: tsVoid,
		})}},
		ReturnType: tsVoid,
	})})
	return obj
}

func makeSetType(elemT tsType) *tsObject {
	if elemT == nil {
		elemT = tsAny
	}
	obj := newTSObject("Set")
	obj.BuiltinKind = "Set"
	obj.TypeArgs = []tsType{elemT}
	obj.setProp(&tsProp{Name: "size", Type: tsNumber, Readonly: true})
	obj.setProp(&tsProp{Name: "add", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: elemT}},
		ReturnType: obj,
	})})
	obj.setProp(&tsProp{Name: "has", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: elemT}},
		ReturnType: tsBoolean,
	})})
	obj.setProp(&tsProp{Name: "delete", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: elemT}},
		ReturnType: tsBoolean,
	})})
	obj.setProp(&tsProp{Name: "clear", Type: newTSFunctionType(&tsSignature{ReturnType: tsVoid})})
	obj.setProp(&tsProp{Name: "keys", Type: newTSFunctionType(&tsSignature{ReturnType: makeIterableType(elemT)})})
	obj.setProp(&tsProp{Name: "values", Type: newTSFunctionType(&tsSignature{ReturnType: makeIterableType(elemT)})})
	obj.setProp(&tsProp{Name: "entries", Type: newTSFunctionType(&tsSignature{
		ReturnType: makeIterableType(&tsTuple{Elements: []tsTupleElem{{Type: elemT}, {Type: elemT}}}),
	})})
	obj.setProp(&tsProp{Name: "forEach", Type: newTSFunctionType(&tsSignature{
		Params: []*tsSigParam{{Name: "callbackfn", Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "value", Type: elemT}, {Name: "value2", Type: elemT}, {Name: "set", Type: obj}},
			ReturnType: tsVoid,
		})}},
		ReturnType: tsVoid,
	})})
	return obj
}

func makeIterableType(elemT tsType) *tsObject {
	if elemT == nil {
		elemT = tsAny
	}
	obj := newTSObject("Iterable")
	obj.BuiltinKind = "Iterable"
	obj.TypeArgs = []tsType{elemT}
	return obj
}

func makeIteratorResultType(elemT tsType) *tsObject {
	if elemT == nil {
		elemT = tsAny
	}
	obj := newTSObject("IteratorResult")
	obj.setProp(&tsProp{Name: "done", Type: tsBoolean})
	obj.setProp(&tsProp{Name: "value", Type: elemT})
	return obj
}

func makeIteratorType(elemT tsType) *tsObject {
	if elemT == nil {
		elemT = tsAny
	}
	obj := newTSObject("Iterator")
	obj.BuiltinKind = "Iterator"
	obj.TypeArgs = []tsType{elemT}
	obj.setProp(&tsProp{Name: "next", Type: newTSFunctionType(&tsSignature{
		ReturnType: makeIteratorResultType(elemT),
	})})
	return obj
}

func makeGeneratorType(yieldT, returnT, nextT tsType, async bool) *tsObject {
	if yieldT == nil {
		yieldT = tsUnknown
	}
	if returnT == nil {
		returnT = tsAny
	}
	if nextT == nil {
		nextT = tsUnknown
	}
	name := "Generator"
	if async {
		name = "AsyncGenerator"
	}
	obj := newTSObject(name)
	obj.BuiltinKind = name
	obj.TypeArgs = []tsType{yieldT, returnT, nextT}

	iterResult := newTSObject("IteratorResult")
	iterResult.setProp(&tsProp{Name: "done", Type: tsBoolean})
	iterResult.setProp(&tsProp{Name: "value", Type: makeUnion(yieldT, returnT)})
	var nextRet tsType = iterResult
	if async {
		nextRet = makePromiseType(iterResult)
	}
	obj.setProp(&tsProp{Name: "next", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: nextT, Optional: true}},
		ReturnType: nextRet,
	})})
	obj.setProp(&tsProp{Name: "return", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: returnT, Optional: true}},
		ReturnType: nextRet,
	})})
	obj.setProp(&tsProp{Name: "throw", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "e", Type: tsAny, Optional: true}},
		ReturnType: nextRet,
	})})
	return obj
}

func makeErrorType(name string) *tsObject {
	obj := newTSObject(name)
	obj.setProp(&tsProp{Name: "name", Type: tsString})
	obj.setProp(&tsProp{Name: "message", Type: tsString})
	obj.setProp(&tsProp{Name: "stack", Type: tsString, Optional: true})
	obj.setProp(&tsProp{Name: "cause", Type: tsUnknown, Optional: true})
	return obj
}

func makeRegExpType() *tsObject {
	obj := newTSObject("RegExp")
	obj.setProp(&tsProp{Name: "source", Type: tsString, Readonly: true})
	obj.setProp(&tsProp{Name: "flags", Type: tsString, Readonly: true})
	obj.setProp(&tsProp{Name: "global", Type: tsBoolean, Readonly: true})
	obj.setProp(&tsProp{Name: "ignoreCase", Type: tsBoolean, Readonly: true})
	obj.setProp(&tsProp{Name: "multiline", Type: tsBoolean, Readonly: true})
	obj.setProp(&tsProp{Name: "lastIndex", Type: tsNumber})
	obj.setProp(&tsProp{Name: "test", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "string", Type: tsString}},
		ReturnType: tsBoolean,
	})})
	obj.setProp(&tsProp{Name: "exec", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "string", Type: tsString}},
		ReturnType: makeUnion(&tsArray{Element: tsString}, tsNull),
	})})
	return obj
}

func makeDateType() *tsObject {
	obj := newTSObject("Date")
	for _, m := range []string{"getTime", "getFullYear", "getMonth", "getDate", "getDay", "getHours", "getMinutes", "getSeconds", "getMilliseconds", "valueOf"} {
		obj.setProp(&tsProp{Name: m, Type: newTSFunctionType(&tsSignature{ReturnType: tsNumber})})
	}
	for _, m := range []string{"toISOString", "toUTCString", "toDateString", "toTimeString", "toString", "toJSON"} {
		obj.setProp(&tsProp{Name: m, Type: newTSFunctionType(&tsSignature{ReturnType: tsString})})
	}
	return obj
}

func makeTypedArrayType(name string, elemT tsType) *tsObject {
	obj := newTSObject(name)
	obj.setProp(&tsProp{Name: "length", Type: tsNumber, Readonly: true})
	obj.setProp(&tsProp{Name: "byteLength", Type: tsNumber, Readonly: true})
	obj.setProp(&tsProp{Name: "byteOffset", Type: tsNumber, Readonly: true})
	obj.setProp(&tsProp{Name: "buffer", Type: newTSObject("ArrayBuffer"), Readonly: true})
	obj.NumberIndex = &tsIndexSig{ValueType: elemT}
	obj.setProp(&tsProp{Name: "slice", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "start", Type: tsNumber, Optional: true}, {Name: "end", Type: tsNumber, Optional: true}},
		ReturnType: obj,
	})})
	obj.setProp(&tsProp{Name: "subarray", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "begin", Type: tsNumber, Optional: true}, {Name: "end", Type: tsNumber, Optional: true}},
		ReturnType: obj,
	})})
	obj.setProp(&tsProp{Name: "set", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "array", Type: makeUnion(&tsArray{Element: elemT}, obj)}, {Name: "offset", Type: tsNumber, Optional: true}},
		ReturnType: tsVoid,
	})})
	return obj
}

// MARK: - Built-in Prototype Property Lookups

func lookupBuiltinProperty(t tsType, prop string) *tsProp {
	t = unwrapLazy(t)

	switch v := t.(type) {
	case *tsLiteral:
		return lookupBuiltinProperty(v.widen(), prop)
	case *tsTemplateType:
		return lookupBuiltinProperty(tsString, prop)
	case *tsEnumMemberType:
		return lookupBuiltinProperty(v.ValueType, prop)
	case *tsPrimitive:
		switch v.Kind {
		case tsPrimString:
			return lookupStringProperty(prop)
		case tsPrimNumber:
			return lookupNumberProperty(prop)
		case tsPrimBoolean:
			return lookupBooleanProperty(prop)
		case tsPrimBigInt:
			return lookupBigIntProperty(prop)
		case tsPrimSymbol:
			return lookupSymbolProperty(prop)
		}
	case *tsArray:
		return lookupArrayProperty(v.Element, v.Readonly, prop)
	case *tsTuple:
		if prop == "length" {
			// Fixed tuple gets exact literal length if no optional/rest elements.
			hasVar := false
			for _, el := range v.Elements {
				if el.Optional || el.Rest {
					hasVar = true
					break
				}
			}
			if !hasVar {
				return &tsProp{Name: "length", Type: tsNumberLit(float64(len(v.Elements))), Readonly: true}
			}
			return &tsProp{Name: "length", Type: tsNumber, Readonly: true}
		}
		var elemTypes []tsType
		for _, el := range v.Elements {
			if el.Rest {
				if arr, ok := unwrapLazy(el.Type).(*tsArray); ok {
					elemTypes = append(elemTypes, arr.Element)
				} else {
					elemTypes = append(elemTypes, el.Type)
				}
			} else {
				elemTypes = append(elemTypes, el.Type)
			}
		}
		return lookupArrayProperty(makeUnion(elemTypes...), v.Readonly, prop)
	case *tsObject:
		if prop == "toString" {
			return &tsProp{Name: "toString", Type: newTSFunctionType(&tsSignature{ReturnType: tsString})}
		}
		if prop == "valueOf" {
			return &tsProp{Name: "valueOf", Type: newTSFunctionType(&tsSignature{ReturnType: v})}
		}
		if prop == "hasOwnProperty" {
			return &tsProp{Name: "hasOwnProperty", Type: newTSFunctionType(&tsSignature{
				Params:     []*tsSigParam{{Name: "v", Type: makeUnion(tsString, tsNumber, tsSymbol)}},
				ReturnType: tsBoolean,
			})}
		}
		if len(v.CallSigs) > 0 {
			switch prop {
			case "name":
				return &tsProp{Name: "name", Type: tsString, Readonly: true}
			case "length":
				return &tsProp{Name: "length", Type: tsNumber, Readonly: true}
			case "call":
				return &tsProp{Name: "call", Type: newTSFunctionType(&tsSignature{
					Params:     []*tsSigParam{{Name: "thisArg", Type: tsAny}, {Name: "args", Type: &tsArray{Element: tsAny}, Rest: true}},
					ReturnType: v.CallSigs[0].ReturnType,
				})}
			case "apply":
				return &tsProp{Name: "apply", Type: newTSFunctionType(&tsSignature{
					Params:     []*tsSigParam{{Name: "thisArg", Type: tsAny}, {Name: "args", Type: &tsArray{Element: tsAny}, Optional: true}},
					ReturnType: v.CallSigs[0].ReturnType,
				})}
			case "bind":
				return &tsProp{Name: "bind", Type: newTSFunctionType(&tsSignature{
					Params:     []*tsSigParam{{Name: "thisArg", Type: tsAny}, {Name: "args", Type: &tsArray{Element: tsAny}, Rest: true}},
					ReturnType: v,
				})}
			}
		}
	}
	return nil
}

func lookupStringProperty(prop string) *tsProp {
	switch prop {
	case "length":
		return &tsProp{Name: "length", Type: tsNumber, Readonly: true}
	case "toUpperCase", "toLowerCase", "trim", "trimStart", "trimEnd", "toString", "valueOf":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{ReturnType: tsString})}
	case "slice", "substring":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "start", Type: tsNumber, Optional: true}, {Name: "end", Type: tsNumber, Optional: true}},
			ReturnType: tsString,
		})}
	case "split":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "separator", Type: makeUnion(tsString, makeRegExpType()), Optional: true}, {Name: "limit", Type: tsNumber, Optional: true}},
			ReturnType: &tsArray{Element: tsString},
		})}
	case "includes", "startsWith", "endsWith":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "searchString", Type: tsString}, {Name: "position", Type: tsNumber, Optional: true}},
			ReturnType: tsBoolean,
		})}
	case "indexOf", "lastIndexOf":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "searchString", Type: tsString}, {Name: "position", Type: tsNumber, Optional: true}},
			ReturnType: tsNumber,
		})}
	case "replace", "replaceAll":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{
				{Name: "searchValue", Type: makeUnion(tsString, makeRegExpType())},
				{Name: "replaceValue", Type: makeUnion(tsString, newTSFunctionType(&tsSignature{
					Params:     []*tsSigParam{{Name: "substring", Type: tsString}, {Name: "args", Type: &tsArray{Element: tsAny}, Rest: true}},
					ReturnType: tsString,
				}))},
			},
			ReturnType: tsString,
		})}
	case "repeat":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "count", Type: tsNumber}},
			ReturnType: tsString,
		})}
	case "padStart", "padEnd":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "maxLength", Type: tsNumber}, {Name: "fillString", Type: tsString, Optional: true}},
			ReturnType: tsString,
		})}
	case "charAt":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "pos", Type: tsNumber}},
			ReturnType: tsString,
		})}
	case "charCodeAt", "codePointAt":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "index", Type: tsNumber}},
			ReturnType: tsNumber,
		})}
	case "at":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "index", Type: tsNumber}},
			ReturnType: makeUnion(tsString, tsUndefined),
		})}
	case "match":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "matcher", Type: makeUnion(tsString, makeRegExpType())}},
			ReturnType: makeUnion(&tsArray{Element: tsString}, tsNull),
		})}
	case "search":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "regexp", Type: makeUnion(tsString, makeRegExpType())}},
			ReturnType: tsNumber,
		})}
	case "concat":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "strings", Type: &tsArray{Element: tsString}, Rest: true}},
			ReturnType: tsString,
		})}
	}
	return nil
}

func lookupNumberProperty(prop string) *tsProp {
	switch prop {
	case "toFixed", "toPrecision", "toExponential":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "fractionDigits", Type: tsNumber, Optional: true}},
			ReturnType: tsString,
		})}
	case "toString":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "radix", Type: tsNumber, Optional: true}},
			ReturnType: tsString,
		})}
	case "valueOf":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{ReturnType: tsNumber})}
	}
	return nil
}

func lookupBooleanProperty(prop string) *tsProp {
	switch prop {
	case "toString":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{ReturnType: tsString})}
	case "valueOf":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{ReturnType: tsBoolean})}
	}
	return nil
}

func lookupBigIntProperty(prop string) *tsProp {
	switch prop {
	case "toString":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "radix", Type: tsNumber, Optional: true}},
			ReturnType: tsString,
		})}
	case "valueOf":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{ReturnType: tsBigInt})}
	}
	return nil
}

func lookupSymbolProperty(prop string) *tsProp {
	switch prop {
	case "description":
		return &tsProp{Name: "description", Type: makeUnion(tsString, tsUndefined), Readonly: true}
	case "toString":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{ReturnType: tsString})}
	}
	return nil
}

func lookupArrayProperty(elemT tsType, readonly bool, prop string) *tsProp {
	arrT := &tsArray{Element: elemT, Readonly: readonly}
	switch prop {
	case "length":
		return &tsProp{Name: "length", Type: tsNumber, Readonly: readonly}
	case "push", "unshift":
		if readonly {
			return nil
		}
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "items", Type: &tsArray{Element: elemT}, Rest: true}},
			ReturnType: tsNumber,
		})}
	case "pop", "shift":
		if readonly {
			return nil
		}
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{ReturnType: makeUnion(elemT, tsUndefined)})}
	case "map":
		tpU := &tsTypeParam{ID: -2001, Name: "U"}
		return &tsProp{Name: "map", Type: newTSFunctionType(&tsSignature{
			TypeParams: []*tsTypeParam{tpU},
			Params: []*tsSigParam{{Name: "callbackfn", Type: newTSFunctionType(&tsSignature{
				Params: []*tsSigParam{
					{Name: "value", Type: elemT},
					{Name: "index", Type: tsNumber},
					{Name: "array", Type: arrT},
				},
				ReturnType: tpU,
			})}},
			ReturnType: &tsArray{Element: tpU},
		})}
	case "flatMap":
		tpU := &tsTypeParam{ID: -2002, Name: "U"}
		return &tsProp{Name: "flatMap", Type: newTSFunctionType(&tsSignature{
			TypeParams: []*tsTypeParam{tpU},
			Params: []*tsSigParam{{Name: "callbackfn", Type: newTSFunctionType(&tsSignature{
				Params: []*tsSigParam{
					{Name: "value", Type: elemT},
					{Name: "index", Type: tsNumber},
					{Name: "array", Type: arrT},
				},
				ReturnType: makeUnion(tpU, &tsArray{Element: tpU, Readonly: true}),
			})}},
			ReturnType: &tsArray{Element: tpU},
		})}
	case "filter":
		return &tsProp{Name: "filter", Type: newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{{Name: "predicate", Type: newTSFunctionType(&tsSignature{
				Params: []*tsSigParam{
					{Name: "value", Type: elemT},
					{Name: "index", Type: tsNumber},
					{Name: "array", Type: arrT},
				},
				ReturnType: tsUnknown,
			})}},
			ReturnType: &tsArray{Element: elemT},
		})}
	case "reduce", "reduceRight":
		tpU := &tsTypeParam{ID: -2003, Name: "U"}
		fnObj := newTSObject("")
		fnObj.CallSigs = []*tsSignature{
			{
				TypeParams: []*tsTypeParam{tpU},
				Params: []*tsSigParam{
					{Name: "callbackfn", Type: newTSFunctionType(&tsSignature{
						Params: []*tsSigParam{
							{Name: "previousValue", Type: tpU},
							{Name: "currentValue", Type: elemT},
							{Name: "currentIndex", Type: tsNumber},
							{Name: "array", Type: arrT},
						},
						ReturnType: tpU,
					})},
					{Name: "initialValue", Type: tpU},
				},
				ReturnType: tpU,
			},
			{
				Params: []*tsSigParam{
					{Name: "callbackfn", Type: newTSFunctionType(&tsSignature{
						Params: []*tsSigParam{
							{Name: "previousValue", Type: elemT},
							{Name: "currentValue", Type: elemT},
							{Name: "currentIndex", Type: tsNumber},
							{Name: "array", Type: arrT},
						},
						ReturnType: elemT,
					})},
				},
				ReturnType: elemT,
			},
		}
		return &tsProp{Name: prop, Type: fnObj}
	case "forEach":
		return &tsProp{Name: "forEach", Type: newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{{Name: "callbackfn", Type: newTSFunctionType(&tsSignature{
				Params: []*tsSigParam{
					{Name: "value", Type: elemT},
					{Name: "index", Type: tsNumber},
					{Name: "array", Type: arrT},
				},
				ReturnType: tsVoid,
			})}},
			ReturnType: tsVoid,
		})}
	case "find":
		return &tsProp{Name: "find", Type: newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{{Name: "predicate", Type: newTSFunctionType(&tsSignature{
				Params:     []*tsSigParam{{Name: "value", Type: elemT}, {Name: "index", Type: tsNumber}, {Name: "array", Type: arrT}},
				ReturnType: tsUnknown,
			})}},
			ReturnType: makeUnion(elemT, tsUndefined),
		})}
	case "findIndex":
		return &tsProp{Name: "findIndex", Type: newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{{Name: "predicate", Type: newTSFunctionType(&tsSignature{
				Params:     []*tsSigParam{{Name: "value", Type: elemT}, {Name: "index", Type: tsNumber}, {Name: "array", Type: arrT}},
				ReturnType: tsUnknown,
			})}},
			ReturnType: tsNumber,
		})}
	case "some", "every":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{{Name: "predicate", Type: newTSFunctionType(&tsSignature{
				Params:     []*tsSigParam{{Name: "value", Type: elemT}, {Name: "index", Type: tsNumber}, {Name: "array", Type: arrT}},
				ReturnType: tsUnknown,
			})}},
			ReturnType: tsBoolean,
		})}
	case "includes":
		return &tsProp{Name: "includes", Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "searchElement", Type: elemT}, {Name: "fromIndex", Type: tsNumber, Optional: true}},
			ReturnType: tsBoolean,
		})}
	case "indexOf", "lastIndexOf":
		return &tsProp{Name: prop, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "searchElement", Type: elemT}, {Name: "fromIndex", Type: tsNumber, Optional: true}},
			ReturnType: tsNumber,
		})}
	case "slice":
		return &tsProp{Name: "slice", Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "start", Type: tsNumber, Optional: true}, {Name: "end", Type: tsNumber, Optional: true}},
			ReturnType: &tsArray{Element: elemT},
		})}
	case "splice":
		if readonly {
			return nil
		}
		return &tsProp{Name: "splice", Type: newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{
				{Name: "start", Type: tsNumber},
				{Name: "deleteCount", Type: tsNumber, Optional: true},
				{Name: "items", Type: &tsArray{Element: elemT}, Rest: true},
			},
			ReturnType: &tsArray{Element: elemT},
		})}
	case "concat":
		return &tsProp{Name: "concat", Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "items", Type: &tsArray{Element: makeUnion(elemT, &tsArray{Element: elemT, Readonly: true})}, Rest: true}},
			ReturnType: &tsArray{Element: elemT},
		})}
	case "join":
		return &tsProp{Name: "join", Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "separator", Type: tsString, Optional: true}},
			ReturnType: tsString,
		})}
	case "reverse":
		if readonly {
			return nil
		}
		return &tsProp{Name: "reverse", Type: newTSFunctionType(&tsSignature{ReturnType: arrT})}
	case "sort":
		if readonly {
			return nil
		}
		return &tsProp{Name: "sort", Type: newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{{Name: "compareFn", Type: newTSFunctionType(&tsSignature{
				Params:     []*tsSigParam{{Name: "a", Type: elemT}, {Name: "b", Type: elemT}},
				ReturnType: tsNumber,
			}), Optional: true}},
			ReturnType: arrT,
		})}
	case "at":
		return &tsProp{Name: "at", Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "index", Type: tsNumber}},
			ReturnType: makeUnion(elemT, tsUndefined),
		})}
	case "fill":
		if readonly {
			return nil
		}
		return &tsProp{Name: "fill", Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "value", Type: elemT}, {Name: "start", Type: tsNumber, Optional: true}, {Name: "end", Type: tsNumber, Optional: true}},
			ReturnType: arrT,
		})}
	case "flat":
		flatElem := elemT
		if innerArr, ok := unwrapLazy(elemT).(*tsArray); ok {
			flatElem = innerArr.Element
		}
		return &tsProp{Name: "flat", Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "depth", Type: tsNumber, Optional: true}},
			ReturnType: &tsArray{Element: flatElem},
		})}
	case "keys":
		return &tsProp{Name: "keys", Type: newTSFunctionType(&tsSignature{ReturnType: makeIterableType(tsNumber)})}
	case "values":
		return &tsProp{Name: "values", Type: newTSFunctionType(&tsSignature{ReturnType: makeIterableType(elemT)})}
	case "entries":
		return &tsProp{Name: "entries", Type: newTSFunctionType(&tsSignature{
			ReturnType: makeIterableType(&tsTuple{Elements: []tsTupleElem{{Type: tsNumber}, {Type: elemT}}}),
		})}
	case "toString":
		return &tsProp{Name: "toString", Type: newTSFunctionType(&tsSignature{ReturnType: tsString})}
	}
	return nil
}

// MARK: - Global Builtin Environment Construction

func newTSBuiltinEnv() *tsTypeEnv {
	env := newTSTypeEnv(nil)

	// Built-in generic container types.
	env.defineType("Array", &tsGenericType{
		Name:       "Array",
		TypeParams: []*tsTypeParam{{ID: -3001, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			var elem tsType = tsAny
			if len(args) > 0 {
				elem = args[0]
			}
			return &tsArray{Element: elem}
		},
	})
	env.defineType("ReadonlyArray", &tsGenericType{
		Name:       "ReadonlyArray",
		TypeParams: []*tsTypeParam{{ID: -3002, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			var elem tsType = tsAny
			if len(args) > 0 {
				elem = args[0]
			}
			return &tsArray{Element: elem, Readonly: true}
		},
	})
	env.defineType("Promise", &tsGenericType{
		Name:       "Promise",
		TypeParams: []*tsTypeParam{{ID: -3003, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			var elem tsType = tsAny
			if len(args) > 0 {
				elem = args[0]
			}
			return makePromiseType(elem)
		},
	})
	env.defineType("Map", &tsGenericType{
		Name:       "Map",
		TypeParams: []*tsTypeParam{{ID: -3004, Name: "K"}, {ID: -3005, Name: "V"}},
		Instantiate: func(args []tsType) tsType {
			var k, v tsType = tsAny, tsAny
			if len(args) > 0 {
				k = args[0]
			}
			if len(args) > 1 {
				v = args[1]
			}
			return makeMapType(k, v)
		},
	})
	env.defineType("Set", &tsGenericType{
		Name:       "Set",
		TypeParams: []*tsTypeParam{{ID: -3006, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			var elem tsType = tsAny
			if len(args) > 0 {
				elem = args[0]
			}
			return makeSetType(elem)
		},
	})
	env.defineType("WeakMap", &tsGenericType{
		Name:       "WeakMap",
		TypeParams: []*tsTypeParam{{ID: -3101, Name: "K"}, {ID: -3102, Name: "V"}},
		Instantiate: func(args []tsType) tsType {
			var k, v tsType = tsAny, tsAny
			if len(args) > 0 {
				k = args[0]
			}
			if len(args) > 1 {
				v = args[1]
			}
			return makeWeakMapType(k, v)
		},
	})
	env.defineType("WeakSet", &tsGenericType{
		Name:       "WeakSet",
		TypeParams: []*tsTypeParam{{ID: -3103, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			var elem tsType = tsAny
			if len(args) > 0 {
				elem = args[0]
			}
			return makeWeakSetType(elem)
		},
	})
	env.defineType("WeakRef", &tsGenericType{
		Name:       "WeakRef",
		TypeParams: []*tsTypeParam{{ID: -3104, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			var target tsType = tsAny
			if len(args) > 0 {
				target = args[0]
			}
			return makeWeakRefType(target)
		},
	})
	env.defineType("Iterable", &tsGenericType{
		Name:       "Iterable",
		TypeParams: []*tsTypeParam{{ID: -3007, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			var elem tsType = tsAny
			if len(args) > 0 {
				elem = args[0]
			}
			return makeIterableType(elem)
		},
	})
	env.defineType("IteratorResult", &tsGenericType{
		Name:       "IteratorResult",
		TypeParams: []*tsTypeParam{{ID: -3015, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			var elem tsType = tsAny
			if len(args) > 0 {
				elem = args[0]
			}
			return makeIteratorResultType(elem)
		},
	})
	env.defineType("Iterator", &tsGenericType{
		Name:       "Iterator",
		TypeParams: []*tsTypeParam{{ID: -3016, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			var elem tsType = tsAny
			if len(args) > 0 {
				elem = args[0]
			}
			return makeIteratorType(elem)
		},
	})
	env.defineType("AsyncIterable", &tsGenericType{
		Name:       "AsyncIterable",
		TypeParams: []*tsTypeParam{{ID: -3008, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			var elem tsType = tsAny
			if len(args) > 0 {
				elem = args[0]
			}
			obj := newTSObject("AsyncIterable")
			obj.BuiltinKind = "AsyncIterable"
			obj.TypeArgs = []tsType{elem}
			return obj
		},
	})
	env.defineType("Generator", &tsGenericType{
		Name: "Generator",
		TypeParams: []*tsTypeParam{
			{ID: -3009, Name: "T", Default: tsUnknown},
			{ID: -3010, Name: "TReturn", Default: tsAny},
			{ID: -3011, Name: "TNext", Default: tsUnknown},
		},
		Instantiate: func(args []tsType) tsType {
			var y, r, n tsType = tsUnknown, tsAny, tsUnknown
			if len(args) > 0 {
				y = args[0]
			}
			if len(args) > 1 {
				r = args[1]
			}
			if len(args) > 2 {
				n = args[2]
			}
			return makeGeneratorType(y, r, n, false)
		},
	})
	env.defineType("AsyncGenerator", &tsGenericType{
		Name: "AsyncGenerator",
		TypeParams: []*tsTypeParam{
			{ID: -3012, Name: "T", Default: tsUnknown},
			{ID: -3013, Name: "TReturn", Default: tsAny},
			{ID: -3014, Name: "TNext", Default: tsUnknown},
		},
		Instantiate: func(args []tsType) tsType {
			var y, r, n tsType = tsUnknown, tsAny, tsUnknown
			if len(args) > 0 {
				y = args[0]
			}
			if len(args) > 1 {
				r = args[1]
			}
			if len(args) > 2 {
				n = args[2]
			}
			return makeGeneratorType(y, r, n, true)
		},
	})

	// Standard TypeScript Utility Types.
	registerTSUtilityTypes(env)

	// Built-in runtime object types.
	env.defineType("RegExp", makeRegExpType())
	env.defineType("Date", makeDateType())
	env.defineType("Error", makeErrorType("Error"))
	env.defineType("TypeError", makeErrorType("TypeError"))
	env.defineType("RangeError", makeErrorType("RangeError"))
	env.defineType("SyntaxError", makeErrorType("SyntaxError"))
	env.defineType("ReferenceError", makeErrorType("ReferenceError"))
	env.defineType("Function", newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "args", Type: &tsArray{Element: tsAny}, Rest: true}},
		ReturnType: tsAny,
	}))
	env.defineType("Object", newTSObject("Object"))
	env.defineType("PropertyKey", makeUnion(tsString, tsNumber, tsSymbol))

	arrayBufferType := newTSObject("ArrayBuffer")
	arrayBufferType.setProp(&tsProp{Name: "byteLength", Type: tsNumber, Readonly: true})
	arrayBufferType.setProp(&tsProp{Name: "slice", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "begin", Type: tsNumber}, {Name: "end", Type: tsNumber, Optional: true}},
		ReturnType: arrayBufferType,
	})})
	env.defineType("ArrayBuffer", arrayBufferType)
	env.defineType("SharedArrayBuffer", arrayBufferType)
	env.defineType("DataView", newTSObject("DataView"))

	for _, name := range []string{"Int8Array", "Uint8Array", "Uint8ClampedArray", "Int16Array", "Uint16Array", "Int32Array", "Uint32Array", "Float32Array", "Float64Array"} {
		taType := makeTypedArrayType(name, tsNumber)
		env.defineType(name, taType)
		ctor := newTSObject(name + "Constructor")
		ctor.ConstructSigs = []*tsSignature{{
			Params:     []*tsSigParam{{Name: "lengthOrSource", Type: tsAny, Optional: true}},
			ReturnType: taType,
		}}
		env.defineValue(name, ctor, true)
	}
	for _, name := range []string{"BigInt64Array", "BigUint64Array"} {
		taType := makeTypedArrayType(name, tsBigInt)
		env.defineType(name, taType)
		ctor := newTSObject(name + "Constructor")
		ctor.ConstructSigs = []*tsSignature{{
			Params:     []*tsSigParam{{Name: "lengthOrSource", Type: tsAny, Optional: true}},
			ReturnType: taType,
		}}
		env.defineValue(name, ctor, true)
	}

	// Global immutable constants.
	env.defineValue("undefined", tsUndefined, true)
	env.defineValue("NaN", tsNumber, true)
	env.defineValue("Infinity", tsNumber, true)
	env.defineValue("globalThis", tsAny, false)

	// Global functions.
	env.defineValue("parseInt", newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "string", Type: tsString}, {Name: "radix", Type: tsNumber, Optional: true}},
		ReturnType: tsNumber,
	}), false)
	env.defineValue("parseFloat", newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "string", Type: tsString}},
		ReturnType: tsNumber,
	}), false)
	env.defineValue("isNaN", newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "number", Type: tsNumber}},
		ReturnType: tsBoolean,
	}), false)
	env.defineValue("isFinite", newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "number", Type: tsNumber}},
		ReturnType: tsBoolean,
	}), false)
	for _, fnName := range []string{"encodeURI", "decodeURI", "encodeURIComponent", "decodeURIComponent"} {
		env.defineValue(fnName, newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "uri", Type: tsString}},
			ReturnType: tsString,
		}), false)
	}

	// Terminal host runtime globals (`console`, `print`, `process`, timers).
	consoleObj := newTSObject("Console")
	for _, m := range []string{"log", "info", "debug", "warn", "error", "dir", "table", "trace", "group", "groupCollapsed", "groupEnd", "count", "countReset", "time", "timeLog", "timeEnd", "clear"} {
		consoleObj.setProp(&tsProp{Name: m, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "data", Type: &tsArray{Element: tsAny}, Rest: true}},
			ReturnType: tsVoid,
		})})
	}
	consoleObj.setProp(&tsProp{Name: "assert", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "condition", Type: tsBoolean, Optional: true}, {Name: "data", Type: &tsArray{Element: tsAny}, Rest: true}},
		ReturnType: tsVoid,
	})})
	env.defineValue("console", consoleObj, false)
	env.defineValue("print", newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "args", Type: &tsArray{Element: tsAny}, Rest: true}},
		ReturnType: tsVoid,
	}), false)
	env.defineValue("assert", newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "condition", Type: tsUnknown}, {Name: "message", Type: tsString, Optional: true}},
		ReturnType: tsVoid,
	}), false)
	env.defineValue("assertEqual", newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "actual", Type: tsUnknown}, {Name: "expected", Type: tsUnknown}, {Name: "message", Type: tsString, Optional: true}},
		ReturnType: tsVoid,
	}), false)

	processObj := newTSObject("Process")
	processObj.setProp(&tsProp{Name: "argv", Type: &tsArray{Element: tsString}})
	env.defineValue("process", processObj, false)

	for _, timer := range []string{"setTimeout", "setInterval"} {
		env.defineValue(timer, newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{
				{Name: "handler", Type: newTSFunctionType(&tsSignature{Params: []*tsSigParam{{Name: "args", Type: &tsArray{Element: tsAny}, Rest: true}}, ReturnType: tsAny})},
				{Name: "timeout", Type: tsNumber, Optional: true},
				{Name: "args", Type: &tsArray{Element: tsAny}, Rest: true},
			},
			ReturnType: tsNumber,
		}), false)
	}
	for _, clearer := range []string{"clearTimeout", "clearInterval"} {
		env.defineValue(clearer, newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "id", Type: tsNumber, Optional: true}},
			ReturnType: tsVoid,
		}), false)
	}

	// Math namespace.
	mathObj := newTSObject("Math")
	for _, c := range []string{"E", "LN10", "LN2", "LOG2E", "LOG10E", "PI", "SQRT1_2", "SQRT2"} {
		mathObj.setProp(&tsProp{Name: c, Type: tsNumber, Readonly: true})
	}
	for _, m := range []string{"abs", "acos", "acosh", "asin", "asinh", "atan", "atanh", "cbrt", "ceil", "clz32", "cos", "cosh", "exp", "expm1", "floor", "fround", "log", "log1p", "log10", "log2", "round", "sign", "sin", "sinh", "sqrt", "tan", "tanh", "trunc"} {
		mathObj.setProp(&tsProp{Name: m, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "x", Type: tsNumber}},
			ReturnType: tsNumber,
		})})
	}
	for _, m := range []string{"atan2", "imul", "pow"} {
		mathObj.setProp(&tsProp{Name: m, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "x", Type: tsNumber}, {Name: "y", Type: tsNumber}},
			ReturnType: tsNumber,
		})})
	}
	for _, m := range []string{"max", "min", "hypot"} {
		mathObj.setProp(&tsProp{Name: m, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "values", Type: &tsArray{Element: tsNumber}, Rest: true}},
			ReturnType: tsNumber,
		})})
	}
	mathObj.setProp(&tsProp{Name: "random", Type: newTSFunctionType(&tsSignature{ReturnType: tsNumber})})
	env.defineValue("Math", mathObj, false)

	// JSON namespace.
	jsonObj := newTSObject("JSON")
	jsonObj.setProp(&tsProp{Name: "parse", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "text", Type: tsString}, {Name: "reviver", Type: tsAny, Optional: true}},
		ReturnType: tsAny,
	})})
	jsonObj.setProp(&tsProp{Name: "stringify", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: tsAny}, {Name: "replacer", Type: tsAny, Optional: true}, {Name: "space", Type: makeUnion(tsString, tsNumber), Optional: true}},
		ReturnType: tsString,
	})})
	env.defineValue("JSON", jsonObj, false)

	// Object constructor & statics.
	objectCtor := newTSObject("ObjectConstructor")
	objectCtor.CallSigs = []*tsSignature{{Params: []*tsSigParam{{Name: "value", Type: tsAny, Optional: true}}, ReturnType: tsAny}}
	objectCtor.ConstructSigs = []*tsSignature{{Params: []*tsSigParam{{Name: "value", Type: tsAny, Optional: true}}, ReturnType: newTSObject("Object")}}
	objectCtor.setProp(&tsProp{Name: "keys", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "o", Type: tsObjectT}},
		ReturnType: &tsArray{Element: tsString},
	})})
	objectCtor.setProp(&tsProp{Name: "values", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "o", Type: tsObjectT}},
		ReturnType: &tsArray{Element: tsAny},
	})})
	objectCtor.setProp(&tsProp{Name: "entries", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "o", Type: tsObjectT}},
		ReturnType: &tsArray{Element: &tsTuple{Elements: []tsTupleElem{{Type: tsString}, {Type: tsAny}}}},
	})})
	objectCtor.setProp(&tsProp{Name: "fromEntries", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "entries", Type: tsAny}},
		ReturnType: tsAny,
	})})
	objectCtor.setProp(&tsProp{Name: "hasOwn", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "o", Type: tsObjectT}, {Name: "v", Type: makeUnion(tsString, tsNumber, tsSymbol)}},
		ReturnType: tsBoolean,
	})})
	objectCtor.setProp(&tsProp{Name: "is", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value1", Type: tsAny}, {Name: "value2", Type: tsAny}},
		ReturnType: tsBoolean,
	})})
	tpFreeze := &tsTypeParam{ID: -3020, Name: "T"}
	objectCtor.setProp(&tsProp{Name: "freeze", Type: newTSFunctionType(&tsSignature{
		TypeParams: []*tsTypeParam{tpFreeze},
		Params:     []*tsSigParam{{Name: "o", Type: tpFreeze}},
		ReturnType: tpFreeze,
	})})
	objectCtor.setProp(&tsProp{Name: "assign", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "target", Type: tsObjectT}, {Name: "sources", Type: &tsArray{Element: tsAny}, Rest: true}},
		ReturnType: tsAny,
	})})
	objectCtor.setProp(&tsProp{Name: "create", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "o", Type: makeUnion(tsObjectT, tsNull)}, {Name: "properties", Type: tsAny, Optional: true}},
		ReturnType: tsAny,
	})})
	objectCtor.setProp(&tsProp{Name: "getPrototypeOf", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "o", Type: tsAny}},
		ReturnType: tsAny,
	})})
	objectCtor.setProp(&tsProp{Name: "defineProperty", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "o", Type: tsAny}, {Name: "p", Type: makeUnion(tsString, tsNumber, tsSymbol)}, {Name: "attributes", Type: tsAny}},
		ReturnType: tsAny,
	})})
	objectCtor.setProp(&tsProp{Name: "getOwnPropertyDescriptor", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "o", Type: tsAny}, {Name: "p", Type: makeUnion(tsString, tsNumber, tsSymbol)}},
		ReturnType: tsAny,
	})})
	env.defineValue("Object", objectCtor, false)

	// Reflect namespace.
	reflectObj := newTSObject("Reflect")
	reflectObj.setProp(&tsProp{Name: "has", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "target", Type: tsObjectT}, {Name: "propertyKey", Type: makeUnion(tsString, tsNumber, tsSymbol)}},
		ReturnType: tsBoolean,
	})})
	reflectObj.setProp(&tsProp{Name: "deleteProperty", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "target", Type: tsObjectT}, {Name: "propertyKey", Type: makeUnion(tsString, tsNumber, tsSymbol)}},
		ReturnType: tsBoolean,
	})})
	reflectObj.setProp(&tsProp{Name: "get", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "target", Type: tsObjectT}, {Name: "propertyKey", Type: makeUnion(tsString, tsNumber, tsSymbol)}, {Name: "receiver", Type: tsAny, Optional: true}},
		ReturnType: tsAny,
	})})
	reflectObj.setProp(&tsProp{Name: "set", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "target", Type: tsObjectT}, {Name: "propertyKey", Type: makeUnion(tsString, tsNumber, tsSymbol)}, {Name: "value", Type: tsAny}, {Name: "receiver", Type: tsAny, Optional: true}},
		ReturnType: tsBoolean,
	})})
	reflectObj.setProp(&tsProp{Name: "ownKeys", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "target", Type: tsObjectT}},
		ReturnType: &tsArray{Element: makeUnion(tsString, tsSymbol)},
	})})
	env.defineValue("Reflect", reflectObj, false)

	// Array constructor & statics.
	arrayCtor := newTSObject("ArrayConstructor")
	tpArr := &tsTypeParam{ID: -3021, Name: "T"}
	arrayCtor.ConstructSigs = []*tsSignature{{
		TypeParams: []*tsTypeParam{tpArr},
		Params:     []*tsSigParam{{Name: "items", Type: &tsArray{Element: tsAny}, Rest: true}},
		ReturnType: &tsArray{Element: tpArr},
	}}
	arrayCtor.CallSigs = arrayCtor.ConstructSigs
	arrayCtor.setProp(&tsProp{Name: "isArray", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "arg", Type: tsAny}},
		ReturnType: tsBoolean,
		Predicate: &tsPredicateInfo{
			ParamIndex: 0,
			ParamName:  "arg",
			Target:     &tsArray{Element: tsAny},
		},
	})})
	tpFrom := &tsTypeParam{ID: -3022, Name: "T"}
	arrayCtor.setProp(&tsProp{Name: "from", Type: newTSFunctionType(&tsSignature{
		TypeParams: []*tsTypeParam{tpFrom},
		Params:     []*tsSigParam{{Name: "iterable", Type: makeUnion(makeIterableType(tpFrom), &tsArray{Element: tpFrom})}},
		ReturnType: &tsArray{Element: tpFrom},
	})})
	tpOf := &tsTypeParam{ID: -3023, Name: "T"}
	arrayCtor.setProp(&tsProp{Name: "of", Type: newTSFunctionType(&tsSignature{
		TypeParams: []*tsTypeParam{tpOf},
		Params:     []*tsSigParam{{Name: "items", Type: &tsArray{Element: tpOf}, Rest: true}},
		ReturnType: &tsArray{Element: tpOf},
	})})
	env.defineValue("Array", arrayCtor, false)

	// String, Number, Boolean, BigInt, Symbol constructors.
	stringCtor := newTSObject("StringConstructor")
	stringCtor.CallSigs = []*tsSignature{{Params: []*tsSigParam{{Name: "value", Type: tsAny, Optional: true}}, ReturnType: tsString}}
	stringCtor.setProp(&tsProp{Name: "fromCharCode", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "codes", Type: &tsArray{Element: tsNumber}, Rest: true}},
		ReturnType: tsString,
	})})
	stringCtor.setProp(&tsProp{Name: "fromCodePoint", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "codePoints", Type: &tsArray{Element: tsNumber}, Rest: true}},
		ReturnType: tsString,
	})})
	env.defineValue("String", stringCtor, false)

	numberCtor := newTSObject("NumberConstructor")
	numberCtor.CallSigs = []*tsSignature{{Params: []*tsSigParam{{Name: "value", Type: tsAny, Optional: true}}, ReturnType: tsNumber}}
	for _, c := range []string{"MAX_VALUE", "MIN_VALUE", "NaN", "NEGATIVE_INFINITY", "POSITIVE_INFINITY", "EPSILON", "MAX_SAFE_INTEGER", "MIN_SAFE_INTEGER"} {
		numberCtor.setProp(&tsProp{Name: c, Type: tsNumber, Readonly: true})
	}
	for _, m := range []string{"isFinite", "isInteger", "isNaN", "isSafeInteger"} {
		numberCtor.setProp(&tsProp{Name: m, Type: newTSFunctionType(&tsSignature{
			Params:     []*tsSigParam{{Name: "number", Type: tsUnknown}},
			ReturnType: tsBoolean,
		})})
	}
	numberCtor.setProp(&tsProp{Name: "parseInt", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "string", Type: tsString}, {Name: "radix", Type: tsNumber, Optional: true}},
		ReturnType: tsNumber,
	})})
	numberCtor.setProp(&tsProp{Name: "parseFloat", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "string", Type: tsString}},
		ReturnType: tsNumber,
	})})
	env.defineValue("Number", numberCtor, false)

	boolCtor := newTSObject("BooleanConstructor")
	boolCtor.CallSigs = []*tsSignature{{Params: []*tsSigParam{{Name: "value", Type: tsAny, Optional: true}}, ReturnType: tsBoolean}}
	env.defineValue("Boolean", boolCtor, false)

	bigIntCtor := newTSObject("BigIntConstructor")
	bigIntCtor.CallSigs = []*tsSignature{{Params: []*tsSigParam{{Name: "value", Type: makeUnion(tsNumber, tsString, tsBigInt, tsBoolean)}}, ReturnType: tsBigInt}}
	env.defineValue("BigInt", bigIntCtor, false)

	symbolCtor := newTSObject("SymbolConstructor")
	symbolCtor.CallSigs = []*tsSignature{{Params: []*tsSigParam{{Name: "description", Type: makeUnion(tsString, tsNumber), Optional: true}}, ReturnType: tsSymbol}}
	for _, s := range []string{"iterator", "asyncIterator", "toStringTag", "hasInstance", "toPrimitive"} {
		symbolCtor.setProp(&tsProp{Name: s, Type: tsSymbol, Readonly: true})
	}
	symbolCtor.setProp(&tsProp{Name: "for", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "key", Type: tsString}},
		ReturnType: tsSymbol,
	})})
	env.defineValue("Symbol", symbolCtor, false)

	// Promise constructor & statics.
	promiseCtor := newTSObject("PromiseConstructor")
	tpProm := &tsTypeParam{ID: -3024, Name: "T"}
	promiseCtor.ConstructSigs = []*tsSignature{{
		TypeParams: []*tsTypeParam{tpProm},
		Params: []*tsSigParam{{Name: "executor", Type: newTSFunctionType(&tsSignature{
			Params: []*tsSigParam{
				{Name: "resolve", Type: newTSFunctionType(&tsSignature{Params: []*tsSigParam{{Name: "value", Type: makeUnion(tpProm, makePromiseLikeShallow(tpProm))}}, ReturnType: tsVoid})},
				{Name: "reject", Type: newTSFunctionType(&tsSignature{Params: []*tsSigParam{{Name: "reason", Type: tsAny, Optional: true}}, ReturnType: tsVoid})},
			},
			ReturnType: tsVoid,
		})}},
		ReturnType: makePromiseType(tpProm),
	}}
	tpRes := &tsTypeParam{ID: -3025, Name: "T"}
	promiseCtor.setProp(&tsProp{Name: "resolve", Type: newTSFunctionType(&tsSignature{
		TypeParams: []*tsTypeParam{tpRes},
		Params:     []*tsSigParam{{Name: "value", Type: tpRes, Optional: true}},
		ReturnType: makePromiseType(tpRes),
	})})
	tpRej := &tsTypeParam{ID: -3026, Name: "T", Default: tsNever}
	promiseCtor.setProp(&tsProp{Name: "reject", Type: newTSFunctionType(&tsSignature{
		TypeParams: []*tsTypeParam{tpRej},
		Params:     []*tsSigParam{{Name: "reason", Type: tsAny, Optional: true}},
		ReturnType: makePromiseType(tpRej),
	})})
	tpAll := &tsTypeParam{ID: -3027, Name: "T"}
	promiseCtor.setProp(&tsProp{Name: "all", Type: newTSFunctionType(&tsSignature{
		TypeParams: []*tsTypeParam{tpAll},
		Params:     []*tsSigParam{{Name: "values", Type: &tsArray{Element: makeUnion(tpAll, makePromiseLikeShallow(tpAll)), Readonly: true}}},
		ReturnType: makePromiseType(&tsArray{Element: tpAll}),
	})})
	tpRace := &tsTypeParam{ID: -3028, Name: "T"}
	promiseCtor.setProp(&tsProp{Name: "race", Type: newTSFunctionType(&tsSignature{
		TypeParams: []*tsTypeParam{tpRace},
		Params:     []*tsSigParam{{Name: "values", Type: &tsArray{Element: makeUnion(tpRace, makePromiseLikeShallow(tpRace)), Readonly: true}}},
		ReturnType: makePromiseType(tpRace),
	})})
	tpWR := &tsTypeParam{ID: -3105, Name: "T"}
	wrRet := newTSObject("PromiseWithResolvers")
	wrRet.setProp(&tsProp{Name: "promise", Type: makePromiseType(tpWR)})
	wrRet.setProp(&tsProp{Name: "resolve", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "value", Type: makeUnion(tpWR, makePromiseLikeShallow(tpWR))}},
		ReturnType: tsVoid,
	})})
	wrRet.setProp(&tsProp{Name: "reject", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "reason", Type: tsAny, Optional: true}},
		ReturnType: tsVoid,
	})})
	promiseCtor.setProp(&tsProp{Name: "withResolvers", Type: newTSFunctionType(&tsSignature{
		TypeParams: []*tsTypeParam{tpWR},
		ReturnType: wrRet,
	})})
	env.defineValue("Promise", promiseCtor, false)

	// Map & Set constructors.
	mapCtor := newTSObject("MapConstructor")
	tpMK := &tsTypeParam{ID: -3029, Name: "K", Default: tsAny}
	tpMV := &tsTypeParam{ID: -3030, Name: "V", Default: tsAny}
	mapEntryTuple := &tsTuple{Elements: []tsTupleElem{{Type: tpMK}, {Type: tpMV}}}
	mapCtor.ConstructSigs = []*tsSignature{{
		TypeParams: []*tsTypeParam{tpMK, tpMV},
		Params: []*tsSigParam{{
			Name:     "entries",
			Type:     makeUnion(&tsArray{Element: mapEntryTuple, Readonly: true}, makeIterableType(mapEntryTuple)),
			Optional: true,
		}},
		ReturnType: makeMapType(tpMK, tpMV),
	}}
	env.defineValue("Map", mapCtor, false)

	setCtor := newTSObject("SetConstructor")
	tpST := &tsTypeParam{ID: -3031, Name: "T", Default: tsAny}
	setCtor.ConstructSigs = []*tsSignature{{
		TypeParams: []*tsTypeParam{tpST},
		Params: []*tsSigParam{{
			Name:     "values",
			Type:     makeUnion(&tsArray{Element: tpST, Readonly: true}, makeIterableType(tpST)),
			Optional: true,
		}},
		ReturnType: makeSetType(tpST),
	}}
	env.defineValue("Set", setCtor, false)

	weakMapCtor := newTSObject("WeakMapConstructor")
	tpWMK := &tsTypeParam{ID: -3106, Name: "K", Default: tsAny}
	tpWMV := &tsTypeParam{ID: -3107, Name: "V", Default: tsAny}
	wmEntryTuple := &tsTuple{Elements: []tsTupleElem{{Type: tpWMK}, {Type: tpWMV}}}
	weakMapCtor.ConstructSigs = []*tsSignature{{
		TypeParams: []*tsTypeParam{tpWMK, tpWMV},
		Params: []*tsSigParam{{
			Name:     "entries",
			Type:     makeUnion(&tsArray{Element: wmEntryTuple, Readonly: true}, makeIterableType(wmEntryTuple), tsNull),
			Optional: true,
		}},
		ReturnType: makeWeakMapType(tpWMK, tpWMV),
	}}
	env.defineValue("WeakMap", weakMapCtor, false)

	weakSetCtor := newTSObject("WeakSetConstructor")
	tpWST := &tsTypeParam{ID: -3108, Name: "T", Default: tsAny}
	weakSetCtor.ConstructSigs = []*tsSignature{{
		TypeParams: []*tsTypeParam{tpWST},
		Params: []*tsSigParam{{
			Name:     "values",
			Type:     makeUnion(&tsArray{Element: tpWST, Readonly: true}, makeIterableType(tpWST), tsNull),
			Optional: true,
		}},
		ReturnType: makeWeakSetType(tpWST),
	}}
	env.defineValue("WeakSet", weakSetCtor, false)

	weakRefCtor := newTSObject("WeakRefConstructor")
	tpWRT := &tsTypeParam{ID: -3109, Name: "T", Default: tsAny}
	weakRefCtor.ConstructSigs = []*tsSignature{{
		TypeParams: []*tsTypeParam{tpWRT},
		Params:     []*tsSigParam{{Name: "target", Type: tpWRT}},
		ReturnType: makeWeakRefType(tpWRT),
	}}
	env.defineValue("WeakRef", weakRefCtor, false)

	// RegExp, Date, Error constructors.
	regexpCtor := newTSObject("RegExpConstructor")
	regexpCtor.ConstructSigs = []*tsSignature{{
		Params:     []*tsSigParam{{Name: "pattern", Type: makeUnion(tsString, makeRegExpType())}, {Name: "flags", Type: tsString, Optional: true}},
		ReturnType: makeRegExpType(),
	}}
	regexpCtor.CallSigs = regexpCtor.ConstructSigs
	env.defineValue("RegExp", regexpCtor, false)

	dateCtor := newTSObject("DateConstructor")
	dateCtor.ConstructSigs = []*tsSignature{{
		Params:     []*tsSigParam{{Name: "value", Type: makeUnion(tsNumber, tsString, makeDateType()), Optional: true}},
		ReturnType: makeDateType(),
	}}
	dateCtor.setProp(&tsProp{Name: "now", Type: newTSFunctionType(&tsSignature{ReturnType: tsNumber})})
	dateCtor.setProp(&tsProp{Name: "parse", Type: newTSFunctionType(&tsSignature{
		Params:     []*tsSigParam{{Name: "s", Type: tsString}},
		ReturnType: tsNumber,
	})})
	env.defineValue("Date", dateCtor, false)

	for _, errName := range []string{"Error", "TypeError", "RangeError", "SyntaxError", "ReferenceError"} {
		errObj := makeErrorType(errName)
		ctor := newTSObject(errName + "Constructor")
		ctor.ConstructSigs = []*tsSignature{{
			Params:     []*tsSigParam{{Name: "message", Type: tsString, Optional: true}, {Name: "options", Type: tsAny, Optional: true}},
			ReturnType: errObj,
		}}
		ctor.CallSigs = ctor.ConstructSigs
		env.defineValue(errName, ctor, false)
	}

	abCtor := newTSObject("ArrayBufferConstructor")
	abCtor.ConstructSigs = []*tsSignature{{
		Params:     []*tsSigParam{{Name: "byteLength", Type: tsNumber}},
		ReturnType: arrayBufferType,
	}}
	env.defineValue("ArrayBuffer", abCtor, false)
	env.defineValue("SharedArrayBuffer", abCtor, false)
	dvCtor := newTSObject("DataViewConstructor")
	dvCtor.ConstructSigs = []*tsSignature{{
		Params:     []*tsSigParam{{Name: "buffer", Type: arrayBufferType}, {Name: "byteOffset", Type: tsNumber, Optional: true}, {Name: "byteLength", Type: tsNumber, Optional: true}},
		ReturnType: newTSObject("DataView"),
	}}
	env.defineValue("DataView", dvCtor, false)

	return env
}

// MARK: - Built-in Utility Types (Partial, Required, Readonly, Pick, Omit, Record, Exclude, Extract, NonNullable, ReturnType, Parameters, InstanceType, Awaited, String Intrinsics)

func registerTSUtilityTypes(env *tsTypeEnv) {
	env.defineType("Partial", &tsGenericType{
		Name:       "Partial",
		TypeParams: []*tsTypeParam{{ID: -4001, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) == 0 {
				return tsAny
			}
			return mapObjectProperties(args[0], func(p *tsProp) *tsProp {
				cp := *p
				cp.Optional = true
				return &cp
			})
		},
	})
	env.defineType("Required", &tsGenericType{
		Name:       "Required",
		TypeParams: []*tsTypeParam{{ID: -4002, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) == 0 {
				return tsAny
			}
			return mapObjectProperties(args[0], func(p *tsProp) *tsProp {
				cp := *p
				cp.Optional = false
				return &cp
			})
		},
	})
	env.defineType("Readonly", &tsGenericType{
		Name:       "Readonly",
		TypeParams: []*tsTypeParam{{ID: -4003, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) == 0 {
				return tsAny
			}
			t := unwrapLazy(args[0])
			if arr, ok := t.(*tsArray); ok {
				return &tsArray{Element: arr.Element, Readonly: true}
			}
			if tup, ok := t.(*tsTuple); ok {
				return &tsTuple{Elements: tup.Elements, Readonly: true}
			}
			return mapObjectProperties(t, func(p *tsProp) *tsProp {
				cp := *p
				cp.Readonly = true
				return &cp
			})
		},
	})
	env.defineType("Pick", &tsGenericType{
		Name:       "Pick",
		TypeParams: []*tsTypeParam{{ID: -4004, Name: "T"}, {ID: -4005, Name: "K"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) < 2 {
				return tsAny
			}
			keys := extractStringLiteralKeys(args[1])
			obj, ok := unwrapLazy(args[0]).(*tsObject)
			if !ok {
				return args[0]
			}
			res := newTSObject("")
			for _, k := range keys {
				if p := obj.getProp(k); p != nil {
					cp := *p
					res.setProp(&cp)
				}
			}
			return res
		},
	})
	env.defineType("Omit", &tsGenericType{
		Name:       "Omit",
		TypeParams: []*tsTypeParam{{ID: -4006, Name: "T"}, {ID: -4007, Name: "K"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) < 2 {
				return tsAny
			}
			omitted := make(map[string]bool)
			for _, k := range extractStringLiteralKeys(args[1]) {
				omitted[k] = true
			}
			obj, ok := unwrapLazy(args[0]).(*tsObject)
			if !ok {
				return args[0]
			}
			res := newTSObject("")
			for _, name := range obj.PropOrder {
				if omitted[name] {
					continue
				}
				cp := *obj.Properties[name]
				res.setProp(&cp)
			}
			return res
		},
	})
	env.defineType("Record", &tsGenericType{
		Name:       "Record",
		TypeParams: []*tsTypeParam{{ID: -4008, Name: "K"}, {ID: -4009, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) < 2 {
				return tsAny
			}
			keyT := unwrapLazy(args[0])
			valT := args[1]
			res := newTSObject("")
			if keys := extractStringLiteralKeys(keyT); len(keys) > 0 && isPureStringLiteralUnion(keyT) {
				for _, k := range keys {
					res.setProp(&tsProp{Name: k, Type: valT})
				}
				return res
			}
			if isAssignableTo(keyT, tsNumber) {
				res.NumberIndex = &tsIndexSig{ValueType: valT}
			} else {
				res.StringIndex = &tsIndexSig{ValueType: valT}
			}
			return res
		},
	})
	env.defineType("Exclude", &tsGenericType{
		Name:       "Exclude",
		TypeParams: []*tsTypeParam{{ID: -4010, Name: "T"}, {ID: -4011, Name: "U"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) < 2 {
				return tsNever
			}
			return excludeType(args[0], args[1])
		},
	})
	env.defineType("Extract", &tsGenericType{
		Name:       "Extract",
		TypeParams: []*tsTypeParam{{ID: -4012, Name: "T"}, {ID: -4013, Name: "U"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) < 2 {
				return tsNever
			}
			return extractType(args[0], args[1])
		},
	})
	env.defineType("NonNullable", &tsGenericType{
		Name:       "NonNullable",
		TypeParams: []*tsTypeParam{{ID: -4014, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) == 0 {
				return tsNever
			}
			return stripNullish(args[0])
		},
	})
	env.defineType("ReturnType", &tsGenericType{
		Name:       "ReturnType",
		TypeParams: []*tsTypeParam{{ID: -4015, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) == 0 {
				return tsAny
			}
			if obj, ok := unwrapLazy(args[0]).(*tsObject); ok && len(obj.CallSigs) > 0 {
				return obj.CallSigs[len(obj.CallSigs)-1].ReturnType
			}
			return tsAny
		},
	})
	env.defineType("Parameters", &tsGenericType{
		Name:       "Parameters",
		TypeParams: []*tsTypeParam{{ID: -4016, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) == 0 {
				return tsNever
			}
			if obj, ok := unwrapLazy(args[0]).(*tsObject); ok && len(obj.CallSigs) > 0 {
				sig := obj.CallSigs[len(obj.CallSigs)-1]
				elems := make([]tsTupleElem, len(sig.Params))
				for i, p := range sig.Params {
					elems[i] = tsTupleElem{Label: p.Name, Type: p.Type, Optional: p.Optional, Rest: p.Rest}
				}
				return &tsTuple{Elements: elems}
			}
			return tsNever
		},
	})
	env.defineType("ConstructorParameters", &tsGenericType{
		Name:       "ConstructorParameters",
		TypeParams: []*tsTypeParam{{ID: -4017, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) == 0 {
				return tsNever
			}
			if obj, ok := unwrapLazy(args[0]).(*tsObject); ok && len(obj.ConstructSigs) > 0 {
				sig := obj.ConstructSigs[len(obj.ConstructSigs)-1]
				elems := make([]tsTupleElem, len(sig.Params))
				for i, p := range sig.Params {
					elems[i] = tsTupleElem{Label: p.Name, Type: p.Type, Optional: p.Optional, Rest: p.Rest}
				}
				return &tsTuple{Elements: elems}
			}
			return tsNever
		},
	})
	env.defineType("InstanceType", &tsGenericType{
		Name:       "InstanceType",
		TypeParams: []*tsTypeParam{{ID: -4018, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) == 0 {
				return tsAny
			}
			if obj, ok := unwrapLazy(args[0]).(*tsObject); ok && len(obj.ConstructSigs) > 0 {
				return obj.ConstructSigs[len(obj.ConstructSigs)-1].ReturnType
			}
			return tsAny
		},
	})
	env.defineType("Awaited", &tsGenericType{
		Name:       "Awaited",
		TypeParams: []*tsTypeParam{{ID: -4019, Name: "T"}},
		Instantiate: func(args []tsType) tsType {
			if len(args) == 0 {
				return tsAny
			}
			return unwrapAwaitedType(args[0], 0)
		},
	})

	// Intrinsic string manipulation types.
	registerStringIntrinsic(env, "Uppercase", -4020, strings.ToUpper)
	registerStringIntrinsic(env, "Lowercase", -4021, strings.ToLower)
	registerStringIntrinsic(env, "Capitalize", -4022, func(s string) string {
		if s == "" {
			return s
		}
		return strings.ToUpper(s[:1]) + s[1:]
	})
	registerStringIntrinsic(env, "Uncapitalize", -4023, func(s string) string {
		if s == "" {
			return s
		}
		return strings.ToLower(s[:1]) + s[1:]
	})
}

func registerStringIntrinsic(env *tsTypeEnv, name string, id int, fn func(string) string) {
	env.defineType(name, &tsGenericType{
		Name:       name,
		TypeParams: []*tsTypeParam{{ID: id, Name: "S", Constraint: tsString}},
		Instantiate: func(args []tsType) tsType {
			if len(args) == 0 {
				return tsString
			}
			return mapStringLiterals(args[0], fn)
		},
	})
}

func mapStringLiterals(t tsType, fn func(string) string) tsType {
	t = unwrapLazy(t)
	if lit, ok := t.(*tsLiteral); ok && lit.Kind == tsLitString {
		return tsStringLit(fn(lit.StringVal))
	}
	if u, ok := t.(*tsUnion); ok {
		out := make([]tsType, len(u.Types))
		for i, sub := range u.Types {
			out[i] = mapStringLiterals(sub, fn)
		}
		return makeUnion(out...)
	}
	return tsString
}

func mapObjectProperties(t tsType, fn func(*tsProp) *tsProp) tsType {
	t = unwrapLazy(t)
	if u, ok := t.(*tsUnion); ok {
		out := make([]tsType, len(u.Types))
		for i, sub := range u.Types {
			out[i] = mapObjectProperties(sub, fn)
		}
		return makeUnion(out...)
	}
	obj, ok := t.(*tsObject)
	if !ok {
		return t
	}
	res := newTSObject("")
	for _, name := range sortedPropNames(obj.allProps()) {
		res.setProp(fn(obj.getProp(name)))
	}
	res.StringIndex = obj.StringIndex
	res.NumberIndex = obj.NumberIndex
	res.CallSigs = obj.CallSigs
	res.ConstructSigs = obj.ConstructSigs
	return res
}

func excludeType(t, excluded tsType) tsType {
	t = unwrapLazy(t)
	if u, ok := t.(*tsUnion); ok {
		var kept []tsType
		for _, sub := range u.Types {
			if !isAssignableTo(sub, excluded) {
				kept = append(kept, sub)
			}
		}
		return makeUnion(kept...)
	}
	if isAssignableTo(t, excluded) {
		return tsNever
	}
	return t
}

func extractType(t, target tsType) tsType {
	t = unwrapLazy(t)
	if u, ok := t.(*tsUnion); ok {
		var kept []tsType
		for _, sub := range u.Types {
			if isAssignableTo(sub, target) {
				kept = append(kept, sub)
			}
		}
		return makeUnion(kept...)
	}
	if isAssignableTo(t, target) {
		return t
	}
	return tsNever
}

func unwrapAwaitedType(t tsType, depth int) tsType {
	if t == nil || depth > 16 {
		return t
	}
	t = unwrapLazy(t)
	if u, ok := t.(*tsUnion); ok {
		out := make([]tsType, len(u.Types))
		for i, sub := range u.Types {
			out[i] = unwrapAwaitedType(sub, depth+1)
		}
		return makeUnion(out...)
	}
	if obj, ok := t.(*tsObject); ok && obj.BuiltinKind == "Promise" && len(obj.TypeArgs) == 1 {
		return unwrapAwaitedType(obj.TypeArgs[0], depth+1)
	}
	return t
}

func extractStringLiteralKeys(t tsType) []string {
	t = unwrapLazy(t)
	switch v := t.(type) {
	case *tsLiteral:
		if v.Kind == tsLitString {
			return []string{v.StringVal}
		}
		if v.Kind == tsLitNumber {
			return []string{v.String()}
		}
	case *tsEnumMemberType:
		return extractStringLiteralKeys(v.ValueType)
	case *tsUnion:
		var keys []string
		for _, sub := range v.Types {
			keys = append(keys, extractStringLiteralKeys(sub)...)
		}
		return keys
	}
	return nil
}

func isPureStringLiteralUnion(t tsType) bool {
	t = unwrapLazy(t)
	switch v := t.(type) {
	case *tsLiteral:
		return v.Kind == tsLitString || v.Kind == tsLitNumber
	case *tsEnumMemberType:
		return isPureStringLiteralUnion(v.ValueType)
	case *tsUnion:
		for _, sub := range v.Types {
			if !isPureStringLiteralUnion(sub) {
				return false
			}
		}
		return len(v.Types) > 0
	default:
		return false
	}
}
