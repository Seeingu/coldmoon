package coldmoon

import (
	"cmp"
	"sync"
)

var initConstantsOnce sync.Once

// DefineBuiltinFunction installs a host-provided built-in function using the
// same descriptor attributes as engine intrinsics. This exported adapter is
// intentionally kept for host packages such as runtime; code inside coldmoon
// should call Object.defineBuiltinFunction directly.
func DefineBuiltinFunction(
	realm *Realm,
	name PropertyConvertable,
	object ObjectType,
	fn BehaviorFn,
	length JSInt,
) {
	object.Ref().defineBuiltinFunction(realm, name, fn, length)
}

// NewBuiltinFunction constructs a standalone host-provided built-in function
// bound to realm without attaching it to an object.
func NewBuiltinFunction(realm *Realm, name string, length JSInt, behavior BehaviorFn) *BuiltinFunction {
	return CreateBuiltinFunction(realm.Agent, behavior, length, CMString(name), builtinFunctionArgs{
		realm: realm,
	})
}

// NewBuiltinConstructor constructs a standalone host-provided built-in
// constructor bound to realm.
func NewBuiltinConstructor(realm *Realm, name string, length JSInt, behavior BehaviorFn) *BuiltinFunction {
	return CreateBuiltinFunction(realm.Agent, behavior, length, CMString(name), builtinFunctionArgs{
		realm:         realm,
		isConstructor: true,
	})
}

func clamp[T cmp.Ordered](value, minVal, maxVal T) T {
	if value < minVal {
		return minVal
	}
	if value > maxVal {
		return maxVal
	}
	return value
}

func IsUndefinedOrNil(v Value) bool {
	return v == nil || v == UndefinedValue
}

func IsUndefinedOrNull(v Value) bool {
	return IsUndefinedOrNil(v) || v == NullValue
}

// BindPrototypeAndConstructor set proto as the prototype of constructor
// and constructor as the constructor of proto
func BindPrototypeAndConstructor(proto ObjectType, constructor ObjectType) {
	constructor.defineBuiltinProperty(CMString("prototype"),
		&PropertyDescriptor{
			Value:        proto.ToValue(),
			Writable:     false,
			Enumerable:   false,
			Configurable: false,
		})
	proto.defineBuiltinProperty(CMString("constructor"), constructor.ToValue().ToBuiltinPropertyDescriptor())
}

func init() {
	InitializeConstants()
}

// InitializeConstants initializes static constants
func InitializeConstants() {
	initConstantsOnce.Do(func() {
		FalseValue.Value = NewBaseValue(FalseValue)
		TrueValue.Value = NewBaseValue(TrueValue)
		UndefinedValue.Value = NewBaseValue(UndefinedValue)
		NullValue.Value = NewBaseValue(NullValue)
	})
}
