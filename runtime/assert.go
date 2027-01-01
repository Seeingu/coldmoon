package runtime

import (
	"github.com/Seeingu/coldmoon/coldmoon"
)

func defineAssert(realm *coldmoon.Realm) {
	object := realm.GlobalObject

	// failure converts an assertion failure into a Value panic carrying an
	// Error object. The builtin boundary converts it to a normal JS throw, so
	// try/catch can observe it; a bare string panic would crash the host.
	failure := func(txt string) coldmoon.Value {
		errorObject := realm.Intrinsics.ErrorConstructor.Construct(
			[]coldmoon.Value{coldmoon.NewStringValue(txt)},
			nil,
		).Data()
		return errorObject.ToValue()
	}
	var assert coldmoon.BehaviorFn = func(thisArgument coldmoon.Value, argumentsList []coldmoon.Value, newTarget coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
		if len(argumentsList) == 0 || argumentsList[0] == nil {
			panic(realm.Agent.ThrowException(coldmoon.TypeError, "assert: no arguments"))
		}
		equality := argumentsList[0]
		if equality.ToBoolean() {
			return coldmoon.UndefinedValue
		}
		txt := "assertion failed"
		if len(argumentsList) <= 1 || argumentsList[1] == nil {
			panic(failure(txt))
		}
		panic(failure(txt + ": " + argumentsList[1].String()))
	}

	var assertEqual coldmoon.BehaviorFn = func(thisArgument coldmoon.Value, argumentsList []coldmoon.Value, newTarget coldmoon.ObjectType) coldmoon.CompletionConvertable[coldmoon.Value] {
		inv := coldmoon.BuiltinInvocation{Arguments: argumentsList}
		a := inv.Argument(0)
		b := inv.Argument(1)
		equality := coldmoon.IsStrictlyEqual(a, b)
		if equality {
			return coldmoon.UndefinedValue
		}
		txt := "assertion failed: a is " + a.String() + ", b is " + b.String()
		if len(argumentsList) <= 2 || argumentsList[2] == nil {
			panic(failure(txt))
		}
		panic(failure(txt + "\nmsg: " + argumentsList[2].String()))
	}
	coldmoon.DefineBuiltinFunction(realm, coldmoon.CMString("assert"), object, assert, 1)
	coldmoon.DefineBuiltinFunction(realm, coldmoon.CMString("assertEqual"), object, assertEqual, 2)
}
