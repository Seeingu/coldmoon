package coldmoon

import (
	"math"
	"strings"

	"github.com/Seeingu/coldmoon/pkg"
)

type TypedArrayContentType int

const (
	TypedArrayContentTypeNumber TypedArrayContentType = iota
	TypedArrayContentTypeBigInt
)

type TypedArrayName int

// String implements fmt.Stringer for diagnostics and delegates to the exact
// ECMAScript constructor name.
func (t TypedArrayName) String() string {
	return t.ECMAScriptName()
}

// ECMAScriptName returns the specification-visible typed-array name.
func (t TypedArrayName) ECMAScriptName() string {
	switch t {
	case TypedArrayNameInt8:
		return "Int8Array"
	case TypedArrayNameUint8:
		return "Uint8Array"
	case TypedArrayNameUint8Clamped:
		return "Uint8ClampedArray"
	case TypedArrayNameInt16:
		return "Int16Array"
	case TypedArrayNameUint16:
		return "Uint16Array"
	case TypedArrayNameInt32:
		return "Int32Array"
	case TypedArrayNameUint32:
		return "Uint32Array"
	case TypedArrayNameBigInt64:
		return "BigInt64Array"
	case TypedArrayNameBigUint64:
		return "BigUint64Array"
	case TypedArrayNameFloat32:
		return "Float32Array"
	case TypedArrayNameFloat64:
		return "Float64Array"
	}
	panic("invalid TypedArrayName")
}

func (t TypedArrayName) ToIntrinsicName() IntrinsicName {
	switch t {
	case TypedArrayNameInt8:
		return IntrinsicNameInt8Array
	case TypedArrayNameUint8:
		return IntrinsicNameUint8Array
	case TypedArrayNameUint8Clamped:
		return IntrinsicNameUint8ClampedArray
	case TypedArrayNameInt16:
		return IntrinsicNameInt16Array
	case TypedArrayNameUint16:
		return IntrinsicNameUint16Array
	case TypedArrayNameInt32:
		return IntrinsicNameInt32Array
	case TypedArrayNameUint32:
		return IntrinsicNameUint32Array
	case TypedArrayNameBigInt64:
		return IntrinsicNameBigInt64Array
	case TypedArrayNameBigUint64:
		return IntrinsicNameBigUint64Array
	case TypedArrayNameFloat32:
		return IntrinsicNameFloat32Array
	case TypedArrayNameFloat64:
		return IntrinsicNameFloat64Array
	}
	panic("invalid TypedArrayName")
}

const (
	TypedArrayNameInt8 TypedArrayName = iota
	TypedArrayNameUint8
	TypedArrayNameUint8Clamped
	TypedArrayNameInt16
	TypedArrayNameUint16
	TypedArrayNameInt32
	TypedArrayNameUint32
	TypedArrayNameBigInt64
	TypedArrayNameBigUint64
	TypedArrayNameFloat32
	TypedArrayNameFloat64
)

type TypedArrayObject struct {
	*Object
	// [[TypedArrayName]]
	TypedArrayName TypedArrayName
	// [[ContentType]]
	ContentType TypedArrayContentType
	// [[ViewedArrayBuffer]]
	ViewedArrayBuffer *ArrayBufferLike
	// [[ByteLength]]
	ByteLength *ByteLength
	// [[ByteOffset]]
	ByteOffset JSInt
	// [[ArrayLength]]
	ArrayLength *ByteLength
}

