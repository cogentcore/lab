// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lab

//go:generate core generate

import (
	"image"
	"io/fs"

	"cogentcore.org/core/base/dirsort"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/text/terminal"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/tensorfs"
)

var (
	// LabBrowser is the current Lab Browser, for interpreter / Go consistent access.
	LabBrowser *Browser

	// OpenNotebook is set if cogentcore.org/lab/notebook is imported.
	// It opens a notebook of the given markdown file, or a new one if the
	// file name is empty, in a tab with the given label.
	OpenNotebook func(ts Tabber, label, filename string)

	// NotebookMenu is set if cogentcore.org/lab/notebook is imported.
	// It returns the menu of the Notebook button of the toolbar of the
	// browser, with New and Open, which open notebooks in the given tabs.
	NotebookMenu func(ts Tabber) func(m *core.Scene)
)

// Browser holds all the elements of a data browser, for browsing data
// either on an OS filesystem or as a tensorfs virtual data filesystem.
// Notebooks of markdown and Goal code (cogentcore.org/lab/notebook) can be
// opened in its tabs, to process and plot the data.
// It is not a [core.Widget] itself, and is intended to be incorporated into
// a [core.Frame] widget, potentially along with other custom elements.
// See [Basic] for a basic implementation.
type Browser struct { //types:add -setters
	// FS is the filesystem, if browsing an FS.
	FS fs.FS

	// DataRoot is the path to the root of the data to browse.
	DataRoot string

	// StartDir is the starting directory, where the app was originally started.
	StartDir string

	// Files is the [DataTree] tree browser of the tensorfs or files.
	Files *DataTree

	// DataFiles is a [DataTree] of the data in tensorfs (tensorfs.CurRoot),
	// if it is shown in addition to the [Browser.Files] of the filesystem,
	// as in an app whose Files are the files of a project, with notebooks
	// that make data in tensorfs. [Browser.UpdateFiles] updates it.
	DataFiles *DataTree

	// Tabs is the [Tabs] element managing tabs of data views.
	Tabs *Tabs

	// Terminal is the terminal, if used, such as for the goal shell of
	// the app (see cogentcore.org/lab/mvmlab.InteractiveTerminal).
	Terminal *terminal.Terminal

	// Toolbar is the top-level toolbar for the browser, if used.
	Toolbar *core.Toolbar

	// Splits is the overall [core.Splits] for the browser.
	Splits *core.Splits
}

// AddTabsTerminal adds the [Browser.Tabs] and the [Browser.Terminal]
// below them, in a column [core.Splits], to the given parent, typically
// the main splits, as the right panel. It also sets [Lab] to the Tabs.
// The Terminal runs the user's shell unless it is configured otherwise,
// such as to run the goal shell of the app with
// cogentcore.org/lab/mvmlab.InteractiveTerminal.
func (br *Browser) AddTabsTerminal(parent tree.Node) {
	tree.AddChildAt(parent, "tabs-terminal", func(w *core.Splits) {
		w.Styler(func(s *styles.Style) {
			s.Direction = styles.Column
		})
		w.SetSplits(.7, .3)
		w.SaveName = "lab-tabs-terminal" // saved for each screen, in the app's data
		tree.AddChildAt(w, "tabs", func(w *Tabs) {
			br.Tabs = w
			Lab = br.Tabs.AsLab()
		})
		tree.AddChildAt(w, "terminal", func(w *terminal.Terminal) {
			br.Terminal = w
		})
	})
}

// UpdateFiles Updates the files list.
func (br *Browser) UpdateFiles() { //types:add
	if br.Files == nil {
		return
	}
	files := br.Files
	if br.FS != nil {
		files.FSSort = dirsort.Sort{By: dirsort.ModTime} // (the order they were made in)
		files.OpenPathFS(br.FS, br.DataRoot)
	} else {
		files.OpenPath(br.DataRoot)
	}
	if br.DataFiles != nil {
		br.DataFiles.FSSort = dirsort.Sort{By: dirsort.ModTime} // (the order they were made in)
		br.DataFiles.OpenPathFS(tensorfs.CurRoot, ".")
	}
}

// MakeToolbar makes a default toolbar for the browser, with an update files
// button and, if cogentcore.org/lab/notebook is imported, a new notebook button.
func (br *Browser) MakeToolbar(p *tree.Plan) {
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(br.UpdateFiles).SetText("").SetIcon(icons.Refresh).SetShortcut("Command+U")
	})
	if NotebookMenu != nil {
		tree.Add(p, func(w *core.Button) {
			menu := NotebookMenu(br.Tabs)
			w.SetMenu(func(m *core.Scene, pos image.Point) { menu(m) })
			w.SetText("Notebook").SetIcon(icons.Notes).
				SetTooltip("Notebooks of markdown and Goal code, in tabs")
		})
	}
}

// PromptOKCancel prompts the user for whether to do something,
// calling the given function if the user clicks OK.
func PromptOKCancel(ctx core.Widget, prompt string, fun func()) {
	d := core.NewBody(prompt)
	d.AddBottomBar(func(bar *core.Frame) {
		d.AddCancel(bar)
		d.AddOK(bar).OnClick(func(e events.Event) {
			if fun != nil {
				fun()
			}
		})
	})
	d.RunDialog(ctx)
}

// PromptString prompts the user for a string value (initial value given),
// calling the given function if the user clicks OK.
func PromptString(ctx core.Widget, str string, prompt string, fun func(s string)) {
	d := core.NewBody(prompt)
	tf := core.NewTextField(d).SetText(str)
	tf.Styler(func(s *styles.Style) {
		s.Min.X.Ch(60)
	})
	d.AddBottomBar(func(bar *core.Frame) {
		d.AddCancel(bar)
		d.AddOK(bar).OnClick(func(e events.Event) {
			if fun != nil {
				fun(tf.Text())
			}
		})
	})
	d.RunDialog(ctx)
}

// PromptStruct prompts the user for the values in given struct (pass a pointer),
// calling the given function if the user clicks OK.
func PromptStruct(ctx core.Widget, str any, prompt string, fun func()) {
	d := core.NewBody(prompt)
	core.NewForm(d).SetStruct(str)
	d.AddBottomBar(func(bar *core.Frame) {
		d.AddCancel(bar)
		d.AddOK(bar).OnClick(func(e events.Event) {
			if fun != nil {
				fun()
			}
		})
	})
	d.RunDialog(ctx)
}
