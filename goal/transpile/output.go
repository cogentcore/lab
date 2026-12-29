// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"go/token"
	"slices"
	"strings"
)

// output makes the Go code of Goal source code, as edits of it: it goes
// through the source once, in order, and its text is copied as it is, or
// skipped, with other text added in its place. The code of each source line
// is on its own line, with the comments, and the source column of each byte.
type output struct {
	src string

	// removed are the parts of the source that are never copied, as start and
	// end offsets, in order.
	removed [][2]int

	// starts are the offsets of the source lines.
	starts []int

	// at is the offset in the source up to which it is used.
	at int

	// lines are the lines of the code.
	lines []outputLine

	// queue has the comments and newlines of the skipped source that are not
	// yet in the code, as a newline there would end the statement.
	queue []queued
}

// outputLine is a line of the code, with the source column of each byte.
type outputLine struct {
	code []byte
	cols []token.Pos
}

// outputPos is a position in the code: a line, and a byte in it.
type outputPos struct {
	line, col int
}

// outputPos returns the current position in the code.
func (o *output) outputPos() outputPos {
	return outputPos{len(o.lines) - 1, len(o.last().code)}
}

// textFrom returns the code from the given position to the current one.
func (o *output) textFrom(from outputPos) string {
	var b strings.Builder
	for i, ln := range o.lines[from.line:] {
		code := ln.code
		if i == 0 {
			code = code[min(from.col, len(code)):]
		} else {
			b.WriteByte('\n')
		}
		b.Write(code)
	}
	return b.String()
}

// queued is a comment or a newline at the given offset in the source.
type queued struct {
	text   string
	offset int
}

// newOutput returns a new output for the given source.
func newOutput(src string, removed [][2]int) *output {
	o := &output{src: src, removed: removed, starts: []int{0}, lines: make([]outputLine, 1)}
	for i := range len(src) {
		if src[i] == '\n' {
			o.starts = append(o.starts, i+1)
		}
	}
	return o
}

// offset returns the offset in the source of the given position.
func offset(pos token.Pos) int { return int(pos) - 1 }

// pos returns the position up to which the source is used.
func (o *output) pos() token.Pos { return token.Pos(o.at + 1) }

// text returns the source between the given positions.
func (o *output) text(from, to token.Pos) string { return o.src[offset(from):offset(to)] }

// lineOf returns the index of the source line of the given offset.
func (o *output) lineOf(offset int) int {
	i, ok := slices.BinarySearch(o.starts, offset)
	if !ok {
		i--
	}
	return i
}

// last returns the current line of the code.
func (o *output) last() *outputLine { return &o.lines[len(o.lines)-1] }

// put adds the given text to the code, that of the source at the given
// offset if isCopy, and otherwise that which is added there.
func (o *output) put(text string, offset int, isCopy bool) {
	line := o.lineOf(offset)
	for i := range len(text) {
		if text[i] == '\n' {
			o.lines = append(o.lines, outputLine{})
			if isCopy {
				line++
			}
			continue
		}
		col := 0
		if line == len(o.lines)-1 {
			col = offset - o.starts[line] + 1
			if isCopy {
				col += i
			}
		}
		ln := o.last()
		ln.code = append(ln.code, text[i])
		ln.cols = append(ln.cols, token.Pos(max(col, 0)))
	}
}

// flush adds the queued comments and newlines.
func (o *output) flush() {
	for _, q := range o.queue {
		ln := o.last()
		n := len(strings.TrimRight(string(ln.code), " \t"))
		if q.text == "\n" {
			ln.code, ln.cols = ln.code[:n], ln.cols[:n]
		} else if n > 0 && n == len(ln.code) {
			o.put(" ", q.offset, false)
		}
		o.put(q.text, q.offset, true)
	}
	o.queue = nil
}

