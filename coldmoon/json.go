package coldmoon

import (
	"encoding/json"
	"fmt"
	"io"
	"math"
	"strings"

	"github.com/Seeingu/coldmoon/pkg"
	"github.com/samber/lo"
)

type JSONSerializationRecord struct {
	// [[ReplacerFunction]]
	ReplacerFunction ObjectType
	// [[PropertyList]]
	PropertyList []PropertyKey
	// [[Gap]]
	Gap string
	// [[Stack]]
	Stack *pkg.Stack[ObjectType]
	// [[Indent]]
	Indent string
}

type JSON struct {
	*Object
}

func decodeJSON(agent *Agent, d *json.Decoder) (Value, error) {
	t, err := d.Token()
	if err != nil {
		return nil, err
	}
	switch t := t.(type) {
	case json.Delim:
		switch t {
		case '[':
			arr := ArrayCreate(agent, 0, nil)
			var i JSInt
			for d.More() {
				elem, err := decodeJSON(agent, d)
				if err != nil {
					return nil, err
				}
				arr.CreateDataPropertyOrThrow(NewIntegerIndexPropertyKey(i), elem)
				i++
			}
			endTok, err := d.Token()
			if err != nil {
				return nil, err
			}
			if endTok != json.Delim(']') {
				return nil, fmt.Errorf("expected ']' in JSON array, got %v", endTok)
			}
			return arr.ToValue(), nil
		case '{':
			realm := agent.CurrentRealm()
			obj := OrdinaryObjectCreate(agent, realm.Intrinsics.ObjectPrototype, nil)
			for d.More() {
				keyTok, err := d.Token()
				if err != nil {
					return nil, err
				}
				keyStr, ok := keyTok.(string)
				if !ok {
					return nil, fmt.Errorf("expected string key in JSON object, got %T", keyTok)
				}
				value, err := decodeJSON(agent, d)
				if err != nil {
					return nil, err
				}
				obj.CreateDataPropertyOrThrow(NewStringPropertyKey(keyStr), value)
			}
			endTok, err := d.Token()
			if err != nil {
				return nil, err
			}
			if endTok != json.Delim('}') {
				return nil, fmt.Errorf("expected '}' in JSON object, got %v", endTok)
			}
			return obj.ToValue(), nil
		default:
			return nil, fmt.Errorf("unexpected token %q in JSON", t)
		}
	case bool:
		return NewBooleanValue(t), nil
	case float64:
		return NewNumberValue(JSNumber(t)), nil
	case string:
		return NewStringValue(t), nil
	case nil:
		return NullValue, nil
	default:
		return nil, fmt.Errorf("unexpected JSON token type %T", t)
	}
}

func NewJSON(realm *Realm) *JSON {
	agent := realm.Agent
	object := NewObject(agent, realm.Intrinsics.ObjectPrototype, "JSON")

	object.defineToStringTag("JSON")

	var parse BehaviorFn = func(thisArgument Value, argumentsList []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		text := argumentAt(argumentsList, 0)
		var reviver Value
		if len(argumentsList) > 1 {
			reviver = argumentAt(argumentsList, 1)
		}
		jsonString := ToString(agent, text)

		r := strings.NewReader(jsonString.Data)
		decoder := json.NewDecoder(r)
		unfiltered, err := decodeJSON(agent, decoder)
		if err != nil {
			return co.ThrowError(agent, SyntaxError, fmt.Sprintf("JSON.parse: %v", err))
		}
		if _, err := decoder.Token(); err != io.EOF {
			return co.ThrowError(agent, SyntaxError, "JSON.parse: unexpected non-whitespace character after JSON data")
		}
		if IsCallable(reviver) {
			root := OrdinaryObjectCreate(agent, realm.Intrinsics.ObjectPrototype, nil)
			rootName := NewStringPropertyKey("")
			root.CreateDataPropertyOrThrow(rootName, unfiltered)
			return InternalizeJSONProperty(agent, root, rootName, reviver)
		} else {
			return unfiltered
		}
	}
	stringify := func(thisArgument Value, argumentsList []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		value := argumentAt(argumentsList, 0)
		var replacer Value = UndefinedValue
		var space Value = UndefinedValue
		if len(argumentsList) > 1 {
			replacer = argumentAt(argumentsList, 1)
		}
		if len(argumentsList) > 2 {
			space = argumentAt(argumentsList, 2)
		}
		indent := ""
		var propertyList []PropertyKey

		var replacerFunction ObjectType
		if obj, ok := replacer.GetObject(); ok {
			if IsCallable(replacer) {
				replacerFunction = obj
			} else {
				isArray := IsArray(replacer)
				if isArray {
					length := ReturnAssertNormal(obj.LengthOfArrayLike())
					for k := range length {
						prop := NewIntegerIndexPropertyKey(k)
						v := obj.Get(prop)
						var item string
						switch vv := v.(type) {
						case *StringValue:
							item = vv.Data
						case *NumberValue:
							item = string(vv.ToString())
						case *ObjectValue:
							if ObjectIs[*StringObject](vv.Object) || ObjectIs[*NumberObject](vv.Object) {
								item = ToString(agent, v).Data
							}
						}
						if item != "" {
							propertyList = append(propertyList, NewStringPropertyKey(item))
						}
					}
				}
			}
		}

		if obj, ok := space.GetObject(); ok {
			if ObjectIs[*NumberObject](obj) {
				_space, isAbrupt, rt := ReturnIfAbrupt(space.ToNumber(agent), co)
				if isAbrupt {
					return rt
				}
				space = _space
			} else if ObjectIs[*StringObject](obj) {
				space = ToString(agent, space)
			}
		}

		var gap string
		if ValueIs[*NumberValue](space) {
			spaceMV, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, space), co)
			if isAbrupt {
				return rt
			}
			if math.IsNaN(float64(spaceMV)) || spaceMV < 1 {
				gap = ""
			} else if spaceMV >= 10 {
				gap = strings.Repeat(" ", 10)
			} else {
				gap = strings.Repeat(" ", int(spaceMV))
			}
		} else if s, ok := ValueGet[*StringValue](space); ok {
			if len(s.Data) <= 10 {
				gap = s.Data
			} else {
				gap = s.Data[:10]
			}
		}

		wrapper := OrdinaryObjectCreate(agent, realm.Intrinsics.ObjectPrototype, nil)
		wrapper.CreateDataPropertyOrThrow(NewStringPropertyKey(""), value)

		stack := pkg.NewStack[ObjectType]()
		state := &JSONSerializationRecord{
			ReplacerFunction: replacerFunction,
			PropertyList:     propertyList,
			Gap:              gap,
			Stack:            stack,
			Indent:           indent,
		}
		s, isAbrupt, rt := ReturnIfAbrupt(SerializeJSONProperty(agent, state, NewStringPropertyKey(""), wrapper), co)
		if isAbrupt {
			return rt
		}
		if s == "" {
			return UndefinedValue
		}
		return NewStringValue(s)
	}

	object.defineBuiltinFunction(realm, CMString("parse"), parse, 2)
	object.defineBuiltinFunction(realm, CMString("stringify"), stringify, 3)

	j := &JSON{
		Object: object,
	}
	j.ref = j
	return j
}

