// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestMarkdownRoundTrip(t *testing.T) {
	cells := []*Cell{
		{Name: "Intro", Kind: Markdown, Source: "# Planets\n\nSome text with $x^2$."},
		{Name: "Data", Kind: Markdown, Source: "## Data", Closed: true, Children: []*Cell{
			{Name: "Load", Kind: Goal, Source: "x := linspace(0, 1, 5)\nprintln(x)"},
			{Name: "Plot; with -->", Kind: Goal, Source: "plot.NewPlot(b)", Children: []*Cell{
				{Name: "Notes", Kind: Markdown, Source: "A note."},
			}},
		}},
		{Name: "End", Kind: Goal, Source: ""},
	}
	md := ToMarkdown(cells)
	assert.Contains(t, md, "<!-- cell: Data; closed -->")
	assert.Contains(t, md, "<!-- cell: Plot, with ->; level 1 -->")
	assert.Contains(t, md, "```Goal\nx := linspace(0, 1, 5)\nprintln(x)\n```")
	got := ParseMarkdown(md)
	cells[1].Children[1].Name = "Plot, with ->"
	assert.Equal(t, cells, got)
	assert.Equal(t, md, ToMarkdown(got))
}

func TestParsePlainMarkdown(t *testing.T) {
	md := "# Title\n\nText.\n\n```Goal\n// the data\nx := 1\n```\n\nMore text.\n\n```Go\nfunc f() {}\n```\n\n```Goal\ny := x\n```\n"
	cells := ParseMarkdown(md)
	if assert.Len(t, cells, 4) {
		assert.Equal(t, &Cell{Name: "Title", Kind: Markdown, Source: "# Title\n\nText."}, cells[0])
		assert.Equal(t, &Cell{Name: "the data", Kind: Goal, Source: "// the data\nx := 1"}, cells[1])
		assert.Equal(t, &Cell{Name: "More text.", Kind: Markdown, Source: "More text.\n\n```Go\nfunc f() {}\n```"}, cells[2])
		assert.Equal(t, &Cell{Name: "Goal", Kind: Goal, Source: "y := x"}, cells[3])
	}
}
