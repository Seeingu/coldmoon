package coldmoon

import (
	"fmt"
	"math"
	"strings"
	"time"
)

type DateObject struct {
	*Object
	Data JSNumber
}

func dateArgument(args []Value, index int) Value {
	if index >= len(args) {
		return UndefinedValue
	}
	return args[index]
}

func NewDatePrototype(realm *Realm) ObjectType {
	object := NewObject(realm.Agent, realm.Intrinsics.ObjectPrototype, "DatePrototype")
	agent := realm.Agent

	// 21.4.4.44
	var valueOf BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		return dateObject.Data.ToValue()
	}
	// 21.4.4.45
	var toPrimitive BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		hintValue := dateArgument(args, 0)
		if !this.IsObject() {
			return agent.ThrowTypeError("is not an object")
		}
		o := MustGetObject(this)
		if !ValueIs[*StringValue](hintValue) {
			return agent.ThrowTypeError("is not a string")
		}
		hint := hintValue.(*StringValue).Data
		var tryFirst PreferredType
		if hint == "string" || hint == "default" {
			tryFirst = PreferredTypeString
		} else if hint == "number" {
			tryFirst = PreferredTypeNumber
		} else {
			return agent.ThrowTypeError("is not a valid hint")
		}
		return o.OrdinaryToPrimitive(tryFirst)
	}
	var toString BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		date := RequireInternalSlot[*DateObject](this)
		return NewStringValue(ToDateString(date.Data))
	}
	var toISOString BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() || tv.IsInf() {
			return co.ThrowRangeError(agent, "invalid date value")
		}

		t := time.UnixMilli(int64(tv)).UTC()
		return NewStringValue(t.Format("2006-01-02T15:04:05.000Z"))
	}
	var toJSON BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		o := MustGetObject(this)
		var co CompletionValue
		tv, isAbrupt, rt := ReturnIfAbrupt(o.ToValue().ToPrimitive(agent, PreferredTypeNumber), co)
		if isAbrupt {
			return rt
		}
		if n, ok := ValueGet[*NumberValue](tv); ok && !n.IsFinite() {
			return NullValue
		}
		return ValueInvoke(agent, (o).ToValue(), NewStringPropertyKey("toISOString"), nil)
	}
	var toUTCString BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		t := time.UnixMilli(int64(tv)).UTC()
		return NewStringValue(t.Format(time.RFC1123))
	}
	var toDateString BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := MustGetObject(this).(*DateObject)
		tv := dateObject.Data
		if !tv.IsValidDateTime() {
			return NewStringValue(InvalidDate)
		}
		return NewStringValue(DateString(LocalTime(tv)))
	}
	var toTimeString BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := MustGetObject(this).(*DateObject)
		tv := dateObject.Data
		if !tv.IsValidDateTime() {
			return NewStringValue(InvalidDate)
		}
		return NewStringValue(TimeString(LocalTime(tv)) + TimeZoneString(tv))
	}
	var toLocaleString BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return ValueInvoke(agent, this, NewStringPropertyKey("toString"), nil)
	}
	var toLocaleDateString BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return ValueInvoke(agent, this, NewStringPropertyKey("toDateString"), nil)
	}
	var toLocaleTimeString BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return ValueInvoke(agent, this, NewStringPropertyKey("toTimeString"), nil)
	}
	var getTimezoneOffset BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue((tv - LocalTime(tv)) / MS_PER_MIN.ToNumber())
	}
	var getDate BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(DateFromTime(LocalTime(tv)))
	}
	var getDay BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(WeekDay(LocalTime(tv)))
	}
	var getFullYear BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(YearFromTime(LocalTime(tv)))
	}
	var getHours BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(HourFromTime(LocalTime(tv)))
	}
	var getMilliseconds BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(msFromTime(LocalTime(tv)))
	}
	var getMinutes BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(MinFromTime(LocalTime(tv)))
	}
	var getMonth BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(MonthFromTime(LocalTime(tv)))
	}
	var getSeconds BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(SecFromTime(LocalTime(tv)))
	}
	var getTime BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		return NewNumberValue(tv)
	}
	var getUTCDate BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(DateFromTime(tv))
	}
	var getUTCDay BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(WeekDay(tv))
	}
	var getUTCFullYear BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(YearFromTime(tv))
	}
	var getUTCHours BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(HourFromTime(tv))
	}
	var getUTCMilliseconds BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(msFromTime(tv))
	}
	var getUTCMinutes BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(MinFromTime(tv))
	}
	var getUTCMonth BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(MonthFromTime(tv))
	}
	var getUTCSeconds BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		if tv.IsNaN() {
			return NaNValue
		}
		return NewNumberValue(SecFromTime(tv))
	}
	var setDate BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		var date JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			date = n.Data
		}
		if tv.IsNaN() {
			return NaNValue
		}
		t := LocalTime(tv)
		newDate := MakeDate(MakeDay(YearFromTime(t), MonthFromTime(t), date), TimeWithinDay(t))
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setFullYear BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		var year JSNumber

		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			year = n.Data
		}
		t := LocalTime(tv)
		if tv.IsNaN() {
			t = 0
		}
		month := MonthFromTime(t)
		date := DateFromTime(t)
		if len(args) >= 2 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			month = n.Data
		}
		if len(args) >= 3 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 2).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			date = n.Data
		}
		day := MakeDay(year, month, date)
		newDate := MakeDate(day, TimeWithinDay(t))
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setHours BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		t := LocalTime(tv)
		var hour JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			hour = n.Data
		}
		minute := MinFromTime(t)
		sec := SecFromTime(t)
		ms := msFromTime(t)
		if len(args) >= 2 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			minute = n.Data
		}
		if len(args) >= 3 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 2).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			sec = n.Data
		}
		if len(args) >= 4 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 3).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			ms = n.Data
		}
		day := MakeDay(YearFromTime(t), MonthFromTime(t), DateFromTime(t))
		newTime := MakeTime(hour, minute, sec, ms)
		newDate := MakeDate(day, newTime)
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setMilliseconds BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		t := LocalTime(tv)
		var ms JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), CompletionValue{}); isAbrupt {
			return rt
		} else {
			ms = n.Data
		}
		day := MakeDay(YearFromTime(t), MonthFromTime(t), DateFromTime(t))
		newTime := MakeTime(HourFromTime(t), MinFromTime(t), SecFromTime(t), ms)
		newDate := MakeDate(day, newTime)
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setMinutes BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		t := LocalTime(tv)
		var minute JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			minute = n.Data
		}

		sec := SecFromTime(t)
		ms := msFromTime(t)
		if len(args) >= 2 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			sec = n.Data
		}
		if len(args) >= 3 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 2).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			ms = n.Data
		}
		day := MakeDay(YearFromTime(t), MonthFromTime(t), DateFromTime(t))
		newTime := MakeTime(HourFromTime(t), minute, sec, ms)
		newDate := MakeDate(day, newTime)
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setMonth BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		t := LocalTime(tv)
		var month JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			month = n.Data
		}
		date := DateFromTime(t)
		if len(args) >= 2 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			date = n.Data
		}
		day := MakeDay(YearFromTime(t), month, date)
		newDate := MakeDate(day, TimeWithinDay(t))
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setSeconds BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		t := LocalTime(tv)
		var sec JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			sec = n.Data
		}
		ms := msFromTime(t)
		if len(args) >= 2 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			ms = n.Data
		}
		day := MakeDay(YearFromTime(t), MonthFromTime(t), DateFromTime(t))
		newTime := MakeTime(HourFromTime(t), MinFromTime(t), sec, ms)
		newDate := MakeDate(day, newTime)
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setTime BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		var co CompletionValue
		var t JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			t = n.Data
		}
		dateObject.Data = TimeClip(t)
		return NewNumberValue(dateObject.Data)
	}
	var setUTCDate BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		var date JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), CompletionValue{}); isAbrupt {
			return rt
		} else {
			date = n.Data
		}
		day := MakeDay(YearFromTime(tv), MonthFromTime(tv), date)
		newDate := MakeDate(day, TimeWithinDay(tv))
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setUTCHours BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		var hour JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			hour = n.Data
		}
		minute := JSNumber(0.0)
		sec := JSNumber(0.0)
		ms := JSNumber(0.0)
		if len(args) >= 2 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			minute = n.Data
		}
		if len(args) >= 3 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 2).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			sec = n.Data
		}
		if len(args) >= 4 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 3).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			ms = n.Data
		}
		day := MakeDay(YearFromTime(tv), MonthFromTime(tv), DateFromTime(tv))
		newTime := MakeTime(hour, minute, sec, ms)
		newDate := MakeDate(day, newTime)
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setUTCMilliseconds BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		var ms JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), CompletionValue{}); isAbrupt {
			return rt
		} else {
			ms = n.Data
		}
		day := MakeDay(YearFromTime(tv), MonthFromTime(tv), DateFromTime(tv))
		newTime := MakeTime(HourFromTime(tv), MinFromTime(tv), SecFromTime(tv), ms)
		newDate := MakeDate(day, newTime)
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setUTCMinutes BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		var minute JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			minute = n.Data
		}
		sec := JSNumber(0.0)
		ms := JSNumber(0.0)
		if len(args) >= 2 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			sec = n.Data
		}
		if len(args) >= 3 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 2).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			ms = n.Data
		}
		day := MakeDay(YearFromTime(tv), MonthFromTime(tv), DateFromTime(tv))
		newTime := MakeTime(HourFromTime(tv), minute, sec, ms)
		newDate := MakeDate(day, newTime)
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setUTCMonth BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		var month JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			month = n.Data
		}
		date := JSNumber(1.0)
		if len(args) >= 2 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			date = n.Data
		}
		day := MakeDay(YearFromTime(tv), month, date)
		newDate := MakeDate(day, TimeWithinDay(tv))
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}
	var setUTCSeconds BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		dateObject := RequireInternalSlot[*DateObject](this)
		tv := dateObject.Data
		var sec JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(dateArgument(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			sec = n.Data
		}
		ms := JSNumber(0.0)
		if len(args) >= 2 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			ms = n.Data
		}
		day := MakeDay(YearFromTime(tv), MonthFromTime(tv), DateFromTime(tv))
		newTime := MakeTime(HourFromTime(tv), MinFromTime(tv), sec, ms)
		newDate := MakeDate(day, newTime)
		u := TimeClip(UTC(newDate))
		dateObject.Data = u
		return NewNumberValue(u)
	}

	object.defineBuiltinFunction(realm, CMString("valueOf"), valueOf, 0)
	object.defineBuiltinFunction(realm, CMString("toString"), toString, 0)
	object.defineBuiltinFunction(realm, CMString("toISOString"), toISOString, 0)
	object.defineBuiltinFunction(realm, CMString("toJSON"), toJSON, 1)
	object.defineBuiltinFunction(realm, CMString("toUTCString"), toUTCString, 0)
	object.defineBuiltinFunction(realm, CMString("toDateString"), toDateString, 0)
	object.defineBuiltinFunction(realm, CMString("toTimeString"), toTimeString, 0)
	object.defineBuiltinFunction(realm, CMString("toLocaleString"), toLocaleString, 0)
	object.defineBuiltinFunction(realm, CMString("toLocaleDateString"), toLocaleDateString, 0)
	object.defineBuiltinFunction(realm, CMString("toLocaleTimeString"), toLocaleTimeString, 0)
	object.defineBuiltinFunction(realm, CMString("getTimezoneOffset"), getTimezoneOffset, 0)
	object.defineBuiltinFunction(realm, CMString("getDate"), getDate, 0)
	object.defineBuiltinFunction(realm, CMString("getDay"), getDay, 0)
	object.defineBuiltinFunction(realm, CMString("getFullYear"), getFullYear, 0)
	object.defineBuiltinFunction(realm, CMString("getHours"), getHours, 0)
	object.defineBuiltinFunction(realm, CMString("getMilliseconds"), getMilliseconds, 0)
	object.defineBuiltinFunction(realm, CMString("getMinutes"), getMinutes, 0)
	object.defineBuiltinFunction(realm, CMString("getMonth"), getMonth, 0)
	object.defineBuiltinFunction(realm, CMString("getSeconds"), getSeconds, 0)
	object.defineBuiltinFunction(realm, CMString("getTime"), getTime, 0)
	object.defineBuiltinFunction(realm, CMString("getUTCDate"), getUTCDate, 0)
	object.defineBuiltinFunction(realm, CMString("getUTCDay"), getUTCDay, 0)
	object.defineBuiltinFunction(realm, CMString("getUTCFullYear"), getUTCFullYear, 0)
	object.defineBuiltinFunction(realm, CMString("getUTCHours"), getUTCHours, 0)
	object.defineBuiltinFunction(realm, CMString("getUTCMilliseconds"), getUTCMilliseconds, 0)
	object.defineBuiltinFunction(realm, CMString("getUTCMinutes"), getUTCMinutes, 0)
	object.defineBuiltinFunction(realm, CMString("getUTCMonth"), getUTCMonth, 0)
	object.defineBuiltinFunction(realm, CMString("getUTCSeconds"), getUTCSeconds, 0)
	object.defineBuiltinFunction(realm, CMString("setDate"), setDate, 1)
	object.defineBuiltinFunction(realm, CMString("setFullYear"), setFullYear, 3)
	object.defineBuiltinFunction(realm, CMString("setHours"), setHours, 4)
	object.defineBuiltinFunction(realm, CMString("setMilliseconds"), setMilliseconds, 1)
	object.defineBuiltinFunction(realm, CMString("setMinutes"), setMinutes, 3)
	object.defineBuiltinFunction(realm, CMString("setMonth"), setMonth, 2)
	object.defineBuiltinFunction(realm, CMString("setSeconds"), setSeconds, 2)
	object.defineBuiltinFunction(realm, CMString("setTime"), setTime, 1)
	object.defineBuiltinFunction(realm, CMString("setUTCDate"), setUTCDate, 1)
	object.defineBuiltinFunction(realm, CMString("setUTCHours"), setUTCHours, 4)
	object.defineBuiltinFunction(realm, CMString("setUTCMilliseconds"), setUTCMilliseconds, 1)
	object.defineBuiltinFunction(realm, CMString("setUTCMinutes"), setUTCMinutes, 3)
	object.defineBuiltinFunction(realm, CMString("setUTCMonth"), setUTCMonth, 2)
	object.defineBuiltinFunction(realm, CMString("setUTCSeconds"), setUTCSeconds, 2)

	object.defineBuiltinFunctionWithAttributes(realm, WellKnownSymbolsToPrimitive, toPrimitive, 1, PropertyDescriptorAttributes{
		Writable:     false,
		Enumerable:   false,
		Configurable: true,
	})
	return object
}

