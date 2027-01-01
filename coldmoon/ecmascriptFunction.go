package coldmoon

import (
	"fmt"

	"github.com/Seeingu/coldmoon/pkg"
)

type ConstructorKind int

const (
	ConstructorKindBase ConstructorKind = iota
	ConstructorKindDerived
)

type ThisMode int

const (
	ThisModeLexical ThisMode = iota
	ThisModeStrict
)

type ECMAScriptFunction struct {
	*Object
	InternalSlotPrivateMethods
	InternalSlotFields
	InternalSlotClassFieldInitializerName
	privateMethods            []*PrivateElement
	fields                    []*ClassFieldDefinition
	classFieldInitializerName ClassFieldInitializerName
	Realm                     *Realm
	Environment               EnvironmentRecord
	PrivateEnvironment        *PrivateEnvironment
	FormalParameters          *FormalParameters
	ECMAScriptCode            *FunctionBody
	ConstructorKind           ConstructorKind
	ScriptOrModule            ScriptOrModule
	ThisMode                  ThisMode
	HomeObject                ObjectType
	SourceText                string
	IsClassConstructor        bool

	// Cached Tier-1 bytecode compilation state and VM closure upvalues.
	vmBytecode       *BytecodeFunc
	vmCompileChecked bool
	vmUpvalues       []*Binding
	vmThisArg        Value
}

var (
	_ InternalSlotPrivateMethods            = (*ECMAScriptFunction)(nil)
	_ InternalSlotFields                    = (*ECMAScriptFunction)(nil)
	_ InternalSlotClassFieldInitializerName = (*ECMAScriptFunction)(nil)
)

func (e *ECMAScriptFunction) PrivateMethods() []*PrivateElement {
	return e.privateMethods
}

func (e *ECMAScriptFunction) Fields() []*ClassFieldDefinition {
	return e.fields
}

func (e *ECMAScriptFunction) SetFields(f []*ClassFieldDefinition) {
	e.fields = f
}

func (e *ECMAScriptFunction) ClassFieldInitializerName() ClassFieldInitializerName {
	return e.classFieldInitializerName
}

func (e *ECMAScriptFunction) SetClassFieldInitializerName(n ClassFieldInitializerName) {
	e.classFieldInitializerName = n
}

func (e *ECMAScriptFunction) EvaluateBody() Completion[Value] {
	return RunNode(e.Agent(), e.ECMAScriptCode)
}

// 7.3.24
func (e *ECMAScriptFunction) GetFunctionRealm() *Realm {
	return e.Realm
}

// Call
// spec: 10.2.1
// returns either normal completion or throw
func (e *ECMAScriptFunction) Call(thisArgument Value, argumentsList []Value) (co CompletionValue) {
	agent := e.Agent()
	function := e

	if agent.engineConfig.Mode != EngineAST &&
		!function.IsClassConstructor &&
		function.ECMAScriptCode != nil &&
		function.ECMAScriptCode.Type == FunctionTypeNormal {
		if result, handled := function.callAccelerated(agent, thisArgument, argumentsList); handled {
			return result
		}
	}

	calleeContext, scope := PrepareForOrdinaryCall(agent, function, nil)
	defer scope.Leave()
	Assert(calleeContext == agent.RunningExecutionContext())

	if function.IsClassConstructor {
		return co.ThrowTypeError(e.Agent(), "IsClassConstructor")
	}

	OrdinaryCallBindThis(agent, function, calleeContext, thisArgument)

	result := OrdinaryCallEvaluateBody(agent, function, argumentsList)

	if result.IsAbrupt() {
		if result.t != CompletionTypeThrow {
			result.t = CompletionTypeNormal
		}
		return result
	}
	return UndefinedValue.ToCompletion()
}