// canBreak returns whether a newline can be at the end of the current line,
// as the statement continues after what it ends in.
func (o *output) canBreak() bool {
	code := strings.TrimRight(string(o.last().code), " \t")
	if code == "" {
		return true
	}
	if strings.HasSuffix(code, "++") || strings.HasSuffix(code, "--") {
		return false
	}
	return strings.IndexByte("(,{[.;:+-*/%&|^<>=!", code[len(code)-1]) >= 0
}

// write adds the given text to the code, as [output.put], with the queued
// comments and newlines where they can be.
func (o *output) write(text string, offset int, isCopy bool) {
	if text == "" {
		return
	}
	if len(o.queue) > 0 && o.canBreak() {
		o.flush()
	}
	if len(o.queue) > 0 && text[0] == ',' {
		o.put(text[:1], offset, isCopy)
		o.flush()
		text = text[1:]
		if isCopy {
			offset++
		}
	}
	if i := strings.IndexByte(text, '\n'); len(o.queue) > 0 && isCopy && i >= 0 && !strings.Contains(text, "`") {
		o.put(text[:i], offset, isCopy)
		o.flush()
		text = text[i:]
		offset += i
	}
	o.put(text, offset, isCopy)
}

// emit adds the given text, which is not in the source, for what is at the
// current position in it.
func (o *output) emit(text string) { o.write(text, o.at, false) }

// emitAt adds the given text, for what is at the given position in the
// source, such as an operator for the function that it calls, so that the
// errors of the call are shown there.
func (o *output) emitAt(text string, pos token.Pos) { o.write(text, offset(pos), false) }

// parts calls the given function for the parts of the source from the current
// position to the given one that are not removed.
func (o *output) parts(pos token.Pos, fun func(text string, offset int)) {
	end := min(offset(pos), len(o.src))
	for _, r := range o.removed {
		if r[1] <= o.at || r[0] >= end {
			continue
		}
		if r[0] > o.at {
			fun(o.src[o.at:r[0]], o.at)
		}
		o.at = r[1]
	}
	if o.at < end {
		fun(o.src[o.at:end], o.at)
		o.at = end
	}
}

// copyTo copies the source up to the given position.
func (o *output) copyTo(pos token.Pos) {
	o.parts(pos, func(text string, offset int) { o.write(text, offset, true) })
}

// skipTo skips the source up to the given position, except for its comments and
// newlines.
func (o *output) skipTo(pos token.Pos) {
	o.parts(pos, func(text string, offset int) {
		for i := 0; i < len(text); i++ {
			n := 1
			switch c := text[i]; {
			case c == '\n':
				for i+n < len(text) && (text[i+n] == ' ' || text[i+n] == '\t') {
					n++
				}
				o.queue = append(o.queue, queued{"\n", offset + i})
				if n > 1 && i+n == len(text) { // the indentation of what is next
					o.queue = append(o.queue, queued{text[i+1 : i+n], offset + i + 1})
				}
			case c == '"' || c == '`' || c == '\'':
				for i+n < len(text) && text[i+n] != c {
					if text[i+n] == '\\' && c != '`' {
						n++
					}
					n++
				}
				n++
			case strings.HasPrefix(text[i:], "//"):
				if n = strings.IndexByte(text[i:], '\n'); n < 0 {
					n = len(text) - i
				}
				o.queue = append(o.queue, queued{text[i : i+n], offset + i})
			case strings.HasPrefix(text[i:], "/*"):
				if n = strings.Index(text[i:], "*/") + 2; n < 2 {
					n = len(text) - i
				}
				o.queue = append(o.queue, queued{text[i : i+n], offset + i})
			}
			i += n - 1
		}
	})
}

// moveTo sets the current position in the source, without its text, which
// is used otherwise.
func (o *output) moveTo(pos token.Pos) { o.at = min(offset(pos), len(o.src)) }

// finish copies the rest of the source.
func (o *output) finish() {
	o.copyTo(token.Pos(len(o.src) + 1))
	o.flush()
}
