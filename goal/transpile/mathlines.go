// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"slices"
	"strings"
	"sync"

	"cogentcore.org/lab/tensor"
)

// Math mode transpiles one line at a time, except for a statement that
// continues over lines, such as a call with a function literal or a list of
// args over lines, or a composite literal: the lines of it are collected
// until it is complete, and it is then transpiled as a whole, with its Go
// code in the same lines as its source. The blocks of statements such as for
// and if are transpiled by line, as each of these lines can be parsed.

// addMathLine processes a line of code that is in math mode, or can start
// math mode, returning false if it is a line to transpile by itself.
func (st *State) addMathLine(ln string) bool {
	trim := strings.TrimSpace(ln)
	if len(st.mathLines) == 0 {
		if !st.MathMode && (!strings.HasPrefix(trim, "#") || strings.HasPrefix(trim, "#!")) {
			return false
		}
		mln := strings.TrimLeft(trim, "# ")
		if ew, _ := ExecWords(mln); isTensorfsCommand(ew, TokensFromString(mln)) {
			return false
		}
	} else if strings.HasPrefix(trim, "##") { // ends math mode
		st.endMathLines()
		return false
	}
	lns := append(slices.Clone(st.mathLines), ln)
	code := strings.Join(lns, "\n")
	if openRawString(code) || mathContinues(mathTokens(TokensFromString(code))) {
		if len(st.mathLines) == 0 {
			st.mathDepths = [3]int{st.ParenDepth, st.BraceDepth, st.BrackDepth}
		}
		st.mathLines = lns
		paren, brace, brack := TokensFromString(code).BracketDepths()
		st.ParenDepth, st.BraceDepth, st.BrackDepth = st.mathDepths[0]+paren, st.mathDepths[1]+brace, st.mathDepths[2]+brack
		return true
	}
	if len(lns) == 1 {
		return false
	}
	st.mathLines = lns
	st.endMathLines()
	return true
}

