package coldmoon

// Control-flow narrowing engine for Coldmoon's TypeScript type checker.
// Understands Coldmoon's runtime semantics including `typeof null === "null"`.

func (c *tsChecker) narrowByCondition(cond Expression, env *tsTypeEnv) (thenEnv *tsTypeEnv, elseEnv *tsTypeEnv) {
	thenEnv = env.cloneShallow()
	elseEnv = env.cloneShallow()
	if cond == nil {
		return
	}

	// Unwrap parens.
	for {
		if paren, ok := cond.(*ParenthesizedExpression); ok {
			cond = paren.Expression
			continue
		}
		break
	}

	switch e := cond.(type) {
	case *UnaryExpression:
		if e.Operator == UnaryOperatorLogicalNot {
			t, f := c.narrowByCondition(e.Operand, env)
			return f, t
		}

	case *ExpressionLogicalExpression:
		switch e.Operator {
		case LogicalOperatorAnd:
			leftThen, _ := c.narrowByCondition(e.Left, env)
			rightThen, _ := c.narrowByCondition(e.Right, leftThen)
			return rightThen, elseEnv
		case LogicalOperatorOr:
			_, leftElse := c.narrowByCondition(e.Left, env)
			_, rightElse := c.narrowByCondition(e.Right, leftElse)
			return thenEnv, rightElse
		}

	case *IdentifierReference:
		name := string(e.Identifier)
		if b, ok := env.lookupValue(name); ok {
			thenEnv.overrideValueType(name, narrowTruthy(b.Type))
			elseEnv.overrideValueType(name, narrowFalsy(b.Type))
		}

	case *MemberExpression:
		if objName, propName, ok := extractSimpleMember(e); ok {
			if b, found := env.lookupValue(objName); found {
				thenT, elseT := narrowDiscriminatedUnionTruthy(b.Type, propName)
				thenEnv.overrideValueType(objName, thenT)
				elseEnv.overrideValueType(objName, elseT)
			}
		}

	case *EqualityExpression:
		negated := e.Operator == EqualityOperatorStrictNotEqual
		c.narrowByEquality(e.Left, e.Right, negated, env, thenEnv, elseEnv)

	case *RelationalExpression:
		if e.Operator == RelationalOperatorInstanceof {
			c.narrowByInstanceof(e.Left, e.Right, env, thenEnv, elseEnv)
		}

	case *CallExpression:
		c.narrowByTypePredicateCall(e, env, thenEnv, elseEnv)
	}

	return thenEnv, elseEnv
}

func (c *tsChecker) narrowByEquality(left, right Expression, negated bool, baseEnv, thenEnv, elseEnv *tsTypeEnv) {
	apply := func(name string, matchType, missType tsType) {
		if negated {
			thenEnv.overrideValueType(name, missType)
			elseEnv.overrideValueType(name, matchType)
		} else {
			thenEnv.overrideValueType(name, matchType)
			elseEnv.overrideValueType(name, missType)
		}
	}

	// 1. `typeof x === "string"` (either operand order).
	if name, tag, ok := matchTypeofComparison(left, right); ok {
		if b, found := baseEnv.lookupValue(name); found {
			matchT, missT := narrowByTypeofTag(b.Type, tag)
			apply(name, matchT, missT)
			return
		}
	}

	// 2. `x === literal / null / undefined / enum member` (either operand order).
	if ident, other, ok := matchIdentAndExpr(left, right); ok {
		name := string(ident.Identifier)
		if b, found := baseEnv.lookupValue(name); found {
			rhsT := c.checkExpression(other, baseEnv, nil)
			matchT, missT := narrowByValueMatch(b.Type, rhsT)
			apply(name, matchT, missT)
			return
		}
	}

	// 3. Discriminated union check: `obj.prop === "kind"` (either operand order).
	if objName, propName, other, ok := matchMemberAndExpr(left, right); ok {
		if b, found := baseEnv.lookupValue(objName); found {
			rhsT := c.checkExpression(other, baseEnv, nil)
			matchT, missT := narrowDiscriminatedUnion(b.Type, propName, rhsT)
			apply(objName, matchT, missT)
			return
		}
	}
}