func NewTypedArrayPrototype(realm *Realm) ObjectType {
	agent := realm.Agent
	object := NewObject(agent, realm.Intrinsics.TypedArrayPrototype, "TypedArrayPrototype")
	typedArray := &TypedArrayObject{
		Object: object,
	}
	typedArray.ref = typedArray
	taAt := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		O := this
		taRecord := ValidateTypedArray(agent, O, SeqCst)
		length := TypedArrayLength(taRecord)
		relativeIndex, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, argumentAt(arguments, 0)), co)
		if isAbrupt {
			return rt
		}
		var k JSInt
		if relativeIndex >= 0 {
			k = relativeIndex
		} else {
			k = length + relativeIndex
		}
		if k < 0 || k >= length {
			return UndefinedValue
		}
		return MustGetObject(O).Get(NewIntegerIndexPropertyKey(k))
	}
	taBuffer := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		ta := RequireInternalSlot[*TypedArrayObject](O)
		buffer := ta.ViewedArrayBuffer
		return buffer.ToValue()
	}
	taByteLength := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		ta := RequireInternalSlot[*TypedArrayObject](O)
		taRecord := MakeTypedArrayWithBufferWitnessRecord(ta, SeqCst)
		size := TypedArrayByteLength(taRecord)
		return size.ToValue()
	}
	taByteOffset := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		ta := RequireInternalSlot[*TypedArrayObject](O)
		taRecord := MakeTypedArrayWithBufferWitnessRecord(ta, SeqCst)
		if IsTypedArrayOutOfBounds(taRecord) {
			return NewNumberValue(0)
		}
		offset := ta.ByteOffset
		return offset.ToValue()
	}
	taCopyWithin := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		target := argumentAt(arguments, 0)
		start := argumentAt(arguments, 1)
		end := pkg.SliceSafeGet(arguments, 2)
		return typedArrayCopyWith(agent, this, target, start, end)
	}
	taEntries := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		ta := ValidateTypedArray(agent, O, SeqCst)
		return CreateArrayIterator(agent, ta.TypedArray, objectOwnPropertiesKindKeyAndValue).ToValue()
	}
	taEvery := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		callback := argumentAt(arguments, 0)
		thisArg := pkg.SliceSafeGet(arguments, 1)
		return typedArrayEvery(agent, this, callback, thisArg)
	}
	taFill := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		value := argumentAt(arguments, 0)
		start := pkg.SliceSafeGet(arguments, 1)
		end := pkg.SliceSafeGet(arguments, 2)
		return typedArrayFill(agent, this, value, start, end)
	}
	taFilter := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		callback := argumentAt(arguments, 0)
		thisArg := pkg.SliceSafeGet(arguments, 1)
		return typedArrayFilter(agent, this, callback, thisArg)
	}
	taFind := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		predicate := argumentAt(arguments, 0)
		thisArg := pkg.SliceSafeGet(arguments, 1)
		taRecord := ValidateTypedArray(agent, this, SeqCst)
		length := TypedArrayLength(taRecord)
		findRec := ReturnAssertNormal(MustGetObject(O).FindViaPredicate(length, DirectionAscending, predicate, thisArg))
		return findRec.Value
	}
	taFindIndex := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		predicate := argumentAt(arguments, 0)
		thisArg := pkg.SliceSafeGet(arguments, 1)
		taRecord := ValidateTypedArray(agent, O, SeqCst)
		length := TypedArrayLength(taRecord)
		findRec := ReturnAssertNormal(MustGetObject(O).FindViaPredicate(length, DirectionAscending, predicate, thisArg))
		return findRec.Index.ToValue()
	}
	taFindLast := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		predicate := argumentAt(arguments, 0)
		thisArg := pkg.SliceSafeGet(arguments, 1)
		taRecord := ValidateTypedArray(agent, O, SeqCst)
		length := TypedArrayLength(taRecord)
		findRec := ReturnAssertNormal(MustGetObject(O).FindViaPredicate(length, DirectionDescending, predicate, thisArg))
		return findRec.Value
	}
	taFindLastIndex := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		predicate := argumentAt(arguments, 0)
		thisArg := pkg.SliceSafeGet(arguments, 1)
		taRecord := ValidateTypedArray(agent, O, SeqCst)
		length := TypedArrayLength(taRecord)
		findRec := ReturnAssertNormal(MustGetObject(O).FindViaPredicate(length, DirectionDescending, predicate, thisArg))
		return findRec.Index.ToValue()
	}
	taForEach := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		callback := argumentAt(arguments, 0)
		thisArg := pkg.SliceSafeGet(arguments, 1)
		return typedArrayForEach(agent, this, callback, thisArg)
	}
	taIncludes := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		searchElement := argumentAt(arguments, 0)
		fromIndex := pkg.SliceSafeGet(arguments, 1)
		return typedArrayIncludes(agent, this, searchElement, fromIndex)
	}
	taIndexOf := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		searchElement := argumentAt(arguments, 0)
		fromIndex := pkg.SliceSafeGet(arguments, 1)
		return typedArrayIndexOf(agent, this, searchElement, fromIndex)
	}
	taJoin := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		separator := pkg.SliceSafeGet(arguments, 0)
		return typedArrayJoin(agent, this, separator)
	}
	taKeys := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		taRecord := ValidateTypedArray(agent, O, SeqCst)
		return CreateArrayIterator(agent, taRecord.TypedArray, objectOwnPropertiesKindKey).ToValue()
	}
	taLastIndexOf := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		searchElement := argumentAt(arguments, 0)
		fromIndex := pkg.SliceSafeGet(arguments, 1)
		return typedArrayLastIndexOf(agent, this, searchElement, fromIndex)
	}
	taLength := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		taRecord := ValidateTypedArray(agent, O, SeqCst)
		if IsTypedArrayOutOfBounds(taRecord) {
			return NewNumberValue(0)
		}
		length := TypedArrayLength(taRecord)
		return length.ToValue()
	}
	taMap := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		callback := argumentAt(arguments, 0)
		thisArg := pkg.SliceSafeGet(arguments, 1)
		return typedArrayMap(agent, this, callback, thisArg)
	}
	taReduce := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		callback := argumentAt(arguments, 0)
		initialValue := pkg.SliceSafeGet(arguments, 1)
		return typedArrayReduce(agent, this, callback, initialValue)
	}
	taReduceRight := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		callback := argumentAt(arguments, 0)
		initialValue := pkg.SliceSafeGet(arguments, 1)
		return typedArrayReduceRight(agent, this, callback, initialValue)
	}
	taReverse := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := MustGetObject(this)
		taRecord := ValidateTypedArray(agent, O.ToValue(), SeqCst)
		length := TypedArrayLength(taRecord)
		middle := length / 2
		lower := JSInt(0)
		for lower != middle {
			upper := length - lower - 1
			lowerP := NewIntegerIndexPropertyKey(lower)
			upperP := NewIntegerIndexPropertyKey(upper)
			lowerValue := O.Get(lowerP)
			upperValue := O.Get(upperP)
			O.Set(lowerP, upperValue, setThrowTypeThrow)
			O.Set(upperP, lowerValue, setThrowTypeThrow)
			lower++
		}
		return O.ToValue()
	}
	taToReversed := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := MustGetObject(this)
		taRecord := ValidateTypedArray(agent, O.ToValue(), SeqCst)
		length := TypedArrayLength(taRecord)
		A := TypedArrayCreateSameType(agent, taRecord.TypedArray, []Value{NewNumberValue(length.ToNumber())})
		k := JSInt(0)
		for k < length {
			Pk := NewIntegerIndexPropertyKey(k)
			kValue := O.Get(Pk)
			A.Set(Pk, kValue, setThrowTypeThrow)
			k++
		}
		return A.ToValue()
	}
	taSet := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		source := argumentAt(arguments, 0)
		offset := argumentAt(arguments, 1)
		return typedArraySet(agent, this, source, offset)
	}
	taSlice := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		start := argumentAt(arguments, 0)
		end := pkg.SliceSafeGet(arguments, 1)
		return typedArraySlice(agent, this, start, end)
	}
	taSome := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		callback := argumentAt(arguments, 0)
		thisArg := pkg.SliceSafeGet(arguments, 1)
		return typedArraySome(agent, this, callback, thisArg)
	}
	taSort := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		compareFn := pkg.SliceSafeGet(arguments, 0)
		return typedArraySort(agent, this, compareFn)
	}
	taToSorted := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		compareFn := argumentAt(arguments, 0)
		return typedArrayToSorted(agent, this, compareFn)
	}
	taSubarray := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		start := argumentAt(arguments, 0)
		end := pkg.SliceSafeGet(arguments, 1)
		return typedArraySubarray(agent, this, start, end)
	}
	taToLocaleString := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		record := ValidateTypedArray(agent, this, SeqCst)
		length := TypedArrayLength(record)
		parts := make([]string, 0, int(length))
		for index := JSInt(0); index < length; index++ {
			element := record.TypedArray.Get(NewIntegerIndexPropertyKey(index))
			localized, isAbrupt, rt := ReturnIfAbrupt(
				ValueInvoke(agent, element, NewStringPropertyKey("toLocaleString"), arguments),
				co,
			)
			if isAbrupt {
				return rt
			}
			parts = append(parts, localized.String())
		}
		return NewStringValue(strings.Join(parts, ","))
	}
	taValues := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		O := this
		taRecord := ValidateTypedArray(agent, O, SeqCst)
		return CreateArrayIterator(agent, taRecord.TypedArray, objectOwnPropertiesKindValue).ToValue()
	}
	taWith := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		index := argumentAt(arguments, 0)
		value := argumentAt(arguments, 1)
		return typedArrayWith(agent, this, index, value)
	}
	typedArray.defineBuiltinFunction(realm, CMString("at"), taAt, 1)
	// buffer, byteLength, byteOffset, and length are accessor properties on
	// %TypedArray%.prototype (ES2024 23.2.3.1/23.2.3.2/23.2.3.3/23.2.3.18);
	// registering them as methods made t.length return the accessor function.
	typedArray.defineBuiltinAccessor(realm, CMString("buffer"), builtinAccessorParams{
		Getter: taBuffer,
	})
	typedArray.defineBuiltinAccessor(realm, CMString("byteLength"), builtinAccessorParams{
		Getter: taByteLength,
	})
	typedArray.defineBuiltinAccessor(realm, CMString("byteOffset"), builtinAccessorParams{
		Getter: taByteOffset,
	})
	typedArray.defineBuiltinFunction(realm, CMString("copyWithin"), taCopyWithin, 2)
	typedArray.defineBuiltinFunction(realm, CMString("entries"), taEntries, 0)
	typedArray.defineBuiltinFunction(realm, CMString("every"), taEvery, 1)
	typedArray.defineBuiltinFunction(realm, CMString("fill"), taFill, 1)
	typedArray.defineBuiltinFunction(realm, CMString("filter"), taFilter, 1)
	typedArray.defineBuiltinFunction(realm, CMString("find"), taFind, 1)
	typedArray.defineBuiltinFunction(realm, CMString("findIndex"), taFindIndex, 1)
	typedArray.defineBuiltinFunction(realm, CMString("findLast"), taFindLast, 1)
	typedArray.defineBuiltinFunction(realm, CMString("findLastIndex"), taFindLastIndex, 1)
	typedArray.defineBuiltinFunction(realm, CMString("forEach"), taForEach, 1)
	typedArray.defineBuiltinFunction(realm, CMString("includes"), taIncludes, 1)
	typedArray.defineBuiltinFunction(realm, CMString("indexOf"), taIndexOf, 1)
	typedArray.defineBuiltinFunction(realm, CMString("join"), taJoin, 1)
	typedArray.defineBuiltinFunction(realm, CMString("keys"), taKeys, 0)
	typedArray.defineBuiltinFunction(realm, CMString("lastIndexOf"), taLastIndexOf, 1)
	typedArray.defineBuiltinAccessor(realm, CMString("length"), builtinAccessorParams{
		Getter: taLength,
	})
	typedArray.defineBuiltinFunction(realm, CMString("map"), taMap, 1)
	typedArray.defineBuiltinFunction(realm, CMString("reduce"), taReduce, 1)
	typedArray.defineBuiltinFunction(realm, CMString("reduceRight"), taReduceRight, 1)
	typedArray.defineBuiltinFunction(realm, CMString("reverse"), taReverse, 0)
	typedArray.defineBuiltinFunction(realm, CMString("toReversed"), taToReversed, 0)
	typedArray.defineBuiltinFunction(realm, CMString("set"), taSet, 1)
	typedArray.defineBuiltinFunction(realm, CMString("slice"), taSlice, 2)
	typedArray.defineBuiltinFunction(realm, CMString("some"), taSome, 1)
	typedArray.defineBuiltinFunction(realm, CMString("sort"), taSort, 1)
	typedArray.defineBuiltinFunction(realm, CMString("toSorted"), taToSorted, 1)
	typedArray.defineBuiltinFunction(realm, CMString("subarray"), taSubarray, 2)
	typedArray.defineBuiltinFunction(realm, CMString("toLocaleString"), taToLocaleString, 0)
	typedArray.defineBuiltinFunction(realm, CMString("values"), taValues, 0)
	typedArray.defineBuiltinFunction(realm, CMString("with"), taWith, 1)

	typedArray.defineBuiltinProperty(CMString("toString"), realm.Intrinsics.ArrayPrototype.ToValue().ToBuiltinPropertyDescriptor())

	toStringTag := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		if !this.IsObject() {
			return UndefinedValue
		}
		o := MustGetObject(this)
		if !ObjectIs[*TypedArrayObject](o) {
			return UndefinedValue
		}
		name := o.(*TypedArrayObject).TypedArrayName
		return NewStringValue(name.ECMAScriptName())
	}
	object.defineBuiltinAccessor(realm, WellKnownSymbolsToStringTag, builtinAccessorParams{
		Getter: toStringTag,
	})
	return typedArray
}

func NewTypedArrayNamePrototype(realm *Realm, name TypedArrayName) ObjectType {
	agent := realm.Agent
	object := NewObject(agent, realm.Intrinsics.TypedArrayPrototype, "TypedArrayNamePrototype "+name.String())

	object.defineBuiltinProperty(CMString("BYTES_PER_ELEMENT"), &PropertyDescriptor{
		Value:        NewNumberValue(getTypedArraySizeFromName(name).ToNumber()),
		Writable:     false,
		Configurable: false,
		Enumerable:   false,
	})
	// A Get override here used to intercept prototype-chain traversal and
	// reject "buffer" on every instance; the accessors on %TypedArray%.prototype
	// now guard their own receivers with RequireInternalSlot.
	return object
}

