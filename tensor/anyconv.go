// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tensor

import (
	"fmt"
	"iter"
	"math"
	"reflect"
	"strings"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/base/reflectx"
)

// The To functions convert a value that is either a [Tensor] or a plain Go
// value (a number, bool, string, or a slice of them) to a given type. Goal
// math mode uses them wherever an expression can be either, as it only
// knows the syntax of the code, not the types of its variables. Their cost
// is a type switch for a value that already has the type.

// ToTensor returns the given value as a [Tensor]: a Tensor as itself,
// a number, bool or string as a scalar tensor, and a slice of them as a
// 1D tensor that wraps the slice values without copying them.
// It panics for a value that cannot be converted: see [TryToTensor].
func ToTensor(v any) Tensor {
	t, err := TryToTensor(v)
	if err != nil {
		panic("tensor.ToTensor: " + err.Error())
	}
	return t
}

// TryToTensor returns the given value as a [Tensor], as [ToTensor] does,
// or an error if it cannot be converted to one.
func TryToTensor(v any) (Tensor, error) {
	if x, ok := v.(Tensor); ok {
		return x, nil
	}
	if x := basicToTensor(v); x != nil {
		return x, nil
	}
	if v == nil {
		return nil, errors.New("nil value")
	}
	if f, err := reflectx.ToFloat(v); err == nil {
		return NewFloat64Scalar(f), nil
	}
	return nil, fmt.Errorf("cannot convert value of type %T to a tensor", v)
}

// basicToTensor returns a tensor of the given value of a standard basic
// type, or slice of one, and otherwise nil.
func basicToTensor(v any) Tensor {
	switch x := v.(type) {
	case float64:
		return NewFloat64Scalar(x)
	case float32:
		return NewFloat32Scalar(x)
	case int:
		return NewIntScalar(x)
	case bool:
		return NewBoolFromValues(x)
	case string:
		return NewStringScalar(x)
	case []float64:
		return NewFloat64FromValues(x...)
	case []float32:
		return NewFloat32FromValues(x...)
	case []int:
		return NewIntFromValues(x...)
	case []bool:
		return NewBoolFromValues(x...)
	case []string:
		return NewStringFromValues(x...)
	}
	return nil
}

// AnyLen returns the length of the given value: the number of elements of
// a [Tensor], and the Go len of other values, such as a slice, map or
// string, for the len function of Goal math mode.
func AnyLen(v any) int {
	if x, ok := v.(Tensor); ok {
		return x.Len()
	}
	return reflect.ValueOf(v).Len()
}

// ToFloat64 returns the given value as a float64: the first value of a
// [Tensor], and any number or bool converted to float64.
func ToFloat64(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case Tensor:
		return AsFloat64Scalar(x)
	}
	f, err := reflectx.ToFloat(v)
	errors.Log(err)
	return f
}

// ToInt returns the given value as an int: the first value of a [Tensor],
// and any number or bool converted to int.
func ToInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case float64:
		return int(x)
	case Tensor:
		return AsIntScalar(x)
	}
	i, err := reflectx.ToInt(v)
	errors.Log(err)
	return int(i)
}

// ToBool returns the given value as a bool: the first value of a [Tensor]
// (true if non-zero for a numerical tensor), and any bool, or number
// (true if non-zero).
func ToBool(v any) bool {
	switch x := v.(type) {
	case bool:
		return x
	case *Bool:
		return x.Len() > 0 && x.Value1D(0)
	case Tensor:
		return x.Len() > 0 && x.Float1D(0) != 0
	}
	b, err := reflectx.ToBool(v)
	errors.Log(err)
	return b
}

// AsTypeOf returns the given value, which is that of an expression of like
// and constants in Goal math mode, as in f(i + 1), converted to the type of
// like (see [SetTypeOf]), so that it is an int for an int, and a tensor for
// a tensor, as an arg of a Go function.
func AsTypeOf[T any](like T, v any, hasFloat bool) T {
	var res T
	SetTypeOf(&res, like, v, hasFloat)
	return res
}

