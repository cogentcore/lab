// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

//go:generate core generate

import "cogentcore.org/core/icons"

// CellKinds are the kinds of cells of a [Notebook].
type CellKinds int32 //enums:enum

const (
	// Markdown is a cell of text in markdown, which can have math
	// ($...$), links, and the other elements of content pages. Its source
	// is edited in the notebook, and it is rendered in the [Output].
	Markdown CellKinds = iota

	// Goal is a cell of Goal code, which runs in the interpreter of the
	// notebook, so that the variables and data that it makes can be used
	// by the cells after it. What it makes, such as plots, is shown in the
	// frame below its code, which the code knows as b.
	Goal
)

// Cell is a cell of a [Notebook]: a block of markdown text or Goal code.
type Cell struct {

	// Kind is the kind of the cell, which is markdown text or Goal code.
	Kind CellKinds

	// Source is the markdown text or Goal code of the cell.
	Source string

	// view is the view of the cell in its notebook, if it has been made.
	view *cellView
}

// clone returns a copy of the cell, without its view.
func (c *Cell) clone() *Cell {
	return &Cell{Kind: c.Kind, Source: c.Source}
}

// icon returns the icon of the cells of the kind.
func (k CellKinds) icon() icons.Icon {
	if k == Goal {
		return icons.Code
	}
	return icons.Notes
}

// ext returns the file extension of the language of the cells of the kind.
func (k CellKinds) ext() string {
	if k == Goal {
		return ".goal"
	}
	return ".md"
}
