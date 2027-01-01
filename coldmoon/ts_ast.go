package coldmoon

import (
	"fmt"
	"strings"
)

// tsSpan identifies a half-open Unicode code-point range in source text.
type tsSpan struct {
	Start int
	End   int
}

// tsTypeNode is a parsed TypeScript type syntax node stored in tsTypeInfo.
// Runtime AST nodes in ast.go never directly depend on tsTypeNode.
type tsTypeNode interface {
	tsTypeSpan() tsSpan
}

type tsKeywordType struct {
	Kind string
	Span tsSpan
}

func (t *tsKeywordType) tsTypeSpan() tsSpan { return t.Span }

type tsLiteralType struct {
	Kind      string // "string", "number", "bigint", "boolean"
	StringVal string
	NumberVal float64
	BigIntVal string
	BoolVal   bool
	Span      tsSpan
}

func (t *tsLiteralType) tsTypeSpan() tsSpan { return t.Span }

type tsTemplateLiteralType struct {
	Quasis []string
	Types  []tsTypeNode
	Span   tsSpan
}

func (t *tsTemplateLiteralType) tsTypeSpan() tsSpan { return t.Span }

type tsTypeReference struct {
	Name     []string
	TypeArgs []tsTypeNode
	Span     tsSpan
}

func (t *tsTypeReference) tsTypeSpan() tsSpan { return t.Span }

type tsArrayType struct {
	Element tsTypeNode
	Span    tsSpan
}

func (t *tsArrayType) tsTypeSpan() tsSpan { return t.Span }

type tsTupleElement struct {
	Label    string
	Type     tsTypeNode
	Optional bool
	Rest     bool
	Span     tsSpan
}

type tsTupleType struct {
	Elements []*tsTupleElement
	Span     tsSpan
}

func (t *tsTupleType) tsTypeSpan() tsSpan { return t.Span }

type tsUnionType struct {
	Types []tsTypeNode
	Span  tsSpan
}

func (t *tsUnionType) tsTypeSpan() tsSpan { return t.Span }

type tsIntersectionType struct {
	Types []tsTypeNode
	Span  tsSpan
}

func (t *tsIntersectionType) tsTypeSpan() tsSpan { return t.Span }

type tsParenthesizedType struct {
	Inner tsTypeNode
	Span  tsSpan
}

func (t *tsParenthesizedType) tsTypeSpan() tsSpan { return t.Span }

type tsTypeMemberKind uint8

const (
	tsMemberProperty tsTypeMemberKind = iota
	tsMemberMethod
	tsMemberGetter
	tsMemberSetter
	tsMemberIndex
	tsMemberCall
	tsMemberConstruct
)

type tsTypeParamDecl struct {
	Name       string
	Constraint tsTypeNode
	Default    tsTypeNode
	IsConst    bool
	Variance   string // "", "in", "out", "in out"
	Span       tsSpan
}

type tsParamType struct {
	Name     string
	Type     tsTypeNode
	Optional bool
	Rest     bool
	Span     tsSpan
}

type tsTypeMember struct {
	Kind       tsTypeMemberKind
	Name       string
	Optional   bool
	Readonly   bool
	Type       tsTypeNode
	TypeParams []*tsTypeParamDecl
	ThisType   tsTypeNode
	Params     []*tsParamType
	ReturnType tsTypeNode
	IndexName  string
	IndexType  tsTypeNode
	Span       tsSpan
}

type tsObjectType struct {
	Members []*tsTypeMember
	Span    tsSpan
}

func (t *tsObjectType) tsTypeSpan() tsSpan { return t.Span }

type tsFunctionType struct {
	IsConstructor bool
	IsAbstract    bool
	TypeParams    []*tsTypeParamDecl
	ThisType      tsTypeNode
	Params        []*tsParamType
	ReturnType    tsTypeNode
	Span          tsSpan
}

func (t *tsFunctionType) tsTypeSpan() tsSpan { return t.Span }

type tsTypeOperator struct {
	Operator string // "keyof", "readonly", "unique"
	Operand  tsTypeNode
	Span     tsSpan
}

func (t *tsTypeOperator) tsTypeSpan() tsSpan { return t.Span }

type tsTypeQuery struct {
	ExprName []string
	TypeArgs []tsTypeNode
	Span     tsSpan
}

func (t *tsTypeQuery) tsTypeSpan() tsSpan { return t.Span }

type tsIndexedAccessType struct {
	ObjectType tsTypeNode
	IndexType  tsTypeNode
	Span       tsSpan
}

func (t *tsIndexedAccessType) tsTypeSpan() tsSpan { return t.Span }

