package coldmoon

import "weak"

const weakSweepThreshold = 64

func isRegisteredSymbol(agent *Agent, sym *SymbolValue) bool {
	for _, registered := range agent.GlobalSymbolRegistry {
		if registered == sym {
			return true
		}
	}
	return false
}

// canBeHeldWeakly implements ECMA-262 CanBeHeldWeakly: objects and
// non-registered symbols can be stored in WeakMap, WeakSet, and WeakRef.
func canBeHeldWeakly(agent *Agent, v Value) (*Object, *SymbolValue, bool) {
	if obj, ok := v.GetObject(); ok {
		return obj.baseObject(), nil, true
	}
	if sym, ok := v.(*SymbolValue); ok && !isRegisteredSymbol(agent, sym) {
		return nil, sym, true
	}
	return nil, nil, false
}

// MARK: - WeakMap

type WeakMapObject struct {
	*Object
	objects map[weak.Pointer[Object]]Value
	symbols map[weak.Pointer[SymbolValue]]Value
}

func (wm *WeakMapObject) sweepDead() {
	for k := range wm.objects {
		if k.Value() == nil {
			delete(wm.objects, k)
		}
	}
	for k := range wm.symbols {
		if k.Value() == nil {
			delete(wm.symbols, k)
		}
	}
}

func NewWeakMapConstructor(realm *Realm) ObjectType {
	agent := realm.Agent
	behavior := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		if newTarget == nil {
			return co.ThrowTypeError(agent, "Constructor WeakMap requires 'new'")
		}
		o := OrdinaryCreateFromConstructor(agent, newTarget, "%WeakMap.prototype%", nil)
		wm := &WeakMapObject{
			Object:  o,
			objects: make(map[weak.Pointer[Object]]Value),
			symbols: make(map[weak.Pointer[SymbolValue]]Value),
		}
		wm.ref = wm

		iterable := argumentAt(arguments, 0)
		if iterable == UndefinedValue || iterable == NullValue {
			return wm.ToValue()
		}
		adderVal, isAbrupt, rt := ReturnIfAbrupt(wm.GetCompletion(NewStringPropertyKey("set")), co)
		if isAbrupt {
			return rt
		}
		if !IsCallable(adderVal) {
			return co.ThrowTypeError(agent, "WeakMap set is not callable")
		}
		_, isAbrupt, rt = ReturnIfAbrupt(AddEntriesFromIterable(agent, wm, iterable, MustGetObject(adderVal)), co)
		if isAbrupt {
			return rt
		}
		return wm.ToValue()
	}
	object := CreateBuiltinFunction(agent, behavior, 0, CMString("WeakMap"), builtinFunctionArgs{
		realm:         realm,
		isConstructor: true,
		prototype:     realm.Intrinsics.FunctionPrototype,
	})
	BindPrototypeAndConstructor(realm.Intrinsics.WeakMapPrototype, object)
	return object
}

func requireWeakMapReceiver(agent *Agent, this Value) (*WeakMapObject, bool, CompletionValue) {
	var co CompletionValue
	obj, ok := this.GetObject()
	if !ok {
		return nil, false, co.ThrowTypeError(agent, "WeakMap method called on incompatible receiver")
	}
	wm, ok := obj.Ref().(*WeakMapObject)
	if !ok {
		return nil, false, co.ThrowTypeError(agent, "WeakMap method called on incompatible receiver")
	}
	return wm, true, co
}

