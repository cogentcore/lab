// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Command notebook opens a notebook of markdown text and Goal code (see
// [notebook.Notebook]), the markdown file given as its argument or a new
// notebook, in a lab browser, whose data tree shows the data that its
// code makes in tensorfs.
package main

import (
	"os"
	"path/filepath"
	"strings"

	"cogentcore.org/core/core"
	"cogentcore.org/lab/lab"
	"cogentcore.org/lab/notebook"
	"cogentcore.org/lab/tensorfs"
)

func main() {
	b, br := lab.NewBasicWindow(tensorfs.CurRoot, ".")
	b.AddTopBar(func(bar *core.Frame) {
		tb := core.NewToolbar(bar)
		br.Toolbar = tb
		tb.Maker(br.MakeToolbar)
	})
	label, file := "Notebook", ""
	if len(os.Args) > 1 {
		file = os.Args[1]
		label = strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
	}
	notebook.NewTab(br.Tabs, label, file)
	b.RunMainWindow()
}