const (
	MS_PER_DAY = JSInt(86400000)
	MS_PER_MIN = JSInt(60000)
)

// 21.4.1.3
func Day(t JSNumber) JSNumber {
	return (t / MS_PER_DAY.ToNumber()).Floor()
}

func TimeWithinDay(t JSNumber) JSNumber {
	result := t.Mod(MS_PER_DAY.ToNumber())
	if result < 0 {
		result += MS_PER_DAY.ToNumber()
	}
	return result
}

func DaysInYear(y JSNumber) JSNumber {
	if y.Mod(4) != 0 {
		return 365
	}
	if y.Mod(100) != 0 {
		return 366
	}
	if y.Mod(400) != 0 {
		return 365
	}
	return 366
}

func DayFromYear(y JSNumber) JSNumber {
	return 365*(y-1970) + ((y - 1969) / 4).Floor() - ((y - 1901) / 100).Floor() + ((y - 1601) / 400).Floor()
}

func TimeFromYear(y JSNumber) JSNumber {
	return MS_PER_DAY.ToNumber() * DayFromYear(y)
}

func YearFromTime(t JSNumber) JSNumber {
	if t.IsNaN() || t.IsInf() {
		return JSNumberNaN
	}
	return JSNumber(time.UnixMilli(int64(t)).UTC().Year())
}

