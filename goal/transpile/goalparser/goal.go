// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package goalparser parses Goal source code: Go, shell commands and math
// mode. It is the parser of the Go standard library (parser.go), with
// the syntax that Goal adds. See DESIGN.md for how it works.
package goalparser

import (
	"go/ast"
	"go/token"
	"strings"
)

// mode is the parsing mode of the Go parser.
type mode uint

const (
	parseComments mode = 1 << iota
	traceMode
)

// LineKind is what a line of code outside of math mode is.
type LineKind int

const (
	// GoCode is a line that starts a Go statement.
	GoCode LineKind = iota

	// Shell is a line that is a command.
	Shell

	// GoBraces is a line of Go code in braces, as in {go build()}.
	GoBraces

	// DefineCommand is a line that starts the definition of a command, as in
	// command name {.
	DefineCommand
)

// Config has what the parser needs to know about the source.
type Config struct {

	// Math is whether the source starts in math mode.
	Math bool

	// Start is the offset in the source of the code to parse, up to its end.
	Start int

	// Line returns what the given line outside of math mode is, which is the
	// first of a statement, and has more lines if a raw string in it has.
	// It also returns the length of it without a comment at its end, which is
	// where a command ends. It is the only place where it is decided whether
	// a line is a command.
	Line func(line string) (LineKind, int)

	// MathCommand returns whether the given line of math mode, which is the
	// first of a statement, is a command.
	MathCommand func(line string) bool
}

// File is the syntax tree of Goal source code.
type File struct {

	// Src is the source, whose first byte is at position 1.
	Src string

	// Stmts are the statements, including the declarations.
	Stmts []ast.Stmt

	// EndMath is whether the source ends in math mode.
	EndMath bool

	// Incomplete is the position of the first statement that is not complete
	// at the end of the source, or 0 if none.
	Incomplete token.Pos

	// math has the statements and clauses that are in math mode, at least
	// up to the block that they have.
	math map[ast.Node]bool

	// indexes has the expressions with several indexes in Go code, which are
	// those of a tensor, or the type args of a generic function.
	indexes map[ast.Expr]bool

	// removed are the parts of the source that only set the mode, as # and ##,
	// at offsets in it, in order.
	removed [][2]int
}

// IsMath returns whether the given statement or clause is in math mode.
func (f *File) IsMath(n ast.Node) bool { return f.math[n] }

// IsIndex returns whether the given expression in Go code has several indexes,
// and is not a type.
func (f *File) IsIndex(ex ast.Expr) bool { return f.indexes[ex] }

// Removed returns the parts of the source that only set the mode, such as #
// and ##, as start and end offsets, in order.
func (f *File) Removed() [][2]int { return f.removed }

// goalState is the state of the parser for the syntax of Goal.
type goalState struct {
	conf Config
	goal *File

	// region is whether the code is between ## lines.
	region bool

	// hash is whether the statement started with a #, which makes the rest
	// of it math, except for the lines of the blocks in it.
	hash bool

	// inline is whether the code is in a #a * b# expression.
	inline bool

	// afterCase is whether the last token is the : of a case.
	afterCase bool

	// prevEnd is the end of the token before the current one.
	prevEnd token.Pos

	// removed is the current value of [File.removed].
	removed [][2]int

	// bad has the errors of the statements that have one, by position, which
	// are not parsed again if the statement around them has one too.
	bad map[token.Pos]*SyntaxError
}

// Parse parses the given source code. It has no error: a statement that has
// one is a [BadStmt].
func Parse(src string, conf Config) *File {
	f := &File{Src: src, math: map[ast.Node]bool{}, indexes: map[ast.Expr]bool{}}
	p := &parser{}
	p.conf, p.goal, p.region = conf, f, conf.Math
	p.bad = map[token.Pos]*SyntaxError{}
	p.scanner.start = conf.Start
	p.init(token.NewFileSet().AddFile("", 1, len(src)), []byte(src), 0)
	f.Stmts = p.parseStmts(false)
	for _, e := range p.scanner.errs {
		if strings.HasPrefix(e.msg, "comment not") {
			p.setIncomplete(p.scanner.pos(e.offset))
		}
	}
	f.EndMath = p.region
	f.removed = p.removed
	return f
}

