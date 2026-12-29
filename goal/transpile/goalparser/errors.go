// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package goalparser

import (
	"go/ast"
	"go/token"
	"strings"
)

// The Go parser continues after an error, to report all of them, with a
// syntax tree that is only good for that. Here, an error ends the
// innermost statement that it is in, which becomes a [BadStmt], and the code
// after it is parsed as usual, so that it can be transpiled.

// setPrevEnd records the end of the current token, before the next one.
func (p *parser) setPrevEnd() {
	if p.pos.IsValid() {
		p.prevEnd = p.end()
	}
}

// stmtError returns the error with the given message at the given position.
func (p *parser) stmtError(pos token.Pos, msg string) *SyntaxError {
	ends := []string{", found newline", ", found 'EOF'", ", found ##"}
	if p.inline {
		ends = append(ends, ", found #")
	}
	for _, end := range ends {
		if m, ok := strings.CutSuffix(msg, end); ok {
			msg = m + " at the end of the line"
		}
	}
	atEnd := p.tok == token.EOF || p.tok == token.SEMICOLON && p.lit == "\n" && p.restIsBlank()
	if pos == p.pos && (p.tok == token.EOF || p.isModeLine() || p.inline && p.isHash()) {
		pos = p.prevEnd
	}
	return &SyntaxError{Pos: pos, Msg: msg, Go: !p.inMath(), AtEnd: atEnd}
}

// goError is [parser.error] for an error that Go does not have a good one for.
func (p *parser) goError(pos token.Pos, msg string) {
	err := p.stmtError(pos, msg)
	err.Go = false
	panic(err)
}

// restIsBlank returns whether there is nothing but comments after the
// current token.
func (p *parser) restIsBlank() bool {
	sc := p.scanner
	for {
		if _, tok, _ := sc.Scan(); tok != token.COMMENT {
			return tok == token.EOF
		}
	}
}

// tryStmt returns the statement that the given function parses, or a [BadStmt]
// if it has an error.
func (p *parser) tryStmt(parse func() ast.Stmt) ast.Stmt {
	start, math := p.pos, p.inMath()
	err := p.bad[start]
	if err == nil {
		save := *p
		var st ast.Stmt
		st, err = p.catch(start, parse)
		if err == nil {
			if p.tok == token.EOF && !p.complete(st) {
				p.setIncomplete(start)
			}
			return st
		}
		*p = save
		p.bad[start] = err
	}
	if err.AtEnd {
		p.setIncomplete(start)
	}
	bad := p.parseBad(err)
	mark(p, bad, math)
	return bad
}

// setIncomplete records that the statement at the given position is not
// complete at the end of the source.
func (p *parser) setIncomplete(pos token.Pos) {
	if f := p.goal; f.Incomplete == 0 || pos < f.Incomplete {
		f.Incomplete = pos
	}
}

// complete returns whether the given last statement of the source has the
// closing brace of its block, if it has one.
func (p *parser) complete(st ast.Stmt) bool {
	var b *ast.BlockStmt
	switch x := st.(type) {
	case *ast.BlockStmt:
		b = x
	case *ast.IfStmt:
		b = x.Body
		if x.Else != nil {
			return p.complete(x.Else)
		}
	case *ast.ForStmt:
		b = x.Body
	case *ast.RangeStmt:
		b = x.Body
	case *ast.SwitchStmt:
		b = x.Body
	case *ast.TypeSwitchStmt:
		b = x.Body
	case *ast.SelectStmt:
		b = x.Body
	case *ast.LabeledStmt:
		return p.complete(x.Stmt)
	case *CommandDef:
		b = x.Body
	case *ast.DeclStmt:
		if fd, ok := x.Decl.(*ast.FuncDecl); ok {
			b = fd.Body
		}
	}
	return b == nil || b.Rbrace.IsValid()
}

// catch returns the statement that the given function parses, or its error,
// which can be one of the scanner.
func (p *parser) catch(start token.Pos, parse func() ast.Stmt) (st ast.Stmt, err *SyntaxError) {
	defer func() {
		switch e := recover().(type) {
		case nil:
		case *SyntaxError:
			err = e
			if se := p.scanError(start, e.Pos+1); se != nil {
				err = se
			}
		default:
			panic(e)
		}
	}()
	st = parse()
	return st, p.scanError(start, p.prevEnd)
}

// scanError returns the first error of the scanner between the given
// positions, or nil if none.
func (p *parser) scanError(start, end token.Pos) *SyntaxError {
	for _, e := range p.scanner.errs {
		if pos := p.scanner.pos(e.offset); pos >= start && pos < end {
			isOpen := strings.HasPrefix(e.msg, "raw string") || strings.HasPrefix(e.msg, "comment")
			return &SyntaxError{Pos: pos, Msg: e.msg, Go: !p.inMath(), AtEnd: isOpen}
		}
	}
	return nil
}