func DayWithinYear(t JSNumber) JSNumber {
	return Day(t) - DayFromYear(YearFromTime(t))
}

func InLeapYear(t JSNumber) bool {
	if DaysInYear(YearFromTime(t)) == 366 {
		return true
	}
	return false
}

func MonthFromTime(t JSNumber) JSNumber {
	if t.IsNaN() || t.IsInf() {
		return JSNumberNaN
	}
	return JSNumber(time.UnixMilli(int64(t)).UTC().Month() - 1)
}

func DateFromTime(t JSNumber) JSNumber {
	if t.IsNaN() || t.IsInf() {
		return JSNumberNaN
	}
	return JSNumber(time.UnixMilli(int64(t)).UTC().Day())
}

func WeekDay(t JSNumber) JSNumber {
	if t.IsNaN() || t.IsInf() {
		return JSNumberNaN
	}
	return JSNumber(time.UnixMilli(int64(t)).UTC().Weekday())
}

func HourFromTime(t JSNumber) JSNumber {
	if t.IsNaN() || t.IsInf() {
		return JSNumberNaN
	}
	return JSNumber(time.UnixMilli(int64(t)).UTC().Hour())
}

func MinFromTime(t JSNumber) JSNumber {
	if t.IsNaN() || t.IsInf() {
		return JSNumberNaN
	}
	return JSNumber(time.UnixMilli(int64(t)).UTC().Minute())
}

