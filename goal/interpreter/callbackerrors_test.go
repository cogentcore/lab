// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package interpreter

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"cogentcore.org/lab/goal/transpile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestCallbackError tests that the panics of functions of the code that Go
// code calls after it ran go to the function of [Interpreter.OnCallbackError]
// for that code, with their position in it.
func TestCallbackError(t *testing.T) {
	in := NewInterpreter(Options{})
	var fun func()
	in.Use(map[string]map[string]reflect.Value{"host": {
		"Keep": reflect.ValueOf(func(f func()) { fun = f }),
	}})
	got := make(chan error, 10)
	cell := ""
	eval := func(name, src string) {
		t.Helper()
		in.OnCallbackError(func(err error) { cell = name; got <- err })
		_, _, err := in.EvalCode(src)
		require.NoError(t, err)
	}
	// check checks the cell, position and message of the error.
	check := func(name string, line, col int, msg string) {
		t.Helper()
		select {
		case err := <-got:
			var e *transpile.Error
			require.True(t, errors.As(err, &e), "%v", err)
			assert.Equal(t, name, cell)
			assert.Equal(t, [2]int{line, col}, [2]int{e.Line, e.Col})
			assert.Equal(t, msg, e.Msg)
		case <-time.After(20 * time.Second):
			t.Error("no error")
		}
	}

	oob := "panic: tensor: index 7 out of range for dimension 0 of size 3"
	eval("one", "x := 1\nfunc get(a tensor.Tensor) float64 {\n\treturn a.Float1D(7)\n}\n")
	eval("two", "host.Keep(func() {\n\t##\n\ta := zeros(3)\n\ta[7] = 1\n\t##\n})")
	keepTwo := fun
	eval("three", "\nhost.Keep(func() { get(tensor.NewFloat64(3)) })")
	keepTwo()
	check("two", 4, 2, oob)
	// The error is in the cell of the function that Go calls.
	fun()
	select {
	case err := <-got:
		var e *transpile.Error
		require.True(t, errors.As(err, &e), "%v", err)
		assert.Equal(t, "three", cell)
		assert.Equal(t, 2, e.Line)
		assert.Contains(t, e.Msg, "(in code that ran before: return a.Float1D(7))")
	default:
		t.Error("no error")
	}

	// A panic on a thread of a tensor function is that of its caller.
	eval("threads", "host.Keep(func() {\n\ttensor.VectorizeOnThreads(4, tensor.NFirstLen, func(i int, tsr ...tensor.Tensor) {\n\t\tpanic(\"on a thread\")\n\t}, tensor.NewFloat64(1000))\n\tx = 2\n})")
	fun()
	check("threads", 3, 8, "panic: on a thread")
	assert.Empty(t, got)
	v, _, err := in.EvalCode("fmt.Sprint(x)")
	require.NoError(t, err)
	assert.Equal(t, "1", v.String(), "the function stops at the panic")

	eval("goroutine", "gate := make(chan int)\ngo func() {\n\t<-gate\n\tpanic(\"in goroutine\")\n}()\nhost.Keep(func() { close(gate) })")
	fun()
	check("goroutine", 4, 7, "panic: in goroutine")
	_, _, err = in.EvalCode("fmt.Sprint(x)")
	assert.NoError(t, err)

	// Without a function, the panic goes to the Go code.
	in.OnCallbackError(nil)
	_, _, err = in.EvalCode("host.Keep(func() { panic(\"oops\") })")
	require.NoError(t, err)
	assert.Panics(t, fun)
}

// TestPanicEarlierCode tests that the error of a panic in a function of code
// that ran before is at its call, with the line that panicked.
func TestPanicEarlierCode(t *testing.T) {
	in := NewInterpreter(Options{})
	_, _, err := in.EvalCode("\n\n\n\nfunc div(a, b int) int {\n\treturn a / b\n}")
	require.NoError(t, err)
	_, _, err = in.EvalCode("y := 1\ny = div(y, 0)")
	var e *transpile.Error
	require.True(t, errors.As(err, &e), "%v", err)
	assert.Equal(t, 2, e.Line)
	assert.Equal(t, "y = div(y, 0)", e.Src)
	assert.Equal(t, "panic: runtime error: integer divide by zero (in code that ran before: return a / b)", e.Msg)
}
