package coldmoon

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// tsType is the semantic type representation used by Coldmoon's built-in
// TypeScript type checker.
type tsType interface {
	String() string
	tsSemanticType()
}

type tsPrimitiveKind uint8

const (
	tsPrimAny tsPrimitiveKind = iota
	tsPrimUnknown
	tsPrimNever
	tsPrimVoid
	tsPrimUndefined
	tsPrimNull
	tsPrimBoolean
	tsPrimNumber
	tsPrimString
	tsPrimBigInt
	tsPrimSymbol
	tsPrimObject
)

type tsPrimitive struct {
	Kind tsPrimitiveKind
	Name string
}

func (p *tsPrimitive) tsSemanticType() {}
func (p *tsPrimitive) String() string  { return p.Name }

var (
	tsAny       = &tsPrimitive{Kind: tsPrimAny, Name: "any"}
	tsUnknown   = &tsPrimitive{Kind: tsPrimUnknown, Name: "unknown"}
	tsNever     = &tsPrimitive{Kind: tsPrimNever, Name: "never"}
	tsVoid      = &tsPrimitive{Kind: tsPrimVoid, Name: "void"}
	tsUndefined = &tsPrimitive{Kind: tsPrimUndefined, Name: "undefined"}
	tsNull      = &tsPrimitive{Kind: tsPrimNull, Name: "null"}
	tsBoolean   = &tsPrimitive{Kind: tsPrimBoolean, Name: "boolean"}
	tsNumber    = &tsPrimitive{Kind: tsPrimNumber, Name: "number"}
	tsString    = &tsPrimitive{Kind: tsPrimString, Name: "string"}
	tsBigInt    = &tsPrimitive{Kind: tsPrimBigInt, Name: "bigint"}
	tsSymbol    = &tsPrimitive{Kind: tsPrimSymbol, Name: "symbol"}
	tsObjectT   = &tsPrimitive{Kind: tsPrimObject, Name: "object"}
)

type tsLitKind uint8

const (
	tsLitString tsLitKind = iota
	tsLitNumber
	tsLitBigInt
	tsLitBoolean
)

type tsLiteral struct {
	Kind      tsLitKind
	StringVal string
	NumberVal float64
	BigIntVal string
	BoolVal   bool
}

func (l *tsLiteral) tsSemanticType() {}
func (l *tsLiteral) String() string {
	switch l.Kind {
	case tsLitString:
		return strconv.Quote(l.StringVal)
	case tsLitNumber:
		return strconv.FormatFloat(l.NumberVal, 'f', -1, 64)
	case tsLitBigInt:
		return l.BigIntVal + "n"
	case tsLitBoolean:
		if l.BoolVal {
			return "true"
		}
		return "false"
	default:
		return "unknown"
	}
}

func (l *tsLiteral) widen() tsType {
	switch l.Kind {
	case tsLitString:
		return tsString
	case tsLitNumber:
		return tsNumber
	case tsLitBigInt:
		return tsBigInt
	case tsLitBoolean:
		return tsBoolean
	default:
		return tsUnknown
	}
}

func tsStringLit(v string) *tsLiteral { return &tsLiteral{Kind: tsLitString, StringVal: v} }
func tsNumberLit(v float64) *tsLiteral {
	return &tsLiteral{Kind: tsLitNumber, NumberVal: v}
}
func tsBigIntLit(v string) *tsLiteral { return &tsLiteral{Kind: tsLitBigInt, BigIntVal: v} }
func tsBoolLit(v bool) *tsLiteral     { return &tsLiteral{Kind: tsLitBoolean, BoolVal: v} }

type tsTemplateType struct {
	Quasis []string
	Types  []tsType
}

func (t *tsTemplateType) tsSemanticType() {}
func (t *tsTemplateType) String() string {
	var sb strings.Builder
	sb.WriteByte('`')
	for i, q := range t.Quasis {
		sb.WriteString(q)
		if i < len(t.Types) {
			sb.WriteString("${")
			sb.WriteString(t.Types[i].String())
			sb.WriteByte('}')
		}
	}
	sb.WriteByte('`')
	return sb.String()
}

type tsUnion struct {
	Types []tsType
}

func (u *tsUnion) tsSemanticType() {}
func (u *tsUnion) String() string {
	parts := make([]string, len(u.Types))
	for i, t := range u.Types {
		parts[i] = t.String()
	}
	return strings.Join(parts, " | ")
}

type tsIntersection struct {
	Types []tsType
}

func (n *tsIntersection) tsSemanticType() {}
func (n *tsIntersection) String() string {
	parts := make([]string, len(n.Types))
	for i, t := range n.Types {
		parts[i] = t.String()
	}
	return strings.Join(parts, " & ")
}

type tsArray struct {
	Element  tsType
	Readonly bool
}

func (a *tsArray) tsSemanticType() {}
func (a *tsArray) String() string {
	elemStr := a.Element.String()
	if _, isUnion := a.Element.(*tsUnion); isUnion {
		elemStr = "(" + elemStr + ")"
	}
	if a.Readonly {
		return "readonly " + elemStr + "[]"
	}
	return elemStr + "[]"
}

type tsTupleElem struct {
	Label    string
	Type     tsType
	Optional bool
	Rest     bool
}

type tsTuple struct {
	Elements []tsTupleElem
	Readonly bool
}

func (t *tsTuple) tsSemanticType() {}
func (t *tsTuple) String() string {
	parts := make([]string, len(t.Elements))
	for i, el := range t.Elements {
		prefix := ""
		if el.Rest {
			prefix = "..."
		}
		suffix := ""
		if el.Optional {
			suffix = "?"
		}
		if el.Label != "" {
			parts[i] = fmt.Sprintf("%s%s%s: %s", prefix, el.Label, suffix, el.Type.String())
		} else {
			parts[i] = fmt.Sprintf("%s%s%s", prefix, el.Type.String(), suffix)
		}
	}
	res := "[" + strings.Join(parts, ", ") + "]"
	if t.Readonly {
		return "readonly " + res
	}
	return res
}

type tsTypeParam struct {
	ID         int
	Name       string
	Constraint tsType
	Default    tsType
}

func (tp *tsTypeParam) tsSemanticType() {}
func (tp *tsTypeParam) String() string  { return tp.Name }

type tsSigParam struct {
	Name     string
	Type     tsType
	Optional bool
	Rest     bool
}

type tsPredicateInfo struct {
	Asserts    bool
	ParamIndex int // -1 for `this`
	ParamName  string
	Target     tsType
}

type tsSignature struct {
	TypeParams []*tsTypeParam
	ThisType   tsType
	Params     []*tsSigParam
	ReturnType tsType
	Predicate  *tsPredicateInfo
	IsAbstract bool
}

