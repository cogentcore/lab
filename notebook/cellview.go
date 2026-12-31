// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"fmt"
	"image"
	"strings"

	"cogentcore.org/core/base/translate"
	"cogentcore.org/core/colors"
	"cogentcore.org/core/content"
	"cogentcore.org/core/core"
	"cogentcore.org/core/cursors"
	"cogentcore.org/core/events"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/keymap"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/styles/abilities"
	"cogentcore.org/core/styles/states"
	"cogentcore.org/core/styles/units"
	"cogentcore.org/core/text/textcore"
	"cogentcore.org/core/tree"
)

// cellView is the view of a [Cell] in a [Page]: a separator above it,
// which is dragged to move the cell and has its menu, the editor of its
// markdown or Goal code, and, for Goal code, its output below: the widgets
// that the code makes and what it prints. A drop of a dragged cell on the
// view puts the cell before it.
type cellView struct {
	core.Frame

	// page is the page that the cell is in.
	page *Page

	cell *Cell

	// editor is the editor of the source of the cell.
	editor *textcore.Editor

	// output is the frame of the output of a Goal cell, which the Goal
	// code knows as b.
	output *core.Frame

	// ran is the code that last ran, for a Goal cell.
	ran string

	// setting is whether the text of the editor is being set by the
	// cell view, which is not an edit that runs the cell.
	setting bool

	// hasText is whether the editor has been given the source of the cell,
	// after which its text is the source (see syncSource).
	hasText bool
}

func (cv *cellView) Init() {
	cv.Frame.Init()
	cv.Styler(func(s *styles.Style) {
		s.Direction = styles.Column
		s.Grow.Set(1, 0)
		s.Gap.Y.Dp(2)
		s.SetAbilities(true, abilities.Droppable)
	})
	dropTarget(cv, func() int { return cv.page.cellIndex(cv.cell) })
	cv.Maker(func(p *tree.Plan) {
		tree.AddAt(p, "separator", func(w *separator) {
			w.cell = cv
		})
		tree.AddAt(p, "editor", func(w *textcore.Editor) {
			cv.editor = w
			w.Styler(func(s *styles.Style) {
				s.Grow.Set(1, 0)
			})
			w.Updater(func() {
				if editorText(w) != cv.cell.Source {
					cv.setText(cv.cell.Source)
				}
				cv.hasText = true
				w.Lines.SetFileExt(cv.cell.Kind.ext())
				w.Lines.Settings.LineNumbers = cv.cell.Kind == Goal
			})
			w.OnFocus(func(e events.Event) {
				cv.page.current = cv.cell
			})
			// Change is sent when the editor loses the focus, even without
			// edits: a Goal cell runs then only if its code changed
			w.OnChange(func(e events.Event) {
				if !cv.setting {
					cv.edited(false)
				}
			})
			w.OnFirst(events.KeyChord, func(e events.Event) {
				switch keymap.Of(e.KeyChord()) {
				case keymap.Accept: // Command+Enter: run, and go to the next cell
					e.SetHandled()
					cv.edited(true)
					cv.page.focusCell(cv.page.cellIndex(cv.cell) + 1)
				case keymap.Insert:
					e.SetHandled()
					cv.promptInsert(0)
				case keymap.InsertAfter:
					e.SetHandled()
					cv.promptInsert(1)
				}
			})
		})
		if cv.cell.Kind != Goal {
			return
		}
		tree.AddAt(p, "output", func(w *core.Frame) {
			cv.output = w
			w.Styler(func(s *styles.Style) {
				s.Direction = styles.Column
				s.Grow.Set(1, 0)
			})
		})
	})
}

