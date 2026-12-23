package coldmoon

const maxVMCallDepth = 10000

func (e *ECMAScriptFunction) callAccelerated(agent *Agent, thisArg Value, args []Value) (CompletionValue, bool) {
	if !e.vmCompileChecked {
		e.vmCompileChecked = true
		bc, err := compileFunctionToBytecode(e, nil)
		if err != nil {
			agent.engineStats.BytecodeFallbacks++
			return CompletionValue{}, false
		}
		e.vmBytecode = bc
		agent.engineStats.BytecodeCompiled++
		if agent.engineConfig.DumpBytecode != nil {
			_, _ = agent.engineConfig.DumpBytecode.Write([]byte(bc.Disassemble()))
		}
	}
	bc := e.vmBytecode
	if bc == nil {
		return CompletionValue{}, false
	}

	if agent.vmCallDepth >= maxVMCallDepth {
		var co CompletionValue
		return co.ThrowRangeError(agent, "Maximum call stack size exceeded"), true
	}
	agent.vmCallDepth++
	defer func() { agent.vmCallDepth-- }()

	// Tier-2 JIT dispatch & profiling.
	if agent.engineConfig.Mode == EngineJIT {
		if bc.Compiled != nil {
			agent.engineStats.JITCalls++
			if res, ok := bc.Compiled.Execute(agent, e, bc, thisArg, args); ok {
				return res, true
			}
			agent.engineStats.JITDeopts++
			bc.DeoptCount++
			if bc.DeoptCount >= agent.engineConfig.maxDeopts() {
				bc.JITDisabled = true
			}
		} else {
			for i := 0; i < bc.NumParams && i < len(args); i++ {
				bc.ParamFeedback[i] = bc.ParamFeedback[i].merge(classifyValueFeedback(args[i]))
			}
			bc.CallCount++
			if !bc.JITDisabled && bc.CallCount >= agent.engineConfig.jitThreshold() {
				compileBytecodeToJIT(agent, bc)
				if bc.Compiled != nil {
					agent.engineStats.JITCalls++
					if res, ok := bc.Compiled.Execute(agent, e, bc, thisArg, args); ok {
						return res, true
					}
					agent.engineStats.JITDeopts++
					bc.DeoptCount++
					if bc.DeoptCount >= agent.engineConfig.maxDeopts() {
						bc.JITDisabled = true
					}
				}
			}
		}
	}

	agent.engineStats.VMCalls++
	return executeBytecodeFunc(agent, e, bc, thisArg, args), true
}

func executeScriptAccelerated(agent *Agent, script *ScriptRecord, lexicalEnv EnvironmentRecord) (CompletionValue, bool) {
	bc, err := compileScriptToBytecode(script)
	if err != nil {
		agent.engineStats.BytecodeFallbacks++
		return CompletionValue{}, false
	}
	agent.engineStats.BytecodeCompiled++
	if agent.engineConfig.DumpBytecode != nil {
		_, _ = agent.engineConfig.DumpBytecode.Write([]byte(bc.Disassemble()))
	}
	agent.engineStats.VMCalls++
	return executeBytecodeFrame(agent, nil, bc, lexicalEnv, agent.CurrentRealm().GlobalObject.ToValue(), nil, nil), true
}

func classifyValueFeedback(v Value) TypeFeedback {
	switch v.(type) {
	case *NumberValue:
		return FBNumber
	case *StringValue:
		return FBString
	case *BooleanValue:
		return FBBool
	default:
		return FBAny
	}
}

func executeBytecodeFunc(agent *Agent, fn *ECMAScriptFunction, bc *BytecodeFunc, thisArg Value, args []Value) CompletionValue {
	if fn.ThisMode == ThisModeLexical && fn.Environment != nil {
		// Arrow functions inherit lexical `this` from their enclosing environment.
		if envRec, ok := fn.Environment.(*FunctionEnvironment); ok && envRec.thisBindingStatus == ThisBindingStatusInitialized {
			thisArg = envRec.thisValue
		}
	}
	return executeBytecodeFrame(agent, fn, bc, fn.Environment, thisArg, args, fn.vmUpvalues)
}