func typedArrayFrom(agent *Agent, this Value, source Value, mapper Value, thisArg Value) (co CompletionValue) {
	C := this
	if !IsConstructor(C) {
		return co.ThrowTypeError(agent, "is not a constructor")
	}
	var mapping bool
	if IsUndefinedOrNil(mapper) {
		mapping = false
	} else {
		if !IsCallable(mapper) {
			return co.ThrowTypeError(agent, "is not callable")
		}
		mapping = true
	}

	usingIterator := GetMethod(agent, source, NewSymbolPropertyKey(WellKnownSymbols[WellKnownSymbolsIterator]))
	if usingIterator != nil {
		values, isAbrupt, rt := ReturnIfAbrupt(GetIteratorFromMethod(agent, source, usingIterator).IteratorToList(), co)
		if isAbrupt {
			return rt
		}
		length := JSInt(len(values))
		targetObj := TypedArrayCreateFromConstructor(agent, MustGetObject(C), []Value{NewNumberValue(length.ToNumber())})
		k := JSInt(0)
		for k < length {
			Pk := NewIntegerIndexPropertyKey(k)
			kValue := values[k]
			var mappedValue Value
			if mapping {
				mappedValue = ReturnAssertNormal(
					mapper.Call(agent, thisArg, []Value{kValue, k.ToValue(), source}),
				)
			} else {
				mappedValue = kValue
			}
			targetObj.Set(Pk, mappedValue, setThrowTypeThrow)
			k++
		}
		co.value = targetObj.ToValue()
		return
	}
	// A primitive source is not iterable but is still boxed by ToObject before
	// the array-like path reads its length.
	arrayLike, isAbrupt, rt := ReturnIfAbrupt(source.ToObject(agent), co)
	if isAbrupt {
		return rt
	}
	length, isAbrupt, rt := ReturnIfAbrupt(arrayLike.LengthOfArrayLike(), co)
	if isAbrupt {
		return rt
	}

	targetObj := TypedArrayCreateFromConstructor(agent, MustGetObject(C), []Value{NewNumberValue(length.ToNumber())})
	k := JSInt(0)
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		kValue := arrayLike.Get(Pk)
		var mappedValue Value
		if mapping {
			mappedValue = ReturnAssertNormal(
				mapper.Call(agent, thisArg, []Value{kValue, k.ToValue(), source}),
			)
		} else {
			mappedValue = kValue
		}
		targetObj.Set(Pk, mappedValue, setThrowTypeThrow)
		k++
	}
	co.value = targetObj.ToValue()
	return
}

// 23.2.3.26.1
func SetTypedArrayFromTypedArray(agent *Agent, target *TypedArrayObject, targetOffset JSInt, source *TypedArrayObject) (co CompletionValue) {
	targetBuffer := target.ViewedArrayBuffer
	targetRecord := MakeTypedArrayWithBufferWitnessRecord(target, SeqCst)
	if IsTypedArrayOutOfBounds(targetRecord) {
		return co.ThrowTypeError(agent, "target TypedArray is out of bounds")
	}
	targetLength := TypedArrayLength(targetRecord)
	srcBuffer := source.ViewedArrayBuffer
	srcRecord := MakeTypedArrayWithBufferWitnessRecord(source, SeqCst)
	if IsTypedArrayOutOfBounds(srcRecord) {
		return co.ThrowTypeError(agent, "source TypedArray is out of bounds")
	}
	srcLength := TypedArrayLength(srcRecord)
	targetType := TypedArrayElementType(target)
	targetElementSize := TypedArrayElementSize(target)
	targetByteOffset := target.ByteOffset
	srcType := source.TypedArrayName
	srcElementSize := TypedArrayElementSize(source)
	srcByteOffset := source.ByteOffset
	if targetOffset.IsPositiveInf() {
		return co.ThrowRangeError(agent, "offset is out of bounds")
	}
	if srcLength+targetOffset > targetLength {
		return co.ThrowRangeError(agent, "offset is out of bounds")
	}
	if target.ContentType != source.ContentType {
		return co.ThrowTypeError(agent, "cannot mix BigInt and other TypedArray types")
	}

	var sameSharedArrayBuffer bool
	if srcBuffer.SharedArrayBuffer != nil && targetBuffer.SharedArrayBuffer != nil {
		if srcBuffer.SharedArrayBuffer == targetBuffer.SharedArrayBuffer {
			sameSharedArrayBuffer = true
		}
	}

	var srcByteIndex JSInt
	if SameObject(srcBuffer, targetBuffer) || sameSharedArrayBuffer {
		srcByteLength := TypedArrayByteLength(srcRecord)
		buffer := CloneArrayBuffer(agent, srcBuffer, srcByteOffset, srcByteLength)
		srcBuffer = NewArrayBufferLike(buffer.Data())
		srcByteIndex = 0
	} else {
		srcByteIndex = srcByteOffset
	}
	targetByteIndex := targetByteOffset + targetOffset*targetElementSize
	limit := targetByteIndex + srcLength*targetElementSize
	if srcType == targetType {
		CopyDataBlockBytes(
			targetBuffer.Data(),
			targetByteIndex,
			srcBuffer.Data(),
			srcByteIndex,
			limit-targetByteIndex,
		)
	} else {
		for targetByteIndex < limit {
			raw := GetValueFromBuffer(agent, srcBuffer, srcByteIndex, srcElementSize, true, Relaxed)
			SetTypedArrayValueInBuffer(
				agent,
				targetBuffer,
				targetByteIndex,
				typedArrayValueFromRaw(srcType, raw),
				targetType,
				Relaxed,
			)
			srcByteIndex += srcElementSize
			targetByteIndex += targetElementSize
		}
	}
	co.value = UndefinedValue
	return
}

// 23.2.3.26.2
func SetTypedArrayFromArrayLike(agent *Agent, target *TypedArrayObject, targetOffset JSInt, source Value) (co CompletionValue) {
	targetRecord := MakeTypedArrayWithBufferWitnessRecord(target, SeqCst)
	if IsTypedArrayOutOfBounds(targetRecord) {
		return co.ThrowTypeError(agent, "target TypedArray is out of bounds")
	}
	targetLength := TypedArrayLength(targetRecord)
	src, isAbrupt, rt := ReturnIfAbrupt(source.ToObject(agent), co)
	if isAbrupt {
		return rt
	}
	srcLength, isAbrupt, rt := ReturnIfAbrupt(src.LengthOfArrayLike(), co)
	if isAbrupt {
		return rt
	}

	if targetOffset.IsPositiveInf() {
		return co.ThrowRangeError(agent, "offset is out of bounds")
	}
	if srcLength+targetOffset > targetLength {
		return co.ThrowRangeError(agent, "offset is out of bounds")
	}
	k := JSInt(0)
	for k < srcLength {
		Pk := NewIntegerIndexPropertyKey(k)
		value := src.Get(Pk)
		targetIndex := targetOffset + k
		if _, isAbrupt, rt := ReturnIfAbrupt(TypedArraySetElement(agent, target, targetIndex, value), co); isAbrupt {
			return rt
		}
		k++
	}
	co.value = UndefinedValue
	return
}

// 23.2.4.1
func TypedArraySpeciesCreate(
	agent *Agent,
	exemplar *TypedArrayObject,
	argumentList []Value,
) *TypedArrayObject {
	realm := agent.CurrentRealm()
	defaultConstructor := realm.Intrinsics.Get(exemplar.TypedArrayName.ToIntrinsicName())
	constructor := exemplar.SpeciesConstructor(defaultConstructor)
	result := TypedArrayCreateFromConstructor(agent, constructor.Data(), argumentList)
	if result.(*TypedArrayObject).ContentType != exemplar.ContentType {
		panic("TypeError")
	}
	return result.(*TypedArrayObject)
}

// 23.2.4.2
func TypedArrayCreateFromConstructor(
	agent *Agent,
	constructor ObjectType,
	argumentList []Value,
) ObjectType {
	newTypedArray := constructor.Construct(argumentList, nil).value
	taRecord := ValidateTypedArray(agent, newTypedArray.ToValue(), SeqCst)

	if len(argumentList) == 1 {
		if n, ok := argumentList[0].(*NumberValue); ok {
			if IsTypedArrayOutOfBounds(taRecord) {
				return agent.ThrowTypeExceptionObject("out of bounds")
			}
			length := TypedArrayLength(taRecord)
			if length.ToNumber() < n.Data {
				return agent.ThrowTypeExceptionObject("out of bounds")
			}
		}
	}
	return newTypedArray
}

// 23.2.4.3
func TypedArrayCreateSameType(agent *Agent, exemplar *TypedArrayObject, argumentList []Value) *TypedArrayObject {
	realm := agent.CurrentRealm()
	constructor := realm.Intrinsics.Get(exemplar.TypedArrayName.ToIntrinsicName())
	result := TypedArrayCreateFromConstructor(agent, constructor, argumentList)
	Assert(result.(*TypedArrayObject).ContentType == exemplar.ContentType)
	return result.(*TypedArrayObject)
}

// 23.2.4.4
func ValidateTypedArray(agent *Agent, O Value, order MemoryOrder) *TypedArrayWithBufferWitnessRecord {
	typedArray := RequireInternalSlot[*TypedArrayObject](O)
	taRecord := MakeTypedArrayWithBufferWitnessRecord(typedArray, order)
	if IsTypedArrayOutOfBounds(taRecord) {
		panic("TypeError")
	}
	return taRecord
}

// CompareTypedArrayElements
// spec: 23.2.4.7
func CompareTypedArrayElements(agent *Agent, x, y Value, comparator ObjectType) (co Completion[JSNumber]) {
	xNumber, xIsNumber := x.(*NumberValue)
	yNumber, yIsNumber := y.(*NumberValue)
	xBigInt, xIsBigInt := x.(*BigIntValue)
	yBigInt, yIsBigInt := y.(*BigIntValue)
	Assert((xIsNumber && yIsNumber) || (xIsBigInt && yIsBigInt))
	if comparator != nil {
		v, isAbrupt, rt := ReturnIfAbrupt(
			comparator.Call(UndefinedValue, []Value{x, y}).value.ToNumber(agent),
			co,
		)
		if isAbrupt {
			return rt
		}
		if v.IsNaN() {
			co.value = 0
			return
		}
		co.value = v.Data
		return
	}
	if xIsNumber && yIsNumber {
		if xNumber.Data < yNumber.Data {
			co.value = -1
			return
		}
		if xNumber.Data > yNumber.Data {
			co.value = 1
			return
		}
		co.value = 0
		return
	} else {
		xn := xBigInt.Data
		yn := yBigInt.Data
		if xn.Cmp(yn) < 0 {
			co.value = -1
			return
		}
		if xn.Cmp(yn) > 0 {
			co.value = 1
			return
		}
		co.value = 0
		return
	}
}

