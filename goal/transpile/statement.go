// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"go/ast"
	"go/token"
	"slices"
	"strings"
)

// The code is transpiled one line at a time, in Go and in math mode, because
// the lines of a block, including the body of a function literal, can be
// anything: Go, math, or commands. Only what cannot be transpiled by line is
// collected into one statement first: a raw string or a block comment, and in
// math mode an expression that continues on the next line, as its Go code
// depends on all of it: a * over b on the next line is a call of a function.
// A statement with function literals over lines, as in f(a, func() {, is
// open while the lines of their bodies are transpiled, and is then
// transpiled without them.

// statement is a statement of the source code over one or more lines.
type statement struct {

	// src are the source lines, and code are the parts of them that are of the
	// statement itself, which are blank for the lines of function bodies.
	src, code []string

	// body has the transpiled lines of function bodies, by line.
	body []*bodyLine

	// math is whether it is an expression or statement of math mode, which
	// was on before it if mathMode is true: it otherwise starts with a #.
	math, mathMode bool

	// comment is whether it is a block comment.
	comment bool

	// paren, brace, brack are the depths of the brackets before it.
	paren, brace, brack int

	// bodyDepth is the brace depth of the function body that is open, or 0
	// if none, in which case the next line is one of the statement.
	bodyDepth int

	// bodyStart is the index in [State.Lines] of the line of the
	// statement, while a function body is open.
	bodyStart int
}

// bodyLine is a transpiled line of a function body.
type bodyLine struct {
	code string
	src  SourceLine
}

// newStatement returns a new statement that starts with the given line.
func (st *State) newStatement(ln string) *statement {
	s := &statement{mathMode: st.MathMode, paren: st.ParenDepth, brace: st.BraceDepth, brack: st.BrackDepth}
	s.comment = openBlockComment(ln)
	trim := strings.TrimSpace(ln)
	if st.MathMode {
		s.math = !strings.HasPrefix(trim, "##") // which ends math mode
	} else {
		s.math = strings.HasPrefix(trim, "#") && !strings.HasPrefix(trim, "#!")
	}
	if s.math {
		mln := strings.TrimLeft(trim, "# ")
		ew, _ := ExecWords(mln)
		s.math = !s.comment && !isTensorfsCommand(ew, TokensFromString(mln))
	}
	s.add(ln, ln)
	return s
}

// add adds the given source line, with the given code of the statement.
func (s *statement) add(src, code string) {
	s.src = append(s.src, src)
	s.code = append(s.code, code)
	s.body = append(s.body, nil)
}

// openStatement returns the innermost statement that is open, or nil if none.
func (st *State) openStatement() *statement {
	if n := len(st.statements); n > 0 {
		return st.statements[n-1]
	}
	return nil
}

// transpileSourceLine transpiles the given source line, or adds it to
// the statement that it continues, which is transpiled when it is complete.
func (st *State) transpileSourceLine(ln string) {
	s := st.openStatement()
	switch {
	case s == nil:
		s = st.newStatement(ln)
	case s.bodyDepth > 0:
		end := st.bodyEnd(ln, s.bodyDepth)
		if end < 0 { // in the body
			s = st.newStatement(ln)
			break
		}
		if strings.TrimSpace(ln[:end]) != "" { // the end of the body, as in return x })
			st.transpileSourceLine(ln[:end])
			for st.openStatement() != s {
				st.endStatement()
			}
			st.endBody(s)
			n := len(s.src) - 1
			s.src[n], s.code[n] = ln, strings.Repeat(" ", end)+ln[end:]
		} else {
			st.endBody(s)
			s.add(ln, ln)
		}
		st.statements = st.statements[:len(st.statements)-1]
	case s.math && strings.HasPrefix(strings.TrimSpace(ln), "##") && !openRawString(strings.Join(s.code, "\n")):
		st.endStatement() // not complete: math mode ends
		s = st.newStatement(ln)
	default:
		s.add(ln, ln)
		st.statements = st.statements[:len(st.statements)-1]
	}
	if !s.continues() {
		st.transpileStatement(s)
		return
	}
	st.statements = append(st.statements, s)
	if !s.math {
		return
	}
	toks := TokensFromString(strings.Join(s.code, "\n"))
	paren, brace, brack := toks.BracketDepths()
	st.ParenDepth, st.BraceDepth, st.BrackDepth = s.paren+paren, s.brace+brace, s.brack+brack
	if ft := funcBodyType(mathTokens(toks)); ft != nil {
		st.startBody(s, ft)
	}
}

