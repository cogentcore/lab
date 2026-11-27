// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Command notebook opens a notebook of markdown text and Goal code (see
// [notebook.Notebook]): the markdown file given as its argument, or a new
// notebook.
package main

import (
	"os"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/core"
	"cogentcore.org/lab/notebook"
)

func main() {
	b := core.NewBody("Notebook")
	nb := notebook.NewNotebook(b)
	b.AddTopBar(func(bar *core.Frame) {
		core.NewToolbar(bar).Maker(nb.MakeToolbar)
	})
	if len(os.Args) > 1 {
		b.Update()
		errors.Log(nb.Open(core.Filename(os.Args[1])))
	}
	b.RunMainWindow()
}
