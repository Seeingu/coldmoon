package coldmoon

import (
	"github.com/Seeingu/coldmoon/pkg"
)

// ByteLength Enum
type ByteLength struct {
	Auto  bool
	Value JSInt
}

func NewByteLength(v JSInt) *ByteLength {
	return &ByteLength{
		Value: v,
	}
}

func (b *ByteLength) toAuto() {
	b.Auto = true
	b.Value = 0
}

type DataView struct {
	*Object
	// [[ViewedArrayBuffer]]
	ViewedArrayBuffer *ArrayBufferLike
	// [[ByteLength]]
	ByteLength *ByteLength
	// [[ByteOffset]]
	ByteOffset JSInt
}

func NewDataViewConstructor(realm *Realm) ObjectType {
	agent := realm.Agent
	behavior := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		bufferValue := argumentAt(args, 0)
		byteOffset := pkg.SliceSafeGet(args, 1)
		byteLength := pkg.SliceSafeGet(args, 2)
		if newTarget == nil {
			return co.ThrowTypeError(agent, "DataView constructor must be called with new")
		}

		buffer := RequireInternalSlot[*ArrayBufferLike](bufferValue)
		offset, isAbrupt, rt := ReturnIfAbrupt(ToIndex(agent, byteOffset), co)
		if isAbrupt {
			return rt
		}
		if IsDetachedBuffer(buffer) {
			return co.ThrowTypeError(agent, "DataView buffer is detached")
		}
		bufferByteLength := ArrayBufferByteLength(buffer, SeqCst)
		if offset > bufferByteLength {
			return co.ThrowError(agent, RangeError, "DataView offset is out of bounds")
		}
		bufferIsFixedLength := IsFixedLengthArrayBuffer(buffer)
		// ES2024 25.3.1.1 steps 7-8: without an explicit byteLength a fixed-length
		// buffer gets the auto view length, a resizable buffer gets the current
		// remainder; with one, the value is indexed and bounds-checked against the
		// whole buffer (not only fixed-length buffers). The old code shadowed the
		// ToIndex result with := and discarded it.
		var viewByteLength *ByteLength
		if byteLength == nil {
			if bufferIsFixedLength {
				viewByteLength = &ByteLength{Auto: true}
			} else {
				viewByteLength = NewByteLength(bufferByteLength - offset)
			}
		} else {
			byteLengthIndex, isAbrupt, rt := ReturnIfAbrupt(ToIndex(agent, byteLength), co)
			if isAbrupt {
				return rt
			}
			if byteLengthIndex > bufferByteLength-offset {
				return co.ThrowError(agent, RangeError, "DataView byteLength is out of bounds")
			}
			viewByteLength = NewByteLength(byteLengthIndex)
		}

		o := OrdinaryCreateFromConstructor(agent, newTarget, "%DataView.prototype%", []string{})
		dataView := &DataView{
			Object: o,
		}
		// The exotic object must point its ref back at itself; otherwise slot
		// lookups such as RequireInternalSlot[*DataView] cannot identify it.
		dataView.ref = dataView
		// OrdinaryCreateFromConstructor may run user code through a custom
		// newTarget, so the buffer invariants are revalidated (spec steps 10-12).
		if IsDetachedBuffer(buffer) {
			return co.ThrowTypeError(agent, "DataView buffer is detached")
		}
		bufferByteLength = ArrayBufferByteLength(buffer, SeqCst)
		if offset > bufferByteLength {
			return co.ThrowError(agent, RangeError, "DataView offset is out of bounds")
		}

		dataView.ViewedArrayBuffer = buffer
		dataView.ByteLength = viewByteLength
		dataView.ByteOffset = offset
		return (dataView).ToValue()
	}
	object := CreateBuiltinFunction(agent, behavior, 1, CMString("DataView"), builtinFunctionArgs{
		realm:         realm,
		isConstructor: true,
		prototype:     realm.Intrinsics.FunctionPrototype,
	})

	BindPrototypeAndConstructor(realm.Intrinsics.DataViewPrototype, object)

	return object
}