// continues returns whether the statement continues on the next line.
func (s *statement) continues() bool {
	if s.comment {
		last := s.src[len(s.src)-1]
		return openBlockComment(s.src[0]) && (len(s.src) == 1 || !strings.Contains(last, "*/"))
	}
	code := strings.Join(s.code, "\n")
	return openRawString(code) || (s.math && mathContinues(mathTokens(TokensFromString(code))))
}

// startBody starts the body of a function literal of the given type, at the
// end of the lines so far of the given statement, which are added to the
// lines, to be replaced when the statement is transpiled.
func (st *State) startBody(s *statement, ft *ast.FuncType) {
	s.bodyDepth = st.BraceDepth
	s.bodyStart = len(st.Lines)
	st.math.endBlocks(s.brace)
	st.math.declareParams(ft.Params, s.bodyDepth)
	st.math.addFunc(ft, s.bodyDepth)
	for i, ln := range s.code {
		if b := s.body[i]; b != nil {
			st.Lines = append(st.Lines, b.code)
			st.SourceLines = append(st.SourceLines, b.src)
			continue
		}
		st.AddLine(ln)
		st.SourceLines[len(st.SourceLines)-1].Src = s.src[i]
	}
}

// bodyEnd returns the offset in the given line of the brace that closes the
// function body of the given depth, or -1 if none. Outside of math mode,
// in which a line can be a command, it is only at the start of a line.
func (st *State) bodyEnd(ln string, bodyDepth int) int {
	depth := st.BraceDepth
	for i, t := range TokensFromString(ln) {
		if i > 0 && !st.MathMode {
			break
		}
		switch t.Tok {
		case token.LBRACE:
			depth++
		case token.RBRACE:
			depth--
			if depth < bodyDepth {
				return int(t.Pos) - 1
			}
		}
	}
	return -1
}

// endBody ends the function body of the given statement, moving its
// transpiled lines from the lines to the statement.
func (st *State) endBody(s *statement) {
	for i := s.bodyStart + len(s.src); i < len(st.Lines); i++ {
		s.add(st.SourceLines[i].Src, "")
		s.body[len(s.body)-1] = &bodyLine{code: st.Lines[i], src: st.SourceLines[i]}
	}
	st.Lines, st.SourceLines = st.Lines[:s.bodyStart], st.SourceLines[:s.bodyStart]
	s.bodyDepth = 0
}

// endStatement ends the innermost open statement, which is not complete:
// one without an open function body is transpiled as it is.
func (st *State) endStatement() {
	s := st.openStatement()
	st.statements = st.statements[:len(st.statements)-1]
	if s.bodyDepth == 0 {
		st.transpileStatement(s)
	}
}

// endStatements ends all of the open statements (see [State.endStatement]).
func (st *State) endStatements() {
	for len(st.statements) > 0 {
		st.endStatement()
	}
}

// transpileStatement transpiles the given statement and adds its Go code to
// the lines, with that of each of its source lines on one line.
func (st *State) transpileStatement(s *statement) {
	// a top-level declaration is a chunk (not one in a function)
	hasDecl := st.DeclDepth > 0 && st.declBrace == 0 && st.declParen == 0
	code := strings.Join(s.code, "\n")
	st.curSrc = code
	st.lastCols = nil
	st.ParenDepth, st.BraceDepth, st.BrackDepth = s.paren, s.brace, s.brack
	line, start := st.lineNumber(), len(st.Lines)
	hasBody := slices.ContainsFunc(s.body, func(b *bodyLine) bool { return b != nil })
	mathMode := st.MathMode
	st.MathMode = s.mathMode
	switch {
	case len(s.src) == 1:
		tl := st.TranspileLine(code)
		st.fixDepths(code, line, s.paren, s.brace, s.brack)
		st.AddLine(tl)
		st.SourceLines[len(st.SourceLines)-1].Cols = st.lastCols
	case s.math:
		toks := st.transpileDepths(code)
		st.fixDepths(code, line, s.paren, s.brace, s.brack)
		st.addTokenLines(toks, s.code)
	default:
		tl := st.TranspileLine(code)
		st.fixDepths(code, line, s.paren, s.brace, s.brack)
		st.addLines(tl, s.src)
	}
	if hasBody { // in which math mode can end or start
		st.MathMode = mathMode
	}
	for i, b := range s.body {
		at := start + i
		st.SourceLines[at].Src = s.src[i]
		if b == nil {
			continue
		}
		if s.code[i] == "" {
			st.Lines[at], st.SourceLines[at] = b.code, b.src
			continue
		}
		// a line with the ends of the body and of the statement
		st.SourceLines[at].Cols = append(append(slices.Clone(b.src.Cols), 0), st.SourceLines[at].Cols...)
		st.Lines[at] = b.code + " " + st.Lines[at]
	}
	if st.BraceDepth == 0 && st.BrackDepth == 0 && st.ParenDepth == 1 && st.lastCommand != "" {
		st.lastCommand = ""
		st.Lines[len(st.Lines)-1] += ")"
		st.ParenDepth--
	}
	if hasDecl && st.DeclDepth == 0 { // break at decl
		st.AddChunk()
	}
}