func SecFromTime(t JSNumber) JSNumber {
	if t.IsNaN() || t.IsInf() {
		return JSNumberNaN
	}
	return JSNumber(time.UnixMilli(int64(t)).UTC().Second())
}

func msFromTime(t JSNumber) JSNumber {
	if t.IsNaN() || t.IsInf() {
		return JSNumberNaN
	}
	return JSNumber(time.UnixMilli(int64(t)).UTC().Nanosecond() / int(time.Millisecond))
}

func GetNamedTimeZoneOffsetNanoseconds(tz string, epochNanoseconds float64) int64 {
	Assert(!math.IsNaN(epochNanoseconds) && !math.IsInf(epochNanoseconds, 0))

	location, err := time.LoadLocation(tz)
	Assert(err == nil)

	// Date time values have millisecond precision, so the offset in effect at
	// the containing epoch second is sufficient here. Using Floor keeps times
	// before the epoch on the correct side of a time-zone transition.
	epochSeconds := math.Floor(epochNanoseconds / float64(time.Second))
	instant := time.Unix(int64(epochSeconds), 0).In(location)
	_, offsetSeconds := instant.Zone()
	return int64(offsetSeconds) * int64(time.Second)
}

func SystemTimeZoneIdentifier() string {
	// The runtime does not currently expose a host hook that can provide a
	// primary IANA identifier. ECMAScript permits implementations without
	// political time-zone data to use UTC as their system time zone.
	return "UTC"
}

