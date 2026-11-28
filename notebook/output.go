// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"path/filepath"
	"testing/fstest"

	"cogentcore.org/core/base/strcase"
	"cogentcore.org/core/content"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/styles"
	_ "cogentcore.org/core/text/tex" // math in markdown
	"cogentcore.org/core/tree"
)

// Output shows a [Notebook] as a content page, which runs its code as
// content does (as in the Cogent Lab docs), in a new interpreter, and can
// be saved as a PDF. It shows the current cells of the notebook when it
// is shown, as when its tab is selected.
type Output struct {
	core.Frame

	// Notebook is the notebook that is shown.
	Notebook *Notebook

	// content shows the page of the notebook.
	content *content.Content

	// shown is the markdown that content shows.
	shown string
}

func (op *Output) Init() {
	op.Frame.Init()
	op.Styler(func(s *styles.Style) {
		s.Grow.Set(1, 1)
		s.Direction = styles.Column
	})
	tree.AddChild(op, func(w *content.Content) {
		op.content = w
		// the notebook is one page: no sidebar of contents and pages, or tabs
		w.SetSplits(0, 1)
		w.SetNoTabs(true)
		w.Styler(func(s *styles.Style) {
			s.Grow.Set(1, 1)
		})
	})
	op.OnShow(func(e events.Event) {
		op.Refresh()
	})
}

// Refresh shows the current cells of the notebook, if they changed.
func (op *Output) Refresh() { //types:add
	if op.Notebook == nil || op.content == nil {
		return
	}
	md := op.Notebook.Markdown()
	if md == op.shown {
		return
	}
	op.shown = md
	name := op.Notebook.name()
	file := name + ".md"
	op.content.SetSource(fstest.MapFS{file: {Data: []byte(md)}})
	op.content.Open(strcase.ToKebab(strcase.ToSentence(name)))
}

// PDF saves the output as a PDF, in the directory of the file of the
// notebook, and opens it.
func (op *Output) PDF() error { //types:add
	op.Refresh()
	dir := ""
	if op.Notebook != nil && op.Notebook.Filename != "" {
		dir = filepath.Dir(string(op.Notebook.Filename))
	}
	return op.content.PagePDF(dir)
}

// MakeToolbar makes the toolbar of the output.
func (op *Output) MakeToolbar(p *tree.Plan) {
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(op.Refresh).SetIcon(icons.Refresh)
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(op.PDF).SetIcon(icons.PictureAsPdf)
	})
}