// addTokenLines adds the code of the given transpiled tokens of the given
// source lines, with the code of each source line on its own line.
func (st *State) addTokenLines(toks Tokens, lns []string) {
	code := strings.Join(lns, "\n")
	starts := make([]int, len(lns)) // offsets of the lines in the source
	for i := 1; i < len(lns); i++ {
		starts[i] = starts[i-1] + len(lns[i-1]) + 1
	}
	lineOf := func(pos token.Pos) int {
		i, ok := slices.BinarySearch(starts, int(pos)-1)
		if !ok {
			i--
		}
		return i
	}
	// The line of each token: that of its source, or for a closing token
	// or a method name that is added, that of the token before it, as a newline
	// before it would end the statement. No token is on a line after the ones after it.
	at := make([]int, len(toks))
	prev := 0 // the line where the previous token ends
	for i, t := range toks {
		at[i] = prev
		if t.Pos != 0 && !(t.added && (t.isCloser() || i > 0 && toks[i-1].Tok == token.PERIOD && !strings.HasPrefix(code[t.Pos-1:], t.Str))) {
			at[i] = lineOf(t.Pos)
			if t.Tok == token.LPAREN && !t.added && strings.TrimSpace(code[starts[at[i]]:t.Pos-1]) != "" {
				at[i] = prev // as in x.\nf()
			}
		}
		prev = at[i]
		if t.Tok == token.STRING {
			prev += strings.Count(t.Str, "\n")
		}
	}
	for i := len(toks) - 2; i >= 0; i-- {
		if toks[i].Tok != token.COMMENT {
			at[i] = min(at[i], at[i+1])
		}
	}
	lines := make([]Tokens, len(lns))
	for i, t := range toks {
		lines[at[i]] = append(lines[at[i]], t)
	}
	tail := []string{} // the rest of a raw string over lines
	for i, lt := range lines {
		code, cols := lt.CodeMap()
		for j, c := range cols {
			if c != 0 {
				cols[j] = token.Pos(max(int(c)-starts[i], 0))
			}
		}
		if len(tail) > 0 {
			if len(tail) == 1 && code != "" {
				code = tail[0] + " " + code
			} else {
				code = tail[0] + code
			}
			tail = tail[1:]
			cols = nil
		}
		if parts := strings.Split(code, "\n"); len(parts) > 1 {
			code, tail, cols = parts[0], parts[1:], nil
		}
		st.AddLine(code)
		st.SourceLines[len(st.SourceLines)-1] = SourceLine{Src: lns[i], Cols: cols}
	}
}

// isCloser returns whether the token closes or separates expressions, so
// that it cannot be on a line after the expression before it.
func (tk *Token) isCloser() bool {
	switch tk.Tok {
	case token.RPAREN, token.RBRACK, token.RBRACE, token.COMMA, token.ELLIPSIS, token.SEMICOLON:
		return true
	}
	return false
}

