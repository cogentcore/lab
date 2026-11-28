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
	"cogentcore.org/core/icons"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/styles"
	_ "cogentcore.org/core/text/tex" // math in markdown
	"cogentcore.org/core/tree"
)

// Output shows a [Notebook] as a content page, which runs its code as
// content does (as in the Cogent Lab docs), in a new interpreter, and can
// be saved as a PDF. It shows the current cells of the notebook when it
// is shown, as when its tab is selected. Its code runs as that of the
// notebook (see [Notebook.RunAll]): from the saved data of the notebook,
// with each code block running as a cell of the notebook, in its data
// directory, and the pages that do not run here are shown with why, and
// their code, which does not run.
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

func init() {
	mvmcore.BeforeEval = outputBeforeEval
}

// outputBeforeEval is [mvmcore.BeforeEval]: code in an [Output] runs as a
// cell of its notebook (see [Notebook.beginRun]), in the data directory of
// the notebook, so that the notebook functions, such as [Dir], work.
func outputBeforeEval(parent *core.Frame) func() {
	op := tree.ParentByType[*Output](parent)
	if op == nil || op.Notebook == nil {
		return nil
	}
	return op.Notebook.beginRun(parent)
}

// Refresh shows the current cells of the notebook, if they changed, and
// runs their code, as [Notebook.RunAll] does: from the saved data of the
// notebook, without the pages that do not run here, whose code is shown,
// and each code block runs as a cell of the notebook.
func (op *Output) Refresh() { //types:add
	if op.Notebook == nil || op.content == nil {
		return
	}
	nb := op.Notebook
	in, err := nb.interpreter()
	if err != nil {
		core.ErrorSnackbar(op, err)
		return
	}
	md := nb.markdown(in)
	if md == op.shown {
		return
	}
	op.shown = md
	nb.resetData()
	name := op.Notebook.name()
	file := name + ".md"
	op.content.SetSource(fstest.MapFS{file: {Data: []byte(md)}})
	op.content.Open(strcase.ToKebab(strcase.ToSentence(name)))
}

// PDF saves the output as a PDF, in the directory of the notebook, and
// opens it.
func (op *Output) PDF() error { //types:add
	op.Refresh()
	dir := ""
	if op.Notebook != nil {
		dir = op.Notebook.Dir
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