func (c *tsChecker) narrowByInstanceof(left, right Expression, baseEnv, thenEnv, elseEnv *tsTypeEnv) {
	ident, ok := unwrapParens(left).(*IdentifierReference)
	if !ok {
		return
	}
	name := string(ident.Identifier)
	b, found := baseEnv.lookupValue(name)
	if !found {
		return
	}
	rhsT := unwrapLazy(c.checkExpression(right, baseEnv, nil))
	ctorObj, ok := rhsT.(*tsObject)
	if !ok || len(ctorObj.ConstructSigs) == 0 {
		return
	}
	instType := ctorObj.ConstructSigs[0].ReturnType
	if instType == nil {
		return
	}
	matchT := narrowToTarget(b.Type, instType)
	missT := excludeType(b.Type, instType)
	thenEnv.overrideValueType(name, matchT)
	elseEnv.overrideValueType(name, missT)
}

func (c *tsChecker) narrowByTypePredicateCall(call *CallExpression, baseEnv, thenEnv, elseEnv *tsTypeEnv) {
	calleeT := unwrapLazy(c.checkExpression(call.Callee, baseEnv, nil))
	obj, ok := calleeT.(*tsObject)
	if !ok {
		return
	}
	for _, sig := range obj.CallSigs {
		if sig.Predicate == nil || sig.Predicate.Asserts || sig.Predicate.ParamIndex < 0 {
			continue
		}
		if sig.Predicate.ParamIndex >= len(call.Arguments) {
			continue
		}
		arg := unwrapParens(call.Arguments[sig.Predicate.ParamIndex])
		ident, ok := arg.(*IdentifierReference)
		if !ok {
			continue
		}
		name := string(ident.Identifier)
		b, found := baseEnv.lookupValue(name)
		if !found {
			continue
		}
		predTarget := sig.Predicate.Target
		if len(sig.TypeParams) > 0 {
			argTypes := make([]tsType, len(call.Arguments))
			for i, a := range call.Arguments {
				argTypes[i] = c.checkExpression(a, baseEnv, nil)
			}
			subst := inferTypeArguments(sig, argTypes)
			predTarget = substituteType(predTarget, subst)
		}
		thenEnv.overrideValueType(name, narrowToTarget(b.Type, predTarget))
		elseEnv.overrideValueType(name, excludeType(b.Type, predTarget))
		return
	}
}

// applyAssertionCallNarrowing applies `asserts x` / `asserts x is T` narrowing
// to the current block environment after an expression statement call.
func (c *tsChecker) applyAssertionCallNarrowing(call *CallExpression, env *tsTypeEnv) {
	calleeT := unwrapLazy(c.checkExpression(call.Callee, env, nil))
	obj, ok := calleeT.(*tsObject)
	if !ok {
		return
	}
	for _, sig := range obj.CallSigs {
		if sig.Predicate == nil || !sig.Predicate.Asserts || sig.Predicate.ParamIndex < 0 {
			continue
		}
		if sig.Predicate.ParamIndex >= len(call.Arguments) {
			continue
		}
		arg := unwrapParens(call.Arguments[sig.Predicate.ParamIndex])
		ident, ok := arg.(*IdentifierReference)
		if !ok {
			continue
		}
		name := string(ident.Identifier)
		b, found := env.lookupValue(name)
		if !found {
			continue
		}
		if sig.Predicate.Target == nil {
			env.overrideValueType(name, narrowTruthy(b.Type))
		} else {
			target := sig.Predicate.Target
			if len(sig.TypeParams) > 0 {
				argTypes := make([]tsType, len(call.Arguments))
				for i, a := range call.Arguments {
					argTypes[i] = c.checkExpression(a, env, nil)
				}
				subst := inferTypeArguments(sig, argTypes)
				target = substituteType(target, subst)
			}
			env.overrideValueType(name, narrowToTarget(b.Type, target))
		}
		return
	}
}

func unwrapParens(expr Expression) Expression {
	for {
		if p, ok := expr.(*ParenthesizedExpression); ok {
			expr = p.Expression
			continue
		}
		return expr
	}
}

func matchTypeofComparison(left, right Expression) (identName string, tag string, ok bool) {
	if name, tagStr, matched := matchTypeofSide(left, right); matched {
		return name, tagStr, true
	}
	return matchTypeofSide(right, left)
}

func matchTypeofSide(typeofSide, literalSide Expression) (string, string, bool) {
	unary, ok := unwrapParens(typeofSide).(*UnaryExpression)
	if !ok || unary.Operator != UnaryOperatorTypeof {
		return "", "", false
	}
	ident, ok := unwrapParens(unary.Operand).(*IdentifierReference)
	if !ok {
		return "", "", false
	}
	lit, ok := unwrapParens(literalSide).(*StringLiteral)
	if !ok {
		return "", "", false
	}
	return string(ident.Identifier), lit.Value, true
}