// PrepareForOrdinaryCall
// spec: 10.2.1.1
func PrepareForOrdinaryCall(agent *Agent, function *ECMAScriptFunction, newTarget ObjectType) (*ExecutionContext, *ExecutionContextScope) {
	localEnv := NewFunctionEnvironment(function, newTarget)
	calleeContext := &ExecutionContext{
		Function:       function,
		Realm:          function.Realm,
		ch:             make(chan struct{}),
		ScriptOrModule: function.ScriptOrModule,
		ECMAScriptCode: &ExecutionContextAdditionalState{
			LexicalEnvironment: localEnv,
			PrivateEnvironment: function.PrivateEnvironment,
		},
	}

	scope := agent.enterExecutionContext(calleeContext)
	return calleeContext, scope
}

// 10.2.1.2
func OrdinaryCallBindThis(agent *Agent, function *ECMAScriptFunction, calleeContext *ExecutionContext, thisArgument Value) {
	if function.ThisMode == ThisModeLexical {
		return
	}

	localEnv := calleeContext.ECMAScriptCode.LexicalEnvironment
	funEnv, ok := localEnv.(*FunctionEnvironment)
	Assert(ok)

	_ = funEnv.BindThisValue(thisArgument)
}

// OrdinaryCallEvaluateBody
// spec: 10.2.1.4
func OrdinaryCallEvaluateBody(agent *Agent, function *ECMAScriptFunction, argumentsList []Value) (value CompletionValue) {
	return function.ECMAScriptCode.EvaluateBody(agent, function, argumentsList)
}

func EvaluateAsyncFunctionBody(agent *Agent, function *ECMAScriptFunction, argumentsList []Value) (co Completion[Value]) {
	realm := agent.CurrentRealm()
	promiseCapability := NewPromiseCapability(agent, (realm.Intrinsics.Promise).ToValue())
	completion := FunctionDeclarationInstantiation(agent, function, argumentsList)
	if completion.IsError() {
		ex := agent.exception
		promiseCapability.Reject.Call(
			UndefinedValue,
			[]Value{ex},
		)
		agent.exception = nil
	} else {
		AsyncFunctionStart(agent, promiseCapability, function)
	}
	co.t = CompletionTypeReturn
	co.value = promiseCapability.Promise.ToValue()
	return
}

func EvaluateFunctionBody(agent *Agent, function *ECMAScriptFunction, argumentsList []Value) CompletionValue {
	functionBody := function.ECMAScriptCode
	completion := FunctionDeclarationInstantiation(agent, function, argumentsList)
	if completion.IsError() {
		// Parameter initializers (e.g. destructuring defaults) can throw; the
		// body must not run when instantiation already failed.
		return completion
	}
	return RunNode(agent, functionBody)
}

// EvaluateAsyncGeneratorBody
// spec: 15.6.2
func EvaluateAsyncGeneratorBody(agent *Agent, function *ECMAScriptFunction, argumentsList []Value) (co CompletionValue) {
	completion := FunctionDeclarationInstantiation(agent, function, argumentsList)
	if completion.IsError() {
		return completion
	}
	o := OrdinaryCreateFromConstructor(agent, function, "%AsyncGeneratorFunction.prototype.prototype%", nil)
	G := &AsyncGeneratorObject{
		Object:         o,
		GeneratorBrand: "",
	}
	G.ref = G
	AsyncGeneratorStart(agent, G, function.ECMAScriptCode)
	co.t = CompletionTypeReturn
	co.value = G.ToValue()
	return
}

// EvaluateGeneratorBody
// spec: 15.5.2
func EvaluateGeneratorBody(agent *Agent, function *ECMAScriptFunction, argumentsList []Value) (co CompletionValue) {
	completion := FunctionDeclarationInstantiation(agent, function, argumentsList)
	if completion.IsError() {
		return completion
	}
	o := OrdinaryCreateFromConstructor(agent, function, "%GeneratorFunction.prototype.prototype%", nil)
	G := &GeneratorObject{
		Object: o,
	}
	G.ref = G

	GeneratorStart(agent, G, function.ECMAScriptCode)
	co.t = CompletionTypeReturn
	co.value = G.ToValue()
	return
}

