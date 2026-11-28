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
	"slices"
	"strings"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/core"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/lab"
	_ "cogentcore.org/lab/mvmlab" // the Goal interpreter
	"cogentcore.org/lab/tensorfs"
)

// Notebook is a notebook of markdown text and Goal code cells, each edited
// in its own editor, one after the other. Command+Enter goes to the next
// cell, running Goal code, which also runs when its editor loses the focus,
// if it changed, in an interpreter that the cells of the notebook share,
// so that the variables and data made by a cell can be used in the cells
// after it, and what it makes, such as plots, is shown below it. Each cell
// has a separator above it, which can be dragged to move the cell (or copy
// it, with Shift), and has a menu to insert, duplicate, and delete cells.
// The insert keys (Control+I and Control+O) insert a cell before or after
// the cell being edited, prompting for its kind.
// Its [Output] shows the whole notebook rendered as a content page, with
// the markdown rendered, which can be saved as a PDF. In the tabs of a lab
// browser (see [NewTab]), the data of the cells, in tensorfs, is in its
// data tree, and the output is in another tab.
type Notebook struct {
	core.Frame

	// Cells are the cells of the notebook.
	Cells []*Cell `set:"-"`

	// Filename is the markdown file of the notebook, if it has one.
	Filename core.Filename `set:"-"`

	// interp is the Goal interpreter that the cells share, made when a
	// cell first runs.
	interp mvmcore.Interpreter

	// out is the output of the interpreter, which is shown below each cell.
	out bytes.Buffer

	// current is the cell that was last edited, after which new cells
	// are added.
	current *Cell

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
		s.Overflow.Y = styles.OverflowAuto
	})
	if len(nb.Cells) == 0 {
		nb.Cells = []*Cell{{Kind: Goal}}
	}
	nb.Maker(func(p *tree.Plan) {
		for _, c := range nb.Cells {
			tree.AddAt(p, fmt.Sprintf("%p", c), func(w *cellView) {
				w.notebook = nb
				w.cell = c
				c.view = w
			})
		}
		tree.AddAt(p, "end", func(w *endBar) {
			w.notebook = nb
		})
	})
}

// DragMovesDefault returns that a drag of a cell moves it, and copies it
// with Shift (see [core.DragMover]).
func (nb *Notebook) DragMovesDefault() bool { return true }