func NewDataViewPrototype(realm *Realm) ObjectType {
	agent := realm.Agent
	object := NewObject(agent, realm.Intrinsics.ObjectPrototype, "DataViewPrototype")

	buffer := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		o := RequireInternalSlot[*DataView](this)
		return o.ViewedArrayBuffer.ToValue()
	}
	object.defineBuiltinAccessor(realm, CMString("buffer"), builtinAccessorParams{
		Getter: buffer,
	})
	byteLength := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		o := RequireInternalSlot[*DataView](this)
		viewRecord := MakeDataViewWithBufferWitnessRecord(o, SeqCst)
		if IsViewOutOfBounds(viewRecord) {
			return co.ThrowRangeError(agent, "DataView is out of bounds")
		}
		size := GetViewByteLength(viewRecord)
		return NewNumberValue(size.ToNumber())
	}
	object.defineBuiltinAccessor(realm, CMString("byteLength"), builtinAccessorParams{
		Getter: byteLength,
	})
	byteOffset := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		o := RequireInternalSlot[*DataView](this)
		viewRecord := MakeDataViewWithBufferWitnessRecord(o, SeqCst)
		if IsViewOutOfBounds(viewRecord) {
			return co.ThrowRangeError(agent, "DataView is out of bounds")
		}
		offset := o.ByteOffset
		return NewNumberValue(offset.ToNumber())
	}
	object.defineBuiltinAccessor(realm, CMString("byteOffset"), builtinAccessorParams{
		Getter: byteOffset,
	})

	getBigInt64 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return GetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), TypedArrayNameBigInt64)
	}
	getBigUint64 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return GetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), TypedArrayNameBigUint64)
	}
	getFloat32 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return GetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), TypedArrayNameFloat32)
	}
	getFloat64 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return GetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), TypedArrayNameFloat64)
	}
	getInt8 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return GetViewValue(agent, this, argumentAt(args, 0), UndefinedValue, TypedArrayNameInt8)
	}
	getInt16 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return GetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), TypedArrayNameInt16)
	}
	getInt32 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return GetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), TypedArrayNameInt32)
	}
	getUint8 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return GetViewValue(agent, this, argumentAt(args, 0), UndefinedValue, TypedArrayNameUint8)
	}
	getUint16 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return GetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), TypedArrayNameUint16)
	}
	getUint32 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return GetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), TypedArrayNameUint32)
	}
	setBigInt64 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return SetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), argumentAt(args, 2), TypedArrayNameBigInt64)
	}
	setBigUint64 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return SetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), argumentAt(args, 2), TypedArrayNameBigUint64)
	}
	setFloat32 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return SetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), argumentAt(args, 2), TypedArrayNameFloat32)
	}
	setFloat64 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return SetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), argumentAt(args, 2), TypedArrayNameFloat64)
	}
	setInt8 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return SetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), UndefinedValue, TypedArrayNameInt8)
	}
	setInt16 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return SetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), argumentAt(args, 2), TypedArrayNameInt16)
	}
	setInt32 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return SetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), argumentAt(args, 2), TypedArrayNameInt32)
	}
	setUint8 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return SetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), UndefinedValue, TypedArrayNameUint8)
	}
	setUint16 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return SetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), argumentAt(args, 2), TypedArrayNameUint16)
	}
	setUint32 := func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return SetViewValue(agent, this, argumentAt(args, 0), argumentAt(args, 1), argumentAt(args, 2), TypedArrayNameUint32)
	}

	object.defineBuiltinFunction(realm, CMString("getBigInt64"), getBigInt64, 2)
	object.defineBuiltinFunction(realm, CMString("getBigUint64"), getBigUint64, 2)
	object.defineBuiltinFunction(realm, CMString("getFloat32"), getFloat32, 2)
	object.defineBuiltinFunction(realm, CMString("getFloat64"), getFloat64, 2)
	object.defineBuiltinFunction(realm, CMString("getInt8"), getInt8, 2)
	object.defineBuiltinFunction(realm, CMString("getInt16"), getInt16, 2)
	object.defineBuiltinFunction(realm, CMString("getInt32"), getInt32, 2)
	object.defineBuiltinFunction(realm, CMString("getUint8"), getUint8, 2)
	object.defineBuiltinFunction(realm, CMString("getUint16"), getUint16, 2)
	object.defineBuiltinFunction(realm, CMString("getUint32"), getUint32, 2)
	object.defineBuiltinFunction(realm, CMString("setBigInt64"), setBigInt64, 3)
	object.defineBuiltinFunction(realm, CMString("setBigUint64"), setBigUint64, 3)
	object.defineBuiltinFunction(realm, CMString("setFloat32"), setFloat32, 3)
	object.defineBuiltinFunction(realm, CMString("setFloat64"), setFloat64, 3)
	object.defineBuiltinFunction(realm, CMString("setInt8"), setInt8, 3)
	object.defineBuiltinFunction(realm, CMString("setInt16"), setInt16, 3)
	object.defineBuiltinFunction(realm, CMString("setInt32"), setInt32, 3)
	object.defineBuiltinFunction(realm, CMString("setUint8"), setUint8, 3)
	object.defineBuiltinFunction(realm, CMString("setUint16"), setUint16, 3)
	object.defineBuiltinFunction(realm, CMString("setUint32"), setUint32, 3)

	object.defineToStringTag("DataView")
	return object
}

// CachedBufferByteLength Enum
type CachedBufferByteLength struct {
	Detached bool
	Value    JSInt
}
type DataViewWithBufferWitnessRecord struct {
	// [[Object]]
	Object *DataView
	// [[CachedBufferByteLength]]
	CachedBufferByteLength *CachedBufferByteLength
}

func MakeDataViewWithBufferWitnessRecord(object *DataView, order MemoryOrder) *DataViewWithBufferWitnessRecord {
	buffer := object.ViewedArrayBuffer
	byteLength := &CachedBufferByteLength{}
	if IsDetachedBuffer(buffer) {
		byteLength.Detached = true
	} else {
		byteLength.Value = ArrayBufferByteLength(buffer, order)
	}
	return &DataViewWithBufferWitnessRecord{
		Object:                 object,
		CachedBufferByteLength: byteLength,
	}
}