func NewTypedArrayConstructor(realm *Realm) ObjectType {
	agent := realm.Agent
	var behavior BehaviorFn = func(thisArgument Value, argumentsList []Value, newTarget ObjectType) CompletionConvertable[Value] {
		panic("TypeError")
	}
	object := CreateBuiltinFunction(agent, behavior, 0, CMString("TypedArray"), builtinFunctionArgs{
		realm:     realm,
		prototype: realm.Intrinsics.FunctionPrototype,
	})
	from := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		source := argumentAt(arguments, 0)
		mapper := pkg.SliceSafeGet(arguments, 1)
		thisArg := pkg.SliceSafeGet(arguments, 2)
		return typedArrayFrom(agent, this, source, mapper, thisArg)
	}
	of := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		length := JSInt(len(arguments))
		C := this
		if !IsConstructor(C) {
			return agent.ThrowException(TypeError, "is not a constructor")
		}
		newObj := TypedArrayCreateFromConstructor(agent, MustGetObject(C), arguments)
		k := JSInt(0)
		for k < length {
			Pk := NewIntegerIndexPropertyKey(k)
			kValue := arguments[k]
			newObj.Set(Pk, kValue, setThrowTypeThrow)
			k++
		}
		return newObj.ToValue()
	}

	object.defineBuiltinFunction(realm, CMString("from"), from, 1)
	object.defineBuiltinFunction(realm, CMString("of"), of, 0)
	species := func(thisArgument Value, argumentsList []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return thisArgument
	}
	object.defineBuiltinAccessor(realm, WellKnownSymbolsSpecies, builtinAccessorParams{
		Getter: species,
	})

	BindPrototypeAndConstructor(realm.Intrinsics.TypedArrayPrototype, object)

	return object
}

func NewTypedArrayNameConstructor(realm *Realm, name TypedArrayName) ObjectType {
	agent := realm.Agent
	var behavior BehaviorFn = func(thisArgument Value, argumentsList []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return typedArrayBehavior(agent, name, thisArgument, argumentsList, newTarget)
	}
	object := CreateBuiltinFunction(agent, behavior, 3, CMString(name.ECMAScriptName()), builtinFunctionArgs{
		realm:         realm,
		prototype:     realm.Intrinsics.TypedArrayConstructor,
		isConstructor: true,
	})

	intrinsicName := IntrinsicName("%" + name.String() + ".prototype%")
	intrinsic := realm.Intrinsics.Get(intrinsicName)
	object.defineBuiltinProperty(CMString("BYTES_PER_ELEMENT"), &PropertyDescriptor{
		Value:        NewNumberValue(getTypedArraySizeFromName(name).ToNumber()),
		Writable:     false,
		Enumerable:   false,
		Configurable: false,
	})

	BindPrototypeAndConstructor(intrinsic, object)

	return object
}

// 23.2.5.1
func typedArrayBehavior(agent *Agent, name TypedArrayName, thisArgument Value, argumentsList []Value, newTarget ObjectType) (co CompletionValue) {
	if newTarget == nil {
		return co.ThrowTypeError(agent, "newTarget is nil")
	}
	constructorName := name
	proto := IntrinsicNameTypedArrayPrototype
	numberOfArgs := len(argumentsList)
	if numberOfArgs == 0 {
		return AllocateTypedArray(agent, constructorName, newTarget, proto, 0).ToValue().ToCompletion()
	} else {
		firstArgument := argumentAt(argumentsList, 0)
		if firstArgument.IsObject() {
			O := AllocateTypedArray(agent, constructorName, newTarget, proto, 0)
			firstArgumentObj := MustGetObject(firstArgument)
			switch fao := firstArgumentObj.(type) {
			case *TypedArrayObject:
				InitializeTypedArrayFromTypedArray(agent, O, fao)
			case *ArrayBufferLike, *SharedArrayBufferObject:
				byteOffset := pkg.SliceSafeGet(argumentsList, 1)
				length := pkg.SliceSafeGet(argumentsList, 2)
				bl := NewArrayBufferLike(fao)
				InitializeTypedArrayFromArrayBuffer(agent, O, bl, byteOffset, length)
			default:
				usingIterator := GetMethod(agent, firstArgument, NewSymbolPropertyKey(WellKnownSymbols[WellKnownSymbolsIterator]))
				if usingIterator != nil {
					values, isAbrupt, rt := ReturnIfAbrupt(GetIteratorFromMethod(agent, firstArgument, usingIterator).IteratorToList(), co)
					if isAbrupt {
						return rt
					}
					InitializeTypedArrayFromList(agent, O, values)
				} else {
					InitializeTypedArrayFromArrayLike(agent, O, MustGetObject(firstArgument))
				}
			}
			return O.ToValue().ToCompletion()
		} else {
			elementLength, isAbrupt, rt := ReturnIfAbrupt(ToIndex(agent, firstArgument), co)
			if isAbrupt {
				return rt
			}
			return AllocateTypedArray(agent, constructorName, newTarget, proto, elementLength).ToValue().ToCompletion()
		}
	}
}

func InitializeTypedArrayFromList(agent *Agent, O *TypedArrayObject, values []Value) {
	length := JSInt(len(values))
	AllocateTypedArrayBuffer(agent, O, length)
	k := JSInt(0)
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		kValue := values[k]
		O.Set(Pk, kValue, setThrowTypeThrow)
		k++
	}
}

// 23.2.5.1.1
func AllocateTypedArray(agent *Agent, constructorName TypedArrayName, newTarget ObjectType, defaultProto IntrinsicName, length JSInt) *TypedArrayObject {
	proto := GetPrototypeFromConstructor(newTarget, defaultProto)
	obj := TypedArrayCreate(agent, constructorName, proto)
	// Every typed array owns an ArrayBuffer, including zero-length ones
	// (spec 23.2.5.1.1 step 6 always allocates). Skipping it for length 0 left
	// ViewedArrayBuffer nil, which crashes validation paths such as
	// %TypedArray%.from on an empty array-like.
	AllocateTypedArrayBuffer(agent, obj, length)
	return obj
}

func TypedArrayCreate(agent *Agent, name TypedArrayName, proto ObjectType) *TypedArrayObject {
	contentType := TypedArrayContentTypeNumber
	if name == TypedArrayNameBigInt64 || name == TypedArrayNameBigUint64 {
		contentType = TypedArrayContentTypeBigInt
	}
	object := &TypedArrayObject{
		Object:            NewObject(agent, proto, "TypedArray "+name.String()),
		ViewedArrayBuffer: nil,
		TypedArrayName:    name,
		ContentType:       contentType,
	}
	object.ref = object
	internalMethods := object.internalMethods()
	internalMethods.PreventExtensions = func(o ObjectType) bool {
		oo := o.(*TypedArrayObject)
		if !oo.IsTypedArrayFixedLength() {
			return false
		}
		return OrdinaryPreventExtensions(oo.Object)
	}
	internalMethods.GetOwnProperty = func(o ObjectType, p PropertyKey) *PropertyDescriptor {
		oo := o.Ref().(*TypedArrayObject)
		if i, err := p.GetIndex(); err == nil {
			value := TypedArrayGetElement(agent, oo, i)
			if IsUndefinedOrNil(value) {
				return nil
			}
			return &PropertyDescriptor{
				Value:        value,
				Writable:     true,
				Enumerable:   true,
				Configurable: true,
			}
		}
		return OrdinaryGetOwnProperty(oo.Object, p)
	}
	internalMethods.HasProperty = func(o ObjectType, p PropertyKey) (co Completion[bool]) {
		if i, err := p.GetIndex(); err == nil {
			co.value = o.(*TypedArrayObject).IsValidIntegerIndex(agent, i)
			return
		}
		return OrdinaryHasProperty(o.(*TypedArrayObject).Object, p)
	}
	internalMethods.DefineOwnProperty = func(o ObjectType, p PropertyKey, desc *PropertyDescriptor) (co Completion[bool]) {
		if i, err := p.GetIndex(); err == nil {
			if !o.(*TypedArrayObject).IsValidIntegerIndex(agent, i) {
				return
			}
			if desc.IsAccessorDescriptor() ||
				(desc.ConfigurableSet && !desc.Configurable) ||
				(desc.EnumerableSet && !desc.Enumerable) ||
				(desc.WritableSet && !desc.Writable) {
				return
			}
			if desc.Value != nil {
				TypedArraySetElement(agent, o.(*TypedArrayObject), i, desc.Value)
			}
		}
		co.value = true
		return
	}
	internalMethods.Get = func(o ObjectType, p PropertyKey, receiver Value) CompletionValue {
		if i, err := p.GetIndex(); err == nil {
			return TypedArrayGetElement(agent, o.(*TypedArrayObject), i).ToCompletion()
		}
		return OrdinaryGet(o.(*TypedArrayObject).Object, p, receiver)
	}
	internalMethods.Set = func(o ObjectType, p PropertyKey, v Value, receiver Value) (co Completion[bool]) {
		if i, err := p.GetIndex(); err == nil {
			TypedArraySetElement(agent, o.(*TypedArrayObject), i, v)
			co.value = true
			return
		}
		return OrdinarySet(o.(*TypedArrayObject).Object, p, v, receiver)
	}
	internalMethods.Delete = func(o ObjectType, p PropertyKey) (co Completion[bool]) {
		if i, err := p.GetIndex(); err == nil {
			co.value = !o.(*TypedArrayObject).IsValidIntegerIndex(agent, i)
			return
		}
		co.value = OrdinaryDelete(o.(*TypedArrayObject).Object, p)
		return
	}
	internalMethods.OwnPropertyKeys = func(o ObjectType) []PropertyKey {
		oo := o.(*TypedArrayObject)
		keys := OrdinaryOwnPropertyKeys(oo.Object)
		length := oo.ArrayLength.Value
		for k := JSInt(0); k < length; k++ {
			keys = append(keys, NewIntegerIndexPropertyKey(k))
		}
		return keys
	}

	return object
}

