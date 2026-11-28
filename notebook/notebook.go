// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package notebook provides a notebook of markdown text and Goal code cells,
// whose code runs as the code blocks of content pages do (as in the Cogent
// Lab docs), sharing its variables and data from one cell to the next, with
// what it makes, such as plots, shown below it. A notebook is saved as a
// markdown content page, which can be read as content, and made into a PDF.
package notebook

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/lab"
	_ "cogentcore.org/lab/mvmlab" // the Goal interpreter
)

// Notebook is a notebook of markdown text and Goal code cells, with an
// outline of its cells, which can be organized into groups, on the left,
// and the cells on the right, with their output below them. Goal code runs
// when it is edited (Command+Enter), in an interpreter that the cells of the
// notebook share, so that the variables and data made by a cell can be used
// in the cells after it. Its [Output] shows the whole notebook rendered as
// a content page, which can be saved as a PDF. In the tabs of a lab browser
// (see [NewTab]), the data of the cells, in tensorfs, is in its data tree,
// and the output is in another tab.
type Notebook struct {
	core.Frame

	// Cells are the top-level cells of the notebook.
	Cells []*Cell `set:"-"`

	// Filename is the markdown file of the notebook, if it has one.
	Filename core.Filename `set:"-"`

	// interp is the Goal interpreter that the cells share, made when a
	// cell first runs.
	interp mvmcore.Interpreter

	// out is the output of the interpreter, which is shown below each cell.
	out bytes.Buffer

	// outline is the tree table of the cells.
	outline *core.TreeTable

	// cellsFrame has the views of the visible cells.
	cellsFrame *core.Frame

	// tabber is the lab tabs that the notebook is in, if it is in lab
	// tabs (see [NewTab]), in which its output is in another tab.
	tabber lab.Tabber

	// output is the output of the notebook, if it has been shown.
	output *Output
}

func (nb *Notebook) Init() {
	nb.Frame.Init()
	nb.Styler(func(s *styles.Style) {
		s.Grow.Set(1, 1)
		s.Direction = styles.Column
	})
	if len(nb.Cells) == 0 {
		nb.Cells = []*Cell{{Name: "Goal", Kind: Goal}}
	}
	tree.AddChild(nb, func(w *core.Splits) {
		w.SetSplits(0.25, 0.75)
		tree.AddChild(w, func(w *core.TreeTable) {
			nb.outline = w
			w.SetItems(&nb.Cells)
			w.OnChange(func(e events.Event) {
				nb.cellsFrame.Update()
			})
			w.OnSelect(func(e events.Event) {
				nb.scrollToCell(nb.visibleCell(w.SelectedIndex))
			})
		})
		tree.AddChild(w, func(w *core.Frame) {
			nb.cellsFrame = w
			w.Styler(func(s *styles.Style) {
				s.Direction = styles.Column
				s.Grow.Set(1, 1)
				s.Overflow.Y = styles.OverflowAuto
			})
			w.Maker(nb.makeCells)
		})
	})
}

// makeCells makes the views of the visible cells.
func (nb *Notebook) makeCells(p *tree.Plan) {
	walkCells(nb.Cells, 0, true, func(c *Cell, depth int) {
		tree.AddAt(p, fmt.Sprintf("%p", c), func(w *cellView) {
			w.notebook = nb
			w.cell = c
			c.view = w
		})
	})
}

// visibleCell returns the cell at the given index of the visible cells, in
// the order of the rows of the outline, or nil.
func (nb *Notebook) visibleCell(idx int) *Cell {
	var found *Cell
	i := 0
	walkCells(nb.Cells, 0, true, func(c *Cell, depth int) {
		if i == idx {
			found = c
		}
		i++
	})
	return found
}

// scrollToCell scrolls the cells to show the given cell.
func (nb *Notebook) scrollToCell(c *Cell) {
	if c == nil || c.view == nil {
		return
	}
	c.view.ScrollThisToTop()
}