func (s *tsSignature) String() string {
	var sb strings.Builder
	if len(s.TypeParams) > 0 {
		sb.WriteByte('<')
		for i, tp := range s.TypeParams {
			if i > 0 {
				sb.WriteString(", ")
			}
			sb.WriteString(tp.Name)
		}
		sb.WriteByte('>')
	}
	sb.WriteByte('(')
	for i, p := range s.Params {
		if i > 0 {
			sb.WriteString(", ")
		}
		if p.Rest {
			sb.WriteString("...")
		}
		if p.Name != "" {
			sb.WriteString(p.Name)
		} else {
			sb.WriteString(fmt.Sprintf("arg%d", i))
		}
		if p.Optional {
			sb.WriteByte('?')
		}
		sb.WriteString(": ")
		sb.WriteString(p.Type.String())
	}
	sb.WriteString(") => ")
	if s.ReturnType != nil {
		sb.WriteString(s.ReturnType.String())
	} else {
		sb.WriteString("void")
	}
	return sb.String()
}

type tsProp struct {
	Name          string
	Type          tsType
	Optional      bool
	Readonly      bool
	Accessibility tsAccessibility
	IsAbstract    bool
	IsStatic      bool
	OwnerClassID  int
}

type tsIndexSig struct {
	ValueType tsType
	Readonly  bool
}

type tsObject struct {
	Name           string
	Properties     map[string]*tsProp
	PropOrder      []string
	CallSigs       []*tsSignature
	ConstructSigs  []*tsSignature
	StringIndex    *tsIndexSig
	NumberIndex    *tsIndexSig
	IsFreshLiteral bool
	ClassID        int
	SuperClass     *tsObject
	IsAbstract     bool
	IsEnumObject   bool
	EnumID         int
	// BuiltinKind tags core generic runtime objects ("Promise", "Map", "Set", "Iterable", "Generator", "AsyncGenerator")
	BuiltinKind string
	TypeArgs    []tsType
}

func newTSObject(name string) *tsObject {
	return &tsObject{
		Name:       name,
		Properties: make(map[string]*tsProp),
	}
}

func (o *tsObject) setProp(p *tsProp) {
	if _, exists := o.Properties[p.Name]; !exists {
		o.PropOrder = append(o.PropOrder, p.Name)
	}
	o.Properties[p.Name] = p
}

func (o *tsObject) getProp(name string) *tsProp {
	if o == nil {
		return nil
	}
	if p, ok := o.Properties[name]; ok {
		return p
	}
	if o.SuperClass != nil {
		return o.SuperClass.getProp(name)
	}
	return nil
}

func (o *tsObject) allProps() map[string]*tsProp {
	result := make(map[string]*tsProp)
	if o == nil {
		return result
	}
	if o.SuperClass != nil {
		for k, v := range o.SuperClass.allProps() {
			result[k] = v
		}
	}
	for k, v := range o.Properties {
		result[k] = v
	}
	return result
}

func (o *tsObject) tsSemanticType() {}
func (o *tsObject) String() string {
	if o.Name != "" {
		if len(o.TypeArgs) > 0 {
			parts := make([]string, len(o.TypeArgs))
			for i, arg := range o.TypeArgs {
				parts[i] = arg.String()
			}
			return fmt.Sprintf("%s<%s>", o.Name, strings.Join(parts, ", "))
		}
		return o.Name
	}
	if len(o.Properties) == 0 && len(o.CallSigs) == 1 && len(o.ConstructSigs) == 0 && o.StringIndex == nil && o.NumberIndex == nil {
		return o.CallSigs[0].String()
	}
	var parts []string
	for _, name := range o.PropOrder {
		p := o.Properties[name]
		prefix := ""
		if p.Readonly {
			prefix = "readonly "
		}
		opt := ""
		if p.Optional {
			opt = "?"
		}
		parts = append(parts, fmt.Sprintf("%s%s%s: %s", prefix, p.Name, opt, p.Type.String()))
	}
	if o.StringIndex != nil {
		parts = append(parts, fmt.Sprintf("[key: string]: %s", o.StringIndex.ValueType.String()))
	}
	if o.NumberIndex != nil {
		parts = append(parts, fmt.Sprintf("[index: number]: %s", o.NumberIndex.ValueType.String()))
	}
	if len(parts) == 0 {
		if len(o.CallSigs) > 0 {
			return o.CallSigs[0].String()
		}
		if len(o.ConstructSigs) > 0 {
			return "new " + o.ConstructSigs[0].String()
		}
		return "{}"
	}
	return "{ " + strings.Join(parts, "; ") + " }"
}

func newTSFunctionType(sig *tsSignature) *tsObject {
	obj := newTSObject("")
	obj.CallSigs = []*tsSignature{sig}
	return obj
}

type tsEnumMemberType struct {
	EnumName   string
	EnumID     int
	MemberName string
	ValueType  tsType // *tsLiteral (number/string) or tsNumber / tsString
}

func (e *tsEnumMemberType) tsSemanticType() {}
func (e *tsEnumMemberType) String() string {
	return e.EnumName + "." + e.MemberName
}

// tsGenericType represents an uninstantiated generic interface, type alias, or class.
type tsGenericType struct {
	Name        string
	TypeParams  []*tsTypeParam
	Instantiate func(args []tsType) tsType
}

func (g *tsGenericType) tsSemanticType() {}
func (g *tsGenericType) String() string  { return g.Name }

// tsLazyType defers resolving recursive type aliases / interfaces until needed.
type tsLazyType struct {
	Name      string
	resolving bool
	resolved  tsType
	resolve   func() tsType
}

func (l *tsLazyType) tsSemanticType() {}
func (l *tsLazyType) String() string {
	if l.Name != "" {
		return l.Name
	}
	if l.resolved != nil {
		return l.resolved.String()
	}
	return "unknown"
}

func unwrapLazy(t tsType) tsType {
	for {
		lazy, ok := t.(*tsLazyType)
		if !ok {
			return t
		}
		if lazy.resolved != nil {
			t = lazy.resolved
			continue
		}
		if lazy.resolving || lazy.resolve == nil {
			return lazy
		}
		lazy.resolving = true
		lazy.resolved = lazy.resolve()
		lazy.resolving = false
		if lazy.resolved == nil {
			return tsUnknown
		}
		t = lazy.resolved
	}
}

// MARK: - Type Normalization (Union / Intersection / Widening)

