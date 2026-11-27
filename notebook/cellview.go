// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"fmt"

	"cogentcore.org/core/colors"
	"cogentcore.org/core/content"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/htmlcore"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/styles/units"
	_ "cogentcore.org/core/text/tex" // math in markdown
	"cogentcore.org/core/text/textcore"
	"cogentcore.org/core/tree"
)

// cellView is the view of a [Cell] in a [Notebook]: the editor of its
// markdown or code, and, below it, its output: the rendered markdown,
// or the widgets that the code makes and what it prints. A markdown cell
// shows its editor while it is edited: Command+Enter renders it, and
// a double click on the rendered markdown edits it again.
type cellView struct {
	core.Frame

	notebook *Notebook

	cell *Cell

	// editor is the editor of the source of the cell.
	editor *textcore.Editor

	// output is the frame of the output of the cell, which the Goal
	// code knows as b.
	output *core.Frame

	// editing is whether the editor of a markdown cell is shown.
	editing bool

	// ran is the source that last ran (or rendered).
	ran string

	// setting is whether the text of the editor is being set by the
	// cell view, which is not an edit that runs the cell.
	setting bool
}

func (cv *cellView) Init() {
	cv.Frame.Init()
	cv.Styler(func(s *styles.Style) {
		s.Direction = styles.Column
		s.Grow.Set(1, 0)
		s.Gap.Y.Dp(4)
		s.Padding.Set(units.Dp(4))
		s.Margin.Bottom.Dp(8)
	})
	tree.AddChildAt(cv, "editor", func(w *textcore.Editor) {
		cv.editor = w
		w.Styler(func(s *styles.Style) {
			s.Grow.Set(1, 0)
			if cv.cell.Kind == Markdown && !cv.editing && cv.cell.Source != "" {
				s.Display = styles.DisplayNone
			}
		})
		w.Updater(func() {
			if w.Lines.String() != cv.cell.Source {
				cv.setText(cv.cell.Source)
			}
			w.Lines.SetFileExt(cv.cell.Kind.ext())
			w.Lines.Settings.LineNumbers = cv.cell.Kind == Goal
		})
		w.OnChange(func(e events.Event) {
			if cv.setting {
				return
			}
			if cv.cell.Kind == Goal {
				cv.formatGoal()
			}
			cv.cell.Source = w.Lines.String()
			cv.editing = false
			cv.run()
		})
	})
	tree.AddChildAt(cv, "output", func(w *core.Frame) {
		cv.output = w
		w.Styler(func(s *styles.Style) {
			s.Direction = styles.Column
			s.Grow.Set(1, 0)
		})
		w.OnDoubleClick(func(e events.Event) {
			if cv.cell.Kind == Markdown {
				cv.editing = true
				cv.editor.Restyle()
				cv.editor.SetFocus()
				cv.NeedsLayout()
			}
		})
	})
	cv.OnShow(func(e events.Event) {
		if cv.ran == "" && cv.cell.Kind == Markdown {
			cv.run()
		}
	})
}

// ext returns the file extension of the language of the cells of the kind.
func (k CellKinds) ext() string {
	if k == Goal {
		return ".goal"
	}
	return ".md"
}

// run runs the Goal code of the cell, or renders its markdown, in its
// output frame.
func (cv *cellView) run() {
	c := cv.cell
	out := cv.output
	out.DeleteChildren()
	cv.ran = c.Source
	if c.Kind == Markdown {
		cv.editor.Restyle()
		if c.Source == "" {
			cv.editing = true
		} else {
			errors := htmlcore.ReadMDString(htmlcore.NewContext(), out, c.Source)
			if errors != nil {
				core.NewText(out).SetText(errors.Error())
			}
		}
		cv.Update()
		return
	}
	nb := cv.notebook
	in, err := nb.interpreter()
	if err != nil {
		core.ErrorSnackbar(cv, err)
		return
	}
	mvmcore.SetParent(out)
	// a program that runs a window adds it to out, but only while it runs
	defer func() { core.ExternalParent = nil }()
	nb.out.Reset()
	err = func() (err error) {
		defer func() {
			if r := recover(); r != nil {
				err = fmt.Errorf("panic: %v", r)
			}
		}()
		_, err = in.Eval(c.Source)
		return
	}()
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

// setText sets the text of the editor, which is not an edit that runs
// the cell.
func (cv *cellView) setText(text string) {
	cv.setting = true
	defer func() { cv.setting = false }()
	cv.editor.Lines.SetString(text)
	cv.editor.Lines.SetChanged(false)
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
	src := ed.Lines.String()
	res, err := f(src)
	if err != nil || res == src { // errors are shown when the code runs
		return
	}
	cur := ed.CursorPos
	cv.setText(res)
	cur.Line = min(cur.Line, ed.Lines.NumLines()-1)
	cur.Char = min(cur.Char, ed.Lines.LineLen(cur.Line))
	ed.SetCursorShow(cur)
}