// SetTypeOf sets the variable that ptr points to, which has the type of like,
// to the given value, for [AsTypeOf]. A specific type of tensor is a new
// one of that type, and others are set with [SetVar]. As in Go, the value of
// an int is truncated, but if hasFloat, there are float constants in the
// expression, which Go does not allow for an int: it panics if the value is
// not that of an int.
func SetTypeOf(ptr, like, v any, hasFloat bool) {
	pv := reflect.ValueOf(ptr).Elem()
	switch {
	case reflectx.KindIsInt(pv.Kind()):
		if f := ToFloat64(v); hasFloat && f != math.Trunc(f) {
			panic(fmt.Sprintf("tensor.AsTypeOf: %v is not a value of type %T, which is that of the variable in the expression: convert it, as in float64(x)", f, like))
		}
	case pv.Kind() != reflect.Interface:
		switch p := ptr.(type) {
		case **Sliced:
			*p = NewSliced(ToTensor(v))
			return
		case **Rows:
			*p = NewRows(ToTensor(v).AsValues())
			return
		}
		vl, ok := like.(Values)
		if !ok {
			break
		}
		tsr := ToTensor(v)
		out := NewOfType(vl.DataType(), tsr.ShapeSizes()...)
		if ov := reflect.ValueOf(out); ov.Type() == pv.Type() {
			for i := range tsr.Len() {
				if out.IsString() {
					out.SetString1D(tsr.String1D(i), i)
				} else {
					out.SetFloat1D(tsr.Float1D(i), i)
				}
			}
			pv.Set(ov)
			return
		}
	}
	SetVar(ptr, v)
}

// AnyEqual returns whether the given values are equal, for the == and != of
// conditions in Goal math mode: the first values of tensors, numbers and
// strings (see [ToTensor]), and other Go values, such as pointers and errors,
// as in Go.
func AnyEqual(a, b any) bool {
	ta, aerr := TryToTensor(a)
	tb, berr := TryToTensor(b)
	if aerr != nil || berr != nil {
		return a == b
	}
	if ta.Len() == 0 || tb.Len() == 0 {
		return false
	}
	if ta.IsString() || tb.IsString() {
		return ta.String1D(0) == tb.String1D(0)
	}
	return ta.Float1D(0) == tb.Float1D(0)
}

// ToString returns the given value as a string: the first value of a
// [Tensor], and any other value formatted as a string.
func ToString(v any) string {
	if x, ok := v.(Tensor); ok {
		return AsStringScalar(x)
	}
	return reflectx.ToString(v)
}

// ConcatString returns the concatenation of the given values as strings (see
// [ToString]), for a sum with a string in an arg of a Go function in Goal
// math mode. A [Tensor] must have a single value, and other values cannot be
// slices: it panics otherwise.
func ConcatString(vals ...any) string {
	var sb strings.Builder
	for _, v := range vals {
		if x, ok := v.(Tensor); ok && x.Len() != 1 {
			panic(fmt.Sprintf("tensor.ConcatString: a tensor of %d values cannot be used in a Go string", x.Len()))
		} else if !ok && reflect.ValueOf(v).Kind() == reflect.Slice {
			panic(fmt.Sprintf("tensor.ConcatString: a slice of type %T cannot be used in a Go string", v))
		}
		sb.WriteString(ToString(v))
	}
	return sb.String()
}

// ToInts returns the given value as a slice of ints, as used for the
// sizes of a shape: the values of a [Tensor], a slice of ints, and any
// number as a slice of one int.
func ToInts(v any) []int {
	switch x := v.(type) {
	case []int:
		return x
	case int:
		return []int{x}
	case Tensor:
		return AsIntSlice(x)
	}
	return []int{ToInt(v)}
}

