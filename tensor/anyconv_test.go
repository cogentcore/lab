// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tensor

import (
	"errors"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestToTensor(t *testing.T) {
	f := NewFloat64(2)
	assert.Same(t, f, ToTensor(f))
	assert.Equal(t, 1.5, ToTensor(1.5).Float1D(0))
	assert.Equal(t, 3, ToTensor(3).Int1D(0))
	assert.Equal(t, "a", ToTensor("a").String1D(0))
	assert.Equal(t, 1.0, ToTensor(true).Float1D(0))
	assert.Equal(t, 2.0, ToTensor(float32(2)).Float1D(0))
	assert.Equal(t, 7.0, ToTensor(int64(7)).Float1D(0))

	// a slice is wrapped, not copied
	vals := []float64{1, 2, 3}
	ts := ToTensor(vals)
	assert.Equal(t, 3, ts.Len())
	ts.SetFloat1D(5, 1)
	assert.Equal(t, 5.0, vals[1])
	assert.Panics(t, func() { ToTensor(struct{}{}) })
}

func TestToValues(t *testing.T) {
	ts := NewFloat64FromValues(2.5, 3)
	assert.Equal(t, 2.5, ToFloat64(ts))
	assert.Equal(t, 2.5, ToFloat64(2.5))
	assert.Equal(t, 3.0, ToFloat64(3))
	assert.Equal(t, 2, ToInt(ts))
	assert.Equal(t, 4, ToInt(4.7))
	assert.Equal(t, 4, ToInt(int32(4)))
	assert.Equal(t, "2.5", ToString(ts))
	assert.Equal(t, "x", ToString("x"))

	assert.True(t, ToBool(true))
	assert.True(t, ToBool(NewBoolFromValues(true, false)))
	assert.False(t, ToBool(NewBoolFromValues(false)))
	assert.True(t, ToBool(ts))
	assert.False(t, ToBool(NewFloat64Scalar(0)))
	assert.False(t, ToBool(NewFloat64(0)))
	assert.True(t, ToBool(1))

	assert.Equal(t, []int{3}, ToInts(3))
	assert.Equal(t, []int{3, 4}, ToInts([]int{3, 4}))
	assert.Equal(t, []int{2, 3}, ToInts(NewIntFromValues(2, 3)))
	assert.Equal(t, []int{2}, ToInts(2.0))
}

func TestIter(t *testing.T) {
	collect := func(v any) (idxs []int, vals []float64) {
		for i, v := range Iter(v) {
			idxs = append(idxs, i)
			vals = append(vals, v.Float1D(0))
		}
		return
	}
	idxs, vals := collect(3)
	assert.Equal(t, []int{0, 1, 2}, idxs)
	assert.Equal(t, []float64{0, 1, 2}, vals)
	idxs, vals = collect(NewFloat64FromValues(5, 6))
	assert.Equal(t, []int{0, 1}, idxs)
	assert.Equal(t, []float64{5, 6}, vals)
	_, vals = collect([]float64{7, 8})
	assert.Equal(t, []float64{7, 8}, vals)
	_, vals = collect([]int{1, 2})
	assert.Equal(t, []float64{1, 2}, vals)

	// the values are scalar tensors of the type of the values
	var strs []string
	for _, v := range Iter([]string{"a", "b"}) {
		assert.True(t, v.IsString())
		strs = append(strs, v.String1D(0))
	}
	assert.Equal(t, []string{"a", "b"}, strs)
	for _, v := range Iter(NewIntFromValues(4)) {
		assert.Equal(t, reflect.Int, v.DataType())
	}
	for _, v := range Iter(NewFloat32FromValues(1.5)) {
		assert.Equal(t, reflect.Float64, v.DataType())
	}

	// stopping early
	n := 0
	for range Iter(10) {
		n++
		if n == 3 {
			break
		}
	}
	assert.Equal(t, 3, n)
}

func TestSetVar(t *testing.T) {
	var tsr Tensor
	SetVar(&tsr, 2.5)
	assert.Equal(t, 2.5, tsr.Float1D(0))
	f := NewFloat64(2)
	SetVar(&tsr, f)
	assert.Same(t, f, tsr)

	var x float64
	SetVar(&x, NewFloat64Scalar(1.5))
	assert.Equal(t, 1.5, x)
	var i int
	SetVar(&i, 3.9)
	assert.Equal(t, 3, i)
	var b bool
	SetVar(&b, NewBoolFromValues(true))
	assert.True(t, b)
	var s string
	SetVar(&s, NewStringScalar("a"))
	assert.Equal(t, "a", s)

	// other types, by reflection
	var f32 float32
	SetVar(&f32, NewFloat64Scalar(2))
	assert.Equal(t, float32(2), f32)
	var ft *Float64
	SetVar(&ft, Tensor(f))
	assert.Same(t, f, ft)
	assert.Panics(t, func() { SetVar(x, 1) })

	// specific types of tensors are converted
	bt := NewBoolFromValues(true, false)
	SetVar(&ft, bt)
	assert.Equal(t, []float64{1, 0}, ft.Values)
	SetVar(&ft, 3)
	assert.Equal(t, []float64{3}, ft.Values)
	var it *Int
	SetVar(&it, NewFloat64FromValues(1, 2))
	assert.Equal(t, []int{1, 2}, it.Values)
	var ba *Bool
	SetVar(&ba, NewFloat64FromValues(0, 2))
	assert.False(t, ba.Value1D(0))
	assert.True(t, ba.Value1D(1))
	SetVar(&ba, bt)
	assert.Same(t, bt, ba)

	// a Go variable has one value
	assert.Panics(t, func() { SetVar(&x, f) })
	assert.Panics(t, func() { SetVar(&f32, f) })
}

func TestTryToTensor(t *testing.T) {
	x, err := TryToTensor(uint8(3))
	assert.NoError(t, err)
	assert.Equal(t, 3.0, x.Float1D(0))
	_, err = TryToTensor(nil)
	assert.Error(t, err)
	_, err = TryToTensor(struct{}{})
	assert.Error(t, err)
}

func TestConcatString(t *testing.T) {
	assert.Equal(t, "V1_Mean2", ConcatString("V1", "_", NewStringScalar("Mean"), 2))
	assert.Panics(t, func() { ConcatString("a", NewStringFromValues("b", "c")) })
	assert.Panics(t, func() { ConcatString("a", []string{"b", "c"}) })
}

func TestAnyLen(t *testing.T) {
	assert.Equal(t, 6, AnyLen(NewFloat64(2, 3)))
	assert.Equal(t, 2, AnyLen([]string{"a", "b"}))
	assert.Equal(t, 1, AnyLen(map[string]int{"a": 1}))
	assert.Equal(t, 3, AnyLen("abc"))
}

func TestAsTypeOf(t *testing.T) {
	assert.Equal(t, 3, AsTypeOf(1, NewIntScalar(3), false))
	assert.Equal(t, 2, AsTypeOf(5, NewFloat64Scalar(2.5), false), "as int division")
	assert.Panics(t, func() { AsTypeOf(5, NewFloat64Scalar(2.5), true) })
	assert.Equal(t, float32(2.5), AsTypeOf(float32(5), NewFloat64Scalar(2.5), true))
	x := NewFloat64FromValues(1, 2)
	assert.Equal(t, []float64{1, 2}, AsTypeOf(NewFloat64(2), Tensor(x), true).Values)
	assert.Equal(t, Tensor(x), AsTypeOf(Tensor(NewInt(1)), Tensor(x), false))
	assert.Equal(t, 2, AsTypeOf(NewSliced(x), Tensor(x), false).Len())
	assert.Equal(t, 2, AsTypeOf(NewRows(x), Tensor(x), false).Len())
}

func TestAnyEqual(t *testing.T) {
	err := errors.New("e")
	assert.True(t, AnyEqual(err, err))
	assert.False(t, AnyEqual(err, nil))
	assert.True(t, AnyEqual(NewIntScalar(2), 2))
	assert.False(t, AnyEqual(NewIntScalar(2), 3))
	assert.True(t, AnyEqual("a", "a"))
}

func TestColumnByNameMap(t *testing.T) {
	m := map[string]int{"a": 1}
	assert.Equal(t, 1.0, ColumnByName(m, "a").Float1D(0))
	assert.Equal(t, 0.0, ColumnByName(m, "b").Float1D(0))
	SetColumnByName(m, "b", NewFloat64Scalar(3))
	assert.Equal(t, 3, m["b"])
}