type tsConditionalType struct {
	CheckType   tsTypeNode
	ExtendsType tsTypeNode
	TrueType    tsTypeNode
	FalseType   tsTypeNode
	Span        tsSpan
}

func (t *tsConditionalType) tsTypeSpan() tsSpan { return t.Span }

type tsInferType struct {
	Name       string
	Constraint tsTypeNode
	Span       tsSpan
}

func (t *tsInferType) tsTypeSpan() tsSpan { return t.Span }

type tsMappedType struct {
	ReadonlyMod string // "", "+", "-"
	OptionalMod string // "", "+", "-"
	ParamName   string
	Constraint  tsTypeNode
	NameType    tsTypeNode
	ValueType   tsTypeNode
	Span        tsSpan
}

func (t *tsMappedType) tsTypeSpan() tsSpan { return t.Span }

type tsImportType struct {
	ModuleSpecifier string
	Qualifier       []string
	TypeArgs        []tsTypeNode
	Span            tsSpan
}

func (t *tsImportType) tsTypeSpan() tsSpan { return t.Span }

type tsTypePredicate struct {
	Asserts   bool
	ParamName string
	IsThis    bool
	Type      tsTypeNode
	Span      tsSpan
}

func (t *tsTypePredicate) tsTypeSpan() tsSpan { return t.Span }

// MARK: - Side-Table Declarations & Annotations

type tsAccessibility uint8

const (
	tsAccessPublic tsAccessibility = iota
	tsAccessProtected
	tsAccessPrivate
)

type tsBindingMeta struct {
	Type     tsTypeNode
	Definite bool
	Span     tsSpan
}

type tsParamMeta struct {
	Name     string
	Type     tsTypeNode
	Optional bool
	Rest     bool
	Span     tsSpan
}

type tsFunctionSignature struct {
	Name        string
	TypeParams  []*tsTypeParamDecl
	ThisType    tsTypeNode
	Params      []*tsParamMeta
	ReturnType  tsTypeNode
	IsAsync     bool
	IsGenerator bool
	Exported    bool
	Span        tsSpan
}

type tsFunctionMeta struct {
	TypeParams []*tsTypeParamDecl
	ThisType   tsTypeNode
	Params     []*tsParamMeta
	ReturnType tsTypeNode
	Span       tsSpan
}

type tsClassMemberMeta struct {
	Accessibility tsAccessibility
	IsStatic      bool
	IsReadonly    bool
	IsOverride    bool
	IsAbstract    bool
	Optional      bool
	Definite      bool
	FieldType     tsTypeNode
	Span          tsSpan
}

type tsErasedClassMember struct {
	Kind          tsTypeMemberKind
	Name          string
	Accessibility tsAccessibility
	IsStatic      bool
	IsReadonly    bool
	IsOverride    bool
	IsAbstract    bool
	IsDeclare     bool
	Optional      bool
	Definite      bool
	FieldType     tsTypeNode
	Signature     *tsFunctionSignature
	IndexName     string
	IndexType     tsTypeNode
	Span          tsSpan
}

type tsClassMeta struct {
	Name          string
	IsAbstract    bool
	TypeParams    []*tsTypeParamDecl
	SuperTypeArgs []tsTypeNode
	Implements    []tsTypeNode
	Members       map[any]*tsClassMemberMeta
	ErasedMembers []*tsErasedClassMember
	Span          tsSpan
}

type tsTypeAliasDecl struct {
	Name       string
	TypeParams []*tsTypeParamDecl
	Type       tsTypeNode
	Exported   bool
	Span       tsSpan
}

type tsInterfaceDecl struct {
	Name       string
	TypeParams []*tsTypeParamDecl
	Extends    []*tsTypeReference
	Members    []*tsTypeMember
	Exported   bool
	Span       tsSpan
}

type tsEnumDecl struct {
	Name        string
	IsConst     bool
	IsDeclare   bool
	Exported    bool
	Members     []*EnumMember
	RuntimeDecl *LexicalDeclaration
	Span        tsSpan
}

type tsAmbientKind uint8

const (
	tsAmbientConst tsAmbientKind = iota
	tsAmbientLet
	tsAmbientFunction
	tsAmbientClass
)

type tsAmbientValueDecl struct {
	Kind        tsAmbientKind
	Name        string
	Exported    bool
	Type        tsTypeNode
	FunctionSig *tsFunctionSignature
	ClassMeta   *tsClassMeta
	SuperClass  Expression
	Span        tsSpan
}

type tsTypeImportSpecifier struct {
	ImportedName string
	LocalName    string
	IsDefault    bool
	IsNamespace  bool
	Span         tsSpan
}

type tsTypeImportDecl struct {
	ModuleSpecifier string
	Specifiers      []*tsTypeImportSpecifier
	Span            tsSpan
}

