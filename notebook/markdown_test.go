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
		{Kind: Markdown, Source: "# Planets\n\nSome text with $x^2$."},
		{Kind: Markdown, Source: "## Data"},
		{Kind: Goal, Source: "x := linspace(0, 1, 5)\nprintln(x)"},
		{Kind: Goal, Source: "plot.NewPlot(b)"},
		{Kind: Markdown, Source: "A note.\n\n```Go\nfunc f() {}\n```"},
		{Kind: Markdown, Source: ""},
		{Kind: Goal, Source: ""},
	}
	md := ToMarkdown(cells)
	assert.Equal(t, "# Planets\n\nSome text with $x^2$.\n\n<!-- cell -->\n\n## Data\n\n```Goal\nx := linspace(0, 1, 5)\nprintln(x)\n```\n\n```Goal\nplot.NewPlot(b)\n```\n\nA note.\n\n```Go\nfunc f() {}\n```\n\n<!-- cell -->\n\n```Goal\n\n```\n", md)
	got := ParseMarkdown(md)
	assert.Equal(t, cells, got)
	assert.Equal(t, md, ToMarkdown(got))
}

func TestParsePlainMarkdown(t *testing.T) {
	md := "# Title\n\nText.\n\n```Goal\n// the data\nx := 1\n```\n\nMore text.\n\n```Go\nfunc f() {}\n```\n\n```Goal\ny := x\n```\n"
	assert.Equal(t, []*Cell{
		{Kind: Markdown, Source: "# Title\n\nText."},
		{Kind: Goal, Source: "// the data\nx := 1"},
		{Kind: Markdown, Source: "More text.\n\n```Go\nfunc f() {}\n```"},
		{Kind: Goal, Source: "y := x"},
	}, ParseMarkdown(md))
}

// TestParseOldMarkers tests reading a notebook with the markers of older
// notebooks, which had names and levels.
func TestParseOldMarkers(t *testing.T) {
	md := "<!-- cell: Intro -->\n\n# Intro\n\n<!-- cell: Data; level 1 -->\n\n```Goal\nx := 1\n```\n\n<!-- cell: Notes; closed -->\n\nA note.\n\n<!-- cell: More -->\n\nMore.\n"
	assert.Equal(t, []*Cell{
		{Kind: Markdown, Source: "# Intro"},
		{Kind: Goal, Source: "x := 1"},
		{Kind: Markdown, Source: "A note."},
		{Kind: Markdown, Source: "More."},
	}, ParseMarkdown(md))
}