// FunctionDeclarationInstantiation
// spec: 10.2.11 (strict lexical scoping only; no var hoisting or legacy arguments object)
func FunctionDeclarationInstantiation(agent *Agent, function *ECMAScriptFunction, argumentsList ArgumentsList) (co Completion[Value]) {
	calleeContext := agent.RunningExecutionContext()
	code := function.ECMAScriptCode
	formals := function.FormalParameters
	static := (StaticSemantics{}).AnalyzeFunctionBody(code, formals)
	parameterNames := static.ParameterNames
	hasParameterExpressions := formals.ContainsExpression()

	env := calleeContext.ECMAScriptCode.LexicalEnvironment

	for _, paramName := range parameterNames {
		if !env.HasBinding(string(paramName)) {
			env.CreateMutableBinding(string(paramName), false)
		}
	}

	vm := calleeContext.VM
	Assert(vm != nil)
	for i, item := range formals.Items {
		switch param := item.(type) {
		case *FormalParameter:
			value := pkg.SliceSafeGet(argumentsList, i)
			if value == nil {
				value = UndefinedValue
			}
			_, isAbrupt, rt := ReturnIfAbrupt(param.BindingElement.BindingInitialization(vm, value, env), co)
			if isAbrupt {
				return rt
			}
		case *FormalParameterFunctionRestParameter:
			array := ArrayCreate(agent, 0, nil)
			var rest []Value
			if i < len(argumentsList) {
				rest = argumentsList[i:]
			}
			for j, value := range rest {
				array.CreateDataPropertyOrThrow(NewIntegerIndexPropertyKey(JSInt(j)), value)
			}
			_, isAbrupt, rt := ReturnIfAbrupt(param.BindingRestElement.BindingInitialization(vm, array.ToValue(), env), co)
			if isAbrupt {
				return rt
			}
		default:
			panic("unreachable")
		}
	}

	bodyEnv := env
	if hasParameterExpressions {
		bodyEnv = NewDeclarativeEnvironment(env)
	}

	instantiatedFunctions := make(map[string]bool)
	privateEnv := calleeContext.ECMAScriptCode.PrivateEnvironment
	for i := len(static.HoistableDeclarations) - 1; i >= 0; i-- {
		declaration := static.HoistableDeclarations[i]
		name, functionObject := instantiateHoistableDeclaration(agent, declaration, bodyEnv, privateEnv)
		if instantiatedFunctions[name] {
			continue
		}
		instantiatedFunctions[name] = true
		if !bodyEnv.HasBinding(name) {
			bodyEnv.CreateMutableBinding(name, false)
			bodyEnv.InitializeBinding(name, functionObject.ToValue())
		} else {
			bodyEnv.SetMutableBinding(agent, name, functionObject.ToValue(), true)
		}
	}

	for _, declaration := range static.LexicalDeclarations {
		for _, name := range declaration.BoundNames() {
			if IsConstantDeclaration(declaration) {
				bodyEnv.CreateImmutableBinding(name, true)
			} else {
				bodyEnv.CreateMutableBinding(name, false)
			}
		}
	}
	calleeContext.ECMAScriptCode.LexicalEnvironment = bodyEnv
	co.value = UndefinedValue
	return
}

type functionCreateThisMode int

const (
	functionCreateThisModeLexical functionCreateThisMode = iota
	functionCreateThisModeNonLexical
)