// endMathLines transpiles the collected lines of a statement in math mode,
// which is not complete if the code or math mode ends in it.
func (st *State) endMathLines() {
	lns := st.mathLines
	if len(lns) == 0 {
		return
	}
	st.mathLines = nil
	st.ParenDepth, st.BraceDepth, st.BrackDepth = st.mathDepths[0], st.mathDepths[1], st.mathDepths[2]
	code := strings.Join(lns, "\n")
	st.curSrc = code
	line := st.lineNumber()
	toks := st.transpileDepths(code)
	st.fixDepths(code, line, st.mathDepths[0], st.mathDepths[1], st.mathDepths[2])
	st.addTokenLines(toks, lns)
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

// mathTokens returns the given source tokens of math mode without the
// comments, and the # of math mode, which has no effect in math mode.
func mathTokens(toks Tokens) Tokens {
	return slices.DeleteFunc(slices.Clone(toks), func(t *Token) bool {
		return t.Tok == token.COMMENT || isHash(t)
	})
}

// isHash returns whether the given token is the # of math mode.
func isHash(t *Token) bool { return t.Tok == token.ILLEGAL && t.Str == "#" }

// cleanMath returns the given source tokens of math mode as [mathTokens],
// the code with spaces in place of the removed ones, and the comments,
// each on one line.
func cleanMath(toks Tokens, code string) (Tokens, string, Tokens) {
	mtoks := mathTokens(toks)
	if len(mtoks) == len(toks) {
		return toks, code, nil
	}
	var comments Tokens
	buf := []byte(code)
	for _, t := range toks {
		if t.Tok != token.COMMENT && !isHash(t) {
			continue
		}
		for i := int(t.Pos) - 1; i < min(int(t.Pos)-1+len(t.Str), len(buf)); i++ {
			if buf[i] != '\n' {
				buf[i] = ' '
			}
		}
		if t.Tok == token.COMMENT {
			ct := *t
			if len(mtoks) > 0 { // otherwise, only comments
				ct.Str = strings.ReplaceAll(ct.Str, "\n", " ")
			}
			comments = append(comments, &ct)
		}
	}
	return mtoks, string(buf), comments
}

// addComments returns the given transpiled tokens with the given comments of
// their source after the tokens of their lines.
func addComments(out, comments Tokens, code string) Tokens {
	for _, c := range comments {
		end := len(code)
		if i := strings.IndexByte(code[int(c.Pos)-1:], '\n'); i >= 0 {
			end = int(c.Pos) - 1 + i
		}
		at := len(out)
		for i, t := range out {
			if int(t.Pos) > end+1 && !(t.added && t.isCloser()) {
				at = i
				break
			}
		}
		out = slices.Insert(out, at, c)
	}
	return out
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
	if slices.ContainsFunc(toks[1:i], func(t *Token) bool { return t.Tok == token.FUNC }) {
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

// mathFunc is a function whose body is open.
type mathFunc struct {
	depth int

	// results are the kinds of values of its results.
	results []mathResult
}

// mathResult is the kind of value of a result of a function.
type mathResult struct {
	kind mathKind
	typ  string
}

// addFunc records a function of the given type whose body is at the given
// depth, for the values of its return statements.
func (mn *mathNames) addFunc(ft *ast.FuncType, depth int) {
	mf := mathFunc{depth: depth}
	if ft.Results != nil {
		for _, fd := range ft.Results.List {
			kind, typ := typeKind(fd.Type)
			for range max(len(fd.Names), 1) {
				mf.results = append(mf.results, mathResult{kind: kind, typ: typ})
			}
		}
	}
	mn.funcs = append(mn.funcs, mf)
}

// declareParams declares the parameters of a function of the given type
// whose body is at the given depth.
func (mn *mathNames) declareParams(fl *ast.FieldList, depth int) {
	if fl == nil {
		return
	}
	for _, fd := range fl.List {
		kind, typ := typeKind(fd.Type)
		for _, nm := range fd.Names {
			if ft, ok := fd.Type.(*ast.FuncType); ok {
				mn.declareFunc(nm.Name, depth, ft)
			} else {
				mn.declare(nm.Name, depth, kind, typ)
			}
		}
	}
}

// recordFunc records the function whose body starts at the end of the given
// line of Go code outside of math mode, if any, for the values of the return
// statements in math mode in it.
func (st *State) recordFunc(toks Tokens) {
	toks = mathTokens(toks)
	n := len(toks)
	if n < 4 || toks[n-1].Tok != token.LBRACE {
		return
	}
	for i := n - 2; i >= 0; i-- {
		if toks[i].Tok != token.FUNC {
			continue
		}
		// not if the { is of something in the body of the function
		if depths, brace, _ := toks[i : n-1].BracketDepths(); depths == 0 && brace == 0 {
			if ft, _ := parseFuncHeader(toks[i : n-1]); ft != nil {
				st.math.endBlocks(st.BraceDepth)
				if toks[i+1].Tok == token.IDENT {
					st.math.declareFunc(toks[i+1].Str, st.BraceDepth, ft)
				} else if i == 2 && toks[1].Tok == token.DEFINE {
					st.math.declareFunc(toks[0].Str, st.BraceDepth, ft)
				}
				st.math.addFunc(ft, st.BraceDepth+1)
			}
		}
		return
	}
}

// parseFuncHeader parses the given tokens of the header of a function, as Go,
// returning its type and receiver, or nil if it is not valid.
func parseFuncHeader(toks Tokens) (*ast.FuncType, *ast.FieldList) {
	src := toks.Code() + " {}"
	if isFuncDecl(toks) {
		f, err := parser.ParseFile(token.NewFileSet(), "", "package p\n"+src, parser.SkipObjectResolution)
		if err != nil || len(f.Decls) != 1 {
			return nil, nil
		}
		if fd, ok := f.Decls[0].(*ast.FuncDecl); ok {
			return fd.Type, fd.Recv
		}
		return nil, nil
	}
	ex, err := parser.ParseExpr(src)
	if err != nil {
		return nil, nil
	}
	if fl, ok := ex.(*ast.FuncLit); ok {
		return fl.Type, nil
	}
	return nil, nil
}

// mathFuncLine transpiles the first line of a function declaration in math
// mode, which is Go, as is all of a function on one line.
func (st *State) mathFuncLine(toks Tokens, depth int) Tokens {
	if toks[len(toks)-1].Tok == token.LBRACE {
		if ft, recv := parseFuncHeader(toks[:len(toks)-1]); ft != nil {
			if toks[1].Tok == token.IDENT {
				st.math.declareFunc(toks[1].Str, depth, ft)
			}
			st.math.declareParams(recv, depth+1)
			st.math.declareParams(ft.Params, depth+1)
			st.math.addFunc(ft, depth+1)
		}
	}
	if st.FuncToVar && toks[1].Tok == token.IDENT { // as in TranspileGo
		out := Tokens{toks[1], &Token{Tok: token.DEFINE, Pos: toks[1].Pos}, &Token{Tok: token.FUNC, Pos: toks[2].Pos}}
		return append(out, toks[2:]...)
	}
	return toks
}

// returnStmt transpiles a return statement, with each value converted to the
// type of the result of the function if it is a basic Go type or a tensor.
func (mp *mathParse) returnStmt(x *ast.ReturnStmt) {
	mp.addToken(token.RETURN)
	var res []mathResult
	if n := len(mp.state.math.funcs); n > 0 {
		res = mp.state.math.funcs[n-1].results
	}
	if len(res) != len(x.Results) {
		mp.exprList(x.Results)
		return
	}
	for i, r := range x.Results {
		if i > 0 {
			mp.addToken(token.COMMA)
		}
		g, _ := mp.goExpr(r)
		switch {
		case isNil(r):
			mp.copyNode(r)
		case res[i].kind == mathTensor:
			if mp.needsToTensor(r) || g {
				mp.toTensor(r)
			} else {
				mp.startFunc("")
				mp.expr(r)
				mp.endFunc()
			}
		case g:
			mp.goExprOut(r)
		case res[i].typ == "bool":
			mp.cond(r)
		case res[i].kind == mathGo && basicTypes[res[i].typ]:
			mp.convertTo(res[i].typ, r)
		default:
			mp.anyExpr(r)
		}
	}
}

// sourceText returns the source code between the given positions.
func (mp *mathParse) sourceText(from, to token.Pos) string {
	base := int(mp.toks[0].Pos) - 2 // both are 1-based
	return mp.code[base+int(from) : base+int(to)]
}

// switchBody transpiles the complete body of a switch statement: the cases of
// one without a tag are conditions.
func (mp *mathParse) switchBody(b *ast.BlockStmt, tagless bool) {
	mp.caseBody(b, func(cc *ast.CaseClause) {
		for i, ex := range cc.List {
			if i > 0 {
				mp.addToken(token.COMMA)
			}
			if tagless {
				mp.cond(ex)
			} else {
				mp.goArg(ex)
			}
		}
	})
}

// caseBody transpiles the complete body of a switch or select statement,
// with the given function for the expressions of each case.
func (mp *mathParse) caseBody(b *ast.BlockStmt, list func(cc *ast.CaseClause)) {
	mp.addToken(token.LBRACE)
	mp.depth++
	for _, s := range b.List {
		switch cc := s.(type) {
		case *ast.CaseClause:
			mp.addCur() // case or default
			list(cc)
			mp.copyTo(cc.Colon + 1)
			mp.stmtList(cc.Body)
		case *ast.CommClause:
			if as, ok := cc.Comm.(*ast.AssignStmt); ok && as.Tok == token.DEFINE {
				for _, l := range as.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						mp.state.math.declare(id.Name, mp.depth, mathUnknown, "")
					}
				}
			}
			mp.copyTo(cc.Colon + 1)
			mp.stmtList(cc.Body)
		}
	}
	mp.depth--
	mp.state.math.endBlocks(mp.depth)
	mp.addToken(token.RBRACE)
}

// compositeLit transpiles a composite literal, which is Go, with math mode
// for the elements that only it has, such as zeros(3), which are converted
// to the type of the elements if it is a basic Go type or a tensor.
func (mp *mathParse) compositeLit(cl *ast.CompositeLit) {
	kind, typ := mathUnknown, ""
	switch t := cl.Type.(type) {
	case *ast.ArrayType:
		kind, typ = typeKind(t.Elt)
	case *ast.MapType:
		kind, typ = typeKind(t.Value)
	}
	for _, e := range cl.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			mp.copyTo(kv.Colon + 1)
			e = kv.Value
		}
		mp.copyTo(exprPos(e))
		switch x := e.(type) {
		case *ast.CompositeLit:
			mp.compositeLit(x)
			continue
		case *ast.FuncLit:
			mp.funcLit(x)
			continue
		}
		switch {
		case !mp.usesMath(e):
			mp.goExprOut(e)
		case kind == mathGo && basicTypes[typ]:
			mp.convertTo(typ, e)
		case kind == mathTensor && mp.needsToTensor(e):
			mp.toTensor(e)
		default:
			mp.anyExpr(e)
		}
	}
	mp.copyNode(cl)
}

