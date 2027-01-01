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
			if !bc.JITDisabled && ((bc.StaticTyped && bc.HasLoopOrCall) || bc.CallCount >= agent.engineConfig.jitThreshold()) {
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

func executeModuleAccelerated(agent *Agent, mod *SourceTextModule) (CompletionValue, bool) {
	bc, err := compileModuleToBytecode(mod)
	if err != nil {
		agent.engineStats.BytecodeFallbacks++
		return CompletionValue{}, false
	}
	agent.engineStats.BytecodeCompiled++
	if agent.engineConfig.DumpBytecode != nil {
		_, _ = agent.engineConfig.DumpBytecode.Write([]byte(bc.Disassemble()))
	}
	agent.engineStats.VMCalls++
	return executeBytecodeFrame(agent, nil, bc, mod.Environment, UndefinedValue, nil, nil), true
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
	if fn.ThisMode == ThisModeLexical {
		if fn.vmThisArg != nil {
			thisArg = fn.vmThisArg
		} else if fn.Environment != nil {
			// Arrow functions inherit lexical `this` from their enclosing environment.
			if envRec, ok := fn.Environment.(*FunctionEnvironment); ok && envRec.thisBindingStatus == ThisBindingStatusInitialized {
				thisArg = envRec.thisValue
			}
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
	var localBuf [16]vmVal
	var locals []vmVal
	if bc.NumLocals <= len(localBuf) {
		locals = localBuf[:bc.NumLocals]
	} else {
		locals = make([]vmVal, bc.NumLocals)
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
			locals[i] = vmFromValue(val)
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
			locals[bc.RestSlot] = vmFromValue(arr)
		}
	}

	var stackBuf [32]vmVal
	var stack []vmVal
	if bc.MaxStack <= len(stackBuf) {
		stack = stackBuf[:bc.MaxStack]
	} else {
		stack = make([]vmVal, bc.MaxStack)
	}
	var argBuf [8]Value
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
		bestCatch := -1
		bestCatchSpan := int(1 << 30)
		for i := len(bc.TryTable) - 1; i >= 0; i-- {
			h := bc.TryTable[i]
			if atPC < h.StartPC || atPC >= h.EndPC || h.IsIterClose {
				continue
			}
			span := h.EndPC - h.StartPC
			if span < bestCatchSpan {
				bestCatchSpan = span
				bestCatch = i
			}
		}
		catchStart, catchEnd := -1, len(code)+1
		if bestCatch >= 0 {
			catchStart = bc.TryTable[bestCatch].StartPC
			catchEnd = bc.TryTable[bestCatch].EndPC
		}
		for i := len(bc.TryTable) - 1; i >= 0; i-- {
			h := bc.TryTable[i]
			if h.IsIterClose && atPC >= h.StartPC && atPC < h.EndPC && h.StartPC >= catchStart && h.EndPC <= catchEnd {
				iterVal := locals[h.IterSlot].toValue()
				if ov, ok := iterVal.(*ObjectValue); ok && ov.Object != nil {
					iterRec := &IteratorRecord{Iterator: ov.Object}
					_ = iterRec.IteratorClose(CompletionValue{t: CompletionTypeThrow, err: errVal})
				}
			}
		}
		if bestCatch >= 0 {
			h := bc.TryTable[bestCatch]
			sp = h.StackDepth
			stack[sp] = vmFromValue(errVal)
			sp++
			pc = h.TargetPC
			return true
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
			stack[sp] = vmFromValue(bc.Constants[ins.A])
			sp++
		case OpUndefined:
			stack[sp] = vmUndefVal()
			sp++
		case OpNull:
			stack[sp] = vmNullVal()
			sp++
		case OpTrue:
			stack[sp] = vmBoolVal(true)
			sp++
		case OpFalse:
			stack[sp] = vmBoolVal(false)
			sp++
		case OpThis:
			stack[sp] = vmFromValue(thisArg)
			sp++
		case OpPop:
			sp--
		case OpDup:
			stack[sp] = stack[sp-1]
			sp++

		case OpGetLocal:
			v := locals[ins.A]
			if v.tag == vmTagEmpty {
				errVal := agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization")
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp] = v
			sp++
		case OpSetLocal:
			if locals[ins.A].tag == vmTagEmpty {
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
			stack[sp] = vmFromValue(cell.Value)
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
			cell.Value = stack[sp-1].toValue()
		case OpInitCell:
			sp--
			cells[ins.A].Value = stack[sp].toValue()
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
				stack[sp] = vmFromValue(b.Value)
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
			stack[sp] = vmFromValue(val)
			sp++

		case OpSetUpvalue:
			val := stack[sp-1].toValue()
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
			stack[sp] = vmFromValue(val)
			sp++

		case OpSetFree:
			name := bc.Names[ins.A]
			val := stack[sp-1].toValue()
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
				stack[sp] = vmFromValue(NewStringValue("undefined"))
			} else {
				stack[sp] = vmFromValue(NewStringValue(val.TypeString()))
			}
			sp++

		case OpIncLocal:
			if cells != nil && cells[ins.A] != nil {
				cell := cells[ins.A]
				if cell.Value == nil {
					if !handleThrow(agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization"), insPC) {
						return
					}
					continue
				}
				if !cell.Mutable {
					if !handleThrow(agent.ThrowTypeError("Assignment to constant variable"), insPC) {
						return
					}
					continue
				}
				if n, ok := cell.Value.(*NumberValue); ok {
					bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
					cell.Value = NewNumberValue(n.Data + 1)
				} else {
					res := getVM().ApplyStringOrNumericBinaryOperator(cell.Value, NewNumberValue(1), BinaryOperatorAddition)
					if res.IsAbrupt() {
						if !handleThrow(res.err, insPC) {
							return
						}
						continue
					}
					cell.Value = res.value
				}
				continue
			}
			if locals[ins.A].tag == vmTagEmpty {
				if !handleThrow(agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization"), insPC) {
					return
				}
				continue
			}
			if locals[ins.A].tag == vmTagNum {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				locals[ins.A].num++
			} else {
				res := getVM().ApplyStringOrNumericBinaryOperator(locals[ins.A].toValue(), NewNumberValue(1), BinaryOperatorAddition)
				if res.IsAbrupt() {
					if !handleThrow(res.err, insPC) {
						return
					}
					continue
				}
				locals[ins.A] = vmFromValue(res.value)
			}
		case OpDecLocal:
			if cells != nil && cells[ins.A] != nil {
				cell := cells[ins.A]
				if cell.Value == nil {
					if !handleThrow(agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization"), insPC) {
						return
					}
					continue
				}
				if !cell.Mutable {
					if !handleThrow(agent.ThrowTypeError("Assignment to constant variable"), insPC) {
						return
					}
					continue
				}
				if n, ok := cell.Value.(*NumberValue); ok {
					bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
					cell.Value = NewNumberValue(n.Data - 1)
				} else {
					res := getVM().ApplyStringOrNumericBinaryOperator(cell.Value, NewNumberValue(1), BinaryOperatorSubtraction)
					if res.IsAbrupt() {
						if !handleThrow(res.err, insPC) {
							return
						}
						continue
					}
					cell.Value = res.value
				}
				continue
			}
			if locals[ins.A].tag == vmTagEmpty {
				if !handleThrow(agent.ThrowException(ReferenceError, "Cannot access lexical binding before initialization"), insPC) {
					return
				}
				continue
			}
			if locals[ins.A].tag == vmTagNum {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				locals[ins.A].num--
			} else {
				res := getVM().ApplyStringOrNumericBinaryOperator(locals[ins.A].toValue(), NewNumberValue(1), BinaryOperatorSubtraction)
				if res.IsAbrupt() {
					if !handleThrow(res.err, insPC) {
						return
					}
					continue
				}
				locals[ins.A] = vmFromValue(res.value)
			}

		case OpAdd:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			if l.tag == vmTagNum && r.tag == vmTagNum {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				stack[sp-1] = vmNumVal(l.num + r.num)
				continue
			}
			lv := l.toValue()
			rv := r.toValue()
			if ls, ok1 := lv.(*StringValue); ok1 {
				if rs, ok2 := rv.(*StringValue); ok2 {
					bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBString)
					stack[sp-1] = vmFromValue(NewStringValue(ls.Data + rs.Data))
					continue
				}
			}
			bc.Feedback[insPC] = FBAny
			res := getVM().ApplyStringOrNumericBinaryOperator(lv, rv, BinaryOperatorAddition)
			if res.IsAbrupt() {
				if !handleThrow(res.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = vmFromValue(res.value)

		case OpSub, OpMul, OpDiv, OpMod, OpExp, OpBitAnd, OpBitOr, OpBitXor, OpShl, OpShr, OpUShr:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			if l.tag == vmTagNum && r.tag == vmTagNum {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				stack[sp-1] = vmNumVal(vmNumBinOpRaw(ins.Op, l.num, r.num))
				continue
			}
			bc.Feedback[insPC] = FBAny
			res := getVM().ApplyStringOrNumericBinaryOperator(l.toValue(), r.toValue(), opToBinaryOp(ins.Op))
			if res.IsAbrupt() {
				if !handleThrow(res.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = vmFromValue(res.value)

		case OpNeg:
			v := stack[sp-1]
			if v.tag == vmTagNum {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				stack[sp-1].num = -v.num
				continue
			}
			num := ToNumeric(agent, v.toValue())
			if num.IsAbrupt() {
				if !handleThrow(num.err, insPC) {
					return
				}
				continue
			}
			if n, ok := num.value.(*NumberValue); ok {
				stack[sp-1] = vmNumVal(-float64(n.Data))
			} else {
				stack[sp-1] = vmFromValue(num.value.(*BigIntValue).UnaryMinus())
			}
		case OpPos:
			v := stack[sp-1]
			if v.tag == vmTagNum {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				continue
			}
			num := v.toValue().ToNumber(agent)
			if num.IsAbrupt() {
				if !handleThrow(num.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = vmNumVal(float64(num.value.Data))
		case OpBitNot:
			v := stack[sp-1]
			if v.tag == vmTagNum {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				stack[sp-1] = vmNumVal(float64(^jsFloatToInt32(v.num)))
				continue
			}
			num := ToNumeric(agent, v.toValue())
			if num.IsAbrupt() {
				if !handleThrow(num.err, insPC) {
					return
				}
				continue
			}
			if n, ok := num.value.(*NumberValue); ok {
				stack[sp-1] = vmFromValue(n.BitwiseNot())
			} else {
				stack[sp-1] = vmFromValue(num.value.(*BigIntValue).BitwiseNot())
			}
		case OpNot:
			stack[sp-1] = vmBoolVal(!stack[sp-1].toBoolean())
		case OpTypeof:
			stack[sp-1] = vmFromValue(NewStringValue(stack[sp-1].typeString()))

		case OpStrictEq:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			if l.tag == vmTagNum && r.tag == vmTagNum {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				stack[sp-1] = vmBoolVal(l.num == r.num)
				continue
			}
			stack[sp-1] = vmBoolVal(vmStrictEq(l, r))
		case OpStrictNeq:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			if l.tag == vmTagNum && r.tag == vmTagNum {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				stack[sp-1] = vmBoolVal(l.num != r.num)
				continue
			}
			stack[sp-1] = vmBoolVal(!vmStrictEq(l, r))

		case OpLt, OpLte, OpGt, OpGte:
			r := stack[sp-1]
			l := stack[sp-2]
			sp--
			if l.tag == vmTagNum && r.tag == vmTagNum {
				bc.Feedback[insPC] = bc.Feedback[insPC].merge(FBNumber)
				stack[sp-1] = vmBoolVal(vmNumCmp(ins.Op, JSNumber(l.num), JSNumber(r.num)))
				continue
			}
			bc.Feedback[insPC] = FBAny
			lv := l.toValue()
			rv := r.toValue()
			var lt CompletionValue
			switch ins.Op {
			case OpLt:
				lt = IsLessThan(agent, lv, rv, IsLessThanOrderLeftFirst)
			case OpLte:
				lt = IsLessThan(agent, rv, lv, IsLessThanOrderRightFirst)
			case OpGt:
				lt = IsLessThan(agent, rv, lv, IsLessThanOrderRightFirst)
			case OpGte:
				lt = IsLessThan(agent, lv, rv, IsLessThanOrderLeftFirst)
			}
			if lt.IsAbrupt() {
				if !handleThrow(lt.err, insPC) {
					return
				}
				continue
			}
			if ins.Op == OpLt || ins.Op == OpGt {
				stack[sp-1] = vmBoolVal(lt.value == TrueValue)
			} else {
				stack[sp-1] = vmBoolVal(lt.value == FalseValue)
			}

		case OpInstanceof:
			r := stack[sp-1].toValue()
			l := stack[sp-2].toValue()
			sp--
			stack[sp-1] = vmBoolVal(getVM().InstanceOfOperator(l, r))

		case OpJump:
			pc = int(ins.A)
		case OpJumpIfFalse:
			sp--
			if !stack[sp].toBoolean() {
				pc = int(ins.A)
			}
		case OpJumpIfTrue:
			sp--
			if stack[sp].toBoolean() {
				pc = int(ins.A)
			}
		case OpJumpIfNullish:
			sp--
			if stack[sp].isNullish() {
				pc = int(ins.A)
			}
		case OpJumpIfNotNullish:
			sp--
			if !stack[sp].isNullish() {
				pc = int(ins.A)
			}
		case OpReturn:
			sp--
			return CompletionValue{value: stack[sp].toValue()}
		case OpThrow:
			sp--
			if !handleThrow(stack[sp].toValue(), insPC) {
				return
			}

		case OpNewArray:
			n := int(ins.A)
			elems := make([]Value, n)
			sp -= n
			for i := 0; i < n; i++ {
				elems[i] = stack[sp+i].toValue()
			}
			stack[sp] = vmFromValue(CreateArrayFromList(agent, elems).ToValue())
			sp++
		case OpNewObject:
			stack[sp] = vmFromValue(OrdinaryObjectCreate(agent, agent.CurrentRealm().Intrinsics.ObjectPrototype, nil).ToValue())
			sp++

		case OpGetProp:
			ovRaw := stack[sp-1]
			key := bc.PropKeys[ins.A]
			if ovRaw.tag == vmTagBoxed {
				if ov, ok := ovRaw.val.(*ObjectValue); ok {
					if arr, ok := ov.Object.(*ArrayObject); ok && arr.isPacked && key.Value == "length" {
						agent.engineStats.ICHits++
						stack[sp-1] = vmNumVal(float64(len(arr.packed)))
						continue
					}
				}
			}
			val, errVal := vmGetProp(agent, ovRaw.toValue(), key, &bc.PropICs[insPC])
			if errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = vmFromValue(val)
		case OpSetProp:
			val := stack[sp-1].toValue()
			objVal := stack[sp-2].toValue()
			sp--
			key := bc.PropKeys[ins.A]
			if errVal := vmSetProp(agent, objVal, key, val, &bc.PropICs[insPC]); errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = stack[sp]
		case OpInitProp:
			val := stack[sp-1].toValue()
			objVal := stack[sp-2].toValue()
			sp--
			key := bc.PropKeys[ins.A]
			MustGetObject(objVal).CreateDataPropertyOrThrow(key, val)
		case OpGetIndex:
			keyRaw := stack[sp-1]
			objRaw := stack[sp-2]
			sp--
			if keyRaw.tag == vmTagNum && objRaw.tag == vmTagBoxed {
				if ov, ok := objRaw.val.(*ObjectValue); ok {
					if arr, ok := ov.Object.(*ArrayObject); ok && arr.isPacked {
						idx := int(keyRaw.num)
						if idx >= 0 && float64(idx) == keyRaw.num && idx < len(arr.packed) {
							agent.engineStats.ICHits++
							stack[sp-1] = vmNumVal(arr.packed[idx])
							continue
						}
					}
				}
			}
			val, errVal := vmGetIndex(agent, objRaw.toValue(), keyRaw.toValue())
			if errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = vmFromValue(val)
		case OpSetIndex:
			valRaw := stack[sp-1]
			keyRaw := stack[sp-2]
			objRaw := stack[sp-3]
			sp -= 2
			if valRaw.tag == vmTagNum && keyRaw.tag == vmTagNum && objRaw.tag == vmTagBoxed {
				if ov, ok := objRaw.val.(*ObjectValue); ok {
					if arr, ok := ov.Object.(*ArrayObject); ok && arr.isPacked {
						idx := int(keyRaw.num)
						if idx >= 0 && float64(idx) == keyRaw.num {
							if idx < len(arr.packed) {
								agent.engineStats.ICHits++
								arr.packed[idx] = valRaw.num
								stack[sp-1] = valRaw
								continue
							}
							if idx == len(arr.packed) {
								agent.engineStats.ICHits++
								arr.packed = append(arr.packed, valRaw.num)
								stack[sp-1] = valRaw
								continue
							}
						}
					}
				}
			}
			if errVal := vmSetIndex(agent, objRaw.toValue(), keyRaw.toValue(), valRaw.toValue()); errVal != nil {
				if !handleThrow(errVal, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = valRaw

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
			} else {
				closure.vmThisArg = thisArg
			}
			if meta.name != "" {
				SetFunctionName(closure, NewStringPropertyKey(meta.name), "")
			}
			closure.vmBytecode = childBC
			closure.vmCompileChecked = true
			if fn != nil {
				applyTSFuncHints(childBC, fn.ScriptOrModule, meta.body)
			} else if som := agent.GetActiveScriptOrModule(); som != nil {
				applyTSFuncHints(childBC, som, meta.body)
			}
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
			stack[sp] = vmFromValue(closure.ToValue())
			sp++

		case OpCall:
			argc := int(ins.A)
			sp -= argc
			var argsSlice []Value
			if argc == 0 {
				argsSlice = nil
			} else if argc <= len(argBuf) {
				argsSlice = argBuf[:argc]
				for i := 0; i < argc; i++ {
					argsSlice[i] = stack[sp+i].toValue()
				}
			} else {
				argsSlice = make([]Value, argc)
				for i := 0; i < argc; i++ {
					argsSlice[i] = stack[sp+i].toValue()
				}
			}
			callee := stack[sp-1].toValue()
			res := vmCall(agent, callee, UndefinedValue, argsSlice)
			if res.IsAbrupt() {
				if !handleThrow(res.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = vmFromValue(res.value)

		case OpCallMethod:
			argc := int(ins.A)
			sp -= argc
			var argsSlice []Value
			if argc == 0 {
				argsSlice = nil
			} else if argc <= len(argBuf) {
				argsSlice = argBuf[:argc]
				for i := 0; i < argc; i++ {
					argsSlice[i] = stack[sp+i].toValue()
				}
			} else {
				argsSlice = make([]Value, argc)
				for i := 0; i < argc; i++ {
					argsSlice[i] = stack[sp+i].toValue()
				}
			}
			callee := stack[sp-1].toValue()
			receiver := stack[sp-2].toValue()
			sp--
			res := vmCall(agent, callee, receiver, argsSlice)
			if res.IsAbrupt() {
				if !handleThrow(res.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = vmFromValue(res.value)

		case OpNew:
			argc := int(ins.A)
			sp -= argc
			var argsSlice []Value
			if argc == 0 {
				argsSlice = nil
			} else if argc <= len(argBuf) {
				argsSlice = argBuf[:argc]
				for i := 0; i < argc; i++ {
					argsSlice[i] = stack[sp+i].toValue()
				}
			} else {
				argsSlice = make([]Value, argc)
				for i := 0; i < argc; i++ {
					argsSlice[i] = stack[sp+i].toValue()
				}
			}
			callee := stack[sp-1].toValue()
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
			stack[sp-1] = vmFromValue(res.value.ToValue())

		case OpForOfInit:
			iterable := stack[sp-1].toValue()
			iterRec := GetIterator(agent, iterable, IteratorKindSync)
			if iterRec.IsAbrupt() {
				if !handleThrow(iterRec.err, insPC) {
					return
				}
				continue
			}
			stack[sp-1] = vmFromValue(iterRec.value.Iterator.ToValue())

		case OpForOfNext:
			iterObj := MustGetObject(stack[sp-1].toValue())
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
			stack[sp] = vmFromValue(step.value)
			sp++

		case OpForOfClose:
			iterVal := locals[ins.A].toValue()
			if ov, ok := iterVal.(*ObjectValue); ok && ov.Object != nil {
				iterRec := &IteratorRecord{Iterator: ov.Object}
				_ = iterRec.IteratorClose(CompletionValue{})
			}

		case OpEvalNode:
			res := RunNode(agent, bc.EvalNodes[ins.A])
			if res.IsAbrupt() {
				if !handleThrow(res.err, insPC) {
					return
				}
				continue
			}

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
		// Fast polymorphic shape IC for ordinary own data properties.
		if ord, ok := obj.(*Object); ok {
			ps := ord.propertyStorage()
			sid := ps.ShapeID()
			if slotIdx, hit := ic.lookup(sid); hit {
				d := &ps.slots[slotIdx]
				if d.IsDataDescriptor() {
					agent.engineStats.ICHits++
					return d.Value, nil
				}
			}
			if ps.shape != nil {
				if slotIdx, exists := ps.shape.SlotOf(key.Value); exists {
					d := &ps.slots[slotIdx]
					if d.IsDataDescriptor() {
						ic.record(sid, slotIdx)
						agent.engineStats.ICHits++
						return d.Value, nil
					}
				}
			} else if desc := ps.Get(key); desc != nil && desc.IsDataDescriptor() {
				agent.engineStats.ICHits++
				return desc.Value, nil
			}
		}
		if arr, ok := obj.(*ArrayObject); ok && key.Value == "length" {
			if arr.isPacked {
				agent.engineStats.ICHits++
				return NewNumberValue(JSNumber(len(arr.packed))), nil
			}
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

func vmSetProp(agent *Agent, objVal Value, key StringPropertyKey, val Value, ic *PropIC) Value {
	if ov, ok := objVal.(*ObjectValue); ok {
		obj := ov.Object
		if ord, ok := obj.(*Object); ok {
			ps := ord.propertyStorage()
			sid := ps.ShapeID()
			if slotIdx, hit := ic.lookup(sid); hit {
				d := &ps.slots[slotIdx]
				if d.IsDataDescriptor() && d.Writable {
					agent.engineStats.ICHits++
					d.Value = val
					return nil
				}
			}
			if ps.shape != nil {
				if slotIdx, exists := ps.shape.SlotOf(key.Value); exists {
					d := &ps.slots[slotIdx]
					if d.IsDataDescriptor() && d.Writable {
						ic.record(sid, slotIdx)
						agent.engineStats.ICHits++
						d.Value = val
						return nil
					}
				}
			} else if desc := ps.Get(key); desc != nil && desc.IsDataDescriptor() && desc.Writable {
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
					if arr.isPacked {
						i := int(idx)
						if i < len(arr.packed) {
							agent.engineStats.ICHits++
							return NewNumberValue(JSNumber(arr.packed[i])), nil
						}
					} else if desc := arr.propertyStorage().Get(NewIntegerIndexPropertyKey(idx)); desc != nil && desc.IsDataDescriptor() {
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
					if arr.isPacked {
						if vn, ok := val.(*NumberValue); ok {
							i := int(idx)
							if i < len(arr.packed) {
								agent.engineStats.ICHits++
								arr.packed[i] = float64(vn.Data)
								return nil
							}
							if i == len(arr.packed) {
								agent.engineStats.ICHits++
								arr.packed = append(arr.packed, float64(vn.Data))
								return nil
							}
						}
					}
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