func executeBytecodeFrame(
	agent *Agent,
	fn *ECMAScriptFunction,
	bc *BytecodeFunc,
	outerEnv EnvironmentRecord,
	thisArg Value,
	args []Value,
	upvalues []*Binding,
) (co CompletionValue) {
	var localBuf [16]Value
	var locals []Value
	if bc.NumLocals <= len(localBuf) {
		locals = localBuf[:bc.NumLocals]
	} else {
		locals = make([]Value, bc.NumLocals)
	}

	var cells []*Binding
	if bc.HasCapturedLocals {
		cells = make([]*Binding, bc.NumLocals)
		for i := 0; i < bc.NumLocals; i++ {
			if bc.LocalCaptured[i] {
				cells[i] = &Binding{
					Mutable: bc.LocalMutable[i],
					Strict:  !bc.LocalMutable[i],
				}
			}
		}
	}

	// Bind parameters (including optional rest parameter).
	for i := 0; i < bc.NumParams; i++ {
		var val Value = UndefinedValue
		if i < len(args) && args[i] != nil {
			val = args[i]
		}
		if cells != nil && cells[i] != nil {
			cells[i].Value = val
		} else {
			locals[i] = val
		}
	}
	if bc.HasRestParam {
		var rest []Value
		if bc.NumParams < len(args) {
			rest = args[bc.NumParams:]
		}
		arr := CreateArrayFromList(agent, rest).ToValue()
		if cells != nil && cells[bc.RestSlot] != nil {
			cells[bc.RestSlot].Value = arr
		} else {
			locals[bc.RestSlot] = arr
		}
	}

	var stackBuf [32]Value
	var stack []Value
	if bc.MaxStack <= len(stackBuf) {
		stack = stackBuf[:bc.MaxStack]
	} else {
		stack = make([]Value, bc.MaxStack)
	}
	sp := 0
	code := bc.Code
	pc := 0

	// Recover language-level throws (Value panics) and route through TryTable.
	defer func() {
		if r := recover(); r != nil {
			if val, ok := r.(Value); ok {
				co = CompletionValue{t: CompletionTypeThrow, err: val}
			} else {
				panic(r)
			}
		}
	}()

	handleThrow := func(errVal Value, atPC int) bool {
		for i := len(bc.TryTable) - 1; i >= 0; i-- {
			h := bc.TryTable[i]
			if atPC >= h.StartPC && atPC < h.EndPC {
				sp = h.StackDepth
				stack[sp] = errVal
				sp++
				pc = h.TargetPC
				return true
			}
		}
		co = CompletionValue{t: CompletionTypeThrow, err: errVal}
		return false
	}

	var vmHelper *VM
	getVM := func() *VM {
		if vmHelper == nil {
			vmHelper = NewVM2(agent)
		}
		return vmHelper
	}

	for pc < len(code) {
		insPC := pc
		ins := code[pc]
		pc++

		switch ins.Op {
		case OpConst:
			stack[sp] = bc.Constants[ins.A]
			sp++
		case OpUndefined:
			stack[sp] = UndefinedValue
			sp++
		case OpNull:
			stack[sp] = NullValue
			sp++
		case OpTrue:
			stack[sp] = TrueValue
			sp++
		case OpFalse:
			stack[sp] = FalseValue
			sp++
		case OpThis:
			stack[sp] = thisArg
			sp++
		case OpPop:
			sp--
		case OpDup:
			stack[sp] = stack[sp-1]
			sp++

		case OpGetLocal:
			v := locals[ins.A]
			if v == nil {
				errVal := agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp] = v
			sp++
		case OpSetLocal:
			if locals[ins.A] == nil {
				errVal := agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			if !bc.LocalMutable[ins.A] {
				errVal := agent.ThrowTypeError("Assignment to constant variable")
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			locals[ins.A] = stack[sp-1]
		case OpInitLocal:
			sp--
			locals[ins.A] = stack[sp]

		case OpGetCell:
			cell := cells[ins.A]
			if cell.Value == nil {
				errVal := agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp] = cell.Value
			sp++
		case OpSetCell:
			cell := cells[ins.A]
			if cell.Value == nil {
				errVal := agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			if !cell.Mutable {
				errVal := agent.ThrowTypeError("Assignment to constant variable")
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			cell.Value = stack[sp-1]
		case OpInitCell:
			sp--
			cells[ins.A].Value = stack[sp]
		case OpCloneCell:
			old := cells[ins.A]
			cells[ins.A] = &Binding{
				Value:   old.Value,
				Mutable: old.Mutable,
				Strict:  old.Strict,
			}

		case OpGetUpvalue:
			if int(ins.A) < len(upvalues) && upvalues[ins.A] != nil {
				b := upvalues[ins.A]
				if b.Value == nil {
					errVal := agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")
					if !handleThrow(errVal, insPC) {
						return
					}
					continue
				}
				stack[sp] = b.Value
				sp++
				continue
			}
			// Fallback if closure was instantiated via AST path without vmUpvalues.
			name := bc.Upvalues[ins.A].Name
			val, errVal := vmGetFree(agent, outerEnv, name, &bc.BindingICs[insPC])
			if errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp] = val
			sp++

		case OpSetUpvalue:
			val := stack[sp-1]
			if int(ins.A) < len(upvalues) && upvalues[ins.A] != nil {
				b := upvalues[ins.A]
				if b.Value == nil {
					errVal := agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")
					if !handleThrow(errVal, insPC) {
						return
					}
					continue
				}
				if !b.Mutable {
					errVal := agent.ThrowTypeError("Assignment to constant variable")
					if !handleThrow(errVal, insPC) {
						return
					}
					continue
				}
				b.Value = val
				continue
			}
			name := bc.Upvalues[ins.A].Name
			if errVal := vmSetFree(agent, outerEnv, name, val, false, &bc.BindingICs[insPC]); errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}

		case OpGetFree:
			name := bc.Names[ins.A]
			val, errVal := vmGetFree(agent, outerEnv, name, &bc.BindingICs[insPC])
			if errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp] = val
			sp++

		case OpSetFree:
			name := bc.Names[ins.A]
			val := stack[sp-1]
			isInit := ins.B == 1
			if errVal := vmSetFree(agent, outerEnv, name, val, isInit, &bc.BindingICs[insPC]); errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}

		case OpTypeofFree:
			name := bc.Names[ins.A]
			val, errVal := vmGetFree(agent, outerEnv, name, &bc.BindingICs[insPC])
			if errVal != nil {
				stack[sp] = NewStringValue("undefined")
			} else {
				stack[sp] = NewStringValue(val.TypeString())
			}
			sp++

		case OpIncLocal:
			if locals[ins.A] == nil {
				if !handleThrow(agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization"), insPC) {
					return
				}
				continue
			}
			if n, ok := locals[ins.A].(*NumberValue); ok {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				locals[ins.A] = NewNumberValue(n.Data + 1)
			} else {
				res := getVM().ApplyStringOrNumericBinaryOperator(locals[ins.A], NewNumberValue(1), BinaryOperatorAddition)
				if res.IsAbrupt() {
					if !handleThrow(res.err, insPC) {
						return
					}
					continue
				}
				locals[ins.A] = res.value
			}
		case OpDecLocal:
			if locals[ins.A] == nil {
				if !handleThrow(agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization"), insPC) {
					return
				}
				continue
			}
			if n, ok := locals[ins.A].(*NumberValue); ok {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				locals[ins.A] = NewNumberValue(n.Data - 1)
			} else {
				res := getVM().ApplyStringOrNumericBinaryOperator(locals[ins.A], NewNumberValue(1), BinaryOperatorSubtraction)
				if res.IsAbrupt() {
					if !handleThrow(res.err, insPC) {
						return
					}
					continue
				}
				locals[ins.A] = res.value
			}

		case OpAdd:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			if ln, ok1 := l.(*NumberValue); ok1 {
				if rn, ok2 := r.(*NumberValue); ok2 {
					bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
					stack[sp-1] = NewNumberValue(ln.Data + rn.Data)
					continue
				}
			}
			if ls, ok1 := l.(*StringValue); ok1 {
				if rs, ok2 := r.(*StringValue); ok2 {
					bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBString)
					stack[sp-1] = NewStringValue(ls.Data + rs.Data)
					continue
				}
			}
			bc.Feedback[insPC] = FBAny
			res := getVM().ApplyStringOrNumericBinaryOperator(l, r, BinaryOperatorAddition)
			if res.IsAbrupt() {
				if !handleThrow(res.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = res.value

		case OpSub, OpMul, OpDiv, OpMod, OpExp, OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			if ln, ok1 := l.(*NumberValue); ok1 {
				if rn, ok2 := r.(*NumberValue); ok2 {
					bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
					stack[sp-1] = vmNumBinOp(ins.Op, ln, rn)
					continue
				}
			}
			bc.Feedback[insPC] = FBAny
			res := getVM().ApplyStringOrNumericBinaryOperator(l, r, opToBinaryOp(ins.Op))
			if res.IsAbrupt() {
				if !handleThrow(res.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = res.value

		case OpNeg:
			v := stack[sp-1]
			if n, ok := v.(*NumberValue); ok {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				stack[sp-1] = NewNumberValue(-n.Data)
				continue
			}
			num := ToNumeric(agent, v)
			if num.IsAbrupt() {
				if !handleThrow(num.err, insPC) {
					return
				}
				continue
			}
			if n, ok := num.value.(*NumberValue); ok {
				stack[sp-1] = NewNumberValue(-n.Data)
			} else {
				stack[sp-1] = num.value.(*BigIntValue).UnaryMinus()
			}
		case OpPos:
			v := stack[sp-1]
			if _, ok := v.(*NumberValue); ok {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				continue
			}
			num := v.ToNumber(agent)
			if num.IsAbrupt() {
				if !handleThrow(num.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = num.value
		case OpBitNot:
			v := stack[sp-1]
			if n, ok := v.(*NumberValue); ok {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				stack[sp-1] = n.BitwiseNot()
				continue
			}
			num := ToNumeric(agent, v)
			if num.IsAbrupt() {
				if !handleThrow(num.err, insPC) {
					return
				}
				continue
			}
			if n, ok := num.value.(*NumberValue); ok {
				stack[sp-1] = n.BitwiseNot()
			} else {
				stack[sp-1] = num.value.(*BigIntValue).BitwiseNot()
			}
		case OpNot:
			stack[sp-1] = NewBooleanValue(!stack[sp-1].ToBoolean())
		case OpTypeof:
			stack[sp-1] = NewStringValue(stack[sp-1].TypeString())

		case OpStrictEq:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			if ln, ok1 := l.(*NumberValue); ok1 {
				if rn, ok2 := r.(*NumberValue); ok2 {
					bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
					stack[sp-1] = NewBooleanValue(ln.Data == rn.Data)
					continue
				}
			}
			stack[sp-1] = NewBooleanValue(IsStrictlyEqual(l, r))
		case OpStrictNeq:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			if ln, ok1 := l.(*NumberValue); ok1 {
				if rn, ok2 := r.(*NumberValue); ok2 {
					bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
					stack[sp-1] = NewBooleanValue(ln.Data != rn.Data)
					continue
				}
			}
			stack[sp-1] = NewBooleanValue(!IsStrictlyEqual(l, r))

		case OpLt, OpLte, OpGt, OpGte:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			if ln, ok1 := l.(*NumberValue); ok1 {
				if rn, ok2 := r.(*NumberValue); ok2 {
					bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
					stack[sp-1] = NewBooleanValue(vmNumCmp(ins.Op, ln.Data, rn.Data))
					continue
				}
			}
			bc.Feedback[insPC] = FBAny
			var lt CompletionValue
			switch ins.Op {
			case OpLt:
				lt = IsLessThan(agent, l, r, IsLessThanOrderLeftFirst)
			case OpLte:
				lt = IsLessThan(agent, r, l, IsLessThanOrderRightFirst)
			case OpGt:
				lt = IsLessThan(agent, r, l, IsLessThanOrderRightFirst)
			case OpGte:
				lt = IsLessThan(agent, l, r, IsLessThanOrderLeftFirst)
			}
			if lt.IsAbrupt() {
				if !handleThrow(lt.err, insPC) {
					return
				}
				continue
			}
			if ins.Op == OpLt || ins.Op == OpGt {
				stack[sp-1] = NewBooleanValue(lt.value == TrueValue)
			} else {
				stack[sp-1] = NewBooleanValue(lt.value == FalseValue)
			}

		case OpInstanceof:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			stack[sp-1] = NewBooleanValue(getVM().InstanceOfOperator(l, r))

		case OpJump:
			pc = int(ins.A)
		case OpJumpIfFalse:
			sp--
			if !stack[sp].ToBoolean() {
				pc = int(ins.A)
			}
		case OpJumpIfTrue:
			sp--
			if stack[sp].ToBoolean() {
				pc = int(ins.A)
			}
		case OpJumpIfNullish:
			if IsUndefinedOrNull(stack[sp-1]) {
				pc = int(ins.A)
			}
		case OpJumpIfNotNullish:
			if !IsUndefinedOrNull(stack[sp-1]) {
				pc = int(ins.A)
			}
		case OpReturn:
			sp--
			return CompletionValue{value: stack[sp]}
		case OpThrow:
			sp--
			if !handleThrow(stack[sp], insPC) {
				return
			}

		case OpNewArray:
			n := int(ins.A)
			elems := make([]Value, n)
			sp -= n
			copy(elems, stack[sp:sp+n])
			stack[sp] = CreateArrayFromList(agent, elems).ToValue()
			sp++
		case OpNewObject:
			stack[sp] = OrdinaryObjectCreate(agent, agent.CurrentRealm().Intrinsics.ObjectPrototype, nil).ToValue()
			sp++

		case OpGetProp:
			objVal := stack[sp-1]
			key := bc.PropKeys[ins.A]
			val, errVal := vmGetProp(agent, objVal, key, &bc.PropICs[insPC])
			if errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = val
		case OpSetProp:
			val := stack[sp-1]
			objVal := stack[sp-2]
			sp--
			key := bc.PropKeys[ins.A]
			if errVal := vmSetProp(agent, objVal, key, val); errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = val
		case OpInitProp:
			val := stack[sp-1]
			objVal := stack[sp-2]
			sp--
			key := bc.PropKeys[ins.A]
			MustGetObject(objVal).CreateDataPropertyOrThrow(key, val)
		case OpGetIndex:
			keyVal := stack[sp-1]
			objVal := stack[sp-2]
			sp--
			val, errVal := vmGetIndex(agent, objVal, keyVal)
			if errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = val
		case OpSetIndex:
			val := stack[sp-1]
			keyVal := stack[sp-2]
			objVal := stack[sp-3]
			sp -= 2
			if errVal := vmSetIndex(agent, objVal, keyVal, val); errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = val

		case OpClosure:
			childBC := bc.Children[ins.A]
			meta := bc.ChildAST[ins.A]
			realm := agent.CurrentRealm()
			closure := OrdinaryFunctionCreate(
				agent,
				realm.Intrinsics.FunctionPrototype,
				meta.sourceText,
				meta.params,
				meta.body,
				meta.thisMode,
				outerEnv,
				nil,
			)
			if !meta.isArrow {
				MakeConstructor(closure, true, nil)
			}
			if meta.name != "" {
				SetFunctionName(closure, NewStringPropertyKey(meta.name), "")
			}
			closure.vmBytecode = childBC
			closure.vmCompileChecked = true
			if len(childBC.Upvalues) > 0 {
				uvs := make([]*Binding, len(childBC.Upvalues))
				for i, u := range childBC.Upvalues {
					if u.IsLocal {
						uvs[i] = cells[u.Index]
					} else if u.Index < len(upvalues) {
						uvs[i] = upvalues[u.Index]
					}
				}
				closure.vmUpvalues = uvs
			}
			stack[sp] = closure.ToValue()
			sp++

		case OpCall:
			argc := int(ins.A)
			sp -= argc
			argsSlice := stack[sp : sp+argc]
			callee := stack[sp-1]
			res := vmCall(agent, callee, UndefinedValue, argsSlice)
			if res.IsAbrupt() {
				if !handleThrow(res.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = res.value

		case OpCallMethod:
			argc := int(ins.A)
			sp -= argc
			argsSlice := stack[sp : sp+argc]
			callee := stack[sp-1]
			receiver := stack[sp-2]
			sp--
			res := vmCall(agent, callee, receiver, argsSlice)
			if res.IsAbrupt() {
				if !handleThrow(res.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = res.value

		case OpNew:
			argc := int(ins.A)
			sp -= argc
			argsSlice := stack[sp : sp+argc]
			callee := stack[sp-1]
			if !IsConstructor(callee) {
				if !handleThrow(agent.ThrowTypeError("Value is not a constructor"), insPC) {
					return
				}
				continue
			}
			res := MustGetObject(callee).Construct(argsSlice, nil)
			if res.IsAbrupt() {
				if !handleThrow(res.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = res.value.ToValue()

		case OpForOfInit:
			iterable := stack[sp-1]
			iterRec := GetIterator(agent, iterable, IteratorKindSync)
			if iterRec.IsAbrupt() {
				if !handleThrow(iterRec.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = iterRec.value.Iterator.ToValue()

		case OpForOfNext:
			iterObj := MustGetObject(stack[sp-1])
			sp--
			nextMethod := iterObj.Get(NewStringPropertyKey("next"))
			iterRec := &IteratorRecord{Iterator: iterObj, NextMethod: nextMethod}
			step, isDone := iterRec.IteratorStepValue()
			if step.IsAbrupt() {
				if !handleThrow(step.err, insPC) {
					return
				}
				continue
			}
			if isDone {
				pc = int(ins.B)
				continue
			}
			stack[sp] = step.value
			sp++

		default:
			panic("coldmoon VM: unhandled opcode " + ins.Op.String())
		}
	}
	return UndefinedValue.ToCompletion()
}

func vmCall(agent *Agent, callee, thisArg Value, args []Value) CompletionValue {
	ov, ok := callee.(*ObjectValue)
	if !ok || !IsCallable(callee) {
		var co CompletionValue
		return co.ThrowTypeError(agent, "Value is not callable")
	}
	if fn, ok := ov.Object.(*ECMAScriptFunction); ok &&
		!fn.IsClassConstructor &&
		fn.ECMAScriptCode != nil &&
		fn.ECMAScriptCode.Type == FunctionTypeNormal {
		if res, handled := fn.callAccelerated(agent, thisArg, args); handled {
			return res
		}
	}
	return callee.Call(agent, thisArg, args)
}

func vmGetFree(agent *Agent, env EnvironmentRecord, name string, ic *BindingIC) (Value, Value) {
	if ic != nil && ic.valid && ic.env == env && ic.binding != nil && ic.binding.Value != nil {
		agent.engineStats.ICHits++
		return ic.binding.Value, nil
	}
	agent.engineStats.ICMisses++
	if env == nil {
		return nil, agent.ThrowException(ReferenceError, name+" is not defined")
	}
	// Cache direct DeclarativeEnvironment bindings for O(1) lookup.
	cur := env
	for cur != nil {
		if decl, ok := cur.(*DeclarativeEnvironment); ok {
			if b, exists := decl.Bindings[name]; exists {
				if b.Value == nil {
					return nil, agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")
				}
				if ic != nil && cur == env {
					ic.env = env
					ic.binding = b
					ic.valid = true
				}
				return b.Value, nil
			}
		} else if fnEnv, ok := cur.(*FunctionEnvironment); ok {
			if b, exists := fnEnv.Bindings[name]; exists {
				if b.Value == nil {
					return nil, agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")
				}
				if ic != nil && cur == env {
					ic.env = env
					ic.binding = b
					ic.valid = true
				}
				return b.Value, nil
			}
		}
		cur = cur.OuterEnv()
	}
	ref := GetIdentifierReference(env, name, true)
	res := ref.GetValue(agent)
	if res.IsAbrupt() {
		return nil, res.err
	}
	return res.value, nil
}

func vmSetFree(agent *Agent, env EnvironmentRecord, name string, val Value, isInit bool, ic *BindingIC) Value {
	if !isInit && ic != nil && ic.valid && ic.env == env && ic.binding != nil && ic.binding.Value != nil {
		if !ic.binding.Mutable {
			return agent.ThrowTypeError("Assignment to constant variable")
		}
		agent.engineStats.ICHits++
		ic.binding.Value = val
		return nil
	}
	agent.engineStats.ICMisses++
	if env == nil {
		return agent.ThrowException(ReferenceError, name+" is not defined")
	}
	if isInit {
		env.InitializeBinding(name, val)
		return nil
	}
	ref := GetIdentifierReference(env, name, true)
	res := ref.PutValue(agent, val)
	if res.IsAbrupt() {
		return res.err
	}
	return nil
}

func vmGetProp(agent *Agent, objVal Value, key StringPropertyKey, ic *PropIC) (Value, Value) {
	if ov, ok := objVal.(*ObjectValue); ok {
		obj := ov.Object
		// Fast own data property check on ordinary objects (no getter/proxy overhead).
		if ord, ok := obj.(*Object); ok {
			if desc := ord.propertyStorage().Get(key); desc != nil && desc.IsDataDescriptor() {
				agent.engineStats.ICHits++
				return desc.Value, nil
			}
		}
		if arr, ok := obj.(*ArrayObject); ok && key.Value == "length" {
			if desc := arr.propertyStorage().Get(key); desc != nil && desc.IsDataDescriptor() {
				agent.engineStats.ICHits++
				return desc.Value, nil
			}
		}
		agent.engineStats.ICMisses++
		res := obj.internalMethods().Get(obj, key, objVal)
		if res.IsAbrupt() {
			return nil, res.err
		}
		return res.value, nil
	}
	if IsUndefinedOrNull(objVal) {
		return nil, agent.ThrowTypeError("Cannot read properties of " + objVal.String() + " (reading '" + key.Value + "')")
	}
	ref := NewReferenceRecord(NewReferenceRecordBaseValue(objVal), &ReferencedName{String: key.Value}, true, UndefinedValue)
	res := ref.GetValue(agent)
	if res.IsAbrupt() {
		return nil, res.err
	}
	return res.value, nil
}

func vmSetProp(agent *Agent, objVal Value, key StringPropertyKey, val Value) Value {
	if ov, ok := objVal.(*ObjectValue); ok {
		obj := ov.Object
		if ord, ok := obj.(*Object); ok {
			if desc := ord.propertyStorage().Get(key); desc != nil && desc.IsDataDescriptor() && desc.Writable {
				agent.engineStats.ICHits++
				desc.Value = val
				return nil
			}
		}
		agent.engineStats.ICMisses++
		res := obj.internalMethods().Set(obj, key, val, objVal)
		if res.IsAbrupt() {
			return res.err
		}
		if !res.value {
			return agent.ThrowTypeError("Cannot assign to read only property '" + key.Value + "'")
		}
		return nil
	}
	return agent.ThrowTypeError("Cannot set properties of " + objVal.String())
}

func vmGetIndex(agent *Agent, objVal, keyVal Value) (Value, Value) {
	if ov, ok := objVal.(*ObjectValue); ok {
		if arr, ok := ov.Object.(*ArrayObject); ok {
			if n, ok := keyVal.(*NumberValue); ok {
				idx := JSInt(n.Data)
				if idx >= 0 && JSNumber(idx) == n.Data {
					if desc := arr.propertyStorage().Get(NewIntegerIndexPropertyKey(idx)); desc != nil && desc.IsDataDescriptor() {
						agent.engineStats.ICHits++
						return desc.Value, nil
					}
				}
			}
		}
		pk := ToPropertyKey(agent, keyVal)
		if pk.IsAbrupt() {
			return nil, pk.err
		}
		res := ov.Object.internalMethods().Get(ov.Object, pk.value, objVal)
		if res.IsAbrupt() {
			return nil, res.err
		}
		return res.value, nil
	}
	if IsUndefinedOrNull(objVal) {
		return nil, agent.ThrowTypeError("Cannot read properties of " + objVal.String())
	}
	pk := ToPropertyKey(agent, keyVal)
	if pk.IsAbrupt() {
		return nil, pk.err
	}
	ref := NewReferenceRecord(NewReferenceRecordBaseValue(objVal), pk.value.ToReference(), true, UndefinedValue)
	res := ref.GetValue(agent)
	if res.IsAbrupt() {
		return nil, res.err
	}
	return res.value, nil
}

func vmSetIndex(agent *Agent, objVal, keyVal, val Value) Value {
	if ov, ok := objVal.(*ObjectValue); ok {
		if arr, ok := ov.Object.(*ArrayObject); ok {
			if n, ok := keyVal.(*NumberValue); ok {
				idx := JSInt(n.Data)
				if idx >= 0 && JSNumber(idx) == n.Data {
					pk := NewIntegerIndexPropertyKey(idx)
					if desc := arr.propertyStorage().Get(pk); desc != nil && desc.IsDataDescriptor() && desc.Writable {
						agent.engineStats.ICHits++
						desc.Value = val
						return nil
					}
					res := arr.internalMethods().Set(arr, pk, val, objVal)
					if res.IsAbrupt() {
						return res.err
					}
					return nil
				}
			}
		}
		pk := ToPropertyKey(agent, keyVal)
		if pk.IsAbrupt() {
			return pk.err
		}
		res := ov.Object.internalMethods().Set(ov.Object, pk.value, val, objVal)
		if res.IsAbrupt() {
			return res.err
		}
		return nil
	}
	return agent.ThrowTypeError("Cannot set properties of " + objVal.String())
}

func vmNumBinOp(op OpCode, l, r *NumberValue) Value {
	switch op {
	case OpSub:
		return NewNumberValue(l.Data - r.Data)
	case OpMul:
		return NewNumberValue(l.Data * r.Data)
	case OpDiv:
		return NewNumberValue(l.Data / r.Data)
	case OpMod:
		return l.Remainder(r)
	case OpExp:
		return l.Exponentiate(r)
	case OpBitAnd:
		return l.BitwiseAnd(r)
	case OpBitOr:
		return l.BitwiseOr(r)
	case OpBitXor:
		return l.BitwiseXor(r)
	case OpShl:
		return l.LeftShift(r)
	case OpShr:
		return l.SignedRightShift(r)
	case OpUShr:
		return l.UnsignedRightShift(r)
	default:
		panic("unreachable vmNumBinOp")
	}
}

func opToBinaryOp(op OpCode) BinaryOperator {
	switch op {
	case OpAdd:
		return BinaryOperatorAddition
	case OpSub:
		return BinaryOperatorSubtraction
	case OpMul:
		return BinaryOperatorMultiplication
	case OpDiv:
		return BinaryOperatorDivision
	case OpMod:
		return BinaryOperatorRemainder
	case OpExp:
		return BinaryOperatorExponentiation
	case OpBitAnd:
		return BinaryOperatorBitwiseAnd
	case OpBitOr:
		return BinaryOperatorBitwiseOr
	case OpBitXor:
		return BinaryOperatorBitwiseXor
	case OpShl:
		return BinaryOperatorLeftShift
	case OpShr:
		return BinaryOperatorRightShift
	case OpUShr:
		return BinaryOperatorUnsignedRightShift
	default:
		panic("unreachable opToBinaryOp")
	}
}

func vmNumCmp(op OpCode, l, r JSNumber) bool {
	switch op {
	case OpLt:
		return l < r
	case OpLte:
		return l <= r
	case OpGt:
		return l > r
	case OpGte:
		return l >= r
	default:
		return false
	}
}
