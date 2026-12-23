// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tensor

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// TestBoolThreaded tests that threads do not overwrite the values of each
// other in the bytes of a [Bool], each of which has 8 values. Run it with
// -race to detect any sharing of the bytes.
func TestBoolThreaded(t *testing.T) {
	n := 100003 // not a multiple of the number of threads, or 8
	a := NewIntRange(n)
	for range 20 {
		out := BoolFloatsFunc(func(a, b float64) bool { return int(a)%3 == int(b) }, a, NewIntScalar(1))
		bad := 0
		for i := range n {
			if out.Bool1D(i) != (i%3 == 1) {
				bad++
			}
		}
		assert.Equal(t, 0, bad)
	}
}