// usesMath returns whether the given expression has something that only math
// mode has: an array literal, slicing, a matrix product or power, a function
// of math mode, or a tensor variable.
func (mp *mathParse) usesMath(ex ast.Expr) bool {
	uses := false
	var visit func(ex ast.Expr)
	visit = func(ex ast.Expr) {
		switch x := ex.(type) {
		case *ast.Ident:
			uses = uses || mp.isConst(x.Name) || mp.state.math.isTensor(x.Name)
		case *ast.ParenExpr:
			visit(x.X)
		case *ast.UnaryExpr:
			visit(x.X)
		case *ast.StarExpr:
			visit(x.X)
		case *ast.BinaryExpr:
			_, isPow := x.Y.(*ast.StarExpr)
			uses = uses || x.Op == token.ILLEGAL || (isPow && x.Op == token.MUL)
			visit(x.X)
			visit(x.Y)
		case *ast.SelectorExpr:
			visit(x.X)
		case *ast.SliceExpr:
			uses = true
		case *ast.IndexListExpr:
			uses = uses || x.X == nil
		case *ast.IndexExpr:
			visit(x.X)
			if il, ok := x.Index.(*ast.IndexListExpr); ok {
				uses = uses || len(il.Indices) > 1
				for _, ix := range il.Indices {
					visit(ix)
				}
			}
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok {
				uses = uses || mp.callIsTensor(x) && id.Name != "len" && id.Name != "copy" && !mp.state.math.isGo(id.Name)
			} else {
				visit(x.Fun)
			}
			for _, a := range x.Args {
				visit(a)
			}
		}
	}
	visit(ex)
	return uses
}