// 21.4.1.26
func UTC(t JSNumber) JSNumber {
	if t.IsInf() {
		return JSNumberNaN
	}
	offsetNs := 0
	offsetMs := math.Trunc(float64(offsetNs) / 1e6)
	return t - JSNumber(offsetMs)
}

// 21.4.1.27
func MakeTime(hour, min, sec, ms JSNumber) JSNumber {
	return hour*60*60*1000 + min*60*1000 + sec*1000 + ms
}

func daysFromCivil(year, month, day JSInt) JSInt {
	y := year
	if month <= 2 {
		y -= 1
	}
	era := y / 400
	if y < 0 && y%400 != 0 {
		era--
	}
	yoe := y - era*400
	var adjustedMonth JSInt
	if month > 2 {
		adjustedMonth = month - 3
	} else {
		adjustedMonth = month + 9
	}
	doy := (153*adjustedMonth+2)/5 + day - 1
	doe := yoe*365 + yoe/4 - yoe/100 + doy
	return era*146097 + doe - 719468
}

// 21.4.1.28
func MakeDay(year, month, date JSNumber) JSNumber {
	if year.IsNaN() || year.IsInf() || month.IsNaN() || month.IsInf() || date.IsNaN() || date.IsInf() {
		return JSNumberNaN
	}
	y := JSInt(math.Trunc(float64(year)))
	m := JSInt(math.Trunc(float64(month)))
	dt := JSInt(math.Trunc(float64(date)))
	yearOffset := m / 12
	if m < 0 && m%12 != 0 {
		yearOffset--
	}
	normalizedYear := y + yearOffset
	normalizedMonth := m - yearOffset*12
	return JSNumber(daysFromCivil(normalizedYear, normalizedMonth+1, 1) + dt - 1)
}

// 21.4.1.29
func MakeDate(day, time JSNumber) JSNumber {
	if day.IsInf() || time.IsInf() {
		return JSNumberNaN
	}
	tv := day*MS_PER_DAY.ToNumber() + time
	if tv.IsInf() {
		return JSNumberNaN
	}
	return tv
}

// 21.4.1.30
func MakeFullYear(year JSNumber) JSNumber {
	if year.IsNaN() {
		return JSNumberNaN
	}
	truncated := JSNumber(math.Trunc(float64(year)))
	if truncated >= 0 && truncated <= 99 {
		return 1900 + truncated
	}
	return truncated
}