func matchIdentAndExpr(left, right Expression) (*IdentifierReference, Expression, bool) {
	if id, ok := unwrapParens(left).(*IdentifierReference); ok {
		return id, right, true
	}
	if id, ok := unwrapParens(right).(*IdentifierReference); ok {
		return id, left, true
	}
	return nil, nil, false
}

func matchMemberAndExpr(left, right Expression) (objName string, propName string, other Expression, ok bool) {
	if o, p, matched := extractSimpleMember(left); matched {
		return o, p, right, true
	}
	if o, p, matched := extractSimpleMember(right); matched {
		return o, p, left, true
	}
	return "", "", nil, false
}

func extractSimpleMember(expr Expression) (string, string, bool) {
	mem, ok := unwrapParens(expr).(*MemberExpression)
	if !ok {
		return "", "", false
	}
	objIdent, ok := unwrapParens(mem.Member).(*IdentifierReference)
	if !ok {
		return "", "", false
	}
	propIdent, ok := mem.Property.(*ASTPropertyIdentifier)
	if !ok {
		return "", "", false
	}
	return string(objIdent.Identifier), string(propIdent.Identifier), true
}

// narrowByTypeofTag implements `typeof x === tag` narrowing aligned with
// Coldmoon's modernized JS runtime where `typeof null === "null"`.
func narrowByTypeofTag(t tsType, tag string) (matched tsType, excluded tsType) {
	t = unwrapLazy(t)
	if t == tsAny || t == tsUnknown {
		switch tag {
		case "string":
			return tsString, t
		case "number":
			return tsNumber, t
		case "boolean":
			return tsBoolean, t
		case "bigint":
			return tsBigInt, t
		case "symbol":
			return tsSymbol, t
		case "undefined":
			return tsUndefined, t
		case "null":
			return tsNull, t
		case "object":
			return tsObjectT, t
		case "function":
			return newTSFunctionType(&tsSignature{
				Params:     []*tsSigParam{{Name: "args", Type: &tsArray{Element: tsAny}, Rest: true}},
				ReturnType: tsAny,
			}), t
		}
		return t, t
	}

	if u, ok := t.(*tsUnion); ok {
		var yes, no []tsType
		for _, sub := range u.Types {
			m, e := narrowByTypeofTag(sub, tag)
			if m != tsNever {
				yes = append(yes, m)
			}
			if e != tsNever {
				no = append(no, e)
			}
		}
		return makeUnion(yes...), makeUnion(no...)
	}

	matches := typeMatchesTypeofTag(t, tag)
	if matches {
		return t, tsNever
	}
	return tsNever, t
}

func typeMatchesTypeofTag(t tsType, tag string) bool {
	t = unwrapLazy(t)
	switch v := t.(type) {
	case *tsPrimitive:
		switch tag {
		case "string":
			return v.Kind == tsPrimString
		case "number":
			return v.Kind == tsPrimNumber
		case "boolean":
			return v.Kind == tsPrimBoolean
		case "bigint":
			return v.Kind == tsPrimBigInt
		case "symbol":
			return v.Kind == tsPrimSymbol
		case "undefined":
			return v.Kind == tsPrimUndefined || v.Kind == tsPrimVoid
		case "null":
			// Coldmoon's modernized JS profile defines `typeof null === "null"`.
			return v.Kind == tsPrimNull
		case "object":
			return v.Kind == tsPrimObject
		}
	case *tsLiteral:
		return typeMatchesTypeofTag(v.widen(), tag)
	case *tsTemplateType:
		return tag == "string"
	case *tsEnumMemberType:
		return typeMatchesTypeofTag(v.ValueType, tag)
	case *tsArray, *tsTuple:
		return tag == "object"
	case *tsObject:
		if len(v.CallSigs) > 0 || len(v.ConstructSigs) > 0 {
			return tag == "function"
		}
		return tag == "object"
	case *tsTypeParam:
		if v.Constraint != nil {
			return typeMatchesTypeofTag(v.Constraint, tag)
		}
		return true
	}
	return false
}