// parseBad parses the current statement, which has the given error: the
// lines of it up to the one with the error, or up to the end of its
// brackets if they are closed. The lines of a block in it are parsed as
// usual.
func (p *parser) parseBad(err *SyntaxError) *BadStmt {
	bad := &BadStmt{From: p.pos, Err: err}
	src := p.scanner.src
	offset := func(pos token.Pos) int { return p.scanner.offset(pos) }
	errLine := p.lineFor(err.Pos)
	firstLine := lineEnd(src, offset(p.pos)) // the end of it, where it ends if it has unclosed brackets
	keyword := p.tok.IsKeyword()

	type bracket struct {
		tok    token.Token
		pos    token.Pos
		isFunc bool // whether there is a func before the current token in it
	}
	stack := []bracket{{}}
	top := func() *bracket { return &stack[len(stack)-1] }

	sc := goalScanner{file: p.file, src: src}
	sc.move(offset(p.pos), false)
	prevLine, prevEnd := p.lineFor(p.pos), offset(p.pos)
	end := -1
	stop := func(at int) { end = at }
	for end < 0 {
		pos, tok, lit := sc.Scan()
		if tok == token.COMMENT || tok == token.SEMICOLON && lit == "\n" {
			continue
		}
		at := offset(pos)
		line := p.lineFor(pos)
		if tok == token.EOF || line > prevLine {
			switch {
			case len(stack) == 1 && (prevLine >= errLine || tok == token.EOF):
				stop(lineEnd(src, prevEnd))
				continue
			case tok == token.EOF || len(stack) > 1 && startsLine(tok, lit, src[at:]):
				if b := top(); tok != token.EOF && err.Pos >= pos && b.tok != token.LBRACE && !err.Go {
					// at the bracket, not at the next statement
					closer := map[token.Token]string{token.LPAREN: ")", token.LBRACK: "]"}[b.tok]
					*err = SyntaxError{Pos: b.pos, Msg: "missing closing " + closer}
				}
				stop(firstLine)
				continue
			case tok == token.ILLEGAL && (lit == "##" || lit == "#!"):
				stop(lineEnd(src, prevEnd))
				continue
			}
		}
		prevLine, prevEnd = line, offset(sc.End())
		if tok == token.STRING {
			prevLine = p.lineFor(sc.End())
		}
		switch tok {
		case token.FUNC:
			top().isFunc = true
		case token.COMMA:
			top().isFunc = false
		case token.LPAREN, token.LBRACK:
			stack = append(stack, bracket{tok: tok, pos: pos})
		case token.LBRACE:
			if endsLine([]byte(strings.TrimLeft(string(src[at+1:]), " \t\r"))) && (top().isFunc || keyword && len(stack) == 1) {
				block := &ast.BlockStmt{Lbrace: pos}
				hash := p.hash
				p.scanner.move(at+1, false)
				p.next()
				block.List = p.parseStmts(true)
				bad.Blocks = append(bad.Blocks, block)
				p.hash = hash
				if p.tok == token.EOF {
					bad.To = p.pos
					return bad
				}
				block.Rbrace = p.pos
				top().isFunc = false
				at = offset(p.pos)
				firstLine = lineEnd(src, at)
				prevLine, prevEnd = p.lineFor(p.pos), at+1
				errLine = max(errLine, prevLine)
				sc.move(at+1, false)
				continue
			}
			stack = append(stack, bracket{tok: tok, pos: pos})
		case token.RPAREN, token.RBRACK:
			if len(stack) > 1 && top().tok != token.LBRACE {
				stack = stack[:len(stack)-1]
			}
		case token.RBRACE:
			for len(stack) > 1 && top().tok != token.LBRACE {
				stack = stack[:len(stack)-1]
			}
			if len(stack) == 1 && at > offset(bad.From) { // that of the block around it
				p.scanner.move(at, false)
				p.next()
				bad.To = p.scanner.pos(at)
				return bad
			}
			if len(stack) > 1 {
				stack = stack[:len(stack)-1]
			}
		}
	}
	bad.To = p.scanner.pos(end)
	p.moveAfter(end)
	return bad
}

// startsLine returns whether the given first token of a line starts a
// statement, which cannot be in brackets that are not a block, or in an
// expression, or ends the block that it is in.
func startsLine(tok token.Token, lit string, src []byte) bool {
	switch tok {
	case token.RBRACE:
		return false
	case token.ILLEGAL:
		return lit == "##" || lit == "#!"
	case token.IDENT: // x := or a, b =
		var sc goalScanner
		sc.file = token.NewFileSet().AddFile("", 1, len(src))
		sc.src = src
		sc.move(0, false)
		for {
			switch _, t, _ := sc.Scan(); t {
			case token.IDENT, token.PERIOD, token.COMMA:
			case token.DEFINE, token.ASSIGN:
				return true
			default:
				return false
			}
		}
	}
	return stmtStart[tok] || tok == token.PACKAGE || tok == token.IMPORT || tok == token.CASE || tok == token.DEFAULT
}