type tsTypeExportSpecifier struct {
	LocalName  string
	ExportName string
	Span       tsSpan
}

type tsTypeExportDecl struct {
	ModuleSpecifier string
	Star            bool
	StarAs          string
	Specifiers      []*tsTypeExportSpecifier
	Span            tsSpan
}

type tsExprWrapperKind uint8

const (
	tsWrapAs tsExprWrapperKind = iota
	tsWrapAsConst
	tsWrapSatisfies
	tsWrapNonNull
	tsWrapInstantiation
)

type tsExprWrapper struct {
	Kind     tsExprWrapperKind
	Type     tsTypeNode
	TypeArgs []tsTypeNode
	Span     tsSpan
}

type tsScopeDecls struct {
	TypeAliases       []*tsTypeAliasDecl
	Interfaces        []*tsInterfaceDecl
	Enums             []*tsEnumDecl
	AmbientValues     []*tsAmbientValueDecl
	FunctionOverloads map[string][]*tsFunctionSignature
	TypeImports       []*tsTypeImportDecl
	TypeExports       []*tsTypeExportDecl
}

// tsFuncTypeHints carries static TypeScript type information harvested during
// type checking into the Tier-1 VM and Tier-2 JIT compiler for zero-warmup
// type-directed compilation.
type tsFuncTypeHints struct {
	ParamTypes  []IRType
	ReturnType  IRType
	LocalTypes  map[string]IRType
	StaticTyped bool
}

// tsTypeInfo is a parser-populated side-table that keeps TypeScript metadata
// completely decoupled from runtime JS AST structs.
type tsTypeInfo struct {
	Spans        map[any]tsSpan
	NameSpans    map[any]tsSpan
	Bindings     map[*LexicalBinding]*tsBindingMeta
	CatchTypes   map[*CatchParameter]tsTypeNode
	Functions    map[any]*tsFunctionMeta
	Classes      map[any]*tsClassMeta
	TypeWrappers map[Expression][]tsExprWrapper
	CallTypeArgs map[any][]tsTypeNode
	ScopeDecls   map[any]*tsScopeDecls
	FuncHints    map[*FunctionBody]*tsFuncTypeHints
	// NonAssignableExpr tracks unparenthesized `as` / `satisfies` expressions
	// that cannot be used directly as the LHS of an assignment.
	NonAssignableExpr map[Expression]bool
}

func newTSTypeInfo() *tsTypeInfo {
	return &tsTypeInfo{
		Spans:             make(map[any]tsSpan),
		NameSpans:         make(map[any]tsSpan),
		Bindings:          make(map[*LexicalBinding]*tsBindingMeta),
		CatchTypes:        make(map[*CatchParameter]tsTypeNode),
		Functions:         make(map[any]*tsFunctionMeta),
		Classes:           make(map[any]*tsClassMeta),
		TypeWrappers:      make(map[Expression][]tsExprWrapper),
		CallTypeArgs:      make(map[any][]tsTypeNode),
		ScopeDecls:        make(map[any]*tsScopeDecls),
		FuncHints:         make(map[*FunctionBody]*tsFuncTypeHints),
		NonAssignableExpr: make(map[Expression]bool),
	}
}

func (info *tsTypeInfo) recordFuncHints(body *FunctionBody, h *tsFuncTypeHints) {
	if info == nil || body == nil || h == nil {
		return
	}
	if info.FuncHints == nil {
		info.FuncHints = make(map[*FunctionBody]*tsFuncTypeHints)
	}
	info.FuncHints[body] = h
}

func (info *tsTypeInfo) funcHintsOf(body *FunctionBody) *tsFuncTypeHints {
	if info == nil || body == nil || info.FuncHints == nil {
		return nil
	}
	return info.FuncHints[body]
}

func (info *tsTypeInfo) recordSpan(node any, start, end int) {
	if info == nil || node == nil {
		return
	}
	if end < start {
		end = start
	}
	info.Spans[node] = tsSpan{Start: start, End: end}
}

func (info *tsTypeInfo) spanOf(node any) (tsSpan, bool) {
	if info == nil || node == nil {
		return tsSpan{}, false
	}
	span, ok := info.Spans[node]
	return span, ok
}

func (info *tsTypeInfo) recordNameSpan(node any, start, end int) {
	if info == nil || node == nil {
		return
	}
	if end < start {
		end = start
	}
	info.NameSpans[node] = tsSpan{Start: start, End: end}
}

func (info *tsTypeInfo) nameSpanOf(node any) (tsSpan, bool) {
	if info == nil || node == nil {
		return tsSpan{}, false
	}
	span, ok := info.NameSpans[node]
	return span, ok
}

