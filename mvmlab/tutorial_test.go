// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mvmlab

import (
	"testing"

	"cogentcore.org/core/core"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/text/textcore"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/plotcore"
	"github.com/stretchr/testify/assert"
)

// TestMathBlockPlots runs Go code that makes plots in a loop, all in one block
// of math mode, as in the compression tutorial of the docs.
func TestMathBlockPlots(t *testing.T) {
	mvmcore.ResetGoalInterpreter()
	defer mvmcore.ResetGoalInterpreter()
	src := `##
x := [0.5, 1.8, -2.2]
U := [[1., 2., 3.], [4., 5., 6.], [7., 8., 9.]]
##
fr := core.NewFrame(b)
fr.Styler(func(s *styles.Style) {
	s.Direction = styles.Column
	s.Gap.Y.Dp(2)
})
##
for i := range x {
	v := U[:, i]
	fig2 := plot.New()
	pw := plotcore.NewPlot(fr).SetPlot(fig2)
	pw.Styler(func(s *styles.Style) {
		s.Min.Y.Dp(80)
	})
	plot.Styler(v, func(s *plot.Style) {
		s.Plot.Axis.On = false
		s.Range.SetMin(-0.5).SetMax(0.5)
	})
	plots.NewPointLine(fig2, v)
	plots.NewLine(fig2, #zeros(len(x))#)
}
##`
	b := core.NewBody()
	ed := textcore.NewEditor(b)
	parent := core.NewFrame(b)
	ed.Lines.SetString(src)
	BindTextEditor(ed, parent, "Goal")
	core.RenderImage(b, core.Locked(b, func() {
		assert.Empty(t, ed.CodeErrors())
		n := 0
		parent.WalkDown(func(k tree.Node) bool {
			if pw, ok := k.(*plotcore.Plot); ok {
				n++
				assert.False(t, pw.Plot.Style.Axis.On)
				assert.Len(t, pw.Plot.Plotters, 2)
				assert.Equal(t, float32(80), pw.Styles.Min.Y.Value)
			}
			return tree.Continue
		})
		assert.Equal(t, 3, n)
	}))
}