// Construct
// spec: 10.2.2
func (e *ECMAScriptFunction) Construct(
	argumentsList []Value,
	_newTarget ObjectType,
) (co Completion[ObjectType]) {
	newTarget := _newTarget
	if newTarget == nil {
		newTarget = e
	}
	agent := e.Agent()
	function := e

	kind := function.ConstructorKind

	var thisArgument Value
	if kind == ConstructorKindBase {
		thisArgument = OrdinaryCreateFromConstructor(
			agent,
			newTarget,
			"%Object.prototype%",
			nil,
		).ToValue()
	}

	calleeContext, scope := PrepareForOrdinaryCall(agent, function, newTarget)
	defer scope.Leave()
	Assert(calleeContext == agent.RunningExecutionContext())

	if kind == ConstructorKindBase {
		OrdinaryCallBindThis(agent, function, calleeContext, thisArgument)

		MustGetObject(thisArgument).InitializeInstanceElements(function)
	}

	constructorEnv := calleeContext.ECMAScriptCode.LexicalEnvironment

	result := OrdinaryCallEvaluateBody(agent, function, argumentsList)

	if result.t == CompletionTypeReturn {
		if o, ok := result.value.(*ObjectValue); ok {
			return o.Object.ToCompletion()
		}
		if kind == ConstructorKindBase {
			return MustGetObject(thisArgument).ToCompletion()
		}
		if result.value != UndefinedValue {
			return co.ThrowTypeError(agent, "Construct TypeError")
		}
	} else if result.IsAbrupt() {
		return CompletionFrom(co, result)
	}

	thisBinding := constructorEnv.GetThisBinding()
	thisBindingObject, ok := thisBinding.(*ObjectValue)
	Assert(ok)

	return thisBindingObject.Object.ToCompletion()
}

func ECMAScriptFunctionConstruct(
	object ObjectType,
	argumentsList []Value,
	newTarget ObjectType,
) Completion[ObjectType] {
	return object.(*ECMAScriptFunction).Construct(argumentsList, newTarget)
}

// 10.2.3
func OrdinaryFunctionCreate(
	agent *Agent,
	functionPrototype ObjectType,
	sourceText string,
	parameterList *FormalParameters,
	body *FunctionBody,
	functionCreateThisMode functionCreateThisMode,
	env EnvironmentRecord,
	privateEnv *PrivateEnvironment,
) *ECMAScriptFunction {
	var thisMode ThisMode
	if functionCreateThisMode == functionCreateThisModeNonLexical {
		thisMode = ThisModeStrict
	} else {
		thisMode = ThisModeLexical
	}

	function := &ECMAScriptFunction{
		Object:             NewObject(agent, functionPrototype, "ECMAScriptFunction"),
		Realm:              agent.CurrentRealm(),
		SourceText:         sourceText,
		FormalParameters:   parameterList,
		ECMAScriptCode:     body,
		ThisMode:           thisMode,
		IsClassConstructor: false,
		Environment:        env,
		PrivateEnvironment: privateEnv,
		ScriptOrModule:     agent.GetActiveScriptOrModule(),
		HomeObject:         nil,
		ConstructorKind:    ConstructorKindBase,
	}
	function.ref = function
	function.internalMethods().Call = func(o ObjectType, this Value, arguments []Value) CompletionValue {
		return o.(*ECMAScriptFunction).Call(this, arguments)
	}

	length := parameterList.ExpectedArgumentCount()
	SetFunctionLength(function.Object, length)

	return function
}

func MakeClassConstructor(function *ECMAScriptFunction) {
	Assert(!function.IsClassConstructor)
	function.IsClassConstructor = true
}

