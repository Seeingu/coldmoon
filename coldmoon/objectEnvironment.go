package coldmoon

// 9.1.1.2
type ObjectEnvironment struct {
	EnvironmentRecord
	BindingObject ObjectType
	outerEnv      EnvironmentRecord
}

var _ EnvironmentRecord = (*ObjectEnvironment)(nil)

func (o *ObjectEnvironment) OuterEnv() EnvironmentRecord {
	return o.outerEnv
}

// 9.1.1.2.1
func (o *ObjectEnvironment) HasBinding(name string) bool {
	return o.BindingObject.HasProperty(NewStringPropertyKey(name))
}

// 9.1.1.2.2
func (o *ObjectEnvironment) CreateMutableBinding(name string, deletable bool) {
	o.BindingObject.DefinePropertyOrThrow(NewStringPropertyKey(name), &PropertyDescriptor{
		Value:        UndefinedValue,
		Writable:     true,
		Enumerable:   true,
		Configurable: deletable,
	})
}

// 9.1.1.2.4
func (o *ObjectEnvironment) InitializeBinding(name string, value Value) {
	o.SetMutableBinding(o.BindingObject.Agent(), name, value, false)
}

func (o *ObjectEnvironment) setMutableBindingCompletion(agent *Agent, name string, value Value, strict bool) (co CompletionValue) {
	bindingObject := o.BindingObject
	stillExists := bindingObject.HasProperty(NewStringPropertyKey(name))
	if !stillExists && strict {
		return co.ThrowError(agent, ReferenceError, "ReferenceError: assignment to undeclared binding")
	}

	throw := setThrowTypeIgnore
	if strict {
		throw = setThrowTypeThrow
	}
	return bindingObject.Set(NewStringPropertyKey(name), value, throw)
}

// 9.1.1.2.5
func (o *ObjectEnvironment) SetMutableBinding(agent *Agent, name string, value Value, strict bool) {
	co := o.setMutableBindingCompletion(agent, name, value, strict)
	if co.IsAbrupt() {
		panic(co.Error())
	}
}

// 9.1.1.2.6
func (o *ObjectEnvironment) GetBindingValue(agent *Agent, name string, strict bool) (co CompletionValue) {
	bindingObject := o.BindingObject
	value := bindingObject.HasProperty(NewStringPropertyKey(name))
	if !value {
		if !strict {
			return UndefinedValue.ToCompletion()
		}
		co.err = agent.ThrowException(ReferenceError, "Binding not found")
		return
	}
	result := bindingObject.Get(NewStringPropertyKey(name))
	return result.ToCompletion()
}

func (o *ObjectEnvironment) DeleteBinding(name string) bool {
	bindingObject := o.BindingObject
	return ReturnAssertNormal(bindingObject.internalMethods().Delete(bindingObject, NewStringPropertyKey(name)))
}

// 9.1.1.2.8
func (o *ObjectEnvironment) HasThisBinding() bool {
	return false
}

func (o *ObjectEnvironment) HasSuperBinding() bool {
	return false
}

// 9.1.2.3
func NewObjectEnvironment(obj ObjectType, outerEnv EnvironmentRecord) *ObjectEnvironment {
	return &ObjectEnvironment{
		BindingObject: obj,
		outerEnv:      outerEnv,
	}
}
