// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"fmt"
	"image"
	"os"
	"path/filepath"
	"strings"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/lab"
)

func init() {
	lab.OpenNotebook = func(ts lab.Tabber, label, filename string) {
		NewTab(ts, label, filename)
	}
}

// NewTab returns a notebook in a tab with the given label of the given
// lab tabs, as in the lab browser, with its toolbar, recycling the tab if
// it exists. If the file name is not empty, the notebook of that markdown
// file is opened in it, unless it already has it.
func NewTab(ts lab.Tabber, label, filename string) *Notebook {
	nb := lab.NewTab(ts, label, func(tab *core.Frame) *Notebook {
		tb := core.NewToolbar(tab)
		nb := NewNotebook(tab)
		nb.tabber = ts
		tb.Maker(nb.MakeToolbar)
		return nb
	})
	ts.AsLab().Update()
	if nb != nil && filename != "" && string(nb.Filename) != filename {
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

// OpenDialog prompts for a notebook markdown file, and opens it in a new
// tab of the given lab tabs, labeled with the name of the file.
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
		if fn == "" || filepath.Ext(fn) == "" {
			return
		}
		OpenTab(ts, fn)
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

// OpenTab opens the notebook of the given markdown file in a tab of the
// given lab tabs, labeled with the name of the file.
func OpenTab(ts lab.Tabber, filename string) *Notebook {
	base := filepath.Base(filename)
	return NewTab(ts, strings.TrimSuffix(base, filepath.Ext(base)), filename)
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