func makeUnion(types ...tsType) tsType {
	var flat []tsType
	var collect func(t tsType)
	collect = func(t tsType) {
		if t == nil {
			return
		}
		t = unwrapLazy(t)
		if u, ok := t.(*tsUnion); ok {
			for _, sub := range u.Types {
				collect(sub)
			}
			return
		}
		if p, ok := t.(*tsPrimitive); ok {
			if p.Kind == tsPrimNever {
				return
			}
		}
		flat = append(flat, t)
	}
	for _, t := range types {
		collect(t)
	}
	if len(flat) == 0 {
		return tsNever
	}

	hasAny := false
	hasUnknown := false
	hasTrue := false
	hasFalse := false
	hasBool := false
	for _, t := range flat {
		if p, ok := t.(*tsPrimitive); ok {
			switch p.Kind {
			case tsPrimAny:
				hasAny = true
			case tsPrimUnknown:
				hasUnknown = true
			case tsPrimBoolean:
				hasBool = true
			}
		} else if lit, ok := t.(*tsLiteral); ok && lit.Kind == tsLitBoolean {
			if lit.BoolVal {
				hasTrue = true
			} else {
				hasFalse = true
			}
		}
	}
	if hasAny {
		return tsAny
	}
	if hasUnknown {
		return tsUnknown
	}
	if hasTrue && hasFalse {
		hasBool = true
	}

	var dedup []tsType
	for _, t := range flat {
		if hasBool {
			if lit, ok := t.(*tsLiteral); ok && lit.Kind == tsLitBoolean {
				continue
			}
		}
		duplicate := false
		for _, existing := range dedup {
			if typesIdentical(existing, t) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			dedup = append(dedup, t)
		}
	}
	if hasBool {
		foundBool := false
		for _, t := range dedup {
			if t == tsBoolean {
				foundBool = true
				break
			}
		}
		if !foundBool {
			dedup = append(dedup, tsBoolean)
		}
	}
	if len(dedup) == 0 {
		return tsNever
	}
	if len(dedup) == 1 {
		return dedup[0]
	}
	return &tsUnion{Types: dedup}
}

func makeIntersection(types ...tsType) tsType {
	var flat []tsType
	var collect func(t tsType)
	collect = func(t tsType) {
		if t == nil {
			return
		}
		t = unwrapLazy(t)
		if inter, ok := t.(*tsIntersection); ok {
			for _, sub := range inter.Types {
				collect(sub)
			}
			return
		}
		if t == tsUnknown {
			return
		}
		flat = append(flat, t)
	}
	for _, t := range types {
		collect(t)
	}
	if len(flat) == 0 {
		return tsUnknown
	}
	for _, t := range flat {
		if t == tsNever {
			return tsNever
		}
		if t == tsAny {
			return tsAny
		}
	}

	// Distribute intersection over unions if one member is a union.
	for i, t := range flat {
		if u, ok := t.(*tsUnion); ok {
			var members []tsType
			for _, ut := range u.Types {
				next := make([]tsType, 0, len(flat))
				next = append(next, flat[:i]...)
				next = append(next, ut)
				next = append(next, flat[i+1:]...)
				members = append(members, makeIntersection(next...))
			}
			return makeUnion(members...)
		}
	}

	// Check disjoint primitives/literals -> never.
	var primKind *tsPrimitiveKind
	for _, t := range flat {
		if pk, ok := primitiveFamily(t); ok {
			if primKind != nil && *primKind != pk {
				return tsNever
			}
			copyKind := pk
			primKind = &copyKind
		}
	}

	// Merge pure object types when all members are plain objects.
	allObjects := true
	for _, t := range flat {
		if _, ok := t.(*tsObject); !ok {
			allObjects = false
			break
		}
	}
	if allObjects && len(flat) > 1 {
		merged := newTSObject("")
		for _, t := range flat {
			obj := t.(*tsObject)
			for _, name := range obj.PropOrder {
				p := obj.Properties[name]
				if existing, ok := merged.Properties[name]; ok {
					merged.Properties[name] = &tsProp{
						Name:          name,
						Type:          makeIntersection(existing.Type, p.Type),
						Optional:      existing.Optional && p.Optional,
						Readonly:      existing.Readonly || p.Readonly,
						Accessibility: existing.Accessibility,
						OwnerClassID:  existing.OwnerClassID,
					}
				} else {
					cp := *p
					merged.setProp(&cp)
				}
			}
			merged.CallSigs = append(merged.CallSigs, obj.CallSigs...)
			merged.ConstructSigs = append(merged.ConstructSigs, obj.ConstructSigs...)
			if obj.StringIndex != nil {
				if merged.StringIndex == nil {
					cp := *obj.StringIndex
					merged.StringIndex = &cp
				} else {
					merged.StringIndex = &tsIndexSig{
						ValueType: makeIntersection(merged.StringIndex.ValueType, obj.StringIndex.ValueType),
						Readonly:  merged.StringIndex.Readonly || obj.StringIndex.Readonly,
					}
				}
			}
			if obj.NumberIndex != nil {
				if merged.NumberIndex == nil {
					cp := *obj.NumberIndex
					merged.NumberIndex = &cp
				} else {
					merged.NumberIndex = &tsIndexSig{
						ValueType: makeIntersection(merged.NumberIndex.ValueType, obj.NumberIndex.ValueType),
						Readonly:  merged.NumberIndex.Readonly || obj.NumberIndex.Readonly,
					}
				}
			}
		}
		return merged
	}

	var dedup []tsType
	for _, t := range flat {
		dup := false
		for _, ex := range dedup {
			if typesIdentical(ex, t) {
				dup = true
				break
			}
		}
		if !dup {
			dedup = append(dedup, t)
		}
	}
	if len(dedup) == 1 {
		return dedup[0]
	}
	return &tsIntersection{Types: dedup}
}

func primitiveFamily(t tsType) (tsPrimitiveKind, bool) {
	switch v := unwrapLazy(t).(type) {
	case *tsPrimitive:
		switch v.Kind {
		case tsPrimString, tsPrimNumber, tsPrimBoolean, tsPrimBigInt, tsPrimSymbol, tsPrimNull, tsPrimUndefined, tsPrimVoid:
			return v.Kind, true
		}
	case *tsLiteral:
		switch v.Kind {
		case tsLitString:
			return tsPrimString, true
		case tsLitNumber:
			return tsPrimNumber, true
		case tsLitBoolean:
			return tsPrimBoolean, true
		case tsLitBigInt:
			return tsPrimBigInt, true
		}
	case *tsEnumMemberType:
		return primitiveFamily(v.ValueType)
	}
	return 0, false
}

func widenType(t tsType) tsType {
	if lit, ok := unwrapLazy(t).(*tsLiteral); ok {
		return lit.widen()
	}
	return t
}

func stripNullish(t tsType) tsType {
	t = unwrapLazy(t)
	if t == tsNull || t == tsUndefined || t == tsVoid {
		return tsNever
	}
	if u, ok := t.(*tsUnion); ok {
		var kept []tsType
		for _, sub := range u.Types {
			s := stripNullish(sub)
			if s != tsNever {
				kept = append(kept, s)
			}
		}
		return makeUnion(kept...)
	}
	return t
}

func isNullishType(t tsType) bool {
	t = unwrapLazy(t)
	return t == tsNull || t == tsUndefined || t == tsVoid
}

func containsNullish(t tsType) bool {
	t = unwrapLazy(t)
	if isNullishType(t) {
		return true
	}
	if u, ok := t.(*tsUnion); ok {
		for _, sub := range u.Types {
			if containsNullish(sub) {
				return true
			}
		}
	}
	return false
}