// cellIndex returns the index of the given cell, or -1.
func (nb *Notebook) cellIndex(c *Cell) int {
	return slices.Index(nb.Cells, c)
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
// without the variables of the cells that ran before. [Notebook.RunAll]
// does this.
func (nb *Notebook) ResetInterpreter() {
	nb.interp = nil
}

// DataDir returns the directory of the data of the notebook in tensorfs,
// in its root (tensorfs.CurRoot), named as the notebook (its file name,
// or Notebook), which is the current directory of each cell when it
// starts, so that the data that the cells make, as of the # x := ...
// definitions of Goal math, goes there, as in its subdirectories that the
// cells make (with mkdir and cd). [Notebook.RunAll] deletes all of it.
func (nb *Notebook) DataDir() *tensorfs.Node {
	return tensorfs.CurRoot.Dir(nb.name())
}

// startCell sets the current directory of tensorfs to the data directory
// of the notebook, before a cell runs.
func (nb *Notebook) startCell() {
	tensorfs.CurDir = nb.DataDir()
}

// RunAll runs all of the Goal cells, in order, in a new interpreter, after
// deleting all of the data of the notebook (see [Notebook.DataDir]).
func (nb *Notebook) RunAll() { //types:add
	nb.ResetInterpreter()
	errors.Log(nb.DataDir().DeleteAll())
	for i, c := range nb.Cells {
		if c.Kind != Goal {
			continue
		}
		if c.view != nil && c.view.output != nil {
			c.view.run()
		} else { // no view yet to show its output
			nb.runHidden(i, c)
		}
	}
}

// runHidden runs the code of the given Goal cell, at the given index,
// which has no view, with its output in a frame that is not shown, so
// that the cells after it have its variables.
func (nb *Notebook) runHidden(idx int, c *Cell) {
	in, err := nb.interpreter()
	if err != nil {
		core.ErrorSnackbar(nb, err)
		return
	}
	fr := core.NewFrame()
	nb.startCell()
	mvmcore.SetParent(fr)
	defer func() { core.ExternalParent = nil }()
	nb.out.Reset()
	if _, err := in.Eval(c.Source); err != nil {
		core.ErrorSnackbar(nb, fmt.Errorf("cell %d: %w", idx+1, err))
	}
}

// SetCells sets the cells of the notebook.
func (nb *Notebook) SetCells(cells []*Cell) *Notebook {
	nb.Cells = cells
	nb.current = nil
	nb.ResetInterpreter()
	nb.Update()
	return nb
}

// InsertCell inserts the given cell at the given index (clamped to the
// cells), and focuses its editor.
func (nb *Notebook) InsertCell(idx int, c *Cell) {
	idx = max(0, min(idx, len(nb.Cells)))
	nb.Cells = slices.Insert(nb.Cells, idx, c)
	nb.current = c
	nb.Update()
	if c.view != nil && c.view.editor != nil {
		c.view.editor.SetFocus()
		c.view.ScrollThisToTop()
	}
}

// focusCell focuses the editor of the cell at the given index, if any,
// and scrolls to it.
func (nb *Notebook) focusCell(idx int) {
	if idx < 0 || idx >= len(nb.Cells) {
		return
	}
	cv := nb.Cells[idx].view
	if cv == nil || cv.editor == nil {
		return
	}
	cv.editor.SetFocus()
	cv.editor.ScrollThisToTop()
}

// AddCell adds a new cell of the given kind after the current cell (the
// one last edited), or at the end, and returns it.
func (nb *Notebook) AddCell(kind CellKinds) *Cell {
	c := &Cell{Kind: kind}
	idx := len(nb.Cells)
	if i := nb.cellIndex(nb.current); i >= 0 {
		idx = i + 1
	}
	nb.InsertCell(idx, c)
	return c
}

// AddMarkdown adds a new markdown cell after the cell last edited.
func (nb *Notebook) AddMarkdown() { //types:add
	nb.AddCell(Markdown)
}

// AddGoal adds a new Goal cell after the cell last edited.
func (nb *Notebook) AddGoal() { //types:add
	nb.AddCell(Goal)
}

// DuplicateCell inserts a copy of the given cell after it.
func (nb *Notebook) DuplicateCell(c *Cell) {
	syncSource(c)
	nb.InsertCell(nb.cellIndex(c)+1, c.clone())
}

// DeleteCell deletes the given cell. The last cell is not deleted.
func (nb *Notebook) DeleteCell(c *Cell) {
	i := nb.cellIndex(c)
	if i < 0 {
		return
	}
	nb.Cells = slices.Delete(nb.Cells, i, i+1)
	if len(nb.Cells) == 0 {
		nb.Cells = []*Cell{{Kind: Markdown}}
	}
	if nb.current == c {
		nb.current = nil
	}
	nb.Update()
}

// MoveCell moves the given cell to the given index in the cells before
// it is moved: the cell goes before the cell at that index, or at the end
// if it is the number of cells.
func (nb *Notebook) MoveCell(c *Cell, to int) {
	i := nb.cellIndex(c)
	if i < 0 {
		return
	}
	to = max(0, min(to, len(nb.Cells)))
	if to == i || to == i+1 {
		return
	}
	nb.Cells = slices.Delete(nb.Cells, i, i+1)
	if to > i {
		to--
	}
	nb.Cells = slices.Insert(nb.Cells, to, c)
	nb.Update()
}

// SetKind changes the given cell to the given kind of cell.
func (nb *Notebook) SetKind(c *Cell, kind CellKinds) {
	syncSource(c)
	c.Kind = kind
	if c.view != nil {
		c.view.output = nil
		c.view.Update()
	}
}

// dropCell drops the given cell, dragged from this notebook, before the
// cell at the given index (or at the end, if it is the number of cells),
// moving it, or copying it if copy is true.
func (nb *Notebook) dropCell(c *Cell, idx int, copy bool) {
	if nb.cellIndex(c) < 0 {
		return
	}
	if copy {
		syncSource(c)
		nb.InsertCell(idx, c.clone())
		return
	}
	nb.MoveCell(c, idx)
}

// Markdown returns the markdown of the notebook, as a content page.
func (nb *Notebook) Markdown() string {
	nb.syncSources()
	return ToMarkdown(nb.Cells)
}

// syncSources sets the sources of the cells from their editors.
func (nb *Notebook) syncSources() {
	for _, c := range nb.Cells {
		syncSource(c)
	}
}

// syncSource sets the source of the given cell from its editor.
func syncSource(c *Cell) {
	if c.view != nil && c.view.editor != nil && c.view.editor.Lines != nil {
		c.Source = editorText(c.view.editor)
	}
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
	tree.Add(p, func(w *core.Separator) {})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.AddMarkdown).SetText("Markdown").SetIcon(icons.Add)
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.AddGoal).SetText("Goal").SetIcon(icons.Add)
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
