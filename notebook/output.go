// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"testing/fstest"

	"cogentcore.org/core/base/strcase"
	"cogentcore.org/core/content"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/tree"
)

// output shows a notebook as a content page, which runs its code as
// content does (as in the Cogent Lab docs), in a new interpreter, and can
// be saved as a PDF.
type output struct {
	notebook *Notebook

	// content shows the page of the notebook.
	content *content.Content

	// shown is the markdown that content shows.
	shown string

	// tabs are the tabs of content whose tab bar is hidden.
	tabs *core.Tabs
}

// newOutput returns a new output of the given notebook in the given parent.
func newOutput(parent *core.Frame, nb *Notebook) *output {
	op := &output{notebook: nb}
	op.content = content.NewContent(parent)
	// no sidebar of contents and pages: the notebook is one page
	op.content.SetSplits(0, 1)
	op.content.Styler(func(s *styles.Style) {
		s.Grow.Set(1, 1)
	})
	// the tab of the output is shown when it is selected
	parent.OnShow(func(e events.Event) {
		op.show()
	})
	return op
}

// show shows the current markdown of the notebook, if it changed.
func (op *output) show() {
	md := op.notebook.Markdown()
	if md == op.shown {
		return
	}
	op.shown = md
	name := op.notebook.name()
	file := name + ".md"
	op.content.SetSource(fstest.MapFS{file: {Data: []byte(md)}})
	op.content.Open(strcase.ToKebab(strcase.ToSentence(name)))
	op.hideTabBar()
	op.content.Defer(op.hideTabBar) // once content has made its tabs
}

// hideTabBar hides the bar of the tabs of content, which has only the tab
// of the page of the notebook.
func (op *output) hideTabBar() {
	op.content.WidgetWalkDown(func(cw core.Widget, cwb *core.WidgetBase) bool {
		ts, ok := cw.(*core.Tabs)
		if !ok {
			return tree.Continue
		}
		if ts != op.tabs {
			op.tabs = ts
			if bar := ts.ChildByName("tabs"); bar != nil {
				bw := core.AsWidget(bar)
				bw.Styler(func(s *styles.Style) {
					s.Display = styles.DisplayNone
				})
				bw.Restyle()
				ts.NeedsLayout()
			}
		}
		return tree.Break
	})
}