func typesIdentical(a, b tsType) bool {
	if a == b {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	a = unwrapLazy(a)
	b = unwrapLazy(b)
	if a == b {
		return true
	}
	switch x := a.(type) {
	case *tsPrimitive:
		y, ok := b.(*tsPrimitive)
		return ok && x.Kind == y.Kind
	case *tsLiteral:
		y, ok := b.(*tsLiteral)
		if !ok || x.Kind != y.Kind {
			return false
		}
		switch x.Kind {
		case tsLitString:
			return x.StringVal == y.StringVal
		case tsLitNumber:
			return x.NumberVal == y.NumberVal || (math.IsNaN(x.NumberVal) && math.IsNaN(y.NumberVal))
		case tsLitBigInt:
			return x.BigIntVal == y.BigIntVal
		case tsLitBoolean:
			return x.BoolVal == y.BoolVal
		}
	case *tsEnumMemberType:
		y, ok := b.(*tsEnumMemberType)
		return ok && x.EnumID == y.EnumID && x.MemberName == y.MemberName
	case *tsTypeParam:
		y, ok := b.(*tsTypeParam)
		return ok && x.ID == y.ID
	case *tsArray:
		y, ok := b.(*tsArray)
		return ok && x.Readonly == y.Readonly && typesIdentical(x.Element, y.Element)
	}
	return false
}

// MARK: - Structural Subtyping (Coinductive Assignability)

type tsTypePair struct {
	src tsType
	dst tsType
}

type tsSubtypeChecker struct {
	assumptions map[tsTypePair]bool
	depth       int
}

func isAssignableTo(src, dst tsType) bool {
	sc := &tsSubtypeChecker{
		assumptions: make(map[tsTypePair]bool),
	}
	return sc.assignable(src, dst)
}

func (sc *tsSubtypeChecker) assignable(src, dst tsType) bool {
	if src == nil || dst == nil {
		return true
	}
	if src == dst {
		return true
	}
	if sc.depth > 48 {
		return true
	}
	src = unwrapLazy(src)
	dst = unwrapLazy(dst)
	if src == dst {
		return true
	}

	// Fast top/bottom/any checks.
	if dst == tsAny || dst == tsUnknown {
		return true
	}
	if src == tsNever {
		return true
	}
	if src == tsAny {
		// In TS, `any` is assignable to everything except `never`.
		return dst != tsNever
	}
	if dst == tsNever {
		return false
	}
	if src == tsUnknown {
		return false
	}

	// Cycle guard for recursive structural types (interfaces, JSON, linked lists).
	pair := tsTypePair{src: src, dst: dst}
	if sc.assumptions[pair] {
		return true
	}
	sc.assumptions[pair] = true
	sc.depth++
	defer func() {
		sc.depth--
		delete(sc.assumptions, pair)
	}()

	// Union on LHS: every constituent must be assignable to dst.
	if u, ok := src.(*tsUnion); ok {
		for _, member := range u.Types {
			if !sc.assignable(member, dst) {
				return false
			}
		}
		return true
	}

	// Intersection on RHS: src must be assignable to every constituent.
	if inter, ok := dst.(*tsIntersection); ok {
		for _, member := range inter.Types {
			if !sc.assignable(src, member) {
				return false
			}
		}
		return true
	}

	// Union on RHS: src must be assignable to at least one constituent.
	if u, ok := dst.(*tsUnion); ok {
		for _, member := range u.Types {
			if sc.assignable(src, member) {
				return true
			}
		}
		return false
	}

	// Intersection on LHS: assignable if any member is assignable (or merged object).
	if inter, ok := src.(*tsIntersection); ok {
		for _, member := range inter.Types {
			if sc.assignable(member, dst) {
				return true
			}
		}
		return false
	}

	// `undefined` is assignable to `void`.
	if src == tsUndefined && dst == tsVoid {
		return true
	}

	// Type parameters.
	if tp, ok := src.(*tsTypeParam); ok {
		if tpDst, ok := dst.(*tsTypeParam); ok && tp.ID == tpDst.ID {
			return true
		}
		if tp.Constraint != nil {
			return sc.assignable(tp.Constraint, dst)
		}
		return false
	}
	if _, ok := dst.(*tsTypeParam); ok {
		return false
	}

	// Enum member assignability.
	if em, ok := src.(*tsEnumMemberType); ok {
		if emDst, ok := dst.(*tsEnumMemberType); ok {
			return em.EnumID == emDst.EnumID && em.MemberName == emDst.MemberName
		}
		// Numeric enum members are assignable to number; string enum members to string (and their literal).
		return sc.assignable(em.ValueType, dst)
	}
	if emDst, ok := dst.(*tsEnumMemberType); ok {
		// Numeric literals matching a numeric enum member are allowed in TS 5.0+,
		// while distinct enum members and non-matching strings are rejected.
		if lit, ok := src.(*tsLiteral); ok && lit.Kind == tsLitNumber {
			if valLit, ok := emDst.ValueType.(*tsLiteral); ok && valLit.Kind == tsLitNumber {
				return lit.NumberVal == valLit.NumberVal
			}
		}
		return false
	}

	// Literal types.
	if lit, ok := src.(*tsLiteral); ok {
		if litDst, ok := dst.(*tsLiteral); ok {
			return typesIdentical(lit, litDst)
		}
		if primDst, ok := dst.(*tsPrimitive); ok {
			return sc.assignable(lit.widen(), primDst)
		}
		if tmpl, ok := dst.(*tsTemplateType); ok && lit.Kind == tsLitString {
			return matchTemplateLiteral(lit.StringVal, tmpl)
		}
		if dstObj, ok := dst.(*tsObject); ok {
			return sc.primitiveAssignableToObject(lit.widen(), dstObj)
		}
		return false
	}

	// Template literal types.
	if tmpl, ok := src.(*tsTemplateType); ok {
		if dst == tsString {
			return true
		}
		if tmplDst, ok := dst.(*tsTemplateType); ok {
			return tmpl.String() == tmplDst.String()
		}
		if dstObj, ok := dst.(*tsObject); ok {
			return sc.primitiveAssignableToObject(tsString, dstObj)
		}
		return false
	}

	// Primitives.
	if prim, ok := src.(*tsPrimitive); ok {
		if primDst, ok := dst.(*tsPrimitive); ok {
			return prim.Kind == primDst.Kind
		}
		if dstObj, ok := dst.(*tsObject); ok {
			return sc.primitiveAssignableToObject(prim, dstObj)
		}
		return false
	}

	// `object` target accepts any non-primitive (objects, arrays, tuples, functions).
	if dst == tsObjectT {
		switch src.(type) {
		case *tsObject, *tsArray, *tsTuple:
			return true
		default:
			return false
		}
	}

	// Array types.
	if arr, ok := src.(*tsArray); ok {
		switch dstVal := dst.(type) {
		case *tsArray:
			if arr.Readonly && !dstVal.Readonly {
				return false
			}
			return sc.assignable(arr.Element, dstVal.Element)
		case *tsObject:
			if dstVal.BuiltinKind == "Iterable" && len(dstVal.TypeArgs) == 1 {
				return sc.assignable(arr.Element, dstVal.TypeArgs[0])
			}
			// Structural check against empty object `{}` or Array-like objects.
			return sc.assignable(arrayToStructuralObject(arr), dstVal)
		default:
			return false
		}
	}

	// Tuple types.
	if tup, ok := src.(*tsTuple); ok {
		switch dstVal := dst.(type) {
		case *tsTuple:
			if tup.Readonly && !dstVal.Readonly {
				return false
			}
			return sc.tupleAssignable(tup, dstVal)
		case *tsArray:
			if tup.Readonly && !dstVal.Readonly {
				return false
			}
			for _, el := range tup.Elements {
				elType := el.Type
				if el.Rest {
					if restArr, ok := unwrapLazy(elType).(*tsArray); ok {
						elType = restArr.Element
					}
				}
				if el.Optional {
					elType = makeUnion(elType, tsUndefined)
				}
				if !sc.assignable(elType, dstVal.Element) {
					return false
				}
			}
			return true
		case *tsObject:
			elemTypes := make([]tsType, 0, len(tup.Elements))
			for _, el := range tup.Elements {
				elemTypes = append(elemTypes, el.Type)
			}
			return sc.assignable(&tsArray{Element: makeUnion(elemTypes...), Readonly: tup.Readonly}, dstVal)
		default:
			return false
		}
	}

	// Object / Interface / Class / Function types.
	if srcObj, ok := src.(*tsObject); ok {
		if dstObj, ok := dst.(*tsObject); ok {
			return sc.objectAssignable(srcObj, dstObj)
		}
		return false
	}

	return false
}

func (sc *tsSubtypeChecker) primitiveAssignableToObject(prim tsType, dst *tsObject) bool {
	p, ok := prim.(*tsPrimitive)
	if !ok {
		return false
	}
	// Nullish primitives are never assignable to structural object types (even `{}`).
	if p.Kind == tsPrimNull || p.Kind == tsPrimUndefined || p.Kind == tsPrimVoid {
		return false
	}
	if len(dst.CallSigs) > 0 || len(dst.ConstructSigs) > 0 || dst.StringIndex != nil || dst.ClassID != 0 {
		return false
	}
	if dst.NumberIndex != nil {
		if p.Kind != tsPrimString || !sc.assignable(tsString, dst.NumberIndex.ValueType) {
			return false
		}
	}
	for name, dstProp := range dst.allProps() {
		bp := lookupBuiltinProperty(p, name)
		if bp == nil {
			if dstProp.Optional {
				continue
			}
			return false
		}
		if !sc.assignable(bp.Type, dstProp.Type) {
			return false
		}
	}
	return true
}

func (sc *tsSubtypeChecker) tupleAssignable(src, dst *tsTuple) bool {
	// Check fixed/optional/rest element alignment.
	dstHasRest := len(dst.Elements) > 0 && dst.Elements[len(dst.Elements)-1].Rest
	srcHasRest := len(src.Elements) > 0 && src.Elements[len(src.Elements)-1].Rest

	if !dstHasRest && srcHasRest {
		return false
	}

	minDst := 0
	for _, el := range dst.Elements {
		if !el.Optional && !el.Rest {
			minDst++
		}
	}
	srcFixed := len(src.Elements)
	if srcHasRest {
		srcFixed--
	}
	if srcFixed < minDst && !srcHasRest {
		return false
	}
	if !dstHasRest && srcFixed > len(dst.Elements) {
		return false
	}

	for i, srcEl := range src.Elements {
		if srcEl.Rest {
			if !dstHasRest {
				return false
			}
			dstRest := dst.Elements[len(dst.Elements)-1]
			if !sc.assignable(srcEl.Type, dstRest.Type) {
				return false
			}
			continue
		}
		var dstType tsType
		if i < len(dst.Elements) && !dst.Elements[i].Rest {
			if srcEl.Optional && !dst.Elements[i].Optional {
				return false
			}
			dstType = dst.Elements[i].Type
		} else if dstHasRest {
			restArr := unwrapLazy(dst.Elements[len(dst.Elements)-1].Type)
			if arr, ok := restArr.(*tsArray); ok {
				dstType = arr.Element
			} else {
				dstType = tsAny
			}
		} else {
			return false
		}
		if !sc.assignable(srcEl.Type, dstType) {
			return false
		}
	}
	return true
}

// iterableElementFromSymbolIterator inspects an object's `[Symbol.iterator]`
// method return type to extract the yielded element type for `for...of`,
// spread, and `Iterable<T>` assignability checks.
func iterableElementFromSymbolIterator(obj *tsObject) (tsType, bool) {
	if obj == nil {
		return nil, false
	}
	prop := obj.getProp("[Symbol.iterator]")
	if prop == nil {
		return nil, false
	}
	fnObj, ok := unwrapLazy(prop.Type).(*tsObject)
	if !ok || len(fnObj.CallSigs) == 0 {
		return nil, false
	}
	ret := unwrapLazy(fnObj.CallSigs[0].ReturnType)
	retObj, ok := ret.(*tsObject)
	if !ok {
		return nil, false
	}
	switch retObj.BuiltinKind {
	case "Generator", "Iterator", "Iterable":
		if len(retObj.TypeArgs) >= 1 {
			return retObj.TypeArgs[0], true
		}
	}
	if nextProp := retObj.getProp("next"); nextProp != nil {
		if nextFn, ok := unwrapLazy(nextProp.Type).(*tsObject); ok && len(nextFn.CallSigs) > 0 {
			res := unwrapLazy(nextFn.CallSigs[0].ReturnType)
			if resObj, ok := res.(*tsObject); ok {
				if valProp := resObj.getProp("value"); valProp != nil {
					return valProp.Type, true
				}
			}
			if u, ok := res.(*tsUnion); ok {
				var vals []tsType
				for _, sub := range u.Types {
					if so, ok := unwrapLazy(sub).(*tsObject); ok {
						if doneP := so.getProp("done"); doneP != nil {
							if lit, ok := unwrapLazy(doneP.Type).(*tsLiteral); ok && lit.Kind == tsLitBoolean && lit.BoolVal {
								continue
							}
						}
						if valProp := so.getProp("value"); valProp != nil {
							vals = append(vals, valProp.Type)
						}
					}
				}
				if len(vals) > 0 {
					return makeUnion(vals...), true
				}
			}
		}
	}
	return nil, false
}

func (sc *tsSubtypeChecker) objectAssignable(src, dst *tsObject) bool {
	// Builtin nominal-ish generic containers (Promise<T>, Map<K,V>, Set<T>, Generator, Iterable).
	if dst.BuiltinKind != "" {
		if src.BuiltinKind == dst.BuiltinKind && len(src.TypeArgs) == len(dst.TypeArgs) {
			for i := range dst.TypeArgs {
				if !sc.assignable(src.TypeArgs[i], dst.TypeArgs[i]) {
					return false
				}
			}
			return true
		}
		if dst.BuiltinKind == "Iterable" && len(dst.TypeArgs) == 1 {
			switch src.BuiltinKind {
			case "Set":
				return len(src.TypeArgs) == 1 && sc.assignable(src.TypeArgs[0], dst.TypeArgs[0])
			case "Map":
				if len(src.TypeArgs) == 2 {
					pairTuple := &tsTuple{Elements: []tsTupleElem{{Type: src.TypeArgs[0]}, {Type: src.TypeArgs[1]}}}
					return sc.assignable(pairTuple, dst.TypeArgs[0])
				}
			case "Generator":
				return len(src.TypeArgs) >= 1 && sc.assignable(src.TypeArgs[0], dst.TypeArgs[0])
			}
			if elemT, ok := iterableElementFromSymbolIterator(src); ok {
				return sc.assignable(elemT, dst.TypeArgs[0])
			}
		}
	}

	// Class inheritance fast-path & private/protected nominal check.
	if dst.ClassID != 0 && src.ClassID != 0 && isSubclassOf(src, dst.ClassID) {
		return true
	}

	// Check properties required by dst.
	dstProps := dst.allProps()
	srcProps := src.allProps()
	for name, dstProp := range dstProps {
		if dstProp.Accessibility == tsAccessPrivate || dstProp.Accessibility == tsAccessProtected {
			if src.ClassID == 0 || !isSubclassOf(src, dstProp.OwnerClassID) {
				return false
			}
		}
		srcProp, exists := srcProps[name]
		if !exists {
			if dstProp.Optional {
				continue
			}
			if src.StringIndex != nil && sc.assignable(src.StringIndex.ValueType, dstProp.Type) {
				continue
			}
			return false
		}
		if srcProp.Optional && !dstProp.Optional {
			return false
		}
		if !sc.assignable(srcProp.Type, dstProp.Type) {
			return false
		}
	}

	// Check index signatures on dst.
	if dst.StringIndex != nil {
		if src.StringIndex != nil {
			if !sc.assignable(src.StringIndex.ValueType, dst.StringIndex.ValueType) {
				return false
			}
		}
		for _, sp := range srcProps {
			propType := sp.Type
			if sp.Optional {
				propType = makeUnion(propType, tsUndefined)
			}
			if !sc.assignable(propType, dst.StringIndex.ValueType) {
				return false
			}
		}
	}
	if dst.NumberIndex != nil {
		if src.NumberIndex != nil && !sc.assignable(src.NumberIndex.ValueType, dst.NumberIndex.ValueType) {
			return false
		}
	}

	// Check call signatures on dst.
	for _, dstSig := range dst.CallSigs {
		matched := false
		for _, srcSig := range src.CallSigs {
			if sc.signatureAssignable(srcSig, dstSig) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}

	// Check construct signatures on dst.
	for _, dstSig := range dst.ConstructSigs {
		matched := false
		for _, srcSig := range src.ConstructSigs {
			if srcSig.IsAbstract && !dstSig.IsAbstract {
				continue
			}
			if sc.signatureAssignable(srcSig, dstSig) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}

	return true
}

func (sc *tsSubtypeChecker) signatureAssignable(src, dst *tsSignature) bool {
	// Instantiate generic source signature if target is concrete.
	if len(src.TypeParams) > 0 && len(dst.TypeParams) == 0 {
		subst := make(map[int]tsType, len(src.TypeParams))
		for _, tp := range src.TypeParams {
			if tp.Constraint != nil {
				subst[tp.ID] = tp.Constraint
			} else {
				subst[tp.ID] = tsAny
			}
		}
		src = instantiateSignature(src, subst)
	}

	// Check return type (covariant; any return is assignable to void).
	if dst.ReturnType != nil && dst.ReturnType != tsVoid {
		srcRet := src.ReturnType
		if srcRet == nil {
			srcRet = tsVoid
		}
		if !sc.assignable(srcRet, dst.ReturnType) {
			return false
		}
	}

	// A source function with fewer required parameters is assignable to a target
	// that supplies more arguments (standard JS/TS callback rule).
	srcReq := requiredParamCount(src.Params)
	dstMax := maxParamCount(dst.Params)
	if dstMax >= 0 && srcReq > dstMax {
		return false
	}

	// Check parameter types contravariantly (dstParam <: srcParam).
	compareCount := len(src.Params)
	if len(dst.Params) > compareCount && !hasRestParam(src.Params) {
		compareCount = len(src.Params)
	}
	for i := 0; i < compareCount; i++ {
		srcParamType := paramTypeAt(src.Params, i)
		dstParamType := paramTypeAt(dst.Params, i)
		if srcParamType == nil || dstParamType == nil {
			continue
		}
		if !sc.assignable(dstParamType, srcParamType) {
			return false
		}
	}
	return true
}

func isSubclassOf(obj *tsObject, targetClassID int) bool {
	for cur := obj; cur != nil; cur = cur.SuperClass {
		if cur.ClassID == targetClassID {
			return true
		}
	}
	return false
}

func requiredParamCount(params []*tsSigParam) int {
	n := 0
	for _, p := range params {
		if !p.Optional && !p.Rest {
			n++
		}
	}
	return n
}

func maxParamCount(params []*tsSigParam) int {
	if hasRestParam(params) {
		return -1
	}
	return len(params)
}

func hasRestParam(params []*tsSigParam) bool {
	return len(params) > 0 && params[len(params)-1].Rest
}

func paramTypeAt(params []*tsSigParam, index int) tsType {
	if index < len(params) {
		p := params[index]
		if p.Rest {
			if arr, ok := unwrapLazy(p.Type).(*tsArray); ok {
				return arr.Element
			}
			return tsAny
		}
		if p.Optional {
			return makeUnion(p.Type, tsUndefined)
		}
		return p.Type
	}
	if hasRestParam(params) {
		last := params[len(params)-1]
		if arr, ok := unwrapLazy(last.Type).(*tsArray); ok {
			return arr.Element
		}
		return tsAny
	}
	return nil
}

func arrayToStructuralObject(arr *tsArray) *tsObject {
	obj := newTSObject("")
	obj.setProp(&tsProp{Name: "length", Type: tsNumber, Readonly: arr.Readonly})
	obj.NumberIndex = &tsIndexSig{ValueType: arr.Element, Readonly: arr.Readonly}
	return obj
}

func matchTemplateLiteral(val string, tmpl *tsTemplateType) bool {
	if len(tmpl.Quasis) == 0 {
		return val == ""
	}
	if len(tmpl.Types) == 0 {
		return val == tmpl.Quasis[0]
	}
	if !strings.HasPrefix(val, tmpl.Quasis[0]) {
		return false
	}
	rest := val[len(tmpl.Quasis[0]):]
	lastQuasi := tmpl.Quasis[len(tmpl.Quasis)-1]
	if !strings.HasSuffix(rest, lastQuasi) {
		return false
	}
	// Check intermediate static segments in order.
	rest = rest[:len(rest)-len(lastQuasi)]
	for i := 1; i < len(tmpl.Quasis)-1; i++ {
		idx := strings.Index(rest, tmpl.Quasis[i])
		if idx < 0 {
			return false
		}
		rest = rest[idx+len(tmpl.Quasis[i]):]
	}
	return true
}

// MARK: - Substitution & Generic Call-Site Inference

func substituteType(t tsType, subst map[int]tsType) tsType {
	return substituteTypeVisited(t, subst, make(map[tsType]tsType))
}

func substituteTypeVisited(t tsType, subst map[int]tsType, visited map[tsType]tsType) tsType {
	if t == nil || len(subst) == 0 {
		return t
	}
	if lazy, ok := t.(*tsLazyType); ok && lazy.resolved == nil && lazy.resolve != nil {
		if cached, found := visited[lazy]; found {
			return cached
		}
		if lazy.resolving {
			return lazy
		}
		substCopy := make(map[int]tsType, len(subst))
		for k, v := range subst {
			substCopy[k] = v
		}
		deferred := &tsLazyType{Name: lazy.Name}
		deferred.resolve = func() tsType {
			return substituteType(unwrapLazy(lazy), substCopy)
		}
		visited[lazy] = deferred
		return deferred
	}
	t = unwrapLazy(t)
	if cached, ok := visited[t]; ok {
		return cached
	}

	switch v := t.(type) {
	case *tsTypeParam:
		if rep, ok := subst[v.ID]; ok {
			return rep
		}
		return v
	case *tsUnion:
		out := make([]tsType, len(v.Types))
		for i, sub := range v.Types {
			out[i] = substituteTypeVisited(sub, subst, visited)
		}
		return makeUnion(out...)
	case *tsIntersection:
		out := make([]tsType, len(v.Types))
		for i, sub := range v.Types {
			out[i] = substituteTypeVisited(sub, subst, visited)
		}
		return makeIntersection(out...)
	case *tsArray:
		return &tsArray{
			Element:  substituteTypeVisited(v.Element, subst, visited),
			Readonly: v.Readonly,
		}
	case *tsTuple:
		elems := make([]tsTupleElem, len(v.Elements))
		for i, el := range v.Elements {
			elems[i] = tsTupleElem{
				Label:    el.Label,
				Type:     substituteTypeVisited(el.Type, subst, visited),
				Optional: el.Optional,
				Rest:     el.Rest,
			}
		}
		return &tsTuple{Elements: elems, Readonly: v.Readonly}
	case *tsTemplateType:
		types := make([]tsType, len(v.Types))
		for i, sub := range v.Types {
			types[i] = substituteTypeVisited(sub, subst, visited)
		}
		return &tsTemplateType{Quasis: v.Quasis, Types: types}
	case *tsObject:
		clone := newTSObject(v.Name)
		clone.ClassID = v.ClassID
		clone.IsAbstract = v.IsAbstract
		clone.IsEnumObject = v.IsEnumObject
		clone.EnumID = v.EnumID
		clone.BuiltinKind = v.BuiltinKind
		visited[v] = clone
		if v.SuperClass != nil {
			if sup, ok := substituteTypeVisited(v.SuperClass, subst, visited).(*tsObject); ok {
				clone.SuperClass = sup
			}
		}
		if len(v.TypeArgs) > 0 {
			clone.TypeArgs = make([]tsType, len(v.TypeArgs))
			for i, a := range v.TypeArgs {
				clone.TypeArgs[i] = substituteTypeVisited(a, subst, visited)
			}
		}
		for _, name := range v.PropOrder {
			p := v.Properties[name]
			clone.setProp(&tsProp{
				Name:          p.Name,
				Type:          substituteTypeVisited(p.Type, subst, visited),
				Optional:      p.Optional,
				Readonly:      p.Readonly,
				Accessibility: p.Accessibility,
				IsAbstract:    p.IsAbstract,
				IsStatic:      p.IsStatic,
				OwnerClassID:  p.OwnerClassID,
			})
		}
		if v.StringIndex != nil {
			clone.StringIndex = &tsIndexSig{
				ValueType: substituteTypeVisited(v.StringIndex.ValueType, subst, visited),
				Readonly:  v.StringIndex.Readonly,
			}
		}
		if v.NumberIndex != nil {
			clone.NumberIndex = &tsIndexSig{
				ValueType: substituteTypeVisited(v.NumberIndex.ValueType, subst, visited),
				Readonly:  v.NumberIndex.Readonly,
			}
		}
		for _, sig := range v.CallSigs {
			clone.CallSigs = append(clone.CallSigs, substituteSignatureVisited(sig, subst, visited))
		}
		for _, sig := range v.ConstructSigs {
			clone.ConstructSigs = append(clone.ConstructSigs, substituteSignatureVisited(sig, subst, visited))
		}
		return clone
	default:
		return t
	}
}

// instantiateSignature substitutes a signature's own type parameters (used at
// generic call/new/instantiation sites) and drops those bound type parameters.
func instantiateSignature(sig *tsSignature, subst map[int]tsType) *tsSignature {
	if sig == nil {
		return nil
	}
	visited := make(map[tsType]tsType)
	params := make([]*tsSigParam, len(sig.Params))
	for i, p := range sig.Params {
		params[i] = &tsSigParam{
			Name:     p.Name,
			Type:     substituteTypeVisited(p.Type, subst, visited),
			Optional: p.Optional,
			Rest:     p.Rest,
		}
	}
	var pred *tsPredicateInfo
	if sig.Predicate != nil {
		pred = &tsPredicateInfo{
			Asserts:    sig.Predicate.Asserts,
			ParamIndex: sig.Predicate.ParamIndex,
			ParamName:  sig.Predicate.ParamName,
			Target:     substituteTypeVisited(sig.Predicate.Target, subst, visited),
		}
	}
	return &tsSignature{
		TypeParams: nil,
		ThisType:   substituteTypeVisited(sig.ThisType, subst, visited),
		Params:     params,
		ReturnType: substituteTypeVisited(sig.ReturnType, subst, visited),
		Predicate:  pred,
		IsAbstract: sig.IsAbstract,
	}
}

func substituteSignature(sig *tsSignature, subst map[int]tsType) *tsSignature {
	return substituteSignatureVisited(sig, subst, make(map[tsType]tsType))
}

func substituteSignatureVisited(sig *tsSignature, subst map[int]tsType, visited map[tsType]tsType) *tsSignature {
	if sig == nil {
		return nil
	}
	// Remove shadowed type parameters.
	filtered := subst
	if len(sig.TypeParams) > 0 {
		filtered = make(map[int]tsType, len(subst))
		for k, v := range subst {
			filtered[k] = v
		}
		for _, tp := range sig.TypeParams {
			delete(filtered, tp.ID)
		}
	}
	params := make([]*tsSigParam, len(sig.Params))
	for i, p := range sig.Params {
		params[i] = &tsSigParam{
			Name:     p.Name,
			Type:     substituteTypeVisited(p.Type, filtered, visited),
			Optional: p.Optional,
			Rest:     p.Rest,
		}
	}
	var pred *tsPredicateInfo
	if sig.Predicate != nil {
		pred = &tsPredicateInfo{
			Asserts:    sig.Predicate.Asserts,
			ParamIndex: sig.Predicate.ParamIndex,
			ParamName:  sig.Predicate.ParamName,
			Target:     substituteTypeVisited(sig.Predicate.Target, filtered, visited),
		}
	}
	return &tsSignature{
		TypeParams: sig.TypeParams,
		ThisType:   substituteTypeVisited(sig.ThisType, filtered, visited),
		Params:     params,
		ReturnType: substituteTypeVisited(sig.ReturnType, filtered, visited),
		Predicate:  pred,
		IsAbstract: sig.IsAbstract,
	}
}

func inferTypeArguments(sig *tsSignature, argTypes []tsType) map[int]tsType {
	inferred := make(map[int][]tsType)
	targetIDs := make(map[int]bool, len(sig.TypeParams))
	for _, tp := range sig.TypeParams {
		targetIDs[tp.ID] = true
	}

	var unify func(paramT, argT tsType, depth int)
	unify = func(paramT, argT tsType, depth int) {
		if paramT == nil || argT == nil || depth > 24 {
			return
		}
		paramT = unwrapLazy(paramT)
		argT = unwrapLazy(argT)

		if tp, ok := paramT.(*tsTypeParam); ok && targetIDs[tp.ID] {
			inferred[tp.ID] = append(inferred[tp.ID], widenType(argT))
			return
		}
		switch pt := paramT.(type) {
		case *tsArray:
			switch at := argT.(type) {
			case *tsArray:
				unify(pt.Element, at.Element, depth+1)
			case *tsTuple:
				var elems []tsType
				for _, el := range at.Elements {
					elems = append(elems, el.Type)
				}
				if len(elems) > 0 {
					unify(pt.Element, makeUnion(elems...), depth+1)
				}
			}
		case *tsTuple:
			if at, ok := argT.(*tsTuple); ok {
				for i := 0; i < len(pt.Elements) && i < len(at.Elements); i++ {
					unify(pt.Elements[i].Type, at.Elements[i].Type, depth+1)
				}
			}
		case *tsUnion:
			// Filter out concrete union constituents (such as `null | undefined` in
			// `T | null | undefined`) before unifying remaining members with type params.
			filteredArg := argT
			for _, sub := range pt.Types {
				if _, isTP := unwrapLazy(sub).(*tsTypeParam); !isTP {
					filteredArg = excludeType(filteredArg, sub)
				}
			}
			if filteredArg == tsNever {
				filteredArg = argT
			}
			for _, sub := range pt.Types {
				if _, isTP := unwrapLazy(sub).(*tsTypeParam); isTP {
					unify(sub, filteredArg, depth+1)
				} else if !isNullishType(sub) {
					unify(sub, filteredArg, depth+1)
				}
			}
		case *tsObject:
			if pt.BuiltinKind == "Iterable" && len(pt.TypeArgs) == 1 {
				switch at := argT.(type) {
				case *tsArray:
					unify(pt.TypeArgs[0], at.Element, depth+1)
					return
				case *tsTuple:
					var elems []tsType
					for _, el := range at.Elements {
						if el.Rest {
							if arr, ok := unwrapLazy(el.Type).(*tsArray); ok {
								elems = append(elems, arr.Element)
							}
						} else {
							elems = append(elems, el.Type)
						}
					}
					if len(elems) > 0 {
						unify(pt.TypeArgs[0], makeUnion(elems...), depth+1)
					}
					return
				case *tsObject:
					switch at.BuiltinKind {
					case "Iterable", "Set", "Generator", "Iterator":
						if len(at.TypeArgs) >= 1 {
							unify(pt.TypeArgs[0], at.TypeArgs[0], depth+1)
							return
						}
					case "Map":
						if len(at.TypeArgs) == 2 {
							pair := &tsTuple{Elements: []tsTupleElem{{Type: at.TypeArgs[0]}, {Type: at.TypeArgs[1]}}}
							unify(pt.TypeArgs[0], pair, depth+1)
							return
						}
					}
					if elemT, ok := iterableElementFromSymbolIterator(at); ok {
						unify(pt.TypeArgs[0], elemT, depth+1)
						return
					}
				}
			}
			if au, ok := argT.(*tsUnion); ok {
				for _, sub := range au.Types {
					unify(pt, sub, depth+1)
				}
				return
			}
			if ao, ok := argT.(*tsObject); ok {
				if pt.BuiltinKind != "" && pt.BuiltinKind == ao.BuiltinKind && len(pt.TypeArgs) == len(ao.TypeArgs) {
					for i := range pt.TypeArgs {
						unify(pt.TypeArgs[i], ao.TypeArgs[i], depth+1)
					}
				}
				for name, pp := range pt.Properties {
					if ap := ao.getProp(name); ap != nil {
						unify(pp.Type, ap.Type, depth+1)
					}
				}
				if len(pt.CallSigs) == 1 && len(ao.CallSigs) >= 1 {
					psig := pt.CallSigs[0]
					asig := ao.CallSigs[0]
					for i := 0; i < len(psig.Params) && i < len(asig.Params); i++ {
						unify(psig.Params[i].Type, asig.Params[i].Type, depth+1)
					}
					unify(psig.ReturnType, asig.ReturnType, depth+1)
				}
			}
		}
	}

	for i, argT := range argTypes {
		pType := paramTypeAt(sig.Params, i)
		if pType != nil {
			unify(pType, argT, 0)
		}
	}

	result := make(map[int]tsType, len(sig.TypeParams))
	for _, tp := range sig.TypeParams {
		if cands := inferred[tp.ID]; len(cands) > 0 {
			result[tp.ID] = makeUnion(cands...)
		} else if tp.Default != nil {
			result[tp.ID] = substituteType(tp.Default, result)
		} else if tp.Constraint != nil {
			result[tp.ID] = substituteType(tp.Constraint, result)
		} else {
			result[tp.ID] = tsUnknown
		}
	}
	return result
}

// typesOverlap reports whether two types have any common values (for `===` and `as` checks).
func typesOverlap(a, b tsType) bool {
	if isAssignableTo(a, b) || isAssignableTo(b, a) {
		return true
	}
	a = unwrapLazy(a)
	b = unwrapLazy(b)
	if a == tsAny || b == tsAny || a == tsUnknown || b == tsUnknown {
		return true
	}
	if ua, ok := a.(*tsUnion); ok {
		for _, sub := range ua.Types {
			if typesOverlap(sub, b) {
				return true
			}
		}
		return false
	}
	if ub, ok := b.(*tsUnion); ok {
		for _, sub := range ub.Types {
			if typesOverlap(a, sub) {
				return true
			}
		}
		return false
	}
	// Two object types may overlap if they don't have conflicting required property types.
	if ao, ok := a.(*tsObject); ok {
		if bo, ok := b.(*tsObject); ok {
			for name, ap := range ao.allProps() {
				if bp := bo.getProp(name); bp != nil && !ap.Optional && !bp.Optional {
					if !typesOverlap(ap.Type, bp.Type) {
						return false
					}
				}
			}
			return true
		}
	}
	return false
}

// sortedPropNames gives deterministic iteration order for error messages and formatting.
func sortedPropNames(props map[string]*tsProp) []string {
	names := make([]string, 0, len(props))
	for k := range props {
		names = append(names, k)
	}
	sort.Strings(names)
	return names
}