// dropTarget makes the given widget a target of the drops of cells, which
// are put before the cell at the index that the given function returns.
// The separator of the target is highlighted while a drag is over it.
func dropTarget(w core.Widget, index func() int) {
	wb := w.AsWidget()
	hover := func(on bool) {
		if sep := separatorOf(w); sep != nil {
			sep.dropHover = on
			sep.Restyle()
		}
	}
	wb.On(events.DragEnter, func(e events.Event) {
		hover(true)
		e.SetHandled()
	})
	wb.On(events.DragLeave, func(e events.Event) {
		hover(false)
		e.SetHandled()
	})
	wb.On(events.Drop, func(e events.Event) {
		hover(false)
		de := e.(*events.DragDrop)
		c, ok := de.Data.(*Cell)
		if !ok {
			return
		}
		e.SetHandled()
		pg := tree.ParentByType[*Page](wb)
		if pg == nil {
			return
		}
		pg.dropCell(c, index(), de.DropMod == events.DropCopy)
	})
}

// separatorOf returns the separator of the given cell view or end bar.
func separatorOf(w core.Widget) *separator {
	switch x := w.(type) {
	case *cellView:
		if s, ok := x.ChildByName("separator").(*separator); ok {
			return s
		}
	case *endBar:
		return x.separator
	}
	return nil
}

// edited stores the source of the cell from its editor, after it was
// edited, formatting Goal code, and runs Goal code if its text was edited,
// or always if force is true. A Change of the editor is also sent without
// edits, as when it loses the focus, or its window is closed, which does
// not run the cell (as a cell of a page that did not run, see
// [Page.skipReason]).
func (cv *cellView) edited(force bool) {
	text := editorText(cv.editor)
	changed := text != cv.cell.Source
	if cv.cell.Kind != Goal {
		cv.cell.Source = text
		return
	}
	cv.formatGoal()
	cv.cell.Source = editorText(cv.editor)
	if force || changed {
		cv.run()
	}
}

// promptInsert prompts for the kind of a new cell, with a menu at the
// cursor of the editor, and inserts it before the cell (offset 0) or
// after it (offset 1).
func (cv *cellView) promptInsert(offset int) {
	pg := cv.page
	c := cv.cell
	where := "above"
	if offset > 0 {
		where = "below"
	}
	ed := cv.editor
	pos := ed.CharStartPos(ed.CursorPos).ToPointFloor()
	core.NewMenu(func(m *core.Scene, _ image.Point) {
		for _, k := range []CellKinds{Markdown, Goal} {
			core.NewButton(m).SetText(k.String() + " " + where).SetIcon(k.icon()).OnClick(func(e events.Event) {
				pg.InsertCell(pg.cellIndex(c)+offset, &Cell{Kind: k})
			})
		}
	}, ed, pos).Run()
}

// run runs the Goal code of the cell, in its output frame.
func (cv *cellView) run() {
	c := cv.cell
	out := cv.output
	if c.Kind != Goal || out == nil {
		return
	}
	cv.ran = c.Source
	out.DeleteChildren()
	nb := cv.page.notebook
	in, err := nb.interpreter()
	if err != nil {
		core.ErrorSnackbar(cv, err)
		return
	}
	// a program that runs a window adds it to out, but only while it runs
	defer nb.beginRun(out)()
	nb.out.Reset()
	if ci, ok := in.(mvmcore.CallbackInterpreter); ok {
		ci.OnCallbackError(mvmcore.ErrorFunc(cv.editor, out))
	}
	err = evalRecover(in, c.Source)
	if s := nb.out.String(); len(s) > 0 {
		ed := textcore.NewEditor(out)
		ed.SetReadOnly(true)
		ed.Lines.Settings.LineNumbers = false
		ed.Lines.SetString(s)
		ed.Styler(func(s *styles.Style) {
			s.Grow.Set(1, 0)
			s.Background = colors.Scheme.SurfaceContainerLow
		})
	}
	content.ShowCodeErrors(cv.editor, out, err)
	out.Update()
	nb.dataChanged()
}

// evalRecover runs the given code in the given interpreter, returning
// a panic that the interpreter does not recover as an error.
func evalRecover(in mvmcore.Interpreter, src string) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("panic: %v", r)
		}
	}()
	_, err = in.Eval(src)
	return err
}

// editorText returns the text of the given editor, without the newline
// that the text of its lines ends with.
func editorText(ed *textcore.Editor) string {
	return strings.TrimSuffix(ed.Lines.String(), "\n")
}

