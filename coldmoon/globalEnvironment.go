package coldmoon

// 9.1.1.4
type GlobalEnvironment struct {
	EnvironmentRecord
	ObjectRecord      *ObjectEnvironment
	GlobalThisValue   ObjectType
	DeclarativeRecord *DeclarativeEnvironment
	outerEnv          EnvironmentRecord
}

var _ EnvironmentRecord = (*GlobalEnvironment)(nil)

func (g *GlobalEnvironment) HasLexicalDeclaration(name string) bool {
	return g.DeclarativeRecord.HasBinding(name)
}

// 9.1.1.4.4
func (g *GlobalEnvironment) InitializeBinding(name string, value Value) {
	if g.DeclarativeRecord.HasBinding(name) {
		g.DeclarativeRecord.InitializeBinding(name, value)
		return
	}
	g.ObjectRecord.InitializeBinding(name, value)
}

func (g *GlobalEnvironment) CreateMutableBinding(name string, deletable bool) {
	if g.DeclarativeRecord.HasBinding(name) {
		panic("TypeError: Binding already exists")
	}
	g.DeclarativeRecord.CreateMutableBinding(name, deletable)
}

func (g *GlobalEnvironment) CreateImmutableBinding(name string, deletable bool) {
	if g.DeclarativeRecord.HasBinding(name) {
		panic("TypeError: Binding already exists")
	}

	g.DeclarativeRecord.CreateImmutableBinding(name, deletable)
}

// 9.1.2.5
func NewGlobalEnvironment(globalObj *Object, thisValue ObjectType) *GlobalEnvironment {
	objRec := NewObjectEnvironment(globalObj, nil)
	dclRec := NewDeclarativeEnvironment(nil)
	globalEnv := &GlobalEnvironment{
		ObjectRecord:      objRec,
		GlobalThisValue:   thisValue,
		DeclarativeRecord: dclRec,
		outerEnv:          nil,
	}

	return globalEnv
}

// 9.1.1.4.1
func (g *GlobalEnvironment) HasBinding(name string) bool {
	DclRec := g.DeclarativeRecord
	if DclRec.HasBinding(name) {
		return true
	}
	ObjRec := g.ObjectRecord
	return ObjRec.HasBinding(name)
}

func (g *GlobalEnvironment) SetMutableBinding(agent *Agent, name string, value Value, strict bool) {
	DclRec := g.DeclarativeRecord
	if DclRec.HasBinding(name) {
		DclRec.SetMutableBinding(agent, name, value, strict)
		return
	}
	ObjRec := g.ObjectRecord
	ObjRec.SetMutableBinding(agent, name, value, strict)
}

// 9.1.1.4.6
func (g *GlobalEnvironment) GetBindingValue(agent *Agent, name string, strict bool) Completion[Value] {
	DclRec := g.DeclarativeRecord
	if DclRec.HasBinding(name) {
		return DclRec.GetBindingValue(agent, name, strict)
	}
	ObjRec := g.ObjectRecord
	return ObjRec.GetBindingValue(agent, name, strict)
}

func (g *GlobalEnvironment) DeleteBinding(name string) bool {
	DclRec := g.DeclarativeRecord
	if DclRec.HasBinding(name) {
		return DclRec.DeleteBinding(name)
	}
	ObjRec := g.ObjectRecord
	globalObject := ObjRec.BindingObject
	existingProp := ObjectHasOwnProperty(globalObject, NewStringPropertyKey(name))
	if existingProp {
		return ObjRec.DeleteBinding(name)
	}
	return true
}

// 9.1.1.4.8
func (g *GlobalEnvironment) HasThisBinding() bool {
	return true
}

func (g *GlobalEnvironment) HasSuperBinding() bool {
	return false
}

func (g *GlobalEnvironment) GetThisBinding() Value {
	return g.GlobalThisValue.ToValue()
}

func (g *GlobalEnvironment) OuterEnv() EnvironmentRecord {
	return g.outerEnv
}