func NewWeakMapPrototype(realm *Realm) ObjectType {
	agent := realm.Agent
	object := NewObject(agent, realm.Intrinsics.ObjectPrototype, "WeakMapPrototype")

	getFn := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		wm, ok, errCo := requireWeakMapReceiver(agent, this)
		if !ok {
			return errCo
		}
		key := argumentAt(arguments, 0)
		objKey, symKey, weakOK := canBeHeldWeakly(agent, key)
		if !weakOK {
			return UndefinedValue
		}
		if objKey != nil {
			if val, found := wm.objects[weak.Make(objKey)]; found {
				return val
			}
			return UndefinedValue
		}
		if val, found := wm.symbols[weak.Make(symKey)]; found {
			return val
		}
		return UndefinedValue
	}

	hasFn := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		wm, ok, errCo := requireWeakMapReceiver(agent, this)
		if !ok {
			return errCo
		}
		key := argumentAt(arguments, 0)
		objKey, symKey, weakOK := canBeHeldWeakly(agent, key)
		if !weakOK {
			return FalseValue
		}
		if objKey != nil {
			_, found := wm.objects[weak.Make(objKey)]
			return NewBooleanValue(found)
		}
		_, found := wm.symbols[weak.Make(symKey)]
		return NewBooleanValue(found)
	}

	deleteFn := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		wm, ok, errCo := requireWeakMapReceiver(agent, this)
		if !ok {
			return errCo
		}
		key := argumentAt(arguments, 0)
		objKey, symKey, weakOK := canBeHeldWeakly(agent, key)
		if !weakOK {
			return FalseValue
		}
		if objKey != nil {
			wp := weak.Make(objKey)
			_, found := wm.objects[wp]
			if found {
				delete(wm.objects, wp)
			}
			return NewBooleanValue(found)
		}
		wp := weak.Make(symKey)
		_, found := wm.symbols[wp]
		if found {
			delete(wm.symbols, wp)
		}
		return NewBooleanValue(found)
	}

	setFn := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		wm, ok, errCo := requireWeakMapReceiver(agent, this)
		if !ok {
			return errCo
		}
		key := argumentAt(arguments, 0)
		val := argumentAt(arguments, 1)
		objKey, symKey, weakOK := canBeHeldWeakly(agent, key)
		if !weakOK {
			var co CompletionValue
			return co.ThrowTypeError(agent, "Invalid value used as weak map key")
		}
		if len(wm.objects)+len(wm.symbols) >= weakSweepThreshold {
			wm.sweepDead()
		}
		if objKey != nil {
			wm.objects[weak.Make(objKey)] = val
		} else {
			wm.symbols[weak.Make(symKey)] = val
		}
		return wm.ToValue()
	}

	object.defineBuiltinFunction(realm, CMString("get"), getFn, 1)
	object.defineBuiltinFunction(realm, CMString("has"), hasFn, 1)
	object.defineBuiltinFunction(realm, CMString("delete"), deleteFn, 1)
	object.defineBuiltinFunction(realm, CMString("set"), setFn, 2)
	object.defineToStringTag("WeakMap")
	return object
}

// MARK: - WeakSet

type WeakSetObject struct {
	*Object
	objects map[weak.Pointer[Object]]struct{}
	symbols map[weak.Pointer[SymbolValue]]struct{}
}

func (ws *WeakSetObject) sweepDead() {
	for k := range ws.objects {
		if k.Value() == nil {
			delete(ws.objects, k)
		}
	}
	for k := range ws.symbols {
		if k.Value() == nil {
			delete(ws.symbols, k)
		}
	}
}

func NewWeakSetConstructor(realm *Realm) ObjectType {
	agent := realm.Agent
	behavior := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		if newTarget == nil {
			return co.ThrowTypeError(agent, "Constructor WeakSet requires 'new'")
		}
		o := OrdinaryCreateFromConstructor(agent, newTarget, "%WeakSet.prototype%", nil)
		ws := &WeakSetObject{
			Object:  o,
			objects: make(map[weak.Pointer[Object]]struct{}),
			symbols: make(map[weak.Pointer[SymbolValue]]struct{}),
		}
		ws.ref = ws

		iterable := argumentAt(arguments, 0)
		if iterable == UndefinedValue || iterable == NullValue {
			return ws.ToValue()
		}
		adderVal, isAbrupt, rt := ReturnIfAbrupt(ws.GetCompletion(NewStringPropertyKey("add")), co)
		if isAbrupt {
			return rt
		}
		if !IsCallable(adderVal) {
			return co.ThrowTypeError(agent, "WeakSet add is not callable")
		}
		adder := MustGetObject(adderVal)
		iteratorRecord, isAbrupt, rt := ReturnIfAbrupt(GetIterator(agent, iterable, IteratorKindSync), co)
		if isAbrupt {
			return rt
		}
		for {
			next, done := iteratorRecord.IteratorStepValue()
			if next.IsAbrupt() {
				return next
			}
			if done {
				return ws.ToValue()
			}
			status := adder.Call(ws.ToValue(), []Value{next.Data()})
			if status.IsAbrupt() {
				return iteratorRecord.IteratorClose(status)
			}
		}
	}
	object := CreateBuiltinFunction(agent, behavior, 0, CMString("WeakSet"), builtinFunctionArgs{
		realm:         realm,
		isConstructor: true,
		prototype:     realm.Intrinsics.FunctionPrototype,
	})
	BindPrototypeAndConstructor(realm.Intrinsics.WeakSetPrototype, object)
	return object
}

func requireWeakSetReceiver(agent *Agent, this Value) (*WeakSetObject, bool, CompletionValue) {
	var co CompletionValue
	obj, ok := this.GetObject()
	if !ok {
		return nil, false, co.ThrowTypeError(agent, "WeakSet method called on incompatible receiver")
	}
	ws, ok := obj.Ref().(*WeakSetObject)
	if !ok {
		return nil, false, co.ThrowTypeError(agent, "WeakSet method called on incompatible receiver")
	}
	return ws, true, co
}

