// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/core"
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