func TimeClip(time JSNumber) JSNumber {
	if time.IsInf() {
		return JSNumberNaN
	}
	return JSNumber(math.Round(time.ToFloat()))
}

func NewDateConstructor(realm *Realm) ObjectType {
	agent := realm.Agent
	var behavior BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		if newTarget == nil {
			now := time.Now().UTC()
			return NewStringValue(ToDateString(JSNumber(now.UnixMilli())))
		}
		numberOfArgs := len(args)
		var dv JSNumber
		if numberOfArgs == 0 {
			dv = JSNumber(time.Now().UnixMilli())
		} else if numberOfArgs == 1 {
			value := argumentAt(args, 0)
			var tv JSNumber

			isDateObject := false
			if o, ok := value.GetObject(); ok {
				if date, ok := o.(*DateObject); ok {
					tv = date.Data
					isDateObject = true
				}
			}
			if !isDateObject {
				v, isAbrupt, rt := ReturnIfAbrupt(value.ToPrimitive(agent, PreferredTypeDefault), co)
				if isAbrupt {
					return rt
				}
				if sv, ok := ValueGet[*StringValue](v); ok {
					tv = DateTimeStringFormat(sv.Data)
				} else {
					n, isAbrupt, rt := ReturnIfAbrupt(v.ToNumber(agent), co)
					if isAbrupt {
						return rt
					}
					tv = n.Data
				}
			}
			dv = TimeClip(tv)
		} else {
			var year JSNumber
			if n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 0).ToNumber(agent), co); isAbrupt {
				return rt
			} else {
				year = n.Data
			}
			var month JSNumber
			if n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co); isAbrupt {
				return rt
			} else {
				month = n.Data
			}
			date := JSNumber(1)
			if numberOfArgs >= 3 {
				if n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 2).ToNumber(agent), co); isAbrupt {
					return rt
				} else {
					date = n.Data
				}
			}
			hour := JSNumber(0.0)
			minute := JSNumber(0.0)
			sec := JSNumber(0.0)
			ms := JSNumber(0.0)
			if numberOfArgs >= 4 {
				n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 3).ToNumber(agent), co)
				if isAbrupt {
					return rt
				}
				hour = n.Data
			}
			if numberOfArgs >= 5 {
				n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 4).ToNumber(agent), co)
				if isAbrupt {
					return rt
				}
				minute = n.Data
			}
			if numberOfArgs >= 6 {
				n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 5).ToNumber(agent), co)
				if isAbrupt {
					return rt
				}
				sec = n.Data
			}
			if numberOfArgs >= 7 {
				n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 6).ToNumber(agent), co)
				if isAbrupt {
					return rt
				}
				ms = n.Data
			}
			year = MakeFullYear(year)
			day := MakeDay(year, month, date)
			_time := MakeTime(hour, minute, sec, ms)
			finalDate := MakeDate(day, _time)
			dv = TimeClip(UTC(finalDate))
		}
		o := OrdinaryCreateFromConstructor(agent, newTarget, "%Date.prototype", nil)
		d := &DateObject{
			Object: o,
			Data:   dv,
		}
		d.ref = d
		return d.ToValue()
	}
	object := CreateBuiltinFunction(agent, behavior, 7, CMString("Date"), builtinFunctionArgs{
		realm:         realm,
		prototype:     realm.Intrinsics.FunctionPrototype,
		isConstructor: true,
	})

	var utc BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		var co CompletionValue
		numberOfArgs := len(args)
		if numberOfArgs < 1 {
			return NaNValue
		}
		var year JSNumber
		if n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 0).ToNumber(agent), co); isAbrupt {
			return rt
		} else {
			year = n.Data
		}
		month := JSNumber(0.0)
		date := JSNumber(1.0)
		hour := JSNumber(0.0)
		minute := JSNumber(0.0)
		sec := JSNumber(0.0)
		ms := JSNumber(0.0)
		if numberOfArgs >= 2 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 1).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			month = n.Data
		}
		if numberOfArgs >= 3 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 2).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			date = n.Data
		}
		if numberOfArgs >= 4 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 3).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			hour = n.Data
		}
		if numberOfArgs >= 5 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 4).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			minute = n.Data
		}
		if numberOfArgs >= 6 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 5).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			sec = n.Data
		}
		if numberOfArgs >= 7 {
			n, isAbrupt, rt := ReturnIfAbrupt(argumentAt(args, 6).ToNumber(agent), co)
			if isAbrupt {
				return rt
			}
			ms = n.Data
		}
		year = MakeFullYear(year)
		day := MakeDay(year, month, date)
		_time := MakeTime(hour, minute, sec, ms)
		finalDate := MakeDate(day, _time)
		dv := TimeClip(UTC(finalDate))
		return NewNumberValue(dv)
	}
	var now BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		return NewNumberValue(JSNumber(time.Now().UnixMilli()))
	}
	var parse BehaviorFn = func(this Value, args []Value, newTarget ObjectType) CompletionConvertable[Value] {
		s := argumentAt(args, 0).String()
		t, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return NaNValue
		}
		return NewNumberValue(JSNumber(t.UnixNano()) / 1e6)
	}

	object.defineBuiltinFunction(realm, CMString("UTC"), utc, 7)
	object.defineBuiltinFunction(realm, CMString("now"), now, 0)
	object.defineBuiltinFunction(realm, CMString("parse"), parse, 1)

	BindPrototypeAndConstructor(realm.Intrinsics.DatePrototype, object)

	return object
}

