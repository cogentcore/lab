// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lab

import (
	"io/fs"
	"os"
	"path/filepath"

	_ "cogentcore.org/lab/docs/translations" // of the text of lab

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/base/fsx"
	"cogentcore.org/core/base/translate"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/tree"
)

// Basic is a basic data browser with the files as the left panel,
// and the Tabber as the right panel, with a [terminal.Terminal] below it,
// which runs the user's shell unless it is configured otherwise, such as
// to run the goal shell of the app with cogentcore.org/lab/mvmlab.InteractiveTerminal.
type Basic struct {
	core.Frame
	Browser
}

// Init initializes with the data and script directories
func (br *Basic) Init() {
	br.Frame.Init()
	br.Styler(func(s *styles.Style) {
		s.Grow.Set(1, 1)
	})
	br.OnShow(func(e events.Event) {
		br.UpdateFiles()
	})
	tree.AddChildAt(br, "splits", func(w *core.Splits) {
		br.Splits = w
		w.SetSplits(.15, .85)
		w.SaveName = "lab-browser" // saved for each screen, in the app's data
		tree.AddChildAt(w, "fileframe", func(w *core.Frame) {
			w.Styler(func(s *styles.Style) {
				s.Direction = styles.Column
				s.Overflow.Set(styles.OverflowAuto)
				s.Grow.Set(1, 1)
			})
			tree.AddChildAt(w, "filetree", func(w *DataTree) {
				br.Files = w
			})
		})
		br.AddTabsTerminal(w)
	})
	br.Updater(func() {
		if br.Files != nil {
			br.Files.Tabber = br.Tabs
		}
	})
}

// NewBasicWindow returns a new Lab Browser window for given
// file system (nil for os files) and data directory, with its
// widgets made (Files, Tabs, Terminal, etc).
// do RunWindow on resulting [core.Body] to open the window.
func NewBasicWindow(fsys fs.FS, dataDir string) (*core.Body, *Basic) {
	startDir, _ := os.Getwd()
	startDir = errors.Log1(filepath.Abs(startDir))
	b := core.NewBody(translate.Sprintf("Cogent Lab: %s", fsx.DirAndFile(startDir)))
	br := NewBasic(b)
	b.AddTopBar(func(bar *core.Frame) {
		tb := core.NewToolbar(bar)
		br.Toolbar = tb
		tb.Maker(br.MakeToolbar)
	})
	br.FS = fsys
	ddr := dataDir
	if fsys == nil {
		ddr = errors.Log1(filepath.Abs(dataDir))
	}
	br.SetDataRoot(ddr)
	br.Update() // makes the widgets, such as the Terminal to configure

	LabBrowser = &br.Browser
	return b, br
}