// InternalizeJSONProperty
// spec: 25.5.1.1
func InternalizeJSONProperty(agent *Agent, holder ObjectType, name PropertyKey, reviver Value) (co CompletionValue) {
	value := holder.Get(name)
	if value.IsObject() {
		obj := MustGetObject(value)
		isArray := IsArray(value)
		if isArray {
			length := ReturnAssertNormal(obj.LengthOfArrayLike())
			for i := JSInt(0); i < length; i++ {
				prop := NewIntegerIndexPropertyKey(i)
				newElement, isAbrupt, rt := ReturnIfAbrupt(InternalizeJSONProperty(agent, obj, prop, reviver), co)
				if isAbrupt {
					return rt
				}
				if newElement == UndefinedValue {
					obj.internalMethods().Delete(obj, prop)
				} else {
					obj.CreateDataProperty(prop, newElement)
				}
			}
		} else {
			keys := obj.EnumerableOwnProperties(objectOwnPropertiesKindKey)
			for _, key := range keys {
				prop, isAbrupt, rt := ReturnIfAbrupt(ToPropertyKey(agent, key), co)
				if isAbrupt {
					return rt
				}
				newElement, isAbrupt, rt := ReturnIfAbrupt(InternalizeJSONProperty(agent, obj, prop, reviver), co)
				if isAbrupt {
					return rt
				}
				if newElement == UndefinedValue {
					obj.internalMethods().Delete(obj, prop)
				} else {
					obj.CreateDataProperty(prop, newElement)
				}
			}
		}
	}
	return reviver.Call(agent, holder.ToValue(), []Value{name.ToValue(), value})
}