// mathContinues returns whether the statement of the given tokens (of
// [mathTokens]) continues on the next line: it has an open bracket that is
// not that of a block of statements, or ends in an operator or comma.
func mathContinues(toks Tokens) bool {
	if len(toks) == 0 {
		return false
	}
	isBlock := false
	switch t0 := toks[0].Tok; t0 {
	case token.RBRACE: // } else {
		return mathContinues(toks[1:])
	case token.ELSE:
		return mathContinues(toks[1:])
	case token.CASE, token.DEFAULT:
		if i := topLevelIndex(toks, 0, token.COLON); i > 0 {
			return mathContinues(toks[i+1:])
		}
	case token.IDENT: // label
		if len(toks) > 1 && toks[1].Tok == token.COLON {
			return mathContinues(toks[2:])
		}
	case token.LBRACE, token.FOR, token.IF, token.SWITCH, token.SELECT:
		isBlock = true
	case token.FUNC:
		isBlock = isFuncDecl(toks)
	}
	var open []int
	for i, t := range toks {
		switch t.Tok {
		case token.LPAREN, token.LBRACK, token.LBRACE:
			open = append(open, i)
		case token.RPAREN, token.RBRACK, token.RBRACE:
			if len(open) > 0 {
				open = open[:len(open)-1]
			}
		}
	}
	if len(open) == 0 {
		lt := toks[len(toks)-1]
		return continues(toks) || (lt.Tok == token.ILLEGAL && lt.Str == "@")
	}
	if !isBlock || toks[open[0]].Tok != token.LBRACE || isTypeBrace(toks, open[0]) {
		return true
	}
	return mathContinues(toks[open[0]+1:])
}

// isTypeBrace returns whether the { at the given index of the header of a
// statement is of a type or a composite literal, as in range []string{,
// or of a function literal, and not of the block of the statement.
func isTypeBrace(toks Tokens, i int) bool {
	if i == 0 {
		return false
	}
	switch toks[i-1].Tok {
	case token.STRUCT, token.INTERFACE:
		return true
	}
	if _, ft := funcHeader(toks[:i+1]); ft != nil && toks[0].Tok != token.FUNC {
		return true
	}
	if toks[0].Tok == token.FUNC { // func f() []string {
		return false
	}
	j := i - 1
	for j > 0 && (toks[j].Tok == token.IDENT || toks[j].Tok == token.PERIOD || toks[j].Tok == token.MUL) {
		j--
	}
	// a type name directly after a ] is an element type
	return j < i-1 && toks[j].Tok == token.RBRACK && toks[j+1].Tok != token.PERIOD &&
		(toks[j+1].Tok == token.IDENT || toks[i-1].Tok == token.IDENT && isTypePrefix(toks, j))
}

// isTypePrefix returns whether the ] at the given index closes the [ of a
// slice, array or map type, as opposed to an index expression.
func isTypePrefix(toks Tokens, j int) bool {
	depth := 0
	for i := j; i >= 0; i-- {
		switch toks[i].Tok {
		case token.RBRACK:
			depth++
		case token.LBRACK:
			depth--
			if depth > 0 {
				continue
			}
			if i == 0 {
				return true
			}
			switch toks[i-1].Tok {
			case token.IDENT, token.RPAREN, token.RBRACK:
				return false
			}
			return true
		}
	}
	return false
}

// isFuncDecl returns whether the given tokens start with a function or
// method declaration, as opposed to a function literal.
func isFuncDecl(toks Tokens) bool {
	if len(toks) < 2 || toks[0].Tok != token.FUNC {
		return false
	}
	if toks[1].Tok == token.IDENT {
		return true
	}
	if toks[1].Tok != token.LPAREN {
		return false
	}
	rp := toks[1:].RightMatching()
	return rp > 0 && rp+3 < len(toks) && toks[rp+2].Tok == token.IDENT && toks[rp+3].Tok == token.LPAREN
}

// funcBodyType returns the type of the function literal whose body starts at
// the end of the given tokens of a statement, or nil if none.
func funcBodyType(toks Tokens) *ast.FuncType {
	i, ft := funcHeader(toks)
	if ft == nil || isFuncDecl(toks[i:]) {
		return nil
	}
	return ft
}

// funcHeader returns the index of the func token, and the type, of the
// function whose body starts at the { that is the last of the given tokens,
// or nil if it is of something else.
func funcHeader(toks Tokens) (int, *ast.FuncType) {
	n := len(toks) - 1
	if n < 3 || toks[n].Tok != token.LBRACE {
		return 0, nil
	}
	for i := range n {
		if toks[i].Tok != token.FUNC || (i > 0 && toks[i-1].Tok == token.RBRACK) { // []func(){ is a list
			continue
		}
		// not if the { is of something in the body or the args of the function
		if paren, brace, brack := toks[i:n].BracketDepths(); paren != 0 || brace != 0 || brack != 0 {
			continue
		}
		if ft, _ := parseFuncHeader(toks[i:n]); ft != nil {
			return i, ft
		}
	}
	return 0, nil
}