// parseStmts parses the statements up to the end of the source, or of
// the block. It takes any that are not in the right place, as the source can
// be only a part of the code, such as a line, or have errors before it.
func (p *parser) parseStmts(inBlock bool) (list []ast.Stmt) {
	for {
		list = append(list, p.parseStmtList()...)
		switch p.tok {
		case token.EOF:
			return
		case token.CASE, token.DEFAULT:
			list = append(list, p.tryStmt(func() ast.Stmt { return p.parseCaseClause() }))
		default: // }
			if inBlock {
				return
			}
			list = append(list, &StrayToken{From: p.pos, To: p.end()})
			p.next()
			if p.tok == token.ELSE {
				list = append(list, &StrayToken{From: p.pos, To: p.end()})
				p.next()
				if p.tok == token.IF || p.tok == token.LBRACE {
					list = append(list, p.tryStmt(p.parseStmt))
				}
			}
			if p.tok == token.SEMICOLON {
				p.next()
			}
		}
	}
}

////////  Modes

// inMath returns whether the current code is in math mode.
func (p *parser) inMath() bool { return p.region || p.hash || p.inline }

// atLineStart returns whether the current token is the first of its line.
func (p *parser) atLineStart() bool {
	return firstOnLine(p.scanner.src, p.scanner.offset(p.pos))
}

// isHash returns whether the current token is a #.
func (p *parser) isHash() bool { return p.tok == token.ILLEGAL && p.lit == "#" }

// isModeLine returns whether the current token is a ## or #! line, which ends
// any statement.
func (p *parser) isModeLine() bool {
	return p.tok == token.ILLEGAL && (p.lit == "##" || p.lit == "#!")
}

// skipHash returns whether the current token is a # that has no effect,
// as the code is in math mode, and removes it from the source. One at the
// start of a line is that of a statement, after one that starts with a #.
func (p *parser) skipHash() bool {
	if !p.isHash() || p.inline || !(p.region || p.hash && !p.atLineStart()) {
		return false
	}
	p.removeTo(p.scanner.offset(p.end()))
	return true
}

// removeTo removes the source from the current token to the given offset,
// and the spaces after it, or if there is nothing after it, those before it.
func (p *parser) removeTo(end int) {
	src := p.scanner.src
	start := p.scanner.offset(p.pos)
	for end < len(src) && (src[end] == ' ' || src[end] == '\t') {
		end++
	}
	if end == len(src) || src[end] == '\n' {
		for start > 0 && (src[start-1] == ' ' || src[start-1] == '\t') {
			start--
		}
	}
	if n := len(p.removed); n > 0 && start < p.removed[n-1][1] {
		start = p.removed[n-1][1]
	}
	p.removed = append(p.removed[:len(p.removed):len(p.removed)], [2]int{start, max(start, end)})
}

// startStmt processes what is before the first statement of a line: a ##
// line, or a # that starts a statement of math mode. It returns true.
func (p *parser) startStmt() bool {
	for p.tok != token.EOF && p.atLineStart() {
		p.hash = false
		switch {
		case p.isModeLine():
			p.modeLine()
			continue
		case p.isHash(): // not in a ## region: see skipHash
			p.removeTo(p.scanner.offset(p.end()))
			p.hash = true
			p.next()
		}
		break
	}
	return true
}

// modeLine processes a ## line, which starts or ends math mode, or a #! line.
// Any code after a ## that starts it is in math mode, and that after one
// that ends it is ignored.
func (p *parser) modeLine() {
	start := p.scanner.offset(p.pos)
	if p.lit == "##" && !p.region {
		p.removeTo(start + 2)
		p.region = true
		p.next()
		return
	}
	end := lineEnd(p.scanner.src, start)
	if p.lit == "##" {
		p.region = false
		if i := strings.Index(string(p.scanner.src[start:end]), "//"); i > 0 {
			end = start + i
		}
	}
	p.removeTo(end)
	p.scanner.move(end, false)
	p.next()
}