// 21.4.1.25
func LocalTime(tv JSNumber) JSNumber {
	timeZone := SystemTimeZoneIdentifier()
	offsetNanoseconds := GetNamedTimeZoneOffsetNanoseconds(timeZone, float64(tv)*1e6)
	offsetMilliseconds := math.Trunc(float64(offsetNanoseconds) / 1e6)
	return tv + JSNumber(offsetMilliseconds)
}

// DateTimeStringFormat parses a string and returns a time value.
// s can be "December 17, 1995 03:24:00"
//
//	or "1995-12-17T03:24:00"
func DateTimeStringFormat(s string) JSNumber {
	if strings.Contains(s, "T") {
		v, err := time.Parse(time.RFC3339, s)
		if err != nil {
			return JSNumberNaN
		}
		return JSNumber(v.UnixMilli())
	} else {
		v, err := time.Parse("January 2, 2006 15:04:05", s)
		if err != nil {
			return JSNumberNaN
		}
		return JSNumber(v.UnixMilli())
	}
}

func DateString(t JSNumber) string {
	weekDayNames := [...]string{"Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"}
	monthNames := [...]string{"Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"}

	year := int64(YearFromTime(t))
	yearString := fmt.Sprintf("%04d", year)
	if year < 0 {
		yearString = fmt.Sprintf("-%04d", -year)
	}

	return fmt.Sprintf(
		"%s %s %02d %s",
		weekDayNames[int(WeekDay(t))],
		monthNames[int(MonthFromTime(t))],
		int(DateFromTime(t)),
		yearString,
	)
}

func TimeString(t JSNumber) string {
	return fmt.Sprintf(
		"%02d:%02d:%02d GMT",
		int(HourFromTime(t)),
		int(MinFromTime(t)),
		int(SecFromTime(t)),
	)
}

func TimeZoneString(tv JSNumber) string {
	timeZone := SystemTimeZoneIdentifier()
	offsetNanoseconds := GetNamedTimeZoneOffsetNanoseconds(timeZone, float64(tv)*1e6)
	offsetMilliseconds := int64(math.Trunc(float64(offsetNanoseconds) / 1e6))

	sign := "+"
	if offsetMilliseconds < 0 {
		sign = "-"
		offsetMilliseconds = -offsetMilliseconds
	}
	totalMinutes := offsetMilliseconds / int64(MS_PER_MIN)
	hours := totalMinutes / 60
	minutes := totalMinutes % 60

	return fmt.Sprintf("%s%02d%02d", sign, hours, minutes)
}

// 21.4.4.41.4
func ToDateString(tv JSNumber) string {
	if !tv.IsValidDateTime() {
		return InvalidDate
	}
	localTime := LocalTime(tv)
	return DateString(localTime) + " " + TimeString(localTime) + TimeZoneString(tv)
}

// MARK: - Date constants

const (
	DateMaxValue = 8640000000000000
	InvalidDate  = "Invalid Date"
)
