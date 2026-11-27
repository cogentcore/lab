// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"fmt"
	"strconv"
	"strings"
)

// The markdown of a notebook is a content page: its markdown cells are
// its text, and its Goal cells are its Goal code blocks, so that it can be
// read as a page of content (as in the Cogent Lab docs), which runs its code
// in the same way, and made into a PDF. Each cell starts with an HTML
// comment with its name, and its level (its depth in the groups) and whether
// it is closed if those are not zero and false, which are not shown when the
// page is rendered:
//
//	<!-- cell: Plot of the data; level 1; closed -->

// cellMarker is the start of the HTML comment before each cell.
const cellMarker = "<!-- cell: "

// ToMarkdown returns the markdown of the given cells, as a content page.
func ToMarkdown(cells []*Cell) string {
	var sb strings.Builder
	walkCells(cells, 0, false, func(c *Cell, depth int) {
		if sb.Len() > 0 {
			sb.WriteString("\n")
		}
		sb.WriteString(cellMarker + markerName(c.Name))
		if depth > 0 {
			fmt.Fprintf(&sb, "; level %d", depth)
		}
		if c.Closed {
			sb.WriteString("; closed")
		}
		sb.WriteString(" -->\n\n")
		src := strings.TrimRight(c.Source, " \t\n")
		if c.Kind == Goal {
			sb.WriteString("```Goal\n" + src + "\n```\n")
		} else if src != "" {
			sb.WriteString(src + "\n")
		}
	})
	return sb.String()
}

// markerName returns the given cell name, without what would end the
// comment of its marker or separate its fields, or start a new line.
func markerName(name string) string {
	name = strings.NewReplacer("-->", "->", ";", ",", "\n", " ").Replace(name)
	return strings.TrimSpace(name)
}

// ParseMarkdown returns the cells of the given markdown. Markdown made by
// [ToMarkdown] has the cells of the markers before each of them. Other
// markdown, such as a content page, is split into a markdown cell for
// each run of text, and a Goal cell for each of its Goal code blocks.
func ParseMarkdown(md string) []*Cell {
	md = strings.ReplaceAll(md, "\r\n", "\n")
	if !strings.Contains(md, cellMarker) {
		return splitMarkdown(md)
	}
	var top []*Cell
	var stack []*Cell // the last cell at each level
	add := func(c *Cell, depth int) {
		depth = min(depth, len(stack))
		stack = stack[:depth]
		if depth == 0 {
			top = append(top, c)
		} else {
			p := stack[depth-1]
			p.Children = append(p.Children, c)
		}
		stack = append(stack, c)
	}
	lines := strings.Split(md, "\n")
	var c *Cell
	var body []string
	finish := func() {
		if c != nil {
			setSource(c, strings.Join(body, "\n"))
		}
		body = nil
	}
	for _, ln := range lines {
		if strings.HasPrefix(ln, cellMarker) && strings.HasSuffix(strings.TrimSpace(ln), "-->") {
			finish()
			var depth int
			c, depth = parseMarker(ln)
			add(c, depth)
			continue
		}
		if c == nil { // text before the first marker
			if strings.TrimSpace(ln) == "" {
				continue
			}
			c = &Cell{}
			add(c, 0)
		}
		body = append(body, ln)
	}
	finish()
	return top
}

// parseMarker returns a new cell with the name and closed state of the
// given marker line, and its level.
func parseMarker(ln string) (*Cell, int) {
	s := strings.TrimSpace(ln)
	s = strings.TrimSuffix(strings.TrimPrefix(s, cellMarker), "-->")
	fields := strings.Split(s, ";")
	c := &Cell{Name: strings.TrimSpace(fields[0])}
	depth := 0
	for _, f := range fields[1:] {
		f = strings.TrimSpace(f)
		switch {
		case f == "closed":
			c.Closed = true
		case strings.HasPrefix(f, "level "):
			depth, _ = strconv.Atoi(strings.TrimSpace(strings.TrimPrefix(f, "level ")))
		}
	}
	return c, max(depth, 0)
}

// setSource sets the source of the given cell from the given text, which
// is Goal code if it is just one Goal code block, and markdown otherwise.
func setSource(c *Cell, text string) {
	text = strings.Trim(text, "\n")
	if code, ok := goalBlock(text); ok {
		c.Kind = Goal
		c.Source = code
	} else {
		c.Kind = Markdown
		c.Source = text
	}
	if c.Name == "" {
		c.Name = defaultName(c)
	}
}

// goalBlock returns the code of the given text if it is just one Goal
// code block.
func goalBlock(text string) (string, bool) {
	lines := strings.Split(strings.TrimSpace(text), "\n")
	if len(lines) < 2 || !isGoalFence(lines[0]) || strings.TrimSpace(lines[len(lines)-1]) != "```" {
		return "", false
	}
	inner := lines[1 : len(lines)-1]
	for _, ln := range inner {
		if strings.HasPrefix(strings.TrimSpace(ln), "```") {
			return "", false
		}
	}
	return strings.Join(inner, "\n"), true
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

// splitMarkdown returns the cells of markdown without cell markers: a
// markdown cell for each run of text, and a Goal cell for each Goal code
// block. Other code blocks are part of the text.
func splitMarkdown(md string) []*Cell {
	var cells []*Cell
	var text []string
	addText := func() {
		s := strings.Trim(strings.Join(text, "\n"), "\n")
		text = nil
		if strings.TrimSpace(s) == "" {
			return
		}
		c := &Cell{Kind: Markdown, Source: s}
		c.Name = defaultName(c)
		cells = append(cells, c)
	}
	lines := strings.Split(md, "\n")
	for i := 0; i < len(lines); i++ {
		ln := lines[i]
		if !isGoalFence(ln) {
			fence := strings.HasPrefix(strings.TrimSpace(ln), "```")
			text = append(text, ln)
			if fence { // another code block: part of the text
				for i++; i < len(lines); i++ {
					text = append(text, lines[i])
					if strings.TrimSpace(lines[i]) == "```" {
						break
					}
				}
			}
			continue
		}
		addText()
		var code []string
		for i++; i < len(lines) && strings.TrimSpace(lines[i]) != "```"; i++ {
			code = append(code, lines[i])
		}
		c := &Cell{Kind: Goal, Source: strings.Join(code, "\n")}
		c.Name = defaultName(c)
		cells = append(cells, c)
	}
	addText()
	return cells
}

// defaultName returns a name for the given cell from its source: the text
// of its first heading or line for markdown, and of its first comment for
// Goal code, if any.
func defaultName(c *Cell) string {
	for _, ln := range strings.Split(c.Source, "\n") {
		ln = strings.TrimSpace(ln)
		if ln == "" {
			continue
		}
		if c.Kind == Goal {
			if strings.HasPrefix(ln, "//") {
				return shortName(strings.TrimSpace(strings.TrimPrefix(ln, "//")))
			}
			if strings.HasPrefix(ln, "#") { // a Goal comment
				return shortName(strings.TrimSpace(strings.TrimLeft(ln, "#")))
			}
			break
		}
		return shortName(strings.TrimSpace(strings.TrimLeft(ln, "#")))
	}
	if c.Kind == Goal {
		return "Goal"
	}
	return "Text"
}

// shortName returns the given text, shortened to a name.
func shortName(s string) string {
	const n = 40
	if r := []rune(s); len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}