// tensorNames returns the names of the methods of tensors, and of the
// properties and methods that math mode adds: a selector of another name
// is that of a Go value that is not a tensor.
var tensorNames = sync.OnceValue(func() map[string]bool {
	names := map[string]bool{}
	for _, t := range []reflect.Type{
		reflect.TypeFor[tensor.Tensor](), reflect.TypeFor[tensor.Values](), reflect.TypeFor[*tensor.Float64](),
		reflect.TypeFor[*tensor.String](), reflect.TypeFor[*tensor.Bool](), reflect.TypeFor[*tensor.Sliced](),
		reflect.TypeFor[*tensor.Rows](), reflect.TypeFor[*tensor.Masked](), reflect.TypeFor[*tensor.Indexed](), reflect.TypeFor[*tensor.Reshaped](),
	} {
		for i := range t.NumMethod() {
			names[t.Method(i).Name] = true
		}
		if t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.Struct {
			for _, f := range reflect.VisibleFields(t.Elem()) {
				names[f.Name] = true
			}
		}
	}
	for nm := range numpyProps {
		names[nm] = true
	}
	for nm := range numpyFuncs {
		names[nm] = true
	}
	for nm := range reductions {
		names[nm] = true
	}
	return names
})

// isGoElement returns whether the given expression is an element of a slice
// or map of Go values that are not numbers, as objs[i] of objs[i].Name,
// given that the given name is selected from it.
func (mp *mathParse) isGoElement(ex ast.Expr, sel string) bool {
	x, ok := ex.(*ast.IndexExpr)
	return ok && !tensorNames()[sel] && mp.isGoIndex(x)
}

// isGoIndex returns whether the given index expression can be one of Go: of
// a variable or field that is not known to be a tensor, with one index.
func (mp *mathParse) isGoIndex(x *ast.IndexExpr) bool {
	il, ok := x.Index.(*ast.IndexListExpr)
	if !ok || len(il.Indices) != 1 {
		return false
	}
	switch il.Indices[0].(type) {
	case *ast.SliceExpr, *ast.Ellipsis, *ast.IndexListExpr:
		return false
	}
	if in, ok := x.X.(*ast.IndexExpr); ok {
		return mp.isGoIndex(in)
	}
	return !mp.isTensorExpr(x.X)
}

// goIndex transpiles an index expression as one of Go (see
// [mathParse.isGoIndex]), in which only an index that is a tensor
// is converted.
func (mp *mathParse) goIndex(x *ast.IndexExpr) {
	if in, ok := x.X.(*ast.IndexExpr); ok && mp.isGoIndex(in) {
		mp.goIndex(in)
	} else {
		mp.anyExpr(x.X)
	}
	mp.addCur() // [
	ix := x.Index.(*ast.IndexListExpr).Indices[0]
	if mp.isTensorExpr(ix) {
		mp.intExpr(ix)
	} else {
		mp.anyExpr(ix)
	}
	mp.addCur() // ]
}