// TypedArraySetElement
// spec: 10.4.5.18
// returns UNUSED or throw
func TypedArraySetElement(agent *Agent, O *TypedArrayObject, index JSInt, value Value) (co CompletionValue) {
	if !O.IsValidIntegerIndex(agent, index) {
		return
	}
	var numValue Value
	if O.ContentType == TypedArrayContentTypeBigInt {
		n, isAbrupt, rt := ReturnIfAbrupt(ToBigInt(agent, value), co)
		if isAbrupt {
			return rt
		}
		numValue = n
	} else {
		n, isAbrupt, rt := ReturnIfAbrupt(value.ToNumber(agent), co)
		if isAbrupt {
			return rt
		}
		numValue = n
	}

	offset := O.ByteOffset
	elementSize := TypedArrayElementSize(O)
	byteIndexInBuffer := offset + index*elementSize
	SetTypedArrayValueInBuffer(
		agent,
		O.ViewedArrayBuffer,
		byteIndexInBuffer,
		numValue,
		O.TypedArrayName,
		Relaxed,
	)
	return
}

// 10.4.5.14
func (t *TypedArrayObject) IsValidIntegerIndex(agent *Agent, index JSInt) bool {
	if IsDetachedBuffer(t.ViewedArrayBuffer) {
		return false
	}
	if index < 0 {
		return false
	}
	taRecord := MakeTypedArrayWithBufferWitnessRecord(t, Relaxed)
	if IsTypedArrayOutOfBounds(taRecord) {
		return false
	}
	length := TypedArrayLength(taRecord)
	if index >= length {
		return false
	}
	return true
}

// 10.4.5.17
func TypedArrayGetElement(agent *Agent, O *TypedArrayObject, index JSInt) Value {
	if !O.IsValidIntegerIndex(agent, index) {
		return UndefinedValue
	}
	offset := O.ByteOffset
	elementSize := TypedArrayElementSize(O)
	byteIndexInBuffer := offset + index*elementSize
	u := GetValueFromBuffer(agent, O.ViewedArrayBuffer, byteIndexInBuffer, elementSize, true, Relaxed)
	return typedArrayValueFromRaw(O.TypedArrayName, u)
}

func typedArrayValueFromRaw(elementType TypedArrayName, raw uint64) Value {
	switch elementType {
	case TypedArrayNameUint8Clamped:
		return NewNumberValue(JSNumber(uint8(raw)))
	case TypedArrayNameFloat32:
		return NewNumberValue(JSNumber(math.Float32frombits(uint32(raw))))
	case TypedArrayNameFloat64:
		return NewNumberValue(JSNumber(math.Float64frombits(raw)))
	default:
		return atomicRawValue(elementType, raw)
	}
}

func AllocateTypedArrayBuffer(agent *Agent, O *TypedArrayObject, length JSInt) {
	realm := agent.CurrentRealm()
	elementSize := TypedArrayElementSize(O)
	byteLength := length * elementSize
	data := AllocateArrayBuffer(agent, realm.Intrinsics.ArrayBufferConstructor, byteLength, 0)
	O.ViewedArrayBuffer = NewArrayBufferLike(data.Data())
	O.ByteLength = NewByteLength(byteLength)
	O.ByteOffset = 0
	O.ArrayLength = NewByteLength(length)
}

func TypedArrayElementType(O *TypedArrayObject) TypedArrayName {
	return O.TypedArrayName
}

// NewUint8ArrayFromBytes creates a new Uint8Array in realm populated with a
// copy of data.
func NewUint8ArrayFromBytes(realm *Realm, data []byte) *TypedArrayObject {
	ta := TypedArrayCreate(realm.Agent, TypedArrayNameUint8, realm.Intrinsics.Uint8ArrayPrototype)
	AllocateTypedArrayBuffer(realm.Agent, ta, JSInt(len(data)))
	if len(data) > 0 {
		ta.ViewedArrayBuffer.Data().Set(0, data)
	}
	return ta
}

// BytesFromValue extracts a copy of the underlying bytes from a TypedArray,
// DataView, ArrayBuffer, or SharedArrayBuffer value. It returns (nil, false)
// for other values or detached/out-of-bounds buffers.
func BytesFromValue(value Value) ([]byte, bool) {
	if value == nil {
		return nil, false
	}
	obj, ok := value.GetObject()
	if !ok {
		return nil, false
	}
	switch v := obj.Ref().(type) {
	case *TypedArrayObject:
		if v.ViewedArrayBuffer == nil || IsDetachedBuffer(v.ViewedArrayBuffer) {
			return nil, false
		}
		record := MakeTypedArrayWithBufferWitnessRecord(v, SeqCst)
		if IsTypedArrayOutOfBounds(record) {
			return nil, false
		}
		byteLen := TypedArrayByteLength(record)
		if byteLen == 0 {
			return []byte{}, true
		}
		return v.ViewedArrayBuffer.Data().Slice(v.ByteOffset, v.ByteOffset+byteLen), true
	case *DataView:
		if v.ViewedArrayBuffer == nil || IsDetachedBuffer(v.ViewedArrayBuffer) {
			return nil, false
		}
		bufLen := v.ViewedArrayBuffer.ByteLength()
		if v.ByteOffset > bufLen {
			return nil, false
		}
		var byteLen JSInt
		if v.ByteLength != nil && !v.ByteLength.Auto {
			byteLen = v.ByteLength.Value
			if v.ByteOffset+byteLen > bufLen {
				return nil, false
			}
		} else {
			byteLen = bufLen - v.ByteOffset
		}
		if byteLen == 0 {
			return []byte{}, true
		}
		return v.ViewedArrayBuffer.Data().Slice(v.ByteOffset, v.ByteOffset+byteLen), true
	case *ArrayBufferLike:
		if IsDetachedBuffer(v) {
			return nil, false
		}
		byteLen := v.ByteLength()
		if byteLen == 0 {
			return []byte{}, true
		}
		return v.Data().Slice(0, byteLen), true
	case *ArrayBufferObject:
		if v.ArrayBufferDetachKey != nil || v.ArrayBufferData == nil {
			return nil, false
		}
		if v.ArrayBufferByteLength == 0 {
			return []byte{}, true
		}
		return v.ArrayBufferData.Slice(0, v.ArrayBufferByteLength), true
	case *SharedArrayBufferObject:
		if v.ArrayBufferData == nil {
			return nil, false
		}
		byteLen := JSInt(v.ArrayBufferByteLength.Load())
		if byteLen == 0 {
			return []byte{}, true
		}
		return v.ArrayBufferData.Slice(0, byteLen), true
	default:
		return nil, false
	}
}

func getTypedArraySizeFromName(name TypedArrayName) JSInt {
	switch name {
	case TypedArrayNameInt8:
		return 1
	case TypedArrayNameUint8:
		return 1
	case TypedArrayNameUint8Clamped:
		return 1
	case TypedArrayNameInt16:
		return 2
	case TypedArrayNameUint16:
		return 2
	case TypedArrayNameInt32:
		return 4
	case TypedArrayNameUint32:
		return 4
	case TypedArrayNameFloat32:
		return 4
	case TypedArrayNameFloat64:
		return 8
	case TypedArrayNameBigInt64:
		return 8
	case TypedArrayNameBigUint64:
		return 8
	}
	panic("unreachable")
}

func TypedArrayElementSize(O *TypedArrayObject) JSInt {
	return getTypedArraySizeFromName(O.TypedArrayName)
}