////////  Statements

// mark records that the given statement or clause is in math mode, if it is.
func mark[T ast.Node](p *parser, n T, math bool) T {
	if math {
		p.goal.math[n] = true
	}
	return n
}

// parseGoalStmt parses a statement, in the mode that it is in. This is
// where it is decided whether it is Go or a command.
func (p *parser) parseGoalStmt() ast.Stmt {
	math := p.inMath()
	first := p.atLineStart() || p.hash || p.afterCase && math
	p.afterCase = false
	if first && math {
		if st := p.parseMathCommand(); st != nil {
			return st
		}
	}
	if first && !math {
		if st := p.parseLine(); st != nil {
			return st
		}
	}
	return mark(p, p.tryStmt(p.parseDeclOrStmt), math)
}

// parseLabeled parses the statement after a label.
func (p *parser) parseLabeled() ast.Stmt {
	p.startStmt()
	if p.tok == token.EOF {
		return &ast.EmptyStmt{Semicolon: p.prevEnd, Implicit: true}
	}
	return p.parseGoalStmt()
}

// parseDeclOrStmt parses a statement or a declaration, which can be anywhere.
func (p *parser) parseDeclOrStmt() ast.Stmt {
	switch p.tok {
	case token.PACKAGE:
		st := &PackageClause{Package: p.pos}
		p.next()
		st.Name = p.parseIdent()
		p.expectSemi()
		return st
	case token.IMPORT:
		return &ast.DeclStmt{Decl: p.parseDecl(nil)}
	case token.FUNC:
		if p.isFuncDecl() {
			return &ast.DeclStmt{Decl: p.parseDecl(nil)}
		}
	case token.ILLEGAL:
		if p.lit == "$" || p.lit == "#" {
			st, _ := p.parseSimpleStmt(basic)
			p.expectSemi()
			return st
		}
	}
	return p.parseStmt()
}

// isFuncDecl returns whether the current func token is that of a function
// or method declaration, and not of a function literal or type: one that
// has a name.
func (p *parser) isFuncDecl() bool {
	sc := p.scanner
	next := func() token.Token {
		for {
			if _, tok, _ := sc.Scan(); tok != token.COMMENT {
				return tok
			}
		}
	}
	tok := next()
	if tok == token.IDENT {
		return true
	}
	if tok != token.LPAREN {
		return false
	}
	for depth := 1; depth > 0; {
		switch next() {
		case token.LPAREN:
			depth++
		case token.RPAREN:
			depth--
		case token.EOF:
			return false
		}
	}
	if next() != token.IDENT { // a result type otherwise, as in func(x int) T {
		return false
	}
	tok = next()
	return tok == token.LPAREN || tok == token.LBRACK
}

// closeBlock parses the closing brace of a block. A block can be not complete
// at the end of the source.
func (p *parser) closeBlock() token.Pos {
	if p.tok == token.EOF {
		return token.NoPos
	}
	return p.expect2(token.RBRACE)
}

// parseLine parses a line outside of math mode that is a command, or another
// one that is not that of a Go statement, returning nil if it is that.
func (p *parser) parseLine() ast.Stmt {
	start := p.scanner.offset(p.pos)
	src := p.scanner.src
	end := lineEnd(src, start)
	for end < len(src) && openRawString(string(src[start:end])) {
		end = lineEnd(src, end+1)
	}
	line := string(src[start:end])
	kind, n := p.conf.Line(line)
	switch kind {
	case Shell:
		if end == len(src) && openRawString(line) {
			p.setIncomplete(p.pos)
		}
		st := &ShellStmt{From: p.pos, To: p.scanner.pos(start + n), Text: line[:n]}
		p.moveAfter(start + n)
		return st
	case GoBraces:
		return p.tryStmt(func() ast.Stmt {
			st := &GoLine{Lbrace: p.pos}
			p.next()
			for p.tok != token.RBRACE {
				st.List = append(st.List, p.parseDeclOrStmt())
			}
			st.Rbrace = p.expect(token.RBRACE)
			p.expectSemi()
			return st
		})
	case DefineCommand:
		st := &CommandDef{Command: p.pos}
		name, _, _ := strings.Cut(line[len("command"):], "{")
		st.Name = strings.TrimSpace(name)
		st.NamePos = p.scanner.pos(start + len("command") + strings.Index(name, st.Name))
		p.scanner.move(start+len("command")+len(name), false)
		p.next()
		st.Body = p.parseBlockStmt()
		p.expectSemi()
		return st
	}
	return nil
}