func (info *tsTypeInfo) scopeDecls(owner any) *tsScopeDecls {
	if info == nil || owner == nil {
		return nil
	}
	decls, ok := info.ScopeDecls[owner]
	if !ok {
		decls = &tsScopeDecls{
			FunctionOverloads: make(map[string][]*tsFunctionSignature),
		}
		info.ScopeDecls[owner] = decls
	}
	return decls
}

func (info *tsTypeInfo) addWrapper(expr Expression, wrapper tsExprWrapper) {
	if info == nil || expr == nil {
		return
	}
	info.TypeWrappers[expr] = append(info.TypeWrappers[expr], wrapper)
}

// MARK: - EnumExpression (Runtime Support for TypeScript `enum` / `const enum`)

// EnumMember represents one member inside a TypeScript enum declaration.
type EnumMember struct {
	Name         string
	IsIdentifier bool
	Initializer  Expression
	Span         tsSpan
}

// EnumExpression evaluates a TypeScript enum declaration into its runtime
// object, preserving numeric auto-increment, previous-member lexical scoping,
// and reverse mappings for numeric values (and omitting reverse mappings for
// string values, matching TypeScript runtime semantics).
type EnumExpression struct {
	Name    IdentifierName
	IsConst bool
	Members []*EnumMember
}

var _ Expression = (*EnumExpression)(nil)

func (e *EnumExpression) AssignmentTargetType() AssignmentTargetType {
	return AssignmentTargetTypeInvalid
}

func (e *EnumExpression) String() string {
	var parts []string
	for _, member := range e.Members {
		if member.Initializer != nil {
			parts = append(parts, fmt.Sprintf("%s = %s", member.Name, member.Initializer.String()))
		} else {
			parts = append(parts, member.Name)
		}
	}
	prefix := "enum"
	if e.IsConst {
		prefix = "const enum"
	}
	return fmt.Sprintf("%s %s { %s }", prefix, e.Name, strings.Join(parts, ", "))
}

func (e *EnumExpression) Evaluation(vm *VM) (co CompletionValue) {
	agent := vm.agent
	enumObj := OrdinaryObjectCreate(agent, agent.CurrentRealm().Intrinsics.ObjectPrototype, nil)

	oldEnv := vm.RunningLexicalEnvironment()
	enumEnv := NewDeclarativeEnvironment(oldEnv)
	if e.Name != "" {
		enumEnv.CreateImmutableBinding(string(e.Name), true)
		enumEnv.InitializeBinding(string(e.Name), enumObj.ToValue())
	}
	vm.SetRunningLexicalEnvironment(enumEnv)
	defer vm.SetRunningLexicalEnvironment(oldEnv)

	var nextNumeric float64
	hasNextNumeric := true

	for _, member := range e.Members {
		var memberValue Value
		if member.Initializer == nil {
			if !hasNextNumeric {
				return co.ThrowTypeError(agent, fmt.Sprintf("enum member %q must have initializer", member.Name))
			}
			memberValue = NewNumberValue(JSNumber(nextNumeric))
			nextNumeric++
		} else {
			val, _, isAbrupt, rt := vm.EvalAndGetValue(member.Initializer, co)
			if isAbrupt {
				return rt
			}
			memberValue = val
			if numVal, ok := val.(*NumberValue); ok {
				nextNumeric = float64(numVal.Data) + 1
				hasNextNumeric = true
			} else {
				hasNextNumeric = false
			}
		}

		if _, isAbrupt, rt := ReturnIfAbrupt(
			enumObj.CreateDataPropertyOrThrow(NewStringPropertyKey(member.Name), memberValue),
			co,
		); isAbrupt {
			return rt
		}

		if numVal, ok := memberValue.(*NumberValue); ok {
			reverseKey := NewStringPropertyKey(string(numVal.ToString()))
			if _, isAbrupt, rt := ReturnIfAbrupt(
				enumObj.CreateDataPropertyOrThrow(reverseKey, NewStringValue(member.Name)),
				co,
			); isAbrupt {
				return rt
			}
		}

		if member.IsIdentifier {
			if !enumEnv.HasBinding(member.Name) {
				enumEnv.CreateMutableBinding(member.Name, false)
				enumEnv.InitializeBinding(member.Name, memberValue)
			} else {
				// If a member shares the enum's own name, keep member shadowing
				// inside a nested lookup only when mutable; otherwise leave enum binding.
				binding := enumEnv.Bindings[member.Name]
				if binding != nil && binding.Mutable {
					binding.Value = memberValue
				}
			}
		}
	}

	return enumObj.ToValue().ToCompletion()
}
