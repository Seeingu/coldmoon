package std

import (
	"bytes"

	"github.com/Seeingu/coldmoon/coldmoon"
)

var bytesExports = []string{
	"fromString",
	"toString",
	"concat",
	"equal",
	"compare",
	"indexOf",
	"lastIndexOf",
	"contains",
	"startsWith",
	"endsWith",
	"split",
	"join",
	"clone",
	"repeat",
	"trim",
	"trimSpace",
	"fill",
	"copy",
}

func buildBytesModule(_ *Context) coldmoon.SyntheticModuleEvaluateFn {
	return func(realm *coldmoon.Realm) (map[string]coldmoon.Value, coldmoon.CompletionValue) {
		return map[string]coldmoon.Value{
			"fromString": fnVal(realm, "fromString", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				s, errCo, ok := requireString(realm, args, 0, "text")
				if !ok {
					return errCo
				}
				return newUint8Array(realm, []byte(s))
			}),
			"toString": fnVal(realm, "toString", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				b, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				return coldmoon.NewStringValue(string(b))
			}),
			"concat": fnVal(realm, "concat", 0, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				var buf bytes.Buffer
				for i := range args {
					arg := argAt(args, i)
					if coldmoon.IsArray(arg) {
						obj, _ := arg.GetObject()
						lenCo := obj.LengthOfArrayLike()
						if lenCo.IsAbrupt() {
							return coldmoon.CompletionFrom(coldmoon.CompletionValue{}, lenCo)
						}
						for j := 0; j < int(lenCo.Data()); j++ {
							el := obj.Get(coldmoon.NewIntegerIndexPropertyKey(coldmoon.JSInt(j)))
							b, ok := coldmoon.BytesFromValue(el)
							if !ok {
								return throwTypeError(realm, "concat array elements must be byte buffers")
							}
							buf.Write(b)
						}
					} else {
						b, ok := coldmoon.BytesFromValue(arg)
						if !ok {
							return throwTypeError(realm, "concat arguments must be byte buffers")
						}
						buf.Write(b)
					}
				}
				return newUint8Array(realm, buf.Bytes())
			}),
			"equal": fnVal(realm, "equal", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				a, errCo, ok := requireBytes(realm, args, 0, "a")
				if !ok {
					return errCo
				}
				b, errCo, ok := requireBytes(realm, args, 1, "b")
				if !ok {
					return errCo
				}
				if bytes.Equal(a, b) {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"compare": fnVal(realm, "compare", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				a, errCo, ok := requireBytes(realm, args, 0, "a")
				if !ok {
					return errCo
				}
				b, errCo, ok := requireBytes(realm, args, 1, "b")
				if !ok {
					return errCo
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(bytes.Compare(a, b)))
			}),
			"indexOf": fnVal(realm, "indexOf", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				hay, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				needle, errCo, ok := requireBytes(realm, args, 1, "sub")
				if !ok {
					return errCo
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(bytes.Index(hay, needle)))
			}),
			"lastIndexOf": fnVal(realm, "lastIndexOf", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				hay, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				needle, errCo, ok := requireBytes(realm, args, 1, "sub")
				if !ok {
					return errCo
				}
				return coldmoon.NewNumberValue(coldmoon.JSNumber(bytes.LastIndex(hay, needle)))
			}),
			"contains": fnVal(realm, "contains", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				hay, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				needle, errCo, ok := requireBytes(realm, args, 1, "sub")
				if !ok {
					return errCo
				}
				if bytes.Contains(hay, needle) {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"startsWith": fnVal(realm, "startsWith", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				hay, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				prefix, errCo, ok := requireBytes(realm, args, 1, "prefix")
				if !ok {
					return errCo
				}
				if bytes.HasPrefix(hay, prefix) {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"endsWith": fnVal(realm, "endsWith", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				hay, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				suffix, errCo, ok := requireBytes(realm, args, 1, "suffix")
				if !ok {
					return errCo
				}
				if bytes.HasSuffix(hay, suffix) {
					return coldmoon.TrueValue
				}
				return coldmoon.FalseValue
			}),
			"split": fnVal(realm, "split", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				data, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				sep, errCo, ok := requireBytes(realm, args, 1, "sep")
				if !ok {
					return errCo
				}
				parts := bytes.Split(data, sep)
				out := make([]coldmoon.Value, len(parts))
				for i, p := range parts {
					out[i] = newUint8Array(realm, p)
				}
				return coldmoon.CreateArrayFromList(realm.Agent, out).ToValue()
			}),
			"join": fnVal(realm, "join", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				listVal := argAt(args, 0)
				obj, ok := listVal.GetObject()
				if !ok || !coldmoon.IsArray(listVal) {
					return throwTypeError(realm, "parts must be an array of Uint8Array")
				}
				sep, errCo, ok := requireBytes(realm, args, 1, "sep")
				if !ok {
					return errCo
				}
				lenCo := obj.LengthOfArrayLike()
				if lenCo.IsAbrupt() {
					return coldmoon.CompletionFrom(coldmoon.CompletionValue{}, lenCo)
				}
				n := int(lenCo.Data())
				slices := make([][]byte, n)
				for i := 0; i < n; i++ {
					el := obj.Get(coldmoon.NewIntegerIndexPropertyKey(coldmoon.JSInt(i)))
					b, ok := coldmoon.BytesFromValue(el)
					if !ok {
						return throwTypeError(realm, "parts elements must be byte buffers")
					}
					slices[i] = b
				}
				return newUint8Array(realm, bytes.Join(slices, sep))
			}),
			"clone": fnVal(realm, "clone", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				b, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				return newUint8Array(realm, b)
			}),
			"repeat": fnVal(realm, "repeat", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				b, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				count, errCo, ok := requireInt(realm, args, 1, "count")
				if !ok {
					return errCo
				}
				if count < 0 {
					return throwRangeError(realm, "count must be non-negative")
				}
				return newUint8Array(realm, bytes.Repeat(b, count))
			}),
			"trim": fnVal(realm, "trim", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				b, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				cutset, errCo, ok := requireString(realm, args, 1, "cutset")
				if !ok {
					return errCo
				}
				return newUint8Array(realm, bytes.Trim(b, cutset))
			}),
			"trimSpace": fnVal(realm, "trimSpace", 1, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				b, errCo, ok := requireBytes(realm, args, 0, "data")
				if !ok {
					return errCo
				}
				return newUint8Array(realm, bytes.TrimSpace(b))
			}),
			"fill": fnVal(realm, "fill", 2, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				length, errCo, ok := requireInt(realm, args, 0, "length")
				if !ok {
					return errCo
				}
				val, errCo, ok := optInt(realm, args, 1, 0, "value")
				if !ok {
					return errCo
				}
				if length < 0 {
					return throwRangeError(realm, "length must be non-negative")
				}
				out := make([]byte, length)
				fillByte := byte(val)
				if fillByte != 0 {
					for i := range out {
						out[i] = fillByte
					}
				}
				return newUint8Array(realm, out)
			}),
			"copy": fnVal(realm, "copy", 3, func(_ coldmoon.Value, args []coldmoon.Value, _ coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
				dstObj, ok := argAt(args, 0).GetObject()
				if !ok {
					return throwTypeError(realm, "dst must be a Uint8Array")
				}
				dstTA, ok := dstObj.Ref().(*coldmoon.TypedArrayObject)
				if !ok || dstTA.TypedArrayName != coldmoon.TypedArrayNameUint8 {
					return throwTypeError(realm, "dst must be a Uint8Array")
				}
				src, errCo, ok := requireBytes(realm, args, 1, "src")
				if !ok {
					return errCo
				}
				offset, errCo, ok := optInt(realm, args, 2, 0, "offset")
				if !ok {
					return errCo
				}
				if offset < 0 {
					return throwRangeError(realm, "offset must be non-negative")
				}
				record := coldmoon.MakeTypedArrayWithBufferWitnessRecord(dstTA, coldmoon.SeqCst)
				if coldmoon.IsTypedArrayOutOfBounds(record) {
					return coldmoon.NewNumberValue(0)
				}
				dstLen := int(coldmoon.TypedArrayByteLength(record))
				if offset >= dstLen || len(src) == 0 {
					return coldmoon.NewNumberValue(0)
				}
				n := min(dstLen-offset, len(src))
				dstTA.ViewedArrayBuffer.Data().Set(dstTA.ByteOffset+coldmoon.JSInt(offset), src[:n])
				return coldmoon.NewNumberValue(coldmoon.JSNumber(n))
			}),
		}, coldmoon.CompletionValue{}
	}
}