func GetViewByteLength(viewRecord *DataViewWithBufferWitnessRecord) JSInt {
	Assert(!IsViewOutOfBounds(viewRecord))

	view := viewRecord.Object
	if !view.ByteLength.Auto {
		return view.ByteLength.Value
	}

	Assert(IsFixedLengthArrayBuffer(view.ViewedArrayBuffer))

	byteOffset := view.ByteOffset
	byteLength := viewRecord.CachedBufferByteLength
	Assert(!byteLength.Detached)
	return byteLength.Value - byteOffset
}

// 25.3.1.5
func GetViewValue(
	agent *Agent,
	viewValue Value,
	requestIndex Value,
	isLittleEndian Value,
	elementType TypedArrayName,
) (co CompletionValue) {
	view := RequireInternalSlot[*DataView](viewValue)
	getIndex, isAbrupt, rt := ReturnIfAbrupt(ToIndex(agent, requestIndex), co)
	if isAbrupt {
		return rt
	}
	littleEndian := !IsUndefinedOrNil(isLittleEndian) && isLittleEndian.ToBoolean()
	viewOffset := view.ByteOffset
	viewRecord := MakeDataViewWithBufferWitnessRecord(view, SeqCst)
	if IsViewOutOfBounds(viewRecord) {
		co.err = agent.ThrowException(RangeError, "DataView is out of bounds")
		return
	}
	viewSize := GetViewByteLength(viewRecord)
	elementSize := getTypedArraySizeFromName(elementType)
	if getIndex+elementSize > viewSize {
		co.err = agent.ThrowException(RangeError, "DataView is out of bounds")
		return
	}
	bufferIndex := getIndex + viewOffset
	block := view.ViewedArrayBuffer.Data()
	var rawBytes []byte
	if IsSharedArrayBuffer(view.ViewedArrayBuffer) {
		rawBytes = GetRawBytesFromSharedBlock(block, bufferIndex, elementSize, false, SeqCst)
	} else {
		rawBytes = block.Slice(bufferIndex, bufferIndex+elementSize)
	}
	raw := RawBytesToNumeric(elementSize, rawBytes, littleEndian)
	co.value = typedArrayValueFromRaw(elementType, raw)
	return
}

// SetViewValue
// spec: 25.3.1.6
func SetViewValue(
	agent *Agent,
	viewValue Value,
	requestIndex Value,
	value Value,
	isLittleEndian Value,
	elementType TypedArrayName,
) (co CompletionValue) {
	view := RequireInternalSlot[*DataView](viewValue)
	setIndex, isAbrupt, rt := ReturnIfAbrupt(ToIndex(agent, requestIndex), co)
	if isAbrupt {
		return rt
	}
	var numValue Value
	if elementType == TypedArrayNameBigInt64 || elementType == TypedArrayNameBigUint64 {
		bi, isAbrupt, rt := ReturnIfAbrupt(ToBigInt(agent, value), co)
		if isAbrupt {
			return rt
		}
		numValue = bi
	} else {
		n, isAbrupt, rt := ReturnIfAbrupt(value.ToNumber(agent), co)
		if isAbrupt {
			return rt
		}
		numValue = n
	}
	littleEndian := !IsUndefinedOrNil(isLittleEndian) && isLittleEndian.ToBoolean()
	viewOffset := view.ByteOffset
	viewRecord := MakeDataViewWithBufferWitnessRecord(view, SeqCst)
	if IsViewOutOfBounds(viewRecord) {
		co.err = agent.ThrowException(RangeError, "DataView is out of bounds")
		return
	}
	viewSize := GetViewByteLength(viewRecord)
	elementSize := getTypedArraySizeFromName(elementType)
	if setIndex+elementSize > viewSize {
		co.err = agent.ThrowException(RangeError, "DataView is out of bounds")
		return
	}
	bufferIndex := setIndex + viewOffset
	rawBytes := NumericToRawBytes(numValue, elementType, littleEndian)
	view.ViewedArrayBuffer.Data().Set(bufferIndex, rawBytes)
	co.value = UndefinedValue
	return
}

func IsViewOutOfBounds(viewRecord *DataViewWithBufferWitnessRecord) bool {
	view := viewRecord.Object
	bufferByteLength := viewRecord.CachedBufferByteLength
	Assert(IsDetachedBuffer(view.ViewedArrayBuffer) == bufferByteLength.Detached)

	byteOffsetStart := view.ByteOffset
	var byteOffsetEnd JSInt
	if view.ByteLength.Auto {
		byteOffsetEnd = bufferByteLength.Value
	} else {
		byteOffsetEnd = view.ByteOffset + view.ByteLength.Value
	}
	if byteOffsetStart > bufferByteLength.Value || byteOffsetEnd > bufferByteLength.Value {
		return true
	}
	return false
}
