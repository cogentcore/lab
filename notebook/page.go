// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"fmt"
	"os"
	"slices"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/colors"
	"cogentcore.org/core/core"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/styles/units"
	"cogentcore.org/core/tree"
)

// Page is a page of a [Notebook]: the markdown text and Goal code cells
// of one of its markdown files, each edited in its own editor, one after
// the other, in a tab of the notebook. Command+Enter goes to the next
// cell, running Goal code, which also runs when its editor loses the focus,
// if it changed, in the interpreter of the notebook, which all of its pages
// share, so that the variables and data made by a cell can be used in the
// cells after it, and in the pages after it, and what it makes, such as
// plots, is shown below it. Each cell has a separator above it, which can
// be dragged to move the cell (or copy it, with Shift), and has a menu to
// insert, duplicate, and delete cells. The insert keys (Control+I and
// Control+O) insert a cell before or after the cell being edited, prompting
// for its kind. The front matter of the file (see [Meta]) is at the start
// of its first markdown cell.
type Page struct {
	core.Frame

	// Cells are the cells of the page.
	Cells []*Cell `set:"-"`

	// Filename is the markdown file of the page, if it has one.
	Filename core.Filename `set:"-"`

	// notebook is the notebook that the page is in.
	notebook *Notebook

	// current is the cell that was last edited, after which new cells
	// are added.
	current *Cell

	// skipped is why the page did not run when the notebook last ran
	// (see [Notebook.RunAll]), if it did not.
	skipped string
}

func (pg *Page) Init() {
	pg.Frame.Init()
	pg.Styler(func(s *styles.Style) {
		s.Grow.Set(1, 1)
		s.Direction = styles.Column
		s.Overflow.Y = styles.OverflowAuto
	})
	if len(pg.Cells) == 0 {
		pg.Cells = []*Cell{{Kind: Goal}}
	}
	pg.Maker(func(p *tree.Plan) {
		if pg.skipped != "" {
			tree.AddAt(p, "skipped", func(w *core.Text) {
				w.Styler(func(s *styles.Style) {
					s.Grow.Set(1, 0)
					s.Padding.Set(units.Dp(8))
					s.Background = colors.Scheme.Warn.Container
					s.Color = colors.Scheme.Warn.OnContainer
				})
				w.Updater(func() { w.SetText(pg.skipped) })
			})
		}
		for _, c := range pg.Cells {
			tree.AddAt(p, fmt.Sprintf("%p", c), func(w *cellView) {
				w.page = pg
				w.cell = c
				c.view = w
			})
		}
		tree.AddAt(p, "end", func(w *endBar) {
			w.page = pg
		})
	})
}

// DragMovesDefault returns that a drag of a cell moves it, and copies it
// with Shift (see [core.DragMover]).
func (pg *Page) DragMovesDefault() bool { return true }

// name returns the name of the page, from its file name, or Notebook.
func (pg *Page) name() string {
	if pg.Filename == "" {
		return "Notebook"
	}
	return pageName(string(pg.Filename))
}

// Meta returns the metadata of the page, from the front matter of its file
// at the start of its first cell (see [Meta]).
func (pg *Page) Meta() (Meta, error) {
	if len(pg.Cells) == 0 || pg.Cells[0].Kind != Markdown {
		return Meta{}, nil
	}
	syncSource(pg.Cells[0])
	return ParseMeta(pg.Cells[0].Source)
}

// cellIndex returns the index of the given cell, or -1.
func (pg *Page) cellIndex(c *Cell) int {
	return slices.Index(pg.Cells, c)
}

// SetCells sets the cells of the page.
func (pg *Page) SetCells(cells []*Cell) *Page {
	pg.Cells = cells
	pg.current = nil
	pg.Update()
	return pg
}

// InsertCell inserts the given cell at the given index (clamped to the
// cells), and focuses its editor.
func (pg *Page) InsertCell(idx int, c *Cell) {
	idx = max(0, min(idx, len(pg.Cells)))
	pg.Cells = slices.Insert(pg.Cells, idx, c)
	pg.current = c
	pg.Update()
	if c.view != nil && c.view.editor != nil {
		c.view.editor.SetFocus()
		c.view.ScrollThisToTop()
	}
}

// focusCell focuses the editor of the cell at the given index, if any,
// and scrolls to it.
func (pg *Page) focusCell(idx int) {
	if idx < 0 || idx >= len(pg.Cells) {
		return
	}
	cv := pg.Cells[idx].view
	if cv == nil || cv.editor == nil {
		return
	}
	cv.editor.SetFocus()
	cv.editor.ScrollThisToTop()
}

// AddCell adds a new cell of the given kind after the current cell (the
// one last edited), or at the end, and returns it.
func (pg *Page) AddCell(kind CellKinds) *Cell {
	c := &Cell{Kind: kind}
	idx := len(pg.Cells)
	if i := pg.cellIndex(pg.current); i >= 0 {
		idx = i + 1
	}
	pg.InsertCell(idx, c)
	return c
}

