// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tensor

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestVectorizeThreadsPanic tests that a panic of the function on another
// thread is raised on the goroutine of the caller, which can recover it,
// instead of crashing the program.
func TestVectorizeThreadsPanic(t *testing.T) {
	x := NewFloat64(100)
	assert.PanicsWithValue(t, "bad value", func() {
		VectorizeOnThreads(4, NFirstLen, func(idx int, tsr ...Tensor) {
			if idx >= 50 { // on two of the threads
				panic("bad value")
			}
			tsr[0].SetFloat1D(1, idx)
		}, x)
	})
	assert.Equal(t, 1.0, x.Float1D(49)) // the other threads finish
}
