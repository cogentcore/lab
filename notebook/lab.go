// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"fmt"
	"image"
	"os"
	"path/filepath"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/lab"
)

func init() {
	lab.NotebookMenu = Menu
	lab.OpenNotebook = func(ts lab.Tabber, label, filename string) {
		if filename != "" {
			OpenTab(ts, filename)
			return
		}
		NewTab(ts, label, filename)
	}
}

// NewTab returns a notebook in a tab with the given label of the given
// lab tabs, as in the lab browser, with its toolbar, recycling the tab if
// it exists. If the file name is not empty, the notebook of that directory
// or markdown file is opened in it (see [Notebook.Open]), unless it
// already has it.
func NewTab(ts lab.Tabber, label, filename string) *Notebook {
	nb := lab.NewTab(ts, label, func(tab *core.Frame) *Notebook {
		tb := core.NewToolbar(tab)
		nb := NewNotebook(tab)
		nb.tabber = ts
		tb.Maker(nb.MakeToolbar)
		return nb
	})
	ts.AsLab().Update()
	if nb != nil && filename != "" && !nb.has(filename) {
		errors.Log(nb.Open(core.Filename(filename)))
	}
	return nb
}

// MakeMenuButton adds to the given plan, as of a toolbar, a Notebook
// button with a menu of New and Open, which make a new notebook in a tab
// of the given lab tabs: an empty one, or that of a markdown file.
// It is typically called in the toolbar maker of an app with lab tabs,
// as MakeMenuButton(p, br.Tabs).
func MakeMenuButton(p *tree.Plan, ts lab.Tabber) {
	tree.AddAt(p, "notebook-menu", func(w *core.Button) {
		menu := Menu(ts)
		w.SetMenu(func(m *core.Scene, pos image.Point) { menu(m) })
		w.SetText("Notebook").SetIcon(icons.Notes).
			SetTooltip("Notebooks of markdown and Goal code, in tabs")
	})
}

// Menu returns a menu of New and Open, which make a new notebook in a tab
// of the given lab tabs: an empty one, or that of a markdown file.
// See [MakeMenuButton] for a button with it.
func Menu(ts lab.Tabber) func(m *core.Scene) {
	return func(m *core.Scene) {
		core.NewButton(m).SetText("New").SetIcon(icons.Add).
			SetTooltip("Open a new, empty notebook in a new tab").
			OnClick(func(e events.Event) {
				NewTab(ts, newTabLabel(ts, "Notebook"), "")
			})
		core.NewButton(m).SetText("Open").SetIcon(icons.Open).
			SetTooltip("Open a notebook markdown file in a new tab").
			OnClick(func(e events.Event) {
				OpenDialog(ts)
			})
	}
}

// OpenDialog prompts for a notebook directory or markdown file, and opens
// it in a new tab of the given lab tabs, labeled with its name: Open with
// no file selected opens the notebook of the directory that is shown.
func OpenDialog(ts lab.Tabber) {
	d := core.NewBody("Open notebook")
	d.DeleteChildByName("body-title") // file picker has its own title
	dir, _ := os.Getwd()
	fp := core.NewFilePicker(d).SetFilename(dir + string(filepath.Separator)).SetExtensions(".md")
	d.AddTopBar(func(bar *core.Frame) {
		core.NewToolbar(bar).Maker(fp.MakeToolbar)
	})
	open := func() {
		fn := fp.SelectedFile()
		if fn == "" {
			return
		}
		runInWindowOf(ts.AsLab(), d, func() { OpenTab(ts, fn) })
	}
	fp.OnDoubleClick(func(e events.Event) { // a file was chosen
		open()
		d.Close()
	})
	d.AddBottomBar(func(bar *core.Frame) {
		d.AddCancel(bar)
		d.AddOK(bar).SetText("Open").OnClick(func(e events.Event) {
			open()
		})
	})
	d.RunWindowDialog(ts.AsLab())
}

// runInWindowOf runs the given function, which updates the given widget,
// from the event handling of the given other widget, as of a dialog. A
// dialog can be in a new window (as from RunWindowDialog on desktop),
// whose event loop does not have the lock of the window of the widget, and
// updating it there would race with that window, which lays out its widgets
// at the same time (as the toolbar of a new notebook, which got duplicated
// and nil parts). The function then runs with the lock of the window of the
// widget, in another goroutine, so that neither window waits on the other.
func runInWindowOf(w, from core.Widget, f func()) {
	wb, fb := w.AsWidget(), from.AsWidget()
	if wb.Scene == nil || fb.Scene == nil || wb.Scene.RenderWindow() == fb.Scene.RenderWindow() {
		f()
		return
	}
	go func() {
		if wb.AsyncLockIfShown() {
			defer wb.AsyncUnlock()
			f()
		}
	}()
}

// OpenTab opens the notebook of the given directory or markdown file (see
// [Notebook.Open]) in a tab of the given lab tabs, labeled with its name.
func OpenTab(ts lab.Tabber, filename string) *Notebook {
	return NewTab(ts, notebookName(filename), filename)
}

// newTabLabel returns the given label, or with a number after it if a tab
// with that label exists, so that a new tab is made.
func newTabLabel(ts lab.Tabber, label string) string {
	lt := ts.AsLab()
	lbl := label
	for i := 2; lt.TabByName(lbl) != nil; i++ {
		lbl = fmt.Sprintf("%s %d", label, i)
	}
	return lbl
}
