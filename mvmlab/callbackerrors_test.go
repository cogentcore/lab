// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mvmlab

import (
	"strings"
	"testing"
	"time"

	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/text/textcore"
	"cogentcore.org/core/tree"
	"github.com/stretchr/testify/assert"
)

// TestCallbackPanic tests that the panics of the event handlers, stylers,
// updaters, and other functions of the code of a text editor, as of a code
// block of the docs, which run after the code, do not crash the app: the error
// is shown below the widgets of the code, once, with its line, which is marked
// in the editor, and the widgets still work.
func TestCallbackPanic(t *testing.T) {
	oob := "panic: tensor: index 7 out of range for dimension 0 of size 3"
	tests := []struct {
		name, lang, src string
		line            int
		msg             string
	}{
		{"click", "Goal", "bt := core.NewButton(b).SetText(\"Run\")\nn := 0\nbt.OnClick(func(e events.Event) {\n\tn++\n\tbt.SetText(fmt.Sprint(n))\n\t##\n\ta := zeros(3)\n\ta[7] = 1\n\t##\n})", 8, oob},
		{"styler", "Goal", "bt := core.NewButton(b).SetText(\"1\")\nbt.Styler(func(s *styles.Style) {\n\ta := tensor.NewFloat64(3)\n\ta.Float1D(7)\n})", 4, "panic: runtime error: index out of range [7] with length 3"},
		{"updater", "Goal", "bt := core.NewButton(b)\nbt.Updater(func() {\n\tbt.SetText(\"1\")\n\tpanic(\"in updater\")\n})", 4, "panic: in updater"},
		{"parent updater", "Goal", "bt := core.NewButton(b).SetText(\"1\")\nb.Updater(func() {\n\tpanic(\"in updater\")\n})", 3, "panic: in updater"},
		{"threads", "Goal", "bt := core.NewButton(b)\nbt.OnClick(func(e events.Event) {\n\tbt.SetText(\"1\")\n\ttensor.VectorizeOnThreads(4, tensor.NFirstLen, func(i int, tsr ...tensor.Tensor) {\n\t\tpanic(\"on a thread\")\n\t}, tensor.NewFloat64(1000))\n})", 5, "panic: on a thread"},
		{"goroutine", "Goal", "bt := core.NewButton(b)\nbt.OnClick(func(e events.Event) {\n\tbt.SetText(\"1\")\n\tgo func() {\n\t\tpanic(\"in goroutine\")\n\t}()\n})", 5, "panic: in goroutine"},
		{"go click", "Go", "bt := core.NewButton(b)\nbt.OnClick(func(e events.Event) {\n\tbt.SetText(\"1\")\n\tvar a []int\n\t_ = a[2]\n})", 5, "panic: runtime error: index out of range"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mvmcore.ResetGoalInterpreter()
			defer mvmcore.ResetGoalInterpreter()
			b := core.NewBody()
			ed := textcore.NewEditor(b)
			parent := core.NewFrame(b)
			ed.Lines.SetString(tt.src)
			BindTextEditor(ed, parent, tt.lang)
			texts := func() []string {
				var s []string
				parent.WalkDown(func(n tree.Node) bool {
					if x, ok := n.(*core.Text); ok && strings.Contains(x.Text, ": ") {
						s = append(s, x.Text)
					}
					return tree.Continue
				})
				return s
			}
			// The error is added later, from another goroutine.
			wait := func() {
				for range 200 {
					b.AsyncLock()
					n := len(texts())
					b.AsyncUnlock()
					if n > 0 {
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
			}
			click := core.Locked(b, func() {
				parent.Child(0).(*core.Button).Send(events.Click)
			})
			core.RenderImage(b, click, wait, click, core.Locked(b, func() {
				parent.Update()
				parent.Restyle()
			}), func() { time.Sleep(50 * time.Millisecond) }, core.Locked(b, func() {
				bt := parent.Child(0).(*core.Button)
				want := "1"
				if tt.name == "click" {
					want = "2" // both clicks ran
				}
				assert.Equal(t, want, bt.Text)
				got := texts()
				if assert.Len(t, got, 1, "%q", got) {
					assert.Regexp(t, `^\d+:\d+: `, got[0])
					assert.True(t, strings.HasSuffix(got[0], ": "+tt.msg), got[0])
				}
				errs := ed.CodeErrors()
				if assert.Len(t, errs, 1) {
					assert.Equal(t, tt.msg, errs[0].Msg)
					assert.Equal(t, tt.line-1, errs[0].Region.Start.Line)
				}

				// fixing the code removes the error
				ed.Lines.SetString("core.NewButton(b).SetText(\"fixed\")")
				ed.SendChange()
				assert.Empty(t, texts())
				assert.Empty(t, ed.CodeErrors())
			}))
		})
	}
}