// DuplicateCell inserts a copy of the given cell after it.
func (pg *Page) DuplicateCell(c *Cell) {
	syncSource(c)
	pg.InsertCell(pg.cellIndex(c)+1, c.clone())
}

// DeleteCell deletes the given cell. The last cell is not deleted.
func (pg *Page) DeleteCell(c *Cell) {
	i := pg.cellIndex(c)
	if i < 0 {
		return
	}
	pg.Cells = slices.Delete(pg.Cells, i, i+1)
	if len(pg.Cells) == 0 {
		pg.Cells = []*Cell{{Kind: Markdown}}
	}
	if pg.current == c {
		pg.current = nil
	}
	pg.Update()
}

// MoveCell moves the given cell to the given index in the cells before
// it is moved: the cell goes before the cell at that index, or at the end
// if it is the number of cells.
func (pg *Page) MoveCell(c *Cell, to int) {
	i := pg.cellIndex(c)
	if i < 0 {
		return
	}
	to = max(0, min(to, len(pg.Cells)))
	if to == i || to == i+1 {
		return
	}
	pg.Cells = slices.Delete(pg.Cells, i, i+1)
	if to > i {
		to--
	}
	pg.Cells = slices.Insert(pg.Cells, to, c)
	pg.Update()
}

// SetKind changes the given cell to the given kind of cell.
func (pg *Page) SetKind(c *Cell, kind CellKinds) {
	syncSource(c)
	c.Kind = kind
	if c.view != nil {
		c.view.output = nil
		c.view.Update()
	}
}

// dropCell drops the given cell, dragged from this page, before the cell
// at the given index (or at the end, if it is the number of cells), moving
// it, or copying it if copy is true.
func (pg *Page) dropCell(c *Cell, idx int, copy bool) {
	if pg.cellIndex(c) < 0 {
		return
	}
	if copy {
		syncSource(c)
		pg.InsertCell(idx, c.clone())
		return
	}
	pg.MoveCell(c, idx)
}

// Markdown returns the markdown of the page, as a content page.
func (pg *Page) Markdown() string {
	pg.syncSources()
	return ToMarkdown(pg.Cells)
}

// syncSources sets the sources of the cells from their editors.
func (pg *Page) syncSources() {
	for _, c := range pg.Cells {
		syncSource(c)
	}
}

// syncSource sets the source of the given cell from its editor, if the
// editor has been given its source: before, its text is empty.
func syncSource(c *Cell) {
	if c.view != nil && c.view.hasText && c.view.editor != nil && c.view.editor.Lines != nil {
		c.Source = editorText(c.view.editor)
	}
}

// open opens the cells of the given markdown file in the page.
func (pg *Page) open(filename string) error {
	b, err := os.ReadFile(filename)
	if err != nil {
		return err
	}
	pg.Filename = core.Filename(filename)
	pg.SetCells(ParseMarkdown(string(b)))
	return nil
}

// Save saves the page to its file, as markdown.
func (pg *Page) Save() error {
	if pg.Filename == "" {
		return errors.New("the page has no file name: use Save as")
	}
	return os.WriteFile(string(pg.Filename), []byte(pg.Markdown()), 0666)
}

// setSkipped sets why the page did not run, or "" if it ran.
func (pg *Page) setSkipped(why string) {
	if pg.skipped == why {
		return
	}
	pg.skipped = why
	pg.Update()
}

// runAll runs all of the Goal cells of the page, in order, in the
// interpreter of the notebook.
func (pg *Page) runAll() {
	for i, c := range pg.Cells {
		if c.Kind != Goal {
			continue
		}
		if c.view != nil && c.view.output != nil {
			c.view.run()
		} else { // no view yet to show its output
			pg.runHidden(i, c)
		}
	}
}

// runHidden runs the code of the given Goal cell, at the given index,
// which has no view, with its output in a frame that is not shown, so
// that the cells after it have its variables.
func (pg *Page) runHidden(idx int, c *Cell) {
	nb := pg.notebook
	in, err := nb.interpreter()
	if err != nil {
		core.ErrorSnackbar(pg, err)
		return
	}
	// in a body that is not shown, which has a scene, as plots need
	defer nb.beginRun(core.NewFrame(core.NewBody()))()
	nb.out.Reset()
	cellError := func(err error) error { return fmt.Errorf("%s: cell %d: %w", pg.Filename, idx+1, err) }
	if ci, ok := in.(mvmcore.CallbackInterpreter); ok {
		ci.OnCallbackError(func(err error) { errors.Log(cellError(err)) })
	}
	if err := evalRecover(in, c.Source); err != nil {
		err = cellError(err)
		errors.Log(err) // also where there is no window, as in tests
		core.ErrorSnackbar(pg, err)
	}
}
