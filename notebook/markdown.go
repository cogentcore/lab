// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"strings"
)

// The markdown of a notebook is a content page: its markdown cells are
// its text, and its Goal cells are its Goal code blocks, so that it can be
// read as a page of content (as in the Cogent Lab docs), which runs its code
// in the same way, and made into a PDF. A markdown cell that follows another
// markdown cell, or is empty, starts with an HTML comment, which is not
// shown when the page is rendered, to separate it:
//
//	<!-- cell -->
//
// Any markdown can be read as a notebook: each run of text is a markdown
// cell, and each Goal code block is a Goal cell. The markers of the cells of
// older notebooks, which had names and levels (<!-- cell: Name; level 1 -->),
// separate cells in the same way.

// cellMarker is the HTML comment that separates markdown cells.
const cellMarker = "<!-- cell -->"

// ToMarkdown returns the markdown of the given cells, as a content page.
func ToMarkdown(cells []*Cell) string {
	var sb strings.Builder
	prev := Goal
	for i, c := range cells {
		if i > 0 {
			sb.WriteString("\n")
		}
		src := strings.TrimRight(strings.Trim(c.Source, "\n"), " \t\n")
		if c.Kind == Goal {
			sb.WriteString("```Goal\n" + src + "\n```\n")
		} else {
			if (i > 0 && prev == Markdown) || src == "" {
				sb.WriteString(cellMarker + "\n")
				if src != "" {
					sb.WriteString("\n")
				}
			}
			if src != "" {
				sb.WriteString(src + "\n")
			}
		}
		prev = c.Kind
	}
	return sb.String()
}

// isMarker returns whether the given line is a cell marker, including the
// markers of older notebooks, with names and levels.
func isMarker(ln string) bool {
	s := strings.TrimSpace(ln)
	return s == cellMarker || (strings.HasPrefix(s, "<!-- cell:") && strings.HasSuffix(s, "-->"))
}

// ParseMarkdown returns the cells of the given markdown: a markdown cell
// for each run of text, separated by cell markers, and a Goal cell for each
// Goal code block. Other code blocks are part of the text.
func ParseMarkdown(md string) []*Cell {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	var cells []*Cell
	var text []string
	marked := false // whether the current text started with a marker
	old := false    // whether that marker is of an old notebook
	// addText adds the current text as a markdown cell, if it has text,
	// or started with a marker: a marker keeps an empty cell, except for
	// the marker of an old notebook, before a Goal cell.
	addText := func(beforeGoal bool) {
		s := strings.Trim(strings.Join(text, "\n"), "\n")
		empty := strings.TrimSpace(s) == ""
		if !empty || (marked && !(old && beforeGoal)) {
			if empty {
				s = ""
			}
			cells = append(cells, &Cell{Kind: Markdown, Source: s})
		}
		text = nil
		marked, old = false, false
	}
	lines := strings.Split(md, "\n")
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		switch {
		case isMarker(ln):
			addText(false)
			marked = true
			old = strings.TrimSpace(ln) != cellMarker
		case isGoalFence(ln):
			addText(true)
			var code []string
			for i++; i < len(lines) && strings.TrimSpace(lines[i]) != "```"; i++ {
				code = append(code, lines[i])
			}
			cells = append(cells, &Cell{Kind: Goal, Source: strings.Join(code, "\n")})
		default:
			text = append(text, ln)
			if strings.HasPrefix(strings.TrimSpace(ln), "```") { // another code block: part of the text
				for i++; i < len(lines); i++ {
					text = append(text, lines[i])
					if strings.TrimSpace(lines[i]) == "```" {
						break
					}
				}
			}
		}
	}
	addText(false)
	return cells
}

// isGoalFence returns whether the given line starts a Goal code block.
func isGoalFence(ln string) bool {
	s := strings.TrimSpace(ln)
	if !strings.HasPrefix(s, "```") {
		return false
	}
	lang := strings.TrimSpace(strings.TrimPrefix(s, "```"))
	lang, _, _ = strings.Cut(lang, " ")
	lang, _, _ = strings.Cut(lang, "{")
	return strings.EqualFold(lang, "goal")
}