// interpreter returns the Goal interpreter of the notebook, making it if
// it does not have one.
func (nb *Notebook) interpreter() (mvmcore.Interpreter, error) {
	if nb.interp != nil {
		return nb.interp, nil
	}
	in, err := mvmcore.Interpreters["Goal"](&nb.out)
	if err != nil {
		return nil, fmt.Errorf("making the Goal interpreter: %w", err)
	}
	nb.interp = in
	return in, nil
}

// ResetInterpreter makes the next cell that runs use a new interpreter,
// without the variables of the cells that ran before.
func (nb *Notebook) ResetInterpreter() { //types:add
	nb.interp = nil
}

// RunAll runs all of the Goal cells, in order, in a new interpreter, and
// renders all of the markdown cells.
func (nb *Notebook) RunAll() { //types:add
	nb.ResetInterpreter()
	walkCells(nb.Cells, 0, false, func(c *Cell, depth int) {
		if c.view != nil {
			c.view.run()
		} else if c.Kind == Goal { // a hidden cell: no view to show its output
			nb.runHidden(c)
		}
	})
}

// runHidden runs the code of the given Goal cell, which has no view, with
// its output in a frame that is not shown, so that the cells after it have
// its variables.
func (nb *Notebook) runHidden(c *Cell) {
	in, err := nb.interpreter()
	if err != nil {
		core.ErrorSnackbar(nb, err)
		return
	}
	fr := core.NewFrame()
	mvmcore.SetParent(fr)
	defer func() { core.ExternalParent = nil }()
	nb.out.Reset()
	if _, err := in.Eval(c.Source); err != nil {
		core.ErrorSnackbar(nb, fmt.Errorf("cell %q: %w", c.Name, err))
	}
}

// SetCells sets the cells of the notebook.
func (nb *Notebook) SetCells(cells []*Cell) *Notebook {
	nb.Cells = cells
	nb.ResetInterpreter()
	if nb.outline != nil {
		nb.outline.SetItems(&nb.Cells)
	}
	nb.Update()
	return nb
}

// AddCell adds a new cell of the given kind after the selected cell, or at
// the end, and runs it.
func (nb *Notebook) AddCell(kind CellKinds) *Cell {
	c := &Cell{Kind: kind, Name: kind.String()}
	sel := nb.visibleCell(nb.outline.SelectedIndex)
	if !insertAfter(&nb.Cells, sel, c) {
		nb.Cells = append(nb.Cells, c)
	}
	nb.outline.SetItems(&nb.Cells)
	nb.Update()
	if c.view != nil {
		c.view.editor.SetFocus()
		nb.scrollToCell(c)
	}
	return c
}

// insertAfter inserts the new cell after the given cell, among its
// siblings in the given cells or their descendants, and returns whether it
// was found.
func insertAfter(cells *[]*Cell, after, c *Cell) bool {
	if after == nil {
		return false
	}
	for i, s := range *cells {
		if s == after {
			*cells = append((*cells)[:i+1], append([]*Cell{c}, (*cells)[i+1:]...)...)
			return true
		}
		if insertAfter(&s.Children, after, c) {
			return true
		}
	}
	return false
}

// AddMarkdown adds a new markdown cell after the selected cell.
func (nb *Notebook) AddMarkdown() { //types:add
	nb.AddCell(Markdown)
}

// AddGoal adds a new Goal cell after the selected cell.
func (nb *Notebook) AddGoal() { //types:add
	nb.AddCell(Goal)
}

// Markdown returns the markdown of the notebook, as a content page.
func (nb *Notebook) Markdown() string {
	nb.syncSources()
	return ToMarkdown(nb.Cells)
}

// syncSources sets the sources of the cells from their editors.
func (nb *Notebook) syncSources() {
	walkCells(nb.Cells, 0, false, func(c *Cell, depth int) {
		if c.view != nil && c.view.editor != nil && c.view.editor.Lines != nil {
			c.Source = c.view.editor.Lines.String()
		}
	})
}