func InitializeTypedArrayFromTypedArray(agent *Agent, O, srcArray *TypedArrayObject) (co Completion[ObjectType]) {
	realm := agent.CurrentRealm()
	srcData := srcArray.ViewedArrayBuffer
	elementSize := TypedArrayElementSize(O)
	elementType := O.TypedArrayName
	srcElementSize := TypedArrayElementSize(srcArray)
	srcType := srcArray.TypedArrayName
	srcByteOffset := srcArray.ByteOffset
	srcRecord := MakeTypedArrayWithBufferWitnessRecord(srcArray, SeqCst)
	if IsTypedArrayOutOfBounds(srcRecord) {
		co.err = agent.ThrowException(RangeError, "out of bounds")
		return
	}
	elementLength := TypedArrayLength(srcRecord)
	byteLength := elementLength * elementSize
	var data Completion[ObjectType]
	if elementType == srcType {
		data = CloneArrayBuffer(agent, srcData, srcByteOffset, byteLength)
	} else {
		data = AllocateArrayBuffer(agent, realm.Intrinsics.ArrayBufferConstructor, byteLength, 0)
		if srcArray.ContentType != O.ContentType {
			co.err = agent.ThrowException(TypeError, "different content type")
			return
		}
		srcByteIndex := srcByteOffset
		targetByteIndex := JSInt(0)
		count := elementLength
		for count > 0 {
			raw := GetValueFromBuffer(agent, srcData, srcByteIndex, srcElementSize, true, Relaxed)
			SetTypedArrayValueInBuffer(
				agent,
				NewArrayBufferLike(data.Data()),
				targetByteIndex,
				typedArrayValueFromRaw(srcType, raw),
				elementType,
				Relaxed)
			srcByteIndex += srcElementSize
			targetByteIndex += elementSize
			count--
		}
	}

	O.ViewedArrayBuffer = NewArrayBufferLike(data.Data())
	O.ByteLength = NewByteLength(byteLength)
	O.ByteOffset = 0
	O.ArrayLength = NewByteLength(elementLength)
	// return UNUSED
	return
}

func InitializeTypedArrayFromArrayBuffer(
	agent *Agent,
	O *TypedArrayObject,
	buffer *ArrayBufferLike, byteOffset, length Value,
) (co Completion[ObjectType]) {
	elementSize := TypedArrayElementSize(O)
	offset, isAbrupt, rt := ReturnIfAbrupt(ToIndex(agent, byteOffset), co)
	if isAbrupt {
		return rt
	}
	if offset%elementSize != 0 {
		co.err = agent.ThrowException(RangeError, "offset is not a multiple of element size")
		return
	}
	bufferIsFixedLength := IsFixedLengthArrayBuffer(buffer)
	var newLength JSInt
	if !IsUndefinedOrNil(length) {
		_newLength, isAbrupt, rt := ReturnIfAbrupt(ToIndex(agent, length), co)
		if isAbrupt {
			return rt
		}
		newLength = _newLength
	}
	if IsDetachedBuffer(buffer) {
		co.err = agent.ThrowException(TypeError, "detached buffer")
		return
	}
	bufferByteLength := ArrayBufferByteLength(buffer, SeqCst)
	if IsUndefinedOrNil(length) && !bufferIsFixedLength {
		if offset > bufferByteLength {
			co.err = agent.ThrowException(RangeError, "offset > bufferByteLength")
			return
		}
		O.ByteLength.toAuto()
		O.ArrayLength.toAuto()
	} else {
		var byteLength JSInt
		if IsUndefinedOrNil(length) {
			if bufferByteLength%elementSize != 0 {
				co.err = agent.ThrowException(RangeError, "bufferByteLength is not a multiple of element size")
				return
			}
			byteLength = bufferByteLength - offset
		} else {
			newByteLength := newLength * elementSize
			if offset+newByteLength > bufferByteLength {
				co.err = agent.ThrowException(RangeError, "out of bounds")
				return
			}
			byteLength = newByteLength
		}
		O.ByteLength = NewByteLength(byteLength)
		O.ArrayLength = NewByteLength(byteLength / elementSize)
	}
	O.ViewedArrayBuffer = buffer
	O.ByteOffset = offset
	// return UNUSED
	return
}

// MARK: - TypedArrayWithBufferWitnessRecord

type TypedArrayWithBufferWitnessRecord struct {
	// [[Object]]
	TypedArray *TypedArrayObject
	// [[CachedBufferByteLength]]
	CachedBufferByteLength *CachedBufferByteLength
}

// 10.4.5.9
func MakeTypedArrayWithBufferWitnessRecord(O *TypedArrayObject, order MemoryOrder) *TypedArrayWithBufferWitnessRecord {
	buffer := O.ViewedArrayBuffer
	cachedBufferByteLength := &CachedBufferByteLength{}
	if IsDetachedBuffer(buffer) {
		cachedBufferByteLength.Detached = true
	} else {
		cachedBufferByteLength.Value = ArrayBufferByteLength(buffer, order)
	}
	return &TypedArrayWithBufferWitnessRecord{
		TypedArray:             O,
		CachedBufferByteLength: cachedBufferByteLength,
	}
}

// 10.4.5.12
func TypedArrayByteLength(taRecord *TypedArrayWithBufferWitnessRecord) JSInt {
	if IsTypedArrayOutOfBounds(taRecord) {
		return 0
	}
	length := TypedArrayLength(taRecord)
	if length == 0 {
		return 0
	}
	O := taRecord.TypedArray
	if !O.ByteLength.Auto {
		return O.ByteLength.Value
	}
	elementSize := TypedArrayElementSize(O)
	return length * elementSize
}

// 10.4.5.14
func IsTypedArrayOutOfBounds(taRecord *TypedArrayWithBufferWitnessRecord) bool {
	O := taRecord.TypedArray
	bufferByteLength := taRecord.CachedBufferByteLength
	Assert(IsDetachedBuffer(O.ViewedArrayBuffer) == bufferByteLength.Detached)
	if bufferByteLength.Detached {
		return true
	}
	byteOffsetStart := O.ByteOffset
	var byteOffsetEnd JSInt
	if O.ArrayLength.Auto {
		byteOffsetEnd = bufferByteLength.Value
	} else {
		elementSize := TypedArrayElementSize(O)
		byteOffsetEnd = byteOffsetStart + O.ArrayLength.Value*elementSize
	}
	if byteOffsetStart > byteOffsetEnd ||
		byteOffsetEnd > bufferByteLength.Value {
		return true
	}
	return false
}

// 10.4.5.15
func (t *TypedArrayObject) IsTypedArrayFixedLength() bool {
	if t.ArrayLength.Auto {
		return false
	}
	buffer := t.ViewedArrayBuffer
	if !IsFixedLengthArrayBuffer(buffer) {
		return false
	}
	return true
}

// 10.4.5.16

func InitializeTypedArrayFromArrayLike(agent *Agent, O *TypedArrayObject, arrayLike ObjectType) {
	var co CompletionValue
	length, isAbrupt, rt := ReturnIfAbrupt(arrayLike.LengthOfArrayLike(), co)
	if isAbrupt {
		panic(rt)
	}

	AllocateTypedArrayBuffer(agent, O, length)
	k := JSInt(0)
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		kValue := arrayLike.Get(Pk)
		O.Set(Pk, kValue, setThrowTypeThrow)
		k++
	}
}

func TypedArrayLength(taRecord *TypedArrayWithBufferWitnessRecord) JSInt {
	Assert(!IsTypedArrayOutOfBounds(taRecord))
	O := taRecord.TypedArray
	if !O.ArrayLength.Auto {
		return O.ArrayLength.Value
	}
	Assert(!IsFixedLengthArrayBuffer(O.ViewedArrayBuffer))
	byteOffset := O.ByteOffset
	elementSize := TypedArrayElementSize(O)
	byteLength := taRecord.CachedBufferByteLength
	Assert(!byteLength.Detached)
	return (byteLength.Value - byteOffset) / elementSize
}

// MARK: - Internal

func typedArrayCopyWith(agent *Agent, this Value, target, start, end Value) (co CompletionValue) {
	O := this

	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	relativeTarget, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, target), co)
	if isAbrupt {
		return rt
	}

	var targetIndex JSInt
	if relativeTarget.IsNegInf() {
		targetIndex = 0
	} else if relativeTarget < 0 {
		targetIndex = (length + relativeTarget).Max(0)
	} else {
		targetIndex = relativeTarget.Min(length)
	}

	relativeStart, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, start), co)
	if isAbrupt {
		return rt
	}
	var startIndex JSInt
	if relativeStart.IsNegInf() {
		startIndex = 0
	} else if relativeStart < 0 {
		startIndex = (length + relativeStart).Max(0)
	} else {
		startIndex = relativeStart.Min(length)
	}

	var relativeEnd JSInt
	if IsUndefinedOrNil(end) {
		relativeEnd = length
	} else {
		_relativeEnd, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, end), co)
		if isAbrupt {
			return rt
		}
		relativeEnd = _relativeEnd
	}
	var endIndex JSInt
	if relativeEnd.IsNegInf() {
		endIndex = 0
	} else if relativeEnd < 0 {
		endIndex = (length + relativeEnd).Max(0)
	} else {
		endIndex = relativeEnd.Min(length)
	}

	count := (endIndex - startIndex).Min(length - targetIndex)
	if count > 0 {
		buffer := ta.ViewedArrayBuffer
		taRecord = MakeTypedArrayWithBufferWitnessRecord(ta, SeqCst)
		if IsTypedArrayOutOfBounds(taRecord) {
			return co.ThrowError(agent, RangeError, "out of bounds")
		}
		length = TypedArrayLength(taRecord)
		elementSize := TypedArrayElementSize(ta)
		byteOffset := ta.ByteOffset
		toByteIndex := (targetIndex * elementSize) + byteOffset
		fromByteIndex := (startIndex * elementSize) + byteOffset
		countBytes := count * elementSize
		CopyDataBlockBytes(buffer.Data(), toByteIndex, buffer.Data(), fromByteIndex, countBytes)
	}
	co.value = ta.ToValue()
	return
}