// usedAsGo returns whether the variable of the given name that the current
// statement defines is used as a Go value that is not a tensor in the rest of
// its block, as in p.Name (see [tensorNames]). For a range loop, whose
// variables are in its body, inBody is true.
func (mp *mathParse) usedAsGo(name string, inBody bool) bool {
	depth := 0
	used, done := false, false
	scan := func(toks Tokens) {
		for i, t := range toks {
			switch t.Tok {
			case token.LBRACE:
				depth++
			case token.RBRACE:
				depth--
				if depth < 0 || (inBody && depth == 0) {
					done = true
					return
				}
			case token.IDENT:
				if t.Str != name || (i > 0 && toks[i-1].Tok == token.PERIOD) || i+2 >= len(toks) {
					continue
				}
				if toks[i+1].Tok == token.DEFINE && depth == 0 {
					done = true // another variable
					return
				}
				if mp.isGoOnlyArg(toks, i) {
					used, done = true, true
					return
				}
				if toks[i+1].Tok == token.LPAREN && t.Pos+token.Pos(len(t.Str)) == toks[i+1].Pos { // a call
					used, done = true, true
					return
				}
				if toks[i+1].Tok == token.PERIOD && (toks[i+2].Tok == token.LPAREN || toks[i+2].Tok == token.IDENT && !tensorNames()[toks[i+2].Str]) {
					used, done = true, true
					return
				}
			}
		}
	}
	scan(mp.toks[min(mp.idx, len(mp.toks)):])
	for _, ln := range mp.state.nextLines {
		if done {
			break
		}
		scan(mathTokens(TokensFromString(ln)))
	}
	return used
}

// goIterFuncs are the packages with functions that return Go iterators or
// slices to range over, as in range maps.All(m).
var goIterFuncs = map[string]bool{"maps": true, "slices": true}

// isGoRange returns whether the given range loop, over a value that is not
// known to be a Go value, is over Go values that are not numbers or strings.
func (mp *mathParse) isGoRange(x *ast.RangeStmt) bool {
	if ix, ok := x.X.(*ast.IndexExpr); ok {
		if !mp.isGoIndex(ix) {
			return false
		}
	} else if mp.isTensorExpr(x.X) {
		return false
	}
	switch r := x.X.(type) {
	case *ast.CallExpr:
		if sel, ok := r.Fun.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok && (goIterFuncs[pkg.Name] || strings.HasSuffix(sel.Sel.Name, "Seq")) {
				return true
			}
		}
	case *ast.UnaryExpr, *ast.BinaryExpr, *ast.IndexListExpr:
		return false
	}
	for _, v := range []ast.Expr{x.Key, x.Value} {
		if id, ok := v.(*ast.Ident); ok && id.Name != "_" && mp.usedAsGo(id.Name, true) {
			return true
		}
	}
	return false
}

// isGoStmts returns whether the given code is valid Go statements.
func isGoStmts(code string) bool {
	_, err := parser.ParseFile(token.NewFileSet(), "", "package p; func _() {"+code+"\n}", parser.SkipObjectResolution)
	return err == nil
}

// isGoOnlyArg returns whether the token of the given index, of a variable,
// is an arg of a function of the code whose parameter is not a tensor or
// a basic value, or is appended to a slice that is not known to be one
// of basic values.
func (mp *mathParse) isGoOnlyArg(toks Tokens, i int) bool {
	if i < 2 || i+1 >= len(toks) || (toks[i+1].Tok != token.COMMA && toks[i+1].Tok != token.RPAREN) ||
		(toks[i-1].Tok != token.COMMA && toks[i-1].Tok != token.LPAREN) {
		return false
	}
	arg, depth := 0, 0
	open := i - 1
	for ; open > 0; open-- {
		switch toks[open].Tok {
		case token.RPAREN, token.RBRACK, token.RBRACE:
			depth++
		case token.LPAREN, token.LBRACK, token.LBRACE:
			depth--
		case token.COMMA:
			if depth == 0 {
				arg++
			}
		}
		if depth < 0 {
			break
		}
	}
	if open < 1 || toks[open].Tok != token.LPAREN || toks[open-1].Tok != token.IDENT || (open > 1 && toks[open-2].Tok == token.PERIOD) {
		return false
	}
	fun := toks[open-1].Str
	if fun == "append" && arg > 0 {
		if toks[open+2].Tok != token.COMMA { // not one variable
			return true
		}
		nm := mp.state.math.lookup(toks[open+1].Str)
		return nm.kind != mathTensor && !basicTypes[elemType(nm.typ)]
	}
	pr, ok := mp.state.math.param(fun, arg)
	return ok && pr.goOnly
}