// Open opens the notebook of the given markdown file, and runs its cells.
func (nb *Notebook) Open(filename core.Filename) error { //types:add
	b, err := os.ReadFile(string(filename))
	if err != nil {
		return err
	}
	nb.Filename = filename
	nb.SetCells(ParseMarkdown(string(b)))
	nb.RunAll()
	return nil
}

// Save saves the notebook to its file, as markdown.
func (nb *Notebook) Save() error { //types:add
	if nb.Filename == "" {
		return errors.New("the notebook has no file name: use Save as")
	}
	return nb.SaveAs(nb.Filename)
}

// SaveAs saves the notebook to the given markdown file.
func (nb *Notebook) SaveAs(filename core.Filename) error { //types:add
	fn := string(filename)
	if filepath.Ext(fn) == "" {
		fn += ".md"
	}
	if err := os.WriteFile(fn, []byte(nb.Markdown()), 0666); err != nil {
		return err
	}
	nb.Filename = core.Filename(fn)
	return nil
}

// name returns the name of the notebook, from its file name.
func (nb *Notebook) name() string {
	if nb.Filename == "" {
		return "Notebook"
	}
	base := filepath.Base(string(nb.Filename))
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// MakeToolbar makes the toolbar of the notebook.
func (nb *Notebook) MakeToolbar(p *tree.Plan) {
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.Open).SetIcon(icons.Open)
		w.Args[0].SetValue(nb.Filename)
		w.Args[0].SetTag(`extension:".md"`)
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.Save).SetIcon(icons.Save).SetShortcut("Command+S")
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.SaveAs).SetIcon(icons.SaveAs)
		w.Args[0].SetValue(nb.Filename)
		w.Args[0].SetTag(`extension:".md"`)
	})
	tree.Add(p, func(w *core.Separator) {})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.RunAll).SetIcon(icons.PlayArrow)
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.ResetInterpreter).SetIcon(icons.Refresh)
	})
	tree.Add(p, func(w *core.Separator) {})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.AddMarkdown).SetIcon(icons.Notes)
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.AddGoal).SetIcon(icons.Code)
	})
	tree.Add(p, func(w *core.Separator) {})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.ShowOutput).SetText("Output").SetIcon(icons.Article)
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.PDF).SetIcon(icons.PictureAsPdf)
	})
}

// ShowOutput shows the output of the notebook: in another tab of its lab
// tabs, if it is in lab tabs, and otherwise in a new window.
func (nb *Notebook) ShowOutput() *Output { //types:add
	if nb.tabber != nil {
		op := lab.NewTab(nb.tabber, "Output: "+nb.name(), func(tab *core.Frame) *Output {
			tb := core.NewToolbar(tab)
			op := NewOutput(tab).SetNotebook(nb)
			tb.Maker(op.MakeToolbar)
			return op
		})
		if op != nil {
			nb.output = op
			ts := nb.tabber.AsLab()
			ts.SelectTabByName("Output: " + nb.name())
			ts.Update() // makes the content of a new output
			op.Refresh()
		}
		return op
	}
	if nb.output != nil && nb.output.Scene != nil && nb.output.Scene.Stage != nil {
		nb.output.Refresh()
		return nb.output
	}
	b := core.NewBody("Output: " + nb.name())
	op := NewOutput(b).SetNotebook(nb)
	b.AddTopBar(func(bar *core.Frame) {
		core.NewToolbar(bar).Maker(op.MakeToolbar)
	})
	nb.output = op
	b.RunWindow()
	return op
}

// PDF saves the output of the notebook as a PDF, in the directory of its
// file, and opens it.
func (nb *Notebook) PDF() error { //types:add
	return nb.ShowOutput().PDF()
}

// dataChanged updates the data tree of the lab browser that the notebook
// is in, if any, after a cell runs, which can make data in tensorfs.
func (nb *Notebook) dataChanged() {
	br := lab.LabBrowser
	if nb.tabber == nil || br == nil || br.Files == nil || br.Tabs == nil {
		return
	}
	if br.Tabs.AsLab() == nb.tabber.AsLab() { // the notebook is in its tabs
		br.UpdateFiles()
	}
}
