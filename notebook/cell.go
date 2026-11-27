// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

//go:generate core generate

// CellKinds are the kinds of cells of a [Notebook].
type CellKinds int32 //enums:enum

const (
	// Markdown is a cell of text in markdown, which can have math
	// ($...$), links, and the other elements of content pages.
	Markdown CellKinds = iota

	// Goal is a cell of Goal code, which runs in the interpreter of the
	// notebook, so that the variables and data that it makes can be used
	// by the cells after it. What it makes, such as plots, is shown in the
	// frame below its code, which the code knows as b.
	Goal
)

// Cell is a cell of a [Notebook]: a block of markdown text or Goal code.
// Cells can have other cells as their children, to organize the notebook
// into groups that can be closed, as in an outline.
type Cell struct {

	// Name is the name of the cell, shown in the outline of the notebook.
	Name string

	// Kind is the kind of the cell, which is markdown text or Goal code.
	Kind CellKinds `display:"-"`

	// Source is the markdown text or Goal code of the cell.
	Source string `display:"-"`

	// Closed is whether the children of the cell are hidden.
	Closed bool `treetable:"closed" display:"-"`

	// Children are the cells in the group of this cell.
	Children []*Cell `display:"-"`

	// view is the view of the cell in its notebook, if it has been made.
	view *cellView
}

// walkCells calls the given function for each of the given cells and their
// descendants, depth first, with the depth of each cell. If visible is true,
// the children of closed cells are skipped.
func walkCells(cells []*Cell, depth int, visible bool, fun func(c *Cell, depth int)) {
	for _, c := range cells {
		fun(c, depth)
		if visible && c.Closed {
			continue
		}
		walkCells(c.Children, depth+1, visible, fun)
	}
}
