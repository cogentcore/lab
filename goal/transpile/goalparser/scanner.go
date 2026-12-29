// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package goalparser

import (
	"go/scanner"
	"go/token"
	"slices"
	"strings"
)

// goalScanner is the Go scanner, with the changes that Goal needs:
//   - It can move to another place in the source, which the parser does
//     after the parts of it that are not Go code, such as a command.
//   - A line that starts with ## has one token for it, as does a #! line,
//     which are [token.ILLEGAL], as are the #, $ and @ of Goal.
//   - It keeps the errors, as the text after the current token can be that of
//     a command, for which they are not errors.
type goalScanner struct {
	file *token.File
	src  []byte

	// start is the offset in the source where it starts.
	start int

	// sc scans the source from the offset base.
	sc   scanner.Scanner
	base int

	// afterOperand is whether the scanner moved to the end of an operand,
	// so that a newline after it ends the statement.
	afterOperand bool

	// end is the end of the current token if it is not one of sc, or else 0.
	end token.Pos

	// errs are the errors, at offsets in the source.
	errs []scanError
}

// scanError is an error of the scanner.
type scanError struct {
	offset int
	msg    string
}

// init initializes the scanner for the given source of the given file.
func (s *goalScanner) init(file *token.File, src []byte) {
	s.file, s.src = file, src
	file.SetLinesForContent(src)
	s.move(s.start, false)
}

// pos returns the position of the given offset in the source.
func (s *goalScanner) pos(offset int) token.Pos { return token.Pos(s.file.Base() + offset) }

// offset returns the offset in the source of the given position.
func (s *goalScanner) offset(pos token.Pos) int { return int(pos) - s.file.Base() }

// move moves the scanner to the given offset in the source, with whether it is
// after an operand.
func (s *goalScanner) move(offset int, afterOperand bool) {
	src := s.src[offset:]
	f := token.NewFileSet().AddFile("", 1, len(src))
	s.base, s.afterOperand = offset, afterOperand
	s.sc = scanner.Scanner{}
	s.sc.Init(f, src, func(pos token.Position, msg string) {
		s.errs = append(s.errs, scanError{offset: offset + pos.Offset, msg: msg})
	}, scanner.ScanComments)
}

// End returns the end of the current token.
func (s *goalScanner) End() token.Pos {
	if s.end != 0 {
		return s.end
	}
	return s.pos(s.base + int(s.sc.End()) - 1)
}

// Scan returns the next token, as [scanner.Scanner.Scan].
func (s *goalScanner) Scan() (token.Pos, token.Token, string) {
	s.end = 0
	if s.afterOperand {
		s.afterOperand = false
		i := s.base
		for i < len(s.src) && (s.src[i] == ' ' || s.src[i] == '\t' || s.src[i] == '\r') {
			i++
		}
		if endsLine(s.src[i:]) {
			s.move(i, false)
			s.end = s.pos(i)
			return s.pos(i), token.SEMICOLON, "\n"
		}
	}
	pos, tok, lit := s.sc.Scan()
	i := s.base + int(pos) - 1
	if tok != token.ILLEGAL {
		return s.pos(i), tok, lit
	}
	s.errs = slices.DeleteFunc(s.errs, func(e scanError) bool { return e.offset == i }) // the parser reports it
	switch lit {
	case "@": // an operator, so that the statement continues on the next line
		s.move(i+1, false)
		s.end = s.pos(i + 1)
	case "#":
		if i+1 >= len(s.src) || !firstOnLine(s.src, i) {
			break
		}
		if n := s.src[i+1]; n == '#' || n == '!' && (i == 0 || s.src[i-1] == '\n') {
			lit += string(n)
			s.move(i+2, false)
			s.end = s.pos(i + 2)
		}
	}
	return s.pos(i), tok, lit
}

// endsLine returns whether the given source, after an operand, ends the
// line: it is at its end, or at a comment to the end of the line.
func endsLine(src []byte) bool {
	s := string(src)
	switch {
	case s == "" || s[0] == '\n' || strings.HasPrefix(s, "//"):
		return true
	case strings.HasPrefix(s, "/*"):
		c, rest, _ := strings.Cut(s[2:], "*/")
		return strings.Contains(c, "\n") || endsLine([]byte(strings.TrimLeft(rest, " \t\r")))
	}
	return false
}

// firstOnLine returns whether there are only spaces before the given offset
// of the source on its line.
func firstOnLine(src []byte, offset int) bool {
	for i := offset - 1; i >= 0 && src[i] != '\n'; i-- {
		if src[i] != ' ' && src[i] != '\t' && src[i] != '\r' {
			return false
		}
	}
	return true
}

// lineEnd returns the offset of the end of the line of the given offset.
func lineEnd(src []byte, offset int) int {
	for offset < len(src) && src[offset] != '\n' {
		offset++
	}
	return offset
}

// scanErrors returns the messages of the errors of scanning the given code
// as Go tokens.
func scanErrors(code string) []string {
	var errs []string
	var s scanner.Scanner
	s.Init(token.NewFileSet().AddFile("", 1, len(code)), []byte(code), func(_ token.Position, msg string) { errs = append(errs, msg) }, scanner.ScanComments)
	for {
		if _, tok, _ := s.Scan(); tok == token.EOF {
			return errs
		}
	}
}

// IsGoTokens returns whether the given code has only valid Go tokens.
func IsGoTokens(code string) bool { return len(scanErrors(code)) == 0 }

// openRawString returns whether the given code has a ` raw string that is not
// closed, outside of other strings, runes and comments, as Go scans it.
func openRawString(code string) bool {
	return strings.Contains(code, "`") && slices.Contains(scanErrors(code), "raw string literal not terminated")
}