// setText sets the text of the editor, which is not an edit that runs
// the cell.
func (cv *cellView) setText(text string) {
	cv.setting = true
	defer func() { cv.setting = false }()
	cv.editor.Lines.SetString(text)
	cv.editor.Lines.SetChanged(false)
	cv.hasText = true
}

// formatGoal formats the Goal code of the editor, as code blocks of
// content are formatted when they are edited, keeping the cursor on its
// line.
func (cv *cellView) formatGoal() {
	f := content.FormatCode["Goal"]
	ed := cv.editor
	if f == nil {
		return
	}
	src := editorText(ed)
	res, err := f(src)
	res = strings.TrimSuffix(res, "\n")
	if err != nil || res == src { // errors are shown when the code runs
		return
	}
	cur := ed.CursorPos
	cv.setText(res)
	cur.Line = min(cur.Line, ed.Lines.NumLines()-1)
	cur.Char = min(cur.Char, ed.Lines.LineLen(cur.Line))
	ed.SetCursorShow(cur)
}

// separator is the line above a cell, labeled with the kind of the cell,
// which is dragged to move the cell (or copy it, with Shift), and has the
// menu of the cell, in its context menu and its menu button. Without a
// cell, it is the separator of the end of the notebook.
type separator struct {
	core.Frame

	// cell is the view of the cell, if any.
	cell *cellView

	// dropHover is whether a dragged cell is over the cell (or the end),
	// which would be dropped here.
	dropHover bool
}

func (sp *separator) Init() {
	sp.Frame.Init()
	sp.Styler(func(s *styles.Style) {
		s.Grow.Set(1, 0)
		s.Align.Items = styles.Center
		s.Gap.X.Dp(6)
		s.Padding.Set(units.Dp(2), units.Dp(4))
		s.Border.Radius = styles.BorderRadiusSmall
		if sp.cell != nil {
			s.SetAbilities(true, abilities.Draggable, abilities.Hoverable)
			s.Cursor = cursors.Grab
		}
		if s.Is(states.Hovered) || sp.dropHover {
			s.Background = colors.Scheme.SurfaceContainerHigh
		}
	})
	sp.On(events.DragStart, func(e events.Event) {
		if sp.cell == nil {
			return
		}
		syncSource(sp.cell.cell)
		sp.Scene.Events.DragStart(sp.cell, sp.cell.cell, e)
		e.SetHandled()
	})
	sp.AddContextMenu(func(m *core.Scene, pos image.Point) {
		if sp.cell != nil {
			sp.cell.makeMenu(m)
		}
	})
	sp.Maker(sp.makeParts)
}

// makeParts makes the parts of the separator, which depend on whether it
// is the separator of a cell.
func (sp *separator) makeParts(p *tree.Plan) {
	tree.AddAt(p, "kind", func(w *core.Text) {
		w.SetType(core.TextLabelSmall)
		w.Styler(func(s *styles.Style) {
			s.Color = colors.Scheme.OnSurfaceVariant
			s.SetNonSelectable()
		})
		w.Updater(func() {
			if sp.cell != nil {
				w.SetText(sp.cell.cell.Kind.String())
			} else {
				w.SetText("End")
			}
		})
	})
	tree.AddAt(p, "line", func(w *core.Frame) {
		w.Styler(func(s *styles.Style) {
			s.Grow.Set(1, 0)
			s.Min.Y.Dp(1)
			s.Max.Y.Dp(1)
			s.Background = colors.Scheme.OutlineVariant
			if sp.dropHover {
				s.Min.Y.Dp(3)
				s.Max.Y.Dp(3)
				s.Background = colors.Scheme.Primary.Base
			}
		})
	})
	if sp.cell == nil {
		return
	}
	tree.AddAt(p, "menu", func(w *core.Button) {
		w.SetType(core.ButtonAction).SetIcon(icons.MoreVert)
		w.SetTooltip("The menu of the cell (drag the line to move the cell, or with Shift, copy it)")
		w.SetMenu(func(m *core.Scene, pos image.Point) { sp.cell.makeMenu(m) })
		w.Styler(func(s *styles.Style) {
			s.Padding.Zero()
		})
	})
}