func typedArrayEvery(agent *Agent, this Value, callback Value, thisArg Value) Value {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if !IsCallable(callback) {
		return agent.ThrowException(TypeError, "is not callable")
	}
	if length == 0 {
		return TrueValue
	}
	k := JSInt(0)
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		kValue := ta.Get(Pk)
		testResult := ReturnAssertNormal(
			callback.Call(agent, thisArg, []Value{kValue, k.ToValue(), ta.ToValue()}),
		)
		if !testResult.ToBoolean() {
			return FalseValue
		}
		k++
	}
	return TrueValue
}

func typedArrayFill(agent *Agent, this Value, _value, start, end Value) (co CompletionValue) {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)

	var value Value
	if ta.ContentType == TypedArrayContentTypeBigInt {
		v, isAbrupt, rt := ReturnIfAbrupt(ToBigInt(agent, _value), co)
		if isAbrupt {
			return rt
		}
		value = v
	} else {
		v, isAbrupt, rt := ReturnIfAbrupt(_value.ToNumber(agent), co)
		if isAbrupt {
			return rt
		}
		value = v
	}

	relativeStart, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, start), co)
	if isAbrupt {
		return rt
	}
	var startIndex JSInt
	if relativeStart.IsNegInf() {
		startIndex = 0
	} else if relativeStart < 0 {
		startIndex = (length + relativeStart).Max(0)
	} else {
		startIndex = relativeStart.Min(length)
	}

	var relativeEnd JSInt
	if IsUndefinedOrNil(end) {
		relativeEnd = length
	} else {
		_relativeEnd, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, end), co)
		if isAbrupt {
			return rt
		}
		relativeEnd = _relativeEnd
	}
	var endIndex JSInt
	if relativeEnd.IsNegInf() {
		endIndex = 0
	} else if relativeEnd < 0 {
		endIndex = (length + relativeEnd).Max(0)
	} else {
		endIndex = relativeEnd.Min(length)
	}

	taRecord = MakeTypedArrayWithBufferWitnessRecord(ta, SeqCst)
	if IsTypedArrayOutOfBounds(taRecord) {
		return co.ThrowError(agent, RangeError, "out of bounds")
	}
	length = TypedArrayLength(taRecord)
	endIndex = endIndex.Min(length)
	k := startIndex
	for k < endIndex {
		Pk := NewIntegerIndexPropertyKey(k)
		ta.Set(Pk, value, setThrowTypeThrow)
		k++
	}

	co.value = ta.ToValue()
	return
}

func typedArrayFilter(agent *Agent, this Value, callback Value, thisArg Value) Value {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if !IsCallable(callback) {
		return agent.ThrowException(TypeError, "is not callable")
	}
	kept := make([]Value, 0)
	captured := JSInt(0)
	k := JSInt(0)
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		kValue := ta.Get(Pk)
		selected := ReturnAssertNormal(
			callback.Call(agent, thisArg, []Value{kValue, k.ToValue(), ta.ToValue()}),
		)
		if selected.ToBoolean() {
			kept = append(kept, kValue)
			captured++
		}
		k++
	}

	A := TypedArraySpeciesCreate(agent, ta, []Value{captured.ToValue()})
	for i, value := range kept {
		Pk := NewIntegerIndexPropertyKey(JSInt(i))
		A.Set(Pk, value, setThrowTypeThrow)
	}

	return A.ToValue()
}

func typedArrayForEach(agent *Agent, this Value, callback Value, thisArg Value) Value {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if !IsCallable(callback) {
		return agent.ThrowException(TypeError, "is not callable")
	}
	k := JSInt(0)
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		kValue := ta.Get(Pk)
		callback.Call(agent, thisArg, []Value{kValue, k.ToValue(), ta.ToValue()})
		k++
	}
	return UndefinedValue
}

func typedArrayIncludes(agent *Agent, this Value, searchElement, fromIndex Value) (co CompletionValue) {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if length == 0 {
		co.value = FalseValue
		return
	}
	n, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, fromIndex), co)
	if isAbrupt {
		return rt
	}
	if IsUndefinedOrNil(fromIndex) {
		Assert(n == 0)
	}
	if n.IsPositiveInf() {
		co.value = FalseValue
		return
	}
	if n.IsNegInf() {
		n = 0
	}

	var k JSInt
	if n >= 0 {
		k = n
	} else {
		k = (length + n).Max(0)
	}
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		elementK := ta.Get(Pk)
		if SameValueZero(searchElement, elementK) {
			co.value = TrueValue
			return
		}
		k++
	}
	co.value = FalseValue
	return
}

func typedArrayIndexOf(agent *Agent, this Value, searchElement, fromIndex Value) (co CompletionValue) {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if length == 0 {
		co.value = NewNumberValue(-1)
		return
	}
	n, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, fromIndex), co)
	if isAbrupt {
		return rt
	}
	if IsUndefinedOrNil(fromIndex) {
		Assert(n == 0)
	}
	if n.IsPositiveInf() {
		co.value = NewNumberValue(-1)
		return
	}
	if n.IsNegInf() {
		n = 0
	}

	var k JSInt
	if n >= 0 {
		k = n
	} else {
		k = (length + n).Max(0)
	}
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		kPresent := ta.HasProperty(Pk)
		if kPresent {
			elementK := ta.Get(Pk)
			if IsStrictlyEqual(searchElement, elementK) {
				co.value = k.ToValue()
				return
			}
		}
		k++
	}
	co.value = NewNumberValue(-1)
	return
}

func typedArrayJoin(agent *Agent, this Value, separator Value) Value {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if length == 0 {
		return NewStringValue("")
	}
	sep := ","
	if !IsUndefinedOrNil(separator) {
		sep = ToString(agent, separator).Data
	}
	var R string
	k := JSInt(0)
	for k < length {
		if k > 0 {
			R += sep
		}
		Pk := NewIntegerIndexPropertyKey(k)
		element := ta.Get(Pk)
		if !IsUndefinedOrNil(element) {
			R += ToString(agent, element).Data
		}
		k++
	}
	return NewStringValue(R)
}

func typedArrayLastIndexOf(agent *Agent, this Value, searchElement, fromIndex Value) (co CompletionValue) {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if length == 0 {
		co.value = NewNumberValue(-1)
		return
	}
	var n JSInt
	if IsUndefinedOrNil(fromIndex) {
		n = length - 1
	} else {
		_n, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, fromIndex), co)
		if isAbrupt {
			return rt
		}
		n = _n
	}
	var k JSInt
	if n >= 0 {
		k = n.Min(length - 1)
	} else {
		k = length + n
	}
	for k >= 0 {
		Pk := NewIntegerIndexPropertyKey(k)
		kPresent := ta.HasProperty(Pk)
		if kPresent {
			elementK := ta.Get(Pk)
			if IsStrictlyEqual(searchElement, elementK) {
				co.value = k.ToValue()
				return
			}
		}
		k--
	}
	co.value = NewNumberValue(-1)
	return
}

func typedArrayMap(agent *Agent, this Value, callback Value, thisArg Value) Value {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if !IsCallable(callback) {
		return agent.ThrowException(TypeError, "is not callable")
	}
	A := TypedArraySpeciesCreate(agent, ta, []Value{length.ToValue()})
	k := JSInt(0)
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		kValue := ta.Get(Pk)
		mappedValue := ReturnAssertNormal(
			callback.Call(agent, thisArg, []Value{kValue, k.ToValue(), ta.ToValue()}),
		)
		A.Set(Pk, mappedValue, setThrowTypeThrow)
		k++
	}
	return A.ToValue()
}

func typedArrayReduce(agent *Agent, this Value, callback Value, initialValue Value) Value {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if !IsCallable(callback) {
		return agent.ThrowException(TypeError, "is not callable")
	}
	if length == 0 && IsUndefinedOrNil(initialValue) {
		return agent.ThrowException(TypeError, "empty")
	}
	k := JSInt(0)
	var accumulator Value
	if IsUndefinedOrNil(initialValue) {
		Pk := NewIntegerIndexPropertyKey(k)
		accumulator = ta.Get(Pk)
		k++
	} else {
		accumulator = initialValue
	}
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		kValue := ta.Get(Pk)
		accumulator = ReturnAssertNormal(
			callback.Call(agent, UndefinedValue, []Value{accumulator, kValue, k.ToValue(), ta.ToValue()}),
		)
		k++
	}
	return accumulator
}

func typedArrayReduceRight(agent *Agent, this Value, callback Value, initialValue Value) Value {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if !IsCallable(callback) {
		return agent.ThrowException(TypeError, "is not callable")
	}
	if length == 0 && IsUndefinedOrNil(initialValue) {
		return agent.ThrowException(TypeError, "empty")
	}
	k := length - 1
	var accumulator Value
	if IsUndefinedOrNil(initialValue) {
		Pk := NewIntegerIndexPropertyKey(k)
		accumulator = ta.Get(Pk)
		k--
	} else {
		accumulator = initialValue
	}
	for k >= 0 {
		Pk := NewIntegerIndexPropertyKey(k)
		kValue := ta.Get(Pk)
		accumulator = ReturnAssertNormal(
			callback.Call(agent, UndefinedValue, []Value{accumulator, kValue, k.ToValue(), ta.ToValue()}),
		)
		k--
	}
	return accumulator
}