// moveAfter moves to the given offset, which is the end of a statement
// that is not parsed as Go tokens, and to the next one after it.
func (p *parser) moveAfter(offset int) {
	p.scanner.move(offset, true)
	p.next()
	if p.tok == token.SEMICOLON {
		p.next()
	}
}

// parseMathCommand parses a line of math mode that is a command, returning nil
// if it is not one.
func (p *parser) parseMathCommand() ast.Stmt {
	if p.tok != token.IDENT {
		return nil
	}
	start := p.scanner.offset(p.pos)
	line := string(p.scanner.src[start:lineEnd(p.scanner.src, start)])
	if i := strings.Index(line, " //"); i >= 0 {
		line = line[:i]
	}
	line = strings.TrimRight(line, " \t\r")
	n := len(line)
	line = strings.TrimRight(strings.TrimSuffix(line, "#"), " \t")
	if !p.conf.MathCommand(line) {
		return nil
	}
	st := &MathCommand{From: p.pos, To: p.scanner.pos(start + len(line)), Text: line}
	if len(line) < n {
		p.pos = st.To
		p.removeTo(start + n)
	}
	p.moveAfter(start + n)
	return mark(p, ast.Stmt(st), true)
}

////////  Expressions

// parseGoalOperand parses an operand that only Goal has, returning nil if it
// is not one.
func (p *parser) parseGoalOperand() ast.Expr {
	switch {
	case p.tok == token.LBRACK && p.inMath():
		return p.parseArrayOrType()
	case p.tok == token.ILLEGAL && !p.inMath() && p.lit == "$":
		return p.parseShellExpr()
	case p.isHash() && !p.inMath():
		return p.parseMathExpr()
	}
	return nil
}

// parseShellExpr parses a command in Go code, as in $ls -l$, which is on
// one line.
func (p *parser) parseShellExpr() ast.Expr {
	x := &ShellExpr{Dollar: p.pos}
	src := p.scanner.src
	start := p.scanner.offset(p.pos) + 1
	end := lineEnd(src, start)
	for end < len(src) && openRawString(string(src[start:end])) {
		end = lineEnd(src, end+1)
	}
	sc := goalScanner{file: p.file, src: src[:end]}
	sc.move(start, false)
	for {
		pos, tok, lit := sc.Scan()
		if tok == token.EOF {
			p.goError(x.Dollar, "missing the closing $ of the command")
		}
		if tok == token.ILLEGAL && lit == "$" {
			x.Dollar2 = pos
			break
		}
	}
	at := p.scanner.offset(x.Dollar2)
	x.Text = string(src[start:at])
	p.scanner.move(at+1, true)
	p.next()
	return x
}

// parseMathExpr parses math in Go code, as in #a * b#, which is an expression
// or a list of them.
func (p *parser) parseMathExpr() ast.Expr {
	x := &MathExpr{Hash: p.pos}
	p.inline = true
	p.next()
	p.exprLev++
	x.List = p.parseList(true)
	p.exprLev--
	if !p.isHash() {
		p.error(p.pos, "missing the closing # of the math expression")
	}
	x.Hash2 = p.pos
	p.inline = false
	p.next()
	return x
}