func narrowByValueMatch(lhs, rhs tsType) (matched tsType, excluded tsType) {
	lhs = unwrapLazy(lhs)
	rhs = unwrapLazy(rhs)

	// Narrowing against `null` / `undefined` / literal / enum member.
	isUnit := rhs == tsNull || rhs == tsUndefined || isLiteralOrEnumMember(rhs)
	if lhs == tsAny || lhs == tsUnknown {
		if isUnit {
			return rhs, lhs
		}
		return lhs, lhs
	}

	if u, ok := lhs.(*tsUnion); ok {
		var yes, no []tsType
		for _, sub := range u.Types {
			m, e := narrowByValueMatch(sub, rhs)
			if m != tsNever {
				yes = append(yes, m)
			}
			if e != tsNever {
				no = append(no, e)
			}
		}
		return makeUnion(yes...), makeUnion(no...)
	}

	if isUnit {
		if typesIdentical(lhs, rhs) {
			return lhs, tsNever
		}
		if isAssignableTo(rhs, lhs) {
			// e.g. lhs is `string` and rhs is `"foo"`.
			return rhs, lhs
		}
		return tsNever, lhs
	}

	if typesOverlap(lhs, rhs) {
		return lhs, lhs
	}
	return tsNever, lhs
}

func narrowDiscriminatedUnion(objType tsType, propName string, valType tsType) (matched tsType, excluded tsType) {
	objType = unwrapLazy(objType)
	valType = unwrapLazy(valType)
	if u, ok := objType.(*tsUnion); ok {
		var yes, no []tsType
		for _, sub := range u.Types {
			m, e := narrowDiscriminatedUnion(sub, propName, valType)
			if m != tsNever {
				yes = append(yes, m)
			}
			if e != tsNever {
				no = append(no, e)
			}
		}
		return makeUnion(yes...), makeUnion(no...)
	}
	obj, ok := objType.(*tsObject)
	if !ok {
		return objType, objType
	}
	prop := obj.getProp(propName)
	if prop == nil {
		if valType == tsUndefined {
			return obj, tsNever
		}
		return tsNever, obj
	}
	propT := prop.Type
	if prop.Optional {
		propT = makeUnion(propT, tsUndefined)
	}
	if typesIdentical(propT, valType) {
		return obj, tsNever
	}
	if typesOverlap(propT, valType) {
		// If prop is a literal union or non-unit, could still match or miss.
		if isLiteralOrEnumMember(propT) && isLiteralOrEnumMember(valType) && !typesIdentical(propT, valType) {
			return tsNever, obj
		}
		return obj, obj
	}
	return tsNever, obj
}

func narrowDiscriminatedUnionTruthy(t tsType, propName string) (thenT, elseT tsType) {
	t = unwrapLazy(t)
	if u, ok := t.(*tsUnion); ok {
		var matchParts, missParts []tsType
		for _, sub := range u.Types {
			mt, xt := narrowDiscriminatedUnionTruthy(sub, propName)
			if mt != tsNever {
				matchParts = append(matchParts, mt)
			}
			if xt != tsNever {
				missParts = append(missParts, xt)
			}
		}
		if len(matchParts) > 0 {
			thenT = makeUnion(matchParts...)
		} else {
			thenT = tsNever
		}
		if len(missParts) > 0 {
			elseT = makeUnion(missParts...)
		} else {
			elseT = tsNever
		}
		return thenT, elseT
	}
	obj, ok := t.(*tsObject)
	if !ok {
		return t, t
	}
	prop := obj.getProp(propName)
	if prop == nil {
		return t, t
	}
	propT := prop.Type
	if prop.Optional {
		propT = makeUnion(propT, tsUndefined)
	}
	matchOk := narrowTruthy(propT) != tsNever
	missOk := narrowFalsy(propT) != tsNever
	if matchOk {
		thenT = obj
	} else {
		thenT = tsNever
	}
	if missOk {
		elseT = obj
	} else {
		elseT = tsNever
	}
	return thenT, elseT
}

func narrowTruthy(t tsType) tsType {
	t = unwrapLazy(t)
	if u, ok := t.(*tsUnion); ok {
		var kept []tsType
		for _, sub := range u.Types {
			n := narrowTruthy(sub)
			if n != tsNever {
				kept = append(kept, n)
			}
		}
		return makeUnion(kept...)
	}
	switch v := t.(type) {
	case *tsPrimitive:
		if v.Kind == tsPrimNull || v.Kind == tsPrimUndefined || v.Kind == tsPrimVoid {
			return tsNever
		}
	case *tsLiteral:
		switch v.Kind {
		case tsLitBoolean:
			if !v.BoolVal {
				return tsNever
			}
		case tsLitNumber:
			if v.NumberVal == 0 {
				return tsNever
			}
		case tsLitString:
			if v.StringVal == "" {
				return tsNever
			}
		case tsLitBigInt:
			if v.BigIntVal == "0" {
				return tsNever
			}
		}
	}
	return t
}