// makeMenu makes the menu of the cell.
func (cv *cellView) makeMenu(m *core.Scene) {
	pg := cv.page
	c := cv.cell
	idx := func() int { return pg.cellIndex(c) }
	core.NewButton(m).SetText("Insert markdown above").SetIcon(icons.Notes).OnClick(func(e events.Event) {
		pg.InsertCell(idx(), &Cell{Kind: Markdown})
	})
	core.NewButton(m).SetText("Insert Goal above").SetIcon(icons.Code).OnClick(func(e events.Event) {
		pg.InsertCell(idx(), &Cell{Kind: Goal})
	})
	core.NewButton(m).SetText("Insert markdown below").SetIcon(icons.Notes).OnClick(func(e events.Event) {
		pg.InsertCell(idx()+1, &Cell{Kind: Markdown})
	})
	core.NewButton(m).SetText("Insert Goal below").SetIcon(icons.Code).OnClick(func(e events.Event) {
		pg.InsertCell(idx()+1, &Cell{Kind: Goal})
	})
	core.NewSeparator(m)
	core.NewButton(m).SetText("Duplicate").SetIcon(icons.ContentCopy).OnClick(func(e events.Event) {
		pg.DuplicateCell(c)
	})
	core.NewButton(m).SetText("Move up").SetIcon(icons.ArrowUpward).OnClick(func(e events.Event) {
		pg.MoveCell(c, idx()-1)
	})
	core.NewButton(m).SetText("Move down").SetIcon(icons.ArrowDownward).OnClick(func(e events.Event) {
		pg.MoveCell(c, idx()+2)
	})
	other := Goal
	if c.Kind == Goal {
		other = Markdown
	}
	core.NewButton(m).SetText(translate.Sprintf("Change to %s", other.String())).SetIcon(icons.SwapHoriz).OnClick(func(e events.Event) {
		pg.SetKind(c, other)
	})
	if c.Kind == Goal {
		core.NewButton(m).SetText("Run").SetIcon(icons.PlayArrow).OnClick(func(e events.Event) {
			syncSource(c)
			cv.run()
		})
	}
	core.NewSeparator(m)
	core.NewButton(m).SetText("Delete").SetIcon(icons.Delete).OnClick(func(e events.Event) {
		pg.DeleteCell(c)
	})
}

// endBar is the end of a [Page], after its cells, with buttons to add
// cells at the end, and a separator on which a dragged cell is dropped at
// the end.
type endBar struct {
	core.Frame

	// page is the page that it ends.
	page *Page

	separator *separator
}

func (eb *endBar) Init() {
	eb.Frame.Init()
	eb.Styler(func(s *styles.Style) {
		s.Direction = styles.Column
		s.Grow.Set(1, 0)
		s.SetAbilities(true, abilities.Droppable)
	})
	dropTarget(eb, func() int { return len(eb.page.Cells) })
	tree.AddChildAt(eb, "separator", func(w *separator) {
		eb.separator = w
	})
	tree.AddChildAt(eb, "add", func(w *core.Frame) {
		w.Styler(func(s *styles.Style) {
			s.Gap.X.Dp(8)
		})
		tree.AddChildAt(w, "markdown", func(w *core.Button) {
			w.SetType(core.ButtonTonal).SetText("Markdown").SetIcon(icons.Add)
			w.SetTooltip("Add a markdown cell at the end")
			w.OnClick(func(e events.Event) {
				eb.page.InsertCell(len(eb.page.Cells), &Cell{Kind: Markdown})
			})
		})
		tree.AddChildAt(w, "goal", func(w *core.Button) {
			w.SetType(core.ButtonTonal).SetText("Goal").SetIcon(icons.Add)
			w.SetTooltip("Add a Goal cell at the end")
			w.OnClick(func(e events.Event) {
				eb.page.InsertCell(len(eb.page.Cells), &Cell{Kind: Goal})
			})
		})
	})
}