// parseArrayOrType parses an array literal of math mode, as in [1, 2], or a
// Go array or slice type, as in []int and [2]int.
func (p *parser) parseArrayOrType() ast.Expr {
	lbrack := p.expect(token.LBRACK)
	if p.tok == token.RBRACK || p.tok == token.ELLIPSIS {
		return p.parseArrayType(lbrack, nil)
	}
	p.exprLev++
	elts := p.parseArrayElems()
	p.exprLev--
	rbrack := p.expect(token.RBRACK)
	if len(elts) == 1 {
		switch p.tok {
		case token.IDENT, token.MAP, token.STRUCT, token.INTERFACE, token.CHAN, token.FUNC:
			return &ast.ArrayType{Lbrack: lbrack, Len: elts[0], Elt: p.parseType()}
		case token.MUL, token.LBRACK, token.LPAREN, token.ARROW: // [2]*int{}, but not [2] * x
			if elt := p.tryLiteralType(); elt != nil {
				return &ast.ArrayType{Lbrack: lbrack, Len: elts[0], Elt: elt}
			}
		}
	}
	return &ArrayLit{Lbrack: lbrack, Elts: elts, Rbrack: rbrack}
}

// tryLiteralType returns the type at the current token if it is that of a
// composite literal, with a { after it, and otherwise nil, at the same token.
func (p *parser) tryLiteralType() (typ ast.Expr) {
	if p.exprLev < 0 { // the { is that of the block
		return nil
	}
	save := *p
	defer func() {
		if e := recover(); e != nil {
			if _, ok := e.(*SyntaxError); !ok {
				panic(e)
			}
			typ = nil
		}
		if typ == nil {
			*p = save
		}
	}()
	if typ = p.parseType(); p.tok != token.LBRACE {
		typ = nil
	}
	return typ
}

// parseArrayElems parses the elements of an array literal or an index
// expression, which can be over several lines, with or without a comma
// after the last one.
func (p *parser) parseArrayElems() (list []ast.Expr) {
	for {
		list = append(list, p.parseArrayElem())
		if p.tok != token.COMMA {
			break
		}
		p.next()
		if p.tok == token.RBRACK {
			break
		}
	}
	if p.tok == token.SEMICOLON && p.lit == "\n" && p.nextIsRbrack() {
		p.next()
	}
	return list
}

// nextIsRbrack returns whether the next token is a ].
func (p *parser) nextIsRbrack() bool {
	sc := p.scanner
	for {
		if _, tok, _ := sc.Scan(); tok != token.COMMENT {
			return tok == token.RBRACK
		}
	}
}

// parseArrayElem parses an element of an array literal or an index
// expression: an expression, a range of indexes (1:3), or an ellipsis.
func (p *parser) parseArrayElem() ast.Expr {
	if p.tok == token.ELLIPSIS {
		x := &ast.Ellipsis{Ellipsis: p.pos}
		p.next()
		return x
	}
	from := p.pos
	var vals [3]ast.Expr
	n := 0
	for ; ; n++ {
		if p.tok != token.COLON && p.tok != token.COMMA && p.tok != token.RBRACK || n == 0 && p.tok != token.COLON {
			vals[n] = p.parseRhs()
		}
		if p.tok != token.COLON || n == 2 {
			break
		}
		p.next()
	}
	if n == 0 {
		return vals[0]
	}
	return &RangeExpr{From: from, To: p.prevEnd, Low: vals[0], High: vals[1], Step: vals[2]}
}

// mathOp returns the current operator if it is one that only math mode
// has: @ or **, or 0 if not.
func (p *parser) mathOp() token.Token {
	if !p.inMath() {
		return 0
	}
	if p.tok == token.ILLEGAL && p.lit == "@" {
		return MatMul
	}
	if src := p.scanner.src; p.tok == token.MUL {
		if i := p.scanner.offset(p.pos) + 1; i < len(src) && src[i] == '*' {
			return Pow
		}
	}
	return 0
}

// expectOp is [parser.expect] for a binary operator, including those of
// [parser.mathOp].
func (p *parser) expectOp(op token.Token) token.Pos {
	pos := p.pos
	switch op {
	case Pow:
		p.next()
		p.next()
		return pos
	case MatMul:
		p.next()
		return pos
	}
	return p.expect(op)
}

// markIndex records that the given expression has several indexes.
func (p *parser) markIndex(x ast.Expr) ast.Expr {
	if _, ok := x.(*ast.IndexListExpr); ok {
		p.goal.indexes[x] = true
	}
	return x
}
