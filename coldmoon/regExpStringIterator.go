package coldmoon

type RegExpStringIteratorObject struct {
	*Object
	RegExp      *RegExpObject
	string      string
	Global      bool
	FullUnicode bool
	Completed   bool
}

// 22.2.9.1
func CreateRegExpStringIterator(agent *Agent, R *RegExpObject, S string, global bool, fullUnicode bool) ObjectType {
	realm := agent.CurrentRealm()

	it := &RegExpStringIteratorObject{
		Object:      NewObject(agent, realm.Intrinsics.RegExpStringIteratorPrototype, "RegExpStringIterator"),
		RegExp:      R,
		string:      S,
		Global:      global,
		FullUnicode: fullUnicode,
	}
	it.ref = it
	return it
}

func NewRegExpStringIteratorPrototype(realm *Realm) ObjectType {
	agent := realm.Agent
	object := NewObject(agent, realm.Intrinsics.IteratorPrototype, "RegExpStringIteratorPrototype")
	var next BehaviorFn = func(thisValue Value, argumentsList []Value, _newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		obj, ok := thisValue.GetObject()
		if !ok {
			return co.ThrowTypeError(agent, "RegExpStringIterator.prototype.next requires a RegExp String Iterator")
		}
		iterator, ok := obj.Ref().(*RegExpStringIteratorObject)
		if !ok {
			return co.ThrowTypeError(agent, "RegExpStringIterator.prototype.next requires a RegExp String Iterator")
		}
		if iterator.Completed {
			return (CreateIterResultObject(agent, UndefinedValue, true)).ToValue()
		}

		matchVal, isAbrupt, rt := ReturnIfAbrupt(RegExpExec(agent, iterator.RegExp, iterator.string), co)
		if isAbrupt {
			return rt
		}
		if matchVal == NullValue {
			iterator.Completed = true
			return (CreateIterResultObject(agent, UndefinedValue, true)).ToValue()
		}
		if !iterator.Global {
			iterator.Completed = true
			return (CreateIterResultObject(agent, matchVal, false)).ToValue()
		}

		matchStr := ToString(agent, MustGetObject(matchVal).Get(NewStringPropertyKey("0")))
		if matchStr.Data == "" {
			thisIndex, isAbrupt, rt := ReturnIfAbrupt(ToLength(agent, iterator.RegExp.Get(NewStringPropertyKey("lastIndex"))), co)
			if isAbrupt {
				return rt
			}
			nextIndex := AdvanceStringIndex(iterator.string, thisIndex, iterator.FullUnicode)
			if _, isAbrupt, rt := ReturnIfAbrupt(iterator.RegExp.Set(NewStringPropertyKey("lastIndex"), NewNumberValue(nextIndex.ToNumber()), setThrowTypeThrow), co); isAbrupt {
				return rt
			}
		}
		return (CreateIterResultObject(agent, matchVal, false)).ToValue()
	}
	object.defineBuiltinFunction(realm, CMString("next"), next, 0)
	object.defineToStringTag("RegExp String Iterator")
	return object
}