func narrowFalsy(t tsType) tsType {
	t = unwrapLazy(t)
	if u, ok := t.(*tsUnion); ok {
		var kept []tsType
		for _, sub := range u.Types {
			n := narrowFalsy(sub)
			if n != tsNever {
				kept = append(kept, n)
			}
		}
		return makeUnion(kept...)
	}
	switch v := t.(type) {
	case *tsPrimitive:
		switch v.Kind {
		case tsPrimNull, tsPrimUndefined, tsPrimVoid, tsPrimAny, tsPrimUnknown:
			return v
		case tsPrimBoolean:
			return tsBoolLit(false)
		case tsPrimNumber:
			return tsNumberLit(0)
		case tsPrimString:
			return tsStringLit("")
		case tsPrimBigInt:
			return tsBigIntLit("0")
		case tsPrimSymbol, tsPrimObject:
			return tsNever
		}
	case *tsLiteral:
		if narrowTruthy(v) == tsNever {
			return v
		}
		return tsNever
	case *tsObject, *tsArray, *tsTuple:
		// Objects, arrays, tuples, and functions are always truthy in JS.
		return tsNever
	}
	return t
}

func narrowToTarget(src, target tsType) tsType {
	src = unwrapLazy(src)
	target = unwrapLazy(target)
	if src == tsAny || src == tsUnknown {
		return target
	}
	if u, ok := src.(*tsUnion); ok {
		var kept []tsType
		for _, sub := range u.Types {
			if isAssignableTo(sub, target) {
				kept = append(kept, sub)
			} else if isAssignableTo(target, sub) {
				kept = append(kept, target)
			}
		}
		if len(kept) > 0 {
			return makeUnion(kept...)
		}
		return target
	}
	if isAssignableTo(src, target) {
		return src
	}
	if isAssignableTo(target, src) {
		return target
	}
	return makeIntersection(src, target)
}

func isLiteralOrEnumMember(t tsType) bool {
	switch unwrapLazy(t).(type) {
	case *tsLiteral, *tsEnumMemberType:
		return true
	default:
		return false
	}
}

// statementAlwaysTerminates conservatively reports whether executing stmt
// cannot fall through to the following statement (used for early-return
// narrowing and definite-return analysis).
func statementAlwaysTerminates(stmt Statement) bool {
	if stmt == nil {
		return false
	}
	switch s := stmt.(type) {
	case *ReturnStatement, *ThrowStatement, *BreakStatement, *StatementContinue:
		return true
	case *BlockStatement:
		return statementListAlwaysTerminates(s.Block.StatementList)
	case *IfStatement:
		return s.Alternate != nil &&
			statementAlwaysTerminates(s.Consequent) &&
			statementAlwaysTerminates(s.Alternate)
	case *TryStatement:
		if s.FinallyBlock != nil && statementListAlwaysTerminates(s.FinallyBlock.StatementList) {
			return true
		}
		tryTerm := statementListAlwaysTerminates(s.TryBlock.StatementList)
		if s.Catch == nil {
			return tryTerm
		}
		return tryTerm && statementListAlwaysTerminates(s.Catch.CatchBlock.StatementList)
	case *BreakableStatement:
		if s.SwitchStatement != nil && s.SwitchStatement.CaseBlock != nil && s.SwitchStatement.CaseBlock.DefaultClause != nil {
			cb := s.SwitchStatement.CaseBlock
			allClauses := append([]*CaseClause{}, cb.CaseClauses...)
			allClauses = append(allClauses, cb.CaseClausesAfterDefault...)
			for _, cc := range allClauses {
				if len(cc.StatementList) > 0 && !statementListAlwaysTerminates(cc.StatementList) {
					return false
				}
			}
			return statementListAlwaysTerminates(cb.DefaultClause.StatementList)
		}
	}
	return false
}

func statementListAlwaysTerminates(list StatementList) bool {
	for _, item := range list {
		if si, ok := item.(*StatementListItemStatement); ok {
			if statementAlwaysTerminates(si.Statement) {
				return true
			}
		}
	}
	return false
}