// 10.2.5
func MakeConstructor(F ObjectType, writable bool, prototype ObjectType) {
	agent := F.Agent()
	realm := agent.CurrentRealm()
	fun, isECMAScriptFunction := F.(*ECMAScriptFunction)

	if isECMAScriptFunction {
		Assert(!IsConstructor((fun).ToValue()))

		Assert(fun.IsExtensible() &&
			!F.propertyStorage().Has(NewStringPropertyKey("prototype")),
		)
		F.internalMethods().Construct = ECMAScriptFunctionConstruct
	} else {
		F.internalMethods().Construct = BuiltinConstruct
	}

	if isECMAScriptFunction {
		fun.ConstructorKind = ConstructorKindBase
	} else if b, isBuiltinFunction := F.(*BuiltinFunction); isBuiltinFunction {
		b.AdditionalFields.ClassConstructorFields.ConstructorKind = ConstructorKindBase
	}

	proto := prototype
	if proto == nil {
		proto = OrdinaryObjectCreate(agent, realm.Intrinsics.ObjectPrototype, nil)

		proto.DefinePropertyOrThrow(NewStringPropertyKey("constructor"), &PropertyDescriptor{
			Value:        F.ToValue(),
			Writable:     writable,
			Enumerable:   false,
			Configurable: true,
		})
	}

	F.DefinePropertyOrThrow(NewStringPropertyKey("prototype"), &PropertyDescriptor{
		Value:        proto.ToValue(),
		Writable:     writable,
		Enumerable:   false,
		Configurable: false,
	})
}

// 10.2.7
func MakeMethod(F *ECMAScriptFunction, homeObject ObjectType) {
	F.HomeObject = homeObject
}

type (
	PropertyKeyOrPrivateName interface {
		_propertyKeyOrPrivateName()
	}
	PropertyKeyOrPrivateNameName struct {
		PropertyKeyOrPrivateName
		PrivateName PrivateName
	}
)

// DefineMethodProperty
// spec: 10.2.8
// return PrivateElement or nil(UNUSED)
func DefineMethodProperty(homeObject ObjectType, key PropertyKeyOrPrivateName, closure ObjectType, enumerable bool) (c Completion[*PrivateElement]) {
	Assert(homeObject.IsExtensible())
	switch k := key.(type) {
	case PropertyKeyOrPrivateNameName:
		c.value = &PrivateElement{
			Key:   k.PrivateName,
			Kind:  PrivateElementKindMethod,
			Value: closure.ToValue(),
		}
		return
	case PropertyKey:
		desc := &PropertyDescriptor{
			Value:        closure.ToValue(),
			Writable:     true,
			Enumerable:   enumerable,
			Configurable: true,
		}
		homeObject.DefinePropertyOrThrow(k, desc)
		// unused
		return
	}
	panic("unreachable")
}

// 10.2.9
func SetFunctionName(function ObjectType, key PropertyKeyOrPrivateName, prefix string) {
	Assert(function.IsExtensible())
	Assert(!function.propertyStorage().Has(NewStringPropertyKey("name")))

	var name string
	switch k := key.(type) {
	case SymbolPropertyKey:
		description := k.Value.Description

		if description == "" {
			name = description
		} else {
			name = fmt.Sprintf("[%s]", description)
		}
	case StringPropertyKey:
		name = k.Value
	case PropertyKeyOrPrivateNameName:
		name = k.PrivateName.Symbol.Description
	default:
		panic(fmt.Sprintf("unsupported function name type %T", key))
	}

	builtinFunction, isBuiltinFunction := function.(*BuiltinFunction)
	if prefix != "" {
		name = prefix + " " + name
	}
	if isBuiltinFunction {
		builtinFunction.InitialName = name
	}

	function.DefinePropertyOrThrow(NewStringPropertyKey("name"), &PropertyDescriptor{
		Value:        NewStringValue(name),
		Writable:     false,
		Enumerable:   false,
		Configurable: true,
	})
}

// 10.2.10
func SetFunctionLength(function ObjectType, length JSInt) {
	Assert(function.IsExtensible())
	Assert(!function.propertyStorage().Has(NewStringPropertyKey("length")))

	function.DefinePropertyOrThrow(NewStringPropertyKey("length"), &PropertyDescriptor{
		Value:        NewNumberValue(length.ToNumber()),
		Writable:     false,
		Enumerable:   false,
		Configurable: true,
	})
}

// MARK: - Internal

func (e *ECMAScriptFunction) String() string {
	return fmt.Sprintf("ECMAScriptFunction: %s", e.SourceText)
}