func NewWeakSetPrototype(realm *Realm) ObjectType {
	agent := realm.Agent
	object := NewObject(agent, realm.Intrinsics.ObjectPrototype, "WeakSetPrototype")

	addFn := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		ws, ok, errCo := requireWeakSetReceiver(agent, this)
		if !ok {
			return errCo
		}
		val := argumentAt(arguments, 0)
		objKey, symKey, weakOK := canBeHeldWeakly(agent, val)
		if !weakOK {
			var co CompletionValue
			return co.ThrowTypeError(agent, "Invalid value used in weak set")
		}
		if len(ws.objects)+len(ws.symbols) >= weakSweepThreshold {
			ws.sweepDead()
		}
		if objKey != nil {
			ws.objects[weak.Make(objKey)] = struct{}{}
		} else {
			ws.symbols[weak.Make(symKey)] = struct{}{}
		}
		return ws.ToValue()
	}

	hasFn := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		ws, ok, errCo := requireWeakSetReceiver(agent, this)
		if !ok {
			return errCo
		}
		val := argumentAt(arguments, 0)
		objKey, symKey, weakOK := canBeHeldWeakly(agent, val)
		if !weakOK {
			return FalseValue
		}
		if objKey != nil {
			_, found := ws.objects[weak.Make(objKey)]
			return NewBooleanValue(found)
		}
		_, found := ws.symbols[weak.Make(symKey)]
		return NewBooleanValue(found)
	}

	deleteFn := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		ws, ok, errCo := requireWeakSetReceiver(agent, this)
		if !ok {
			return errCo
		}
		val := argumentAt(arguments, 0)
		objKey, symKey, weakOK := canBeHeldWeakly(agent, val)
		if !weakOK {
			return FalseValue
		}
		if objKey != nil {
			wp := weak.Make(objKey)
			_, found := ws.objects[wp]
			if found {
				delete(ws.objects, wp)
			}
			return NewBooleanValue(found)
		}
		wp := weak.Make(symKey)
		_, found := ws.symbols[wp]
		if found {
			delete(ws.symbols, wp)
		}
		return NewBooleanValue(found)
	}

	object.defineBuiltinFunction(realm, CMString("add"), addFn, 1)
	object.defineBuiltinFunction(realm, CMString("has"), hasFn, 1)
	object.defineBuiltinFunction(realm, CMString("delete"), deleteFn, 1)
	object.defineToStringTag("WeakSet")
	return object
}

// MARK: - WeakRef

type WeakRefObject struct {
	*Object
	targetObj weak.Pointer[Object]
	targetSym weak.Pointer[SymbolValue]
	isSym     bool
}

func NewWeakRefConstructor(realm *Realm) ObjectType {
	agent := realm.Agent
	behavior := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		if newTarget == nil {
			return co.ThrowTypeError(agent, "Constructor WeakRef requires 'new'")
		}
		target := argumentAt(arguments, 0)
		objTarget, symTarget, weakOK := canBeHeldWeakly(agent, target)
		if !weakOK {
			return co.ThrowTypeError(agent, "WeakRef target must be an object or non-registered symbol")
		}
		o := OrdinaryCreateFromConstructor(agent, newTarget, "%WeakRef.prototype%", nil)
		wr := &WeakRefObject{Object: o}
		if objTarget != nil {
			wr.targetObj = weak.Make(objTarget)
		} else {
			wr.targetSym = weak.Make(symTarget)
			wr.isSym = true
		}
		wr.ref = wr
		return wr.ToValue()
	}
	object := CreateBuiltinFunction(agent, behavior, 1, CMString("WeakRef"), builtinFunctionArgs{
		realm:         realm,
		isConstructor: true,
		prototype:     realm.Intrinsics.FunctionPrototype,
	})
	BindPrototypeAndConstructor(realm.Intrinsics.WeakRefPrototype, object)
	return object
}

func NewWeakRefPrototype(realm *Realm) ObjectType {
	agent := realm.Agent
	object := NewObject(agent, realm.Intrinsics.ObjectPrototype, "WeakRefPrototype")

	derefFn := func(this Value, arguments []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		obj, ok := this.GetObject()
		if !ok {
			return co.ThrowTypeError(agent, "WeakRef.prototype.deref requires a WeakRef receiver")
		}
		wr, ok := obj.Ref().(*WeakRefObject)
		if !ok {
			return co.ThrowTypeError(agent, "WeakRef.prototype.deref requires a WeakRef receiver")
		}
		if wr.isSym {
			sym := wr.targetSym.Value()
			if sym == nil {
				return UndefinedValue
			}
			return sym
		}
		target := wr.targetObj.Value()
		if target == nil {
			return UndefinedValue
		}
		return target.Ref().ToValue()
	}

	object.defineBuiltinFunction(realm, CMString("deref"), derefFn, 0)
	object.defineToStringTag("WeakRef")
	return object
}