func typedArraySet(agent *Agent, this Value, source, offset Value) (co CompletionValue) {
	target := RequireInternalSlot[*TypedArrayObject](this)
	var targetOffset JSInt
	if !IsUndefinedOrNil(offset) {
		var isAbrupt bool
		var rt CompletionValue
		targetOffset, isAbrupt, rt = ReturnIfAbrupt(ToIntegerOrInfinity(agent, offset), co)
		if isAbrupt {
			return rt
		}
	}
	if targetOffset < 0 {
		return co.ThrowError(agent, RangeError, "negative offset")
	}
	var sourceIsTypedArray bool
	if s, ok := source.GetObject(); ok {
		if ta, ok := s.Ref().(*TypedArrayObject); ok {
			if _, isAbrupt, rt := ReturnIfAbrupt(SetTypedArrayFromTypedArray(agent, target, targetOffset, ta), co); isAbrupt {
				return rt
			}
			sourceIsTypedArray = true
		}
	}
	if !sourceIsTypedArray {
		if _, isAbrupt, rt := ReturnIfAbrupt(SetTypedArrayFromArrayLike(agent, target, targetOffset, source), co); isAbrupt {
			return rt
		}
	}

	co.value = UndefinedValue
	return
}

func typedArraySlice(agent *Agent, this Value, start, end Value) (co CompletionValue) {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray

	srcArrayLength := TypedArrayLength(taRecord)
	relativeStart, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, start), co)
	if isAbrupt {
		return rt
	}
	var startIndex JSInt
	if relativeStart.IsNegInf() {
		startIndex = 0
	} else if relativeStart < 0 {
		startIndex = (srcArrayLength + relativeStart).Max(0)
	} else {
		startIndex = relativeStart.Min(srcArrayLength)
	}
	var relativeEnd JSInt
	if IsUndefinedOrNil(end) {
		relativeEnd = srcArrayLength
	} else {
		_relativeEnd, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, end), co)
		if isAbrupt {
			return rt
		}
		relativeEnd = _relativeEnd
	}
	var endIndex JSInt
	if relativeEnd.IsNegInf() {
		endIndex = 0
	} else if relativeEnd < 0 {
		endIndex = (srcArrayLength + relativeEnd).Max(0)
	} else {
		endIndex = relativeEnd.Min(srcArrayLength)
	}

	countBytes := (endIndex - startIndex).Max(0)

	A := TypedArraySpeciesCreate(agent, ta, []Value{countBytes.ToValue()})
	if countBytes > 0 {
		taRecord = MakeTypedArrayWithBufferWitnessRecord(ta, SeqCst)
		if IsTypedArrayOutOfBounds(taRecord) {
			return co.ThrowError(agent, RangeError, "out of bounds")
		}

		endIndex = endIndex.Min(TypedArrayLength(taRecord))
		countBytes = (endIndex - startIndex).Max(0)
		srcType := ta.TypedArrayName
		targetType := A.TypedArrayName
		if srcType == targetType {
			srcBuffer := ta.ViewedArrayBuffer
			targetBuffer := A.ViewedArrayBuffer
			elementSize := TypedArrayElementSize(ta)
			srcByteOffset := ta.ByteOffset
			srcByteIndex := startIndex*elementSize + srcByteOffset
			targetByteIndex := A.ByteOffset
			CopyDataBlockBytes(
				targetBuffer.Data(),
				targetByteIndex,
				srcBuffer.Data(),
				srcByteIndex,
				countBytes*elementSize,
			)
		} else {
			n := JSInt(0)
			k := startIndex
			for k < endIndex {
				Pk := NewIntegerIndexPropertyKey(k)
				kValue := ta.Get(Pk)
				A.Set(NewIntegerIndexPropertyKey(n), kValue, setThrowTypeThrow)
				k++
				n++
			}
		}
	}
	co.value = A.ToValue()
	return
}

func typedArraySome(agent *Agent, this Value, callback Value, thisArg Value) Value {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	if !IsCallable(callback) {
		return agent.ThrowException(TypeError, "is not callable")
	}
	if length == 0 {
		return FalseValue
	}
	k := JSInt(0)
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		kValue := ta.Get(Pk)
		testResult := ReturnAssertNormal(
			callback.Call(agent, thisArg, []Value{kValue, k.ToValue(), ta.ToValue()}),
		)
		if testResult.ToBoolean() {
			return TrueValue
		}
		k++
	}
	return FalseValue
}

func typedArraySort(agent *Agent, this Value, compareFn Value) Value {
	if !IsUndefinedOrNil(compareFn) && !IsCallable(compareFn) {
		return agent.ThrowException(TypeError, "is not callable")
	}
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)

	// compareFn is optional: with no comparator the elements use their default
	// numeric ordering, and a nil ObjectType must not be asserted to an object.
	var compareObject ObjectType
	if !IsUndefinedOrNil(compareFn) {
		compareObject = MustGetObject(compareFn)
	}
	sortCompare := SortCompare{
		impl:      CompareTypedArrayElements,
		compareFn: compareObject,
	}
	sortedList := SortIndexedProperties(agent, ta, length, sortCompare, sortHolesTypeReadThroughHoles)

	j := JSInt(0)
	for j < length {
		Pk := NewIntegerIndexPropertyKey(j)
		ta.Set(Pk, sortedList[j], setThrowTypeThrow)
		j++
	}
	return ta.ToValue()
}

func typedArrayToSorted(agent *Agent, this Value, compareFn Value) Value {
	if !IsUndefinedOrNil(compareFn) && !IsCallable(compareFn) {
		return agent.ThrowException(TypeError, "is not callable")
	}
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)

	var compareObject ObjectType
	if !IsUndefinedOrNil(compareFn) {
		compareObject = MustGetObject(compareFn)
	}
	sortCompare := SortCompare{
		impl:      CompareTypedArrayElements,
		compareFn: compareObject,
	}
	sortedList := SortIndexedProperties(agent, ta, length, sortCompare, sortHolesTypeReadThroughHoles)

	A := TypedArrayCreateSameType(agent, ta, []Value{length.ToValue()})
	for j, value := range sortedList {
		Pk := NewIntegerIndexPropertyKey(JSInt(j))
		A.Set(Pk, value, setThrowTypeThrow)
	}

	return A.ToValue()
}

func typedArraySubarray(agent *Agent, this Value, begin, end Value) (co CompletionValue) {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	buffer := ta.ViewedArrayBuffer
	srcRecord := MakeTypedArrayWithBufferWitnessRecord(ta, SeqCst)
	var srcLength JSInt
	if IsTypedArrayOutOfBounds(srcRecord) {
		srcLength = 0
	} else {
		srcLength = TypedArrayLength(srcRecord)
	}
	relativeStart, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, begin), co)
	if isAbrupt {
		return rt
	}
	var startIndex JSInt
	if relativeStart.IsNegInf() {
		startIndex = 0
	} else if relativeStart < 0 {
		startIndex = (srcLength + relativeStart).Max(0)
	} else {
		startIndex = relativeStart.Min(srcLength)
	}

	elementSize := TypedArrayElementSize(ta)
	srcByteOffset := ta.ByteOffset
	beginByteOffset := startIndex*elementSize + srcByteOffset
	var argumentsList []Value
	if ta.ArrayLength.Auto && IsUndefinedOrNil(end) {
		argumentsList = []Value{buffer.ToValue(), beginByteOffset.ToValue()}
	} else {
		var relativeEnd JSInt
		if IsUndefinedOrNil(end) {
			relativeEnd = srcLength
		} else {
			_relativeEnd, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, end), co)
			if isAbrupt {
				return rt
			}
			relativeEnd = _relativeEnd
		}
		var endIndex JSInt
		if relativeEnd.IsNegInf() {
			endIndex = 0
		} else if relativeEnd < 0 {
			endIndex = (srcLength + relativeEnd).Max(0)
		} else {
			endIndex = relativeEnd.Min(srcLength)
		}

		newLength := (endIndex - startIndex).Max(0)
		argumentsList = []Value{buffer.ToValue(), beginByteOffset.ToValue(), newLength.ToValue()}
	}
	return TypedArraySpeciesCreate(agent, ta, argumentsList).ToValue().ToCompletion()
}

func typedArrayWith(agent *Agent, this Value, index, value Value) (co CompletionValue) {
	O := this
	taRecord := ValidateTypedArray(agent, O, SeqCst)
	ta := taRecord.TypedArray
	length := TypedArrayLength(taRecord)
	relativeIndex, isAbrupt, rt := ReturnIfAbrupt(ToIntegerOrInfinity(agent, index), co)
	if isAbrupt {
		return rt
	}
	var actualIndex JSInt
	if relativeIndex >= 0 {
		actualIndex = relativeIndex
	} else {
		actualIndex = length + relativeIndex
	}

	var numericValue Value
	if ta.ContentType == TypedArrayContentTypeBigInt {
		n, isAbrupt, rt := ReturnIfAbrupt(ToBigInt(agent, value), co)
		if isAbrupt {
			return rt
		}
		numericValue = n
	} else {
		n, isAbrupt, rt := ReturnIfAbrupt(value.ToNumber(agent), co)
		if isAbrupt {
			return rt
		}
		numericValue = n
	}
	if !ta.IsValidIntegerIndex(agent, actualIndex) {
		return co.ThrowError(agent, RangeError, "invalid index")
	}
	A := TypedArrayCreateSameType(agent, ta, []Value{length.ToValue()})
	k := JSInt(0)
	for k < length {
		Pk := NewIntegerIndexPropertyKey(k)
		if k == actualIndex {
			A.Set(Pk, numericValue, setThrowTypeThrow)
		} else {
			A.Set(Pk, ta.Get(Pk), setThrowTypeThrow)
		}
		k++
	}
	co.value = A.ToValue()
	return
}