// Iter returns an iterator over the given value, for the range loops of
// Goal math mode: over 0..n-1 for an int n, and over the indexes and
// values of a [Tensor] or a slice (see [ToTensor]), as of strings or
// numbers. Each value is a scalar tensor of the type of the values: a
// string, an int, or a float64 (for other numbers), so that the loop works
// on any values, as in NumPy, without knowing their types.
func Iter(v any) iter.Seq2[int, Tensor] {
	if n, ok := v.(int); ok {
		return func(yield func(int, Tensor) bool) {
			for i := range n {
				if !yield(i, NewIntScalar(i)) {
					return
				}
			}
		}
	}
	tsr, err := TryToTensor(v)
	if err != nil {
		pkg := "slices"
		if reflect.ValueOf(v).Kind() == reflect.Map {
			pkg = "maps"
		}
		panic(fmt.Sprintf("tensor.Iter: math mode ranges over tensors here, not values of type %T: use %s.All(x)", v, pkg))
	}
	return func(yield func(int, Tensor) bool) {
		n := tsr.Len()
		for i := range n {
			var val Tensor
			switch {
			case tsr.IsString():
				val = NewStringScalar(tsr.String1D(i))
			case reflectx.KindIsInt(tsr.DataType()):
				val = NewIntScalar(tsr.Int1D(i))
			default:
				val = NewFloat64Scalar(tsr.Float1D(i))
			}
			if !yield(i, val) {
				return
			}
		}
	}
}

// SetVar sets the variable that the given pointer points to to the given
// value, converted to its type, for the assignments of Goal math mode,
// whose variables can be either tensors or plain Go values:
// a [Tensor] variable is set to the value as a Tensor (see [ToTensor]),
// a variable of a specific type of tensor, such as [*Float64], to the value
// converted to that type (see [AsFloat64]), and a number, bool or string
// variable to the value converted to its type, which must be a single value:
// it panics for a tensor of more values, instead of using only the first one.
func SetVar(ptr any, v any) {
	switch p := ptr.(type) {
	case *Tensor:
		*p = ToTensor(v)
		return
	case *Values:
		*p = ToTensor(v).AsValues()
		return
	case **Float64:
		*p = AsFloat64(ToTensor(v))
		return
	case **Float32:
		*p = AsFloat32(ToTensor(v))
		return
	case **Int:
		*p = AsInt(ToTensor(v))
		return
	case **String:
		*p = AsString(ToTensor(v))
		return
	case **Bool:
		x := ToTensor(v)
		if b, ok := x.(*Bool); ok {
			*p = b
			return
		}
		b := NewBool(x.ShapeSizes()...)
		for i := range x.Len() {
			b.SetBool1D(x.Float1D(i) != 0, i)
		}
		*p = b
		return
	case *float64:
		mustBeOneValue(ptr, v)
		*p = ToFloat64(v)
		return
	case *int:
		mustBeOneValue(ptr, v)
		*p = ToInt(v)
		return
	case *bool:
		mustBeOneValue(ptr, v)
		*p = ToBool(v)
		return
	case *string:
		mustBeOneValue(ptr, v)
		*p = ToString(v)
		return
	}
	// Other types are set by reflection, from a value that is assignable,
	// or by conversion for a number.
	pv := reflect.ValueOf(ptr)
	if pv.Kind() != reflect.Pointer || pv.IsNil() {
		panic(fmt.Sprintf("tensor.SetVar: %T is not a pointer to a variable", ptr))
	}
	dst := pv.Elem()
	val := reflect.ValueOf(v)
	switch {
	case val.IsValid() && val.Type().AssignableTo(dst.Type()):
		dst.Set(val)
	case reflectx.KindIsNumber(dst.Kind()):
		mustBeOneValue(ptr, v)
		dst.Set(reflect.ValueOf(ToFloat64(v)).Convert(dst.Type()))
	default:
		panic(fmt.Sprintf("tensor.SetVar: cannot set a variable of type %s to a value of type %T", dst.Type(), v))
	}
}

// mustBeOneValue panics if the given value for the Go variable that ptr
// points to is a tensor of more than one value.
func mustBeOneValue(ptr, v any) {
	if x, ok := v.(Tensor); ok && x.Len() > 1 {
		panic(fmt.Sprintf("tensor.SetVar: cannot set a variable of type %s to a tensor of %d values", reflect.TypeOf(ptr).Elem(), x.Len()))
	}
}