func SerializeJSONProperty(agent *Agent, state *JSONSerializationRecord, key PropertyKey, holder ObjectType) (co Completion[string]) {
	value := holder.Get(key)
	if value.IsObject() || ValueIs[*BigIntValue](value) {
		toJSON, isAbrupt, rt := ReturnIfAbrupt(GetV(agent, value, NewStringPropertyKey("toJSON")), co)
		if isAbrupt {
			return rt
		}
		if IsCallable(toJSON) {
			value, isAbrupt, rt = ReturnIfAbrupt(
				toJSON.Call(agent, value, []Value{key.ToValue()}),
				co,
			)
			if isAbrupt {
				return rt
			}
		}
	}

	if state.ReplacerFunction != nil {
		var isAbrupt bool
		var rt Completion[string]
		value, isAbrupt, rt = ReturnIfAbrupt(
			state.ReplacerFunction.Call(holder.ToValue(), []Value{key.ToValue(), value}),
			co,
		)
		if isAbrupt {
			return rt
		}
	}

	if obj, ok := value.GetObject(); ok {
		if ObjectIs[*NumberObject](obj) {
			_value, isAbrupt, rt := ReturnIfAbrupt(value.ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			value = _value
		} else if ObjectIs[*StringObject](obj) {
			value = ToString(agent, value)
		} else if ObjectIs[*BooleanObject](obj) {
			value = NewBooleanValue(value.ToBoolean())
		} else if ObjectIs[*BigIntObject](obj) {
			v, isAbrupt, rt := ReturnIfAbrupt(ToBigInt(agent, value), co)
			if isAbrupt {
				return rt
			}
			value = v
		}
	}

	switch v := value.(type) {
	case *nullValue:
		co.value = "null"
		return
	case *BooleanValue:
		co.value = value.String()
		return
	case *NumberValue:
		if math.IsNaN(float64(v.Data)) || math.IsInf(float64(v.Data), 0) {
			co.value = "null"
		} else {
			co.value = value.String()
		}
		return
	case *StringValue:
		co.value = QuoteJSONString(agent, v.Data)
		return
	case *BigIntValue:
		return co.ThrowTypeError(agent, "TypeError")
	case *ObjectValue:
		if !IsCallable(value) {
			isArray := IsArray(value)
			if isArray {
				return SerializeJSONArray(agent, state, v.Object)
			}
			return SerializeJSONObject(agent, state, v.Object)
		}
	}
	co.value = ""
	return
}

func QuoteJSONString(agent *Agent, value string) string {
	product := "\""
	for _, c := range value {
		if c == '"' || c == '\\' {
			product += "\\" + string(c)
		} else if c == '\b' {
			product += "\\b"
		} else if c == '\f' {
			product += "\\f"
		} else if c == '\n' {
			product += "\\n"
		} else if c == '\r' {
			product += "\\r"
		} else if c == '\t' {
			product += "\\t"
		} else if c < 0x20 {
			product += UnicodeEscape(uint16(c))
		} else {
			product += string(c)
		}
	}
	product += "\""
	return product
}

func UnicodeEscape(c uint16) string {
	const hexadecimalDigits = "0123456789abcdef"
	return string([]byte{
		'\\',
		'u',
		hexadecimalDigits[c>>12],
		hexadecimalDigits[(c>>8)&0x0f],
		hexadecimalDigits[(c>>4)&0x0f],
		hexadecimalDigits[c&0x0f],
	})
}

func SerializeJSONObject(agent *Agent, state *JSONSerializationRecord, value ObjectType) (co Completion[string]) {
	if lo.Contains(state.Stack.Data(), value) {
		return co.ThrowTypeError(agent, "Converting circular structure to JSON")
	}
	state.Stack.Push(value)
	defer state.Stack.Pop()

	stepBack := state.Indent
	defer func() {
		state.Indent = stepBack
	}()
	state.Indent = state.Indent + state.Gap

	var K []PropertyKey
	if state.PropertyList == nil {
		keys := value.EnumerableOwnProperties(objectOwnPropertiesKindKey)
		converted := make([]PropertyKey, len(keys))
		for i, key := range keys {
			v, isAbrupt, rt := ReturnIfAbrupt(ToPropertyKey(agent, key), co)
			if isAbrupt {
				return rt
			}
			converted[i] = v
		}
		K = converted
	} else {
		K = state.PropertyList
	}

	var partial []string
	for _, P := range K {
		strP, isAbrupt, rt := ReturnIfAbrupt(SerializeJSONProperty(agent, state, P, value), co)
		if isAbrupt {
			return rt
		}
		if strP != "" {
			colon := ":"
			if state.Gap != "" {
				colon = ": "
			}
			member := QuoteJSONString(agent, P.ToValue().String()) + colon + strP
			partial = append(partial, member)
		}
	}

	var final string
	if len(partial) == 0 {
		final = "{}"
	} else if state.Gap == "" {
		properties := strings.Join(partial, ",")
		final = "{" + properties + "}"
	} else {
		sep := ",\n" + state.Indent
		properties := strings.Join(partial, sep)
		final = "{\n" + state.Indent + properties + "\n" + stepBack + "}"
	}

	co.value = final
	return
}

func SerializeJSONArray(agent *Agent, state *JSONSerializationRecord, value ObjectType) (co Completion[string]) {
	if lo.Contains(state.Stack.Data(), value) {
		return co.ThrowTypeError(agent, "Converting circular structure to JSON")
	}
	state.Stack.Push(value)
	defer state.Stack.Pop()

	stepBack := state.Indent
	defer func() {
		state.Indent = stepBack
	}()
	state.Indent = state.Indent + state.Gap

	var partial []string
	length := ReturnAssertNormal(value.LengthOfArrayLike())
	for i := JSInt(0); i < length; i++ {
		strI, isAbrupt, rt := ReturnIfAbrupt(SerializeJSONProperty(agent, state, NewIntegerIndexPropertyKey(i), value), co)
		if isAbrupt {
			return rt
		}
		if strI == "" {
			strI = "null"
		}
		partial = append(partial, strI)
	}

	var final string
	if len(partial) == 0 {
		final = "[]"
	} else if state.Gap == "" {
		elements := strings.Join(partial, ",")
		final = "[" + elements + "]"
	} else {
		sep := ",\n" + state.Indent
		elements := strings.Join(partial, sep)
		final = "[\n" + state.Indent + elements + "\n" + stepBack + "]"
	}

	co.value = final
	return
}
