// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"cogentcore.org/core/base/stack"
	"cogentcore.org/lab/goal/transpile/mparser"
	"cogentcore.org/lab/tensor"
)

// TranspileMath does math mode transpiling. fullLine indicates code should be
// full statement(s).
func (st *State) TranspileMath(toks Tokens, code string, fullLine bool) Tokens {
	if fullLine {
		st.math.endBlocks(st.BraceDepth)
	}
	toks, code, comments := cleanMath(toks, code)
	out := st.transpileMath(toks, code, fullLine, st.BraceDepth)
	if !fullLine {
		return out
	}
	return addComments(out, comments, code)
}

// transpileMath does math mode transpiling of the given tokens, which are
// in the block of the given brace depth.
func (st *State) transpileMath(toks Tokens, code string, fullLine bool, depth int) Tokens {
	nt := len(toks)
	if nt == 0 {
		return nil
	}
	if fullLine {
		switch toks[0].Tok {
		case token.RBRACE:
			return st.mathCloseLine(toks, code, depth)
		case token.CASE, token.DEFAULT:
			return st.mathCaseLine(toks, code, depth)
		case token.IDENT: // a label on its own line
			if nt == 2 && toks[1].Tok == token.COLON {
				return toks
			}
		case token.FUNC:
			if isFuncDecl(toks) {
				return st.mathFuncLine(toks, depth)
			}
		}
	}

	str := mathSource(toks, code)
	mp := mathParse{state: st, toks: toks, code: code, depth: depth}
	// mp.trace = true

	mods := mparser.AllErrors // | Trace

	if fullLine {
		ewords, _ := ExecWords(str)
		if isTensorfsCommand(ewords, toks) {
			mp.ewords = ewords
			if err := tensorfsCommands[ewords[0]](&mp); err != nil {
				st.addSourceError(int(toks[0].Pos), ewords[0]+": "+err.Error())
				return nil
			}
			return mp.out
		}

		stmts, err := mparser.ParseLine(str, mods)
		if err != nil {
			if !isGoStmts(str) { // otherwise, it is Go that math mode does not parse, as a generic type
				st.addParseError(toks, err)
			} else if toks[0].Tok == token.VAR || (nt > 1 && toks[1].Tok == token.DEFINE) {
				st.math.declare(toks[min(1, nt-1)].Str, depth, mathUnknown, "")
				st.math.declare(toks[0].Str, depth, mathUnknown, "")
			}
			return toks
		}
		if len(stmts) == 0 {
			return toks
		}
		mp.stmtList(stmts)
	} else {
		// a list of expressions, as in x, y := # a, b #
		start := 0
		for start < nt {
			end := topLevelIndex(toks, start, token.COMMA)
			if end < 0 {
				end = nt
			}
			part := toks[start:end]
			ex, err := mparser.ParseExpr(mathSource(part, code), mods)
			if err != nil {
				st.addParseError(part, err)
				return toks
			}
			mp.expr(ex)
			if end < nt {
				mp.addToken(token.COMMA)
			}
			start = end + 1
		}
	}

	if mp.idx != len(toks) {
		col := int(toks[min(mp.idx, len(toks)-1)].Pos)
		st.addSourceError(col, "math mode cannot transpile this code (it may not be supported in math mode yet)")
	}

	return mp.out
}

// addParseError adds the given error of parsing the code of the given
// tokens in math mode, at its position in the source line.
func (st *State) addParseError(toks Tokens, err error) {
	col, msg := int(toks[0].Pos), err.Error()
	if el, ok := err.(scanner.ErrorList); ok && len(el) > 0 {
		col += el[0].Pos.Offset
		msg = el[0].Msg
	}
	for _, end := range []string{", found 'EOF'", ", found newline"} {
		if m, ok := strings.CutSuffix(msg, end); ok {
			msg = m + " at the end of the line"
		}
	}
	st.addSourceError(col, msg)
}

// mathSource returns the source code of the given tokens.
func mathSource(toks Tokens, code string) string {
	last := toks[len(toks)-1]
	n := len(last.Str)
	if n == 0 { // operators and other tokens without their text
		n = len(last.Tok.String())
	}
	return code[toks[0].Pos-1 : int(last.Pos)-1+n]
}

// mathCloseLine transpiles a line of the given block depth that starts with
// a closing brace, such as "} else if x > 0 {". The rest of it is in the
// enclosing block.
func (st *State) mathCloseLine(toks Tokens, code string, depth int) Tokens {
	out := Tokens{toks[0]}
	rest := toks[1:]
	if len(rest) > 0 && rest[0].Tok == token.ELSE {
		out = append(out, rest[0])
		rest = rest[1:]
		if len(rest) > 0 && rest[0].Tok == token.IF {
			return append(out, st.transpileMath(rest, code, true, depth-1)...)
		}
	}
	return append(out, rest...) // "{", or the end of an expression, such as ")"
}

// mathCaseLine transpiles a case or default line of a switch statement
// whose block is at the given depth: the cases of a switch without a tag
// are conditions (see [mathParse.cond]), and the others expressions.
// Statements after the colon are transpiled as in the case block.
func (st *State) mathCaseLine(toks Tokens, code string, depth int) Tokens {
	colon := topLevelIndex(toks, 0, token.COLON)
	if colon < 0 {
		return toks
	}
	out := Tokens{toks[0]}
	if toks[0].Tok == token.CASE {
		tagless := st.math.taglessSwitch(depth)
		start := 1
		for start < colon {
			end := topLevelIndex(toks[:colon], start, token.COMMA)
			if end < 0 {
				end = colon
			}
			out = append(out, st.mathCaseExpr(toks[start:end], code, depth, tagless)...)
			if end < colon {
				out = append(out, toks[end])
			}
			start = end + 1
		}
	}
	out = append(out, toks[colon])
	if colon+1 < len(toks) {
		out = append(out, st.transpileMath(toks[colon+1:], code, true, depth)...)
	}
	return out
}

// mathCaseExpr transpiles an expression of a case, as a condition if cond.
func (st *State) mathCaseExpr(toks Tokens, code string, depth int, cond bool) Tokens {
	if len(toks) == 0 {
		return nil
	}
	mp := mathParse{state: st, toks: toks, code: code, depth: depth}
	ex, err := mparser.ParseExpr(mathSource(toks, code), mparser.AllErrors)
	if err != nil {
		return toks
	}
	if cond {
		mp.cond(ex)
	} else {
		mp.goArg(ex)
	}
	return mp.out
}

// topLevelIndex returns the index of the first token of the given kind at
// or after start that is not within parentheses, brackets or braces,
// or -1 if there is none.
func topLevelIndex(toks Tokens, start int, tok token.Token) int {
	depth := 0
	for i := start; i < len(toks); i++ {
		switch toks[i].Tok {
		case token.LPAREN, token.LBRACK, token.LBRACE:
			depth++
		case token.RPAREN, token.RBRACK, token.RBRACE:
			depth--
		case tok:
			if depth == 0 {
				return i
			}
		}
	}
	return -1
}

// funcInfo is info about the function being processed
type funcInfo struct {
	tensor.Func

	// current arg index we are processing
	curArg int

	// nargs is the number of args of the call.
	nargs int

	// argOffset is the number of args of the function that are not in the
	// args list of the call, such as the receiver of a.reshape(3, 2).
	argOffset int
}

// mathParse has the parsing state, active only during a parsing pass
// on one specific chunk of code and tokens.
type mathParse struct {
	state   *State
	code    string   // code string
	toks    Tokens   // source tokens we are parsing
	ewords  []string // exec words
	idx     int      // current index in source tokens -- critical to sync as we "use" source
	out     Tokens   // output tokens we generate
	trace   bool     // trace of parsing -- turn on to see alignment
	inArray bool     // we are in an array

	// depth is the brace depth of the block of the code.
	depth int

	// stack of function info -- top of stack reflects the current function
	funcs stack.Stack[*funcInfo]
}

// returns the current argument for current function
func (mp *mathParse) curArg() *tensor.Arg {
	cfun := mp.funcs.Peek()
	if cfun == nil {
		return nil
	}
	if cfun.curArg < len(cfun.Args) {
		return cfun.Args[cfun.curArg]
	}
	return nil
}

func (mp *mathParse) nextArg() {
	cfun := mp.funcs.Peek()
	if cfun == nil || len(cfun.Args) == 0 {
		// fmt.Println("next arg no fun or no args")
		return
	}
	n := len(cfun.Args)
	if cfun.curArg == n-1 {
		carg := cfun.Args[n-1]
		if !carg.IsVariadic {
			fmt.Println("math transpile: args exceed registered function number:", cfun)
		}
		return
	}
	cfun.curArg++
}

func (mp *mathParse) curArgIsTensor() bool {
	carg := mp.curArg()
	if carg == nil {
		return false
	}
	return carg.IsTensor
}

func (mp *mathParse) curArgIsInts() bool {
	carg := mp.curArg()
	if carg == nil {
		return false
	}
	return carg.IsInt && carg.IsVariadic
}

// curArgIsInt returns whether the current arg is an int, and if so,
// whether it is the only arg of a variadic ...int parameter, which then
// takes a slice of ints.
func (mp *mathParse) curArgIsInt() (isInt, ints bool) {
	carg := mp.curArg()
	if carg == nil || !carg.IsInt {
		return false, false
	}
	cfun := mp.funcs.Peek()
	return true, carg.IsVariadic && cfun.nargs == len(cfun.Args)
}

// startFunc is called when starting a new function.
// empty is "dummy" assign case using Inc.
// optional noLookup indicates to not lookup type and just
// push the name -- for internal cases to prevent arg conversions.
func (mp *mathParse) startFunc(name string, noLookup ...bool) *funcInfo {
	fi := &funcInfo{}
	sname := name
	if name == "" || name == "tensor.Tensor" {
		sname = "tmath.Inc" // one arg tensor fun
	}
	if len(noLookup) == 1 && noLookup[0] {
		fi.Name = name
	} else {
		if tf, err := tensor.FuncByName(sname); err == nil {
			fi.Func = *tf
		} else {
			fi.Name = name
		}
	}
	mp.funcs.Push(fi)
	if name != "" {
		mp.emit(token.IDENT, name)
	}
	return fi
}

func (mp *mathParse) endFunc() {
	mp.funcs.Pop()
}

// emit adds an output token, with the position of the current source
// token, from which the code that it is part of comes.
func (mp *mathParse) emit(tok token.Token, str ...string) *Token {
	t := mp.out.Add(tok, str...)
	if n := len(mp.toks); n > 0 {
		t.Pos = mp.toks[min(mp.idx, n-1)].Pos
	}
	t.added = true
	return t
}

// emitMulti adds output tokens (not IDENT), as [mathParse.emit].
func (mp *mathParse) emitMulti(toks ...token.Token) {
	for _, t := range toks {
		mp.emit(t)
	}
}

// addToken adds output token and increments idx
func (mp *mathParse) addToken(tok token.Token) {
	mp.emit(tok).added = false
	if mp.trace {
		ctok := &Token{}
		if mp.idx < len(mp.toks) {
			ctok = mp.toks[mp.idx]
		}
		fmt.Printf("%d\ttok: %s \t replaces: %s\n", mp.idx, tok, ctok)
	}
	mp.idx++
}

func (mp *mathParse) addCur() {
	if len(mp.toks) > mp.idx {
		mp.out.AddTokens(mp.toks[mp.idx])
		mp.idx++
		return
	}
	fmt.Println("out of tokens!", mp.idx, mp.toks)
}

// astPos returns the position in the parsed source of source token i.
func (mp *mathParse) astPos(i int) token.Pos {
	return mp.toks[i].Pos - mp.toks[0].Pos + 1
}

// copyTo copies the source tokens before the given position to the output.
func (mp *mathParse) copyTo(end token.Pos) {
	for mp.idx < len(mp.toks) && mp.astPos(mp.idx) < end {
		mp.addCur()
	}
}

// exprPos returns the position of the given expression, including that of
// an array literal ([1, 2]) or a slice (1:2), which are an IndexListExpr and
// SliceExpr without the indexed expression, whose Pos method would panic.
func exprPos(ex ast.Expr) token.Pos {
	if il, ok := ex.(*ast.IndexListExpr); ok && il.X == nil {
		return il.Lbrack
	}
	if se, ok := ex.(*ast.SliceExpr); ok && se.X == nil {
		if se.Low != nil {
			return exprPos(se.Low)
		}
		return se.Lbrack
	}
	return ex.Pos()
}

// copyNode copies the source tokens of the given node (and of any before
// it that are not yet used) to the output, as plain Go code.
func (mp *mathParse) copyNode(n ast.Node) {
	mp.copyTo(n.End())
}

// copySemi copies a semicolon that is the current source token.
func (mp *mathParse) copySemi() {
	if mp.idx < len(mp.toks) && mp.toks[mp.idx].Tok == token.SEMICOLON {
		mp.addCur()
	}
}

func (mp *mathParse) stmtList(sts []ast.Stmt) {
	for _, st := range sts {
		mp.stmt(st)
		mp.copySemi()
	}
}

func (mp *mathParse) stmt(st ast.Stmt) {
	if st == nil {
		return
	}
	switch x := st.(type) {
	case *ast.BadStmt:
		fmt.Println("bad stmt!")

	case *ast.DeclStmt:
		mp.declStmt(x)

	case *ast.LabeledStmt:
		mp.addCur() // label
		mp.addCur() // :
		mp.stmt(x.Stmt)

	case *ast.ExprStmt:
		mp.expr(x.X)

	case *ast.SendStmt:
		mp.expr(x.Chan)
		mp.addToken(token.ARROW)
		mp.expr(x.Value)

	case *ast.IncDecStmt:
		mp.incDecStmt(x)

	case *ast.AssignStmt:
		switch x.Tok {
		case token.DEFINE:
			mp.defineStmt(x)
		default:
			mp.assignStmt(x)
		}

	case *ast.GoStmt:
		mp.addToken(token.GO)
		mp.callExpr(x.Call)

	case *ast.DeferStmt:
		mp.addToken(token.DEFER)
		mp.callExpr(x.Call)

	case *ast.ReturnStmt:
		mp.returnStmt(x)

	case *ast.BranchStmt:
		mp.addToken(x.Tok)
		mp.ident(x.Label)

	case *ast.BlockStmt:
		mp.block(x)

	case *ast.IfStmt:
		mp.addToken(token.IF)
		if x.Init != nil {
			mp.stmt(x.Init)
			mp.addToken(token.SEMICOLON)
		}
		mp.cond(x.Cond)
		mp.block(x.Body)
		if x.Else != nil {
			mp.addToken(token.ELSE)
			mp.stmt(x.Else)
		}

	case *ast.ForStmt:
		mp.forStmt(x)

	case *ast.RangeStmt:
		mp.rangeStmt(x)

	case *ast.SwitchStmt:
		mp.addToken(token.SWITCH)
		if x.Init != nil {
			mp.stmt(x.Init)
			mp.copySemi()
		}
		if x.Tag != nil {
			if mp.isTensorExpr(x.Tag) {
				mp.state.addSourceError(int(mp.toks[mp.idx].Pos), "the cases of a switch are Go values, so a tensor must be converted to one, as in switch int(x)")
			}
			mp.anyExpr(x.Tag)
		}
		if x.Body.Rbrace.IsValid() {
			mp.switchBody(x.Body, x.Tag == nil)
			return
		}
		mp.state.math.addSwitch(mp.depth+1, x.Tag == nil)
		mp.copyNode(x.Body)

	case *ast.TypeSwitchStmt:
		if as, ok := x.Assign.(*ast.AssignStmt); ok {
			if id, ok := as.Lhs[0].(*ast.Ident); ok {
				mp.state.math.declare(id.Name, mp.depth+1, mathUnknown, "")
			}
		}
		if x.Body.Rbrace.IsValid() {
			mp.copyTo(x.Body.Lbrace)
			mp.caseBody(x.Body, func(cc *ast.CaseClause) {})
			return
		}
		mp.copyNode(x)
		mp.state.math.addSwitch(mp.depth+1, false)

	case *ast.SelectStmt:
		if x.Body.Rbrace.IsValid() {
			mp.copyTo(x.Body.Lbrace)
			mp.caseBody(x.Body, nil)
			return
		}
		mp.copyNode(x)

	default: // plain Go
		mp.copyNode(x)
	}
}

// block transpiles a block, which can be only its opening brace, at the
// end of a line.
func (mp *mathParse) block(b *ast.BlockStmt) {
	if b == nil {
		return
	}
	mp.addToken(token.LBRACE)
	mp.depth++
	mp.stmtList(b.List)
	mp.depth--
	if b.Rbrace.IsValid() {
		mp.state.math.endBlocks(mp.depth)
		mp.addToken(token.RBRACE)
	}
}

// forStmt transpiles a for loop, whose init and post statements are plain
// Go, so that its variables are Go values, and whose condition is a
// condition (see [mathParse.cond]).
func (mp *mathParse) forStmt(x *ast.ForStmt) {
	mp.addToken(token.FOR)
	if x.Init != nil {
		if as, ok := x.Init.(*ast.AssignStmt); ok && as.Tok == token.DEFINE {
			for i, l := range as.Lhs {
				if id, ok := l.(*ast.Ident); ok {
					typ := ""
					if len(as.Lhs) == len(as.Rhs) {
						typ, _, _ = mp.goType(as.Rhs[i])
					}
					mp.state.math.declare(id.Name, mp.depth+1, mathGo, defaultType(typ))
				}
			}
		}
		if as, ok := x.Init.(*ast.AssignStmt); ok && len(as.Rhs) == 1 && mp.isTensorSum(as.Rhs[0]) { // i := n - 1
			mp.copyTo(exprPos(as.Rhs[0]))
			mp.intExpr(as.Rhs[0])
		} else {
			mp.goStmt(x.Init)
		}
	}
	mp.copySemi()
	if x.Cond != nil {
		mp.cond(x.Cond)
	}
	mp.copySemi()
	if x.Post != nil {
		if mp.isGoStmt(x.Post) {
			mp.goStmt(x.Post)
		} else {
			mp.stmt(x.Post)
		}
	}
	mp.block(x.Body)
}

// rangeStmt transpiles a range loop. A range over a Go int is plain Go.
// Otherwise, it is over [tensor.Iter], which ranges over an int, or the
// indexes and values of a tensor or a slice, as scalar tensors of their
// type (string, int or float64), so that its index is a Go int and its
// value is a tensor, whatever the type of the values, as in NumPy.
// isTensorSum returns whether the given expression is a tensor variable, or
// has one in its operators.
func (mp *mathParse) isTensorSum(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.ParenExpr:
		return mp.isTensorSum(x.X)
	case *ast.BinaryExpr:
		return mp.isTensorSum(x.X) || mp.isTensorSum(x.Y)
	case *ast.Ident:
		return mp.state.math.isTensor(x.Name)
	}
	return false
}

func (mp *mathParse) rangeStmt(x *ast.RangeStmt) {
	mp.addToken(token.FOR)
	mp.copyTo(exprPos(x.X)) // key, value, := and range
	goRange := mp.isGoExpr(x.X)
	if lit, ok := x.X.(*ast.BasicLit); ok && lit.Kind == token.INT {
		goRange = true
	}
	xtyp, _, _ := mp.goType(x.X)
	if goRange {
		mp.goExprOut(x.X)
	} else if mp.isGoRange(x) {
		goRange = true
		if ix, ok := x.X.(*ast.IndexExpr); ok && mp.isGoIndex(ix) {
			mp.goIndex(ix)
		} else {
			mp.anyExpr(x.X)
		}
	} else {
		mp.emit(token.IDENT, "tensor.Iter")
		mp.emit(token.LPAREN)
		mp.anyExpr(x.X)
		mp.emit(token.RPAREN)
	}
	if x.Tok == token.DEFINE {
		if id, ok := x.Key.(*ast.Ident); ok {
			typ := "int"
			if goRange {
				typ = keyType(xtyp)
			}
			mp.state.math.declare(id.Name, mp.depth+1, mathGo, typ)
		}
		if id, ok := x.Value.(*ast.Ident); ok {
			if goRange { // of a Go slice etc
				mp.state.math.declare(id.Name, mp.depth+1, mathGo, elemType(xtyp))
			} else { // a scalar tensor of tensor.Iter
				mp.state.math.declare(id.Name, mp.depth+1, mathTensor, scalarTensor)
			}
		}
	}
	mp.block(x.Body)
}

// declStmt transpiles a var, const or type declaration, which is plain Go.
// The variables of basic types, and of untyped Go values, are Go values.
func (mp *mathParse) declStmt(ds *ast.DeclStmt) {
	gd, ok := ds.Decl.(*ast.GenDecl)
	if !ok || gd.Tok == token.TYPE || gd.Tok == token.IMPORT {
		mp.copyNode(ds)
		return
	}
	for _, sp := range gd.Specs {
		vs, ok := sp.(*ast.ValueSpec)
		if !ok {
			continue
		}
		for i, nm := range vs.Names {
			kind, typ := mathUnknown, ""
			switch {
			case vs.Type != nil:
				kind, typ = typeKind(vs.Type)
			case i < len(vs.Values):
				if vt, g, _ := mp.goType(vs.Values[i]); g {
					kind, typ = mathGo, defaultType(vt)
				}
			}
			mp.state.math.declare(nm.Name, mp.depth, kind, typ)
		}
		for _, v := range vs.Values {
			mp.copyTo(exprPos(v))
			mp.goExprOut(v)
		}
	}
	mp.copyNode(ds)
}

// basicTypes are the Go basic types, whose values math mode handles.
var basicTypes = map[string]bool{
	"bool": true, "string": true, "int": true, "int8": true, "int16": true,
	"int32": true, "int64": true, "uint": true, "uint8": true, "uint16": true,
	"uint32": true, "uint64": true, "uintptr": true, "byte": true, "rune": true,
	"float32": true, "float64": true,
}

// typeKind returns the kind of the values of the given type expression:
// Go for basic types, with the type, tensor for tensor.Tensor and
// tensor.Values, and unknown for others.
func typeKind(typ ast.Expr) (mathKind, string) {
	switch x := typ.(type) {
	case *ast.Ident:
		if basicTypes[x.Name] {
			return mathGo, x.Name
		}
	case *ast.FuncType:
		return mathGo, funcType
	case *ast.Ellipsis:
		return typeKind(&ast.ArrayType{Elt: x.Elt})
	case *ast.ArrayType: // slices of numbers and bools can be used as tensors
		if el := typeString(x.Elt); (!basicTypes[el] || el == "string") && !mentionsTensor(x) {
			return mathGo, "[]" + el
		}
	case *ast.MapType:
		if !mentionsTensor(x) {
			return mathGo, typeString(x)
		}
	case *ast.SelectorExpr:
		if pkg, ok := x.X.(*ast.Ident); ok && pkg.Name == "tensor" && (x.Sel.Name == "Tensor" || x.Sel.Name == "Values") {
			return mathTensor, ""
		}
	}
	return mathUnknown, ""
}

// funcLit transpiles a function literal. The body of one over several lines
// is in math mode, with its parameters declared in it, and one on a single
// line is plain Go, such as the function of a sort.
func (mp *mathParse) funcLit(fl *ast.FuncLit) {
	complete := fl.Body != nil && fl.Body.Rbrace.IsValid()
	if complete && !strings.Contains(mp.sourceText(fl.Body.Lbrace, fl.Body.Rbrace), "\n") {
		mp.copyNode(fl)
		return
	}
	if fl.Body != nil {
		mp.state.math.declareParams(fl.Type.Params, mp.depth+1)
		mp.state.math.addFunc(fl.Type, mp.depth+1)
	}
	if !complete {
		mp.copyNode(fl)
		return
	}
	mp.copyTo(fl.Body.Lbrace)
	inArray := mp.inArray
	mp.inArray = false
	mp.startFunc("", true) // the args of the function it is in are not those of its calls
	mp.block(fl.Body)
	mp.endFunc()
	mp.inArray = inArray
}

// isGoStmt returns whether the given statement only involves Go values:
// an increment of a Go variable, or an assignment of Go values to them.
func (mp *mathParse) isGoStmt(s ast.Stmt) bool {
	switch x := s.(type) {
	case *ast.IncDecStmt:
		id, ok := x.X.(*ast.Ident)
		return ok && mp.state.math.isGo(id.Name)
	case *ast.AssignStmt:
		if x.Tok == token.DEFINE {
			return false
		}
		for i, l := range x.Lhs {
			id, ok := l.(*ast.Ident)
			if !ok || (id.Name != "_" && !mp.state.math.isGo(id.Name)) {
				return false
			}
			if len(x.Lhs) != len(x.Rhs) {
				continue
			}
			rt, g, _ := mp.goType(x.Rhs[i])
			if !g {
				return false
			}
			if _, ok := commonType(mp.state.math.lookup(id.Name).typ, rt); !ok && id.Name != "_" {
				return false
			}
		}
		for _, r := range x.Rhs {
			if g, _ := mp.goExpr(r); !g {
				return false
			}
		}
		return true
	}
	return false
}

// goStmt transpiles a statement as plain Go, in which only the
// conversions are transpiled (see [mathParse.goExprOut]).
func (mp *mathParse) goStmt(s ast.Stmt) {
	if as, ok := s.(*ast.AssignStmt); ok {
		if as.Tok == token.ASSIGN {
			for _, l := range as.Lhs {
				if ix, ok := l.(*ast.IndexExpr); ok && mp.isGoIndex(ix) { // its index can be a tensor
					mp.copyTo(exprPos(l))
					mp.goIndex(ix)
				}
			}
		}
		for _, r := range as.Rhs {
			mp.copyTo(exprPos(r))
			if fl, ok := r.(*ast.FuncLit); ok {
				mp.funcLit(fl)
			} else {
				mp.goExprOut(r)
			}
		}
	}
	mp.copyNode(s)
}

func (mp *mathParse) incDecStmt(x *ast.IncDecStmt) {
	fn := "Inc"
	if x.Tok == token.DEC {
		fn = "Dec"
	}
	if _, isIdent := x.X.(*ast.Ident); !isIdent && mp.isGoExpr(x.X) { // an element or field of a Go value
		mp.copyNode(x)
		return
	}
	switch lx := x.X.(type) {
	case *ast.Ident:
		switch mp.state.math.kind(lx.Name) {
		case mathGo:
			mp.copyNode(x)
			return
		case mathUnknown:
			mp.varAssign(x.X, x.Tok, nil)
			return
		}
	case *ast.SelectorExpr, *ast.StarExpr:
		mp.varAssign(x.X, x.Tok, nil)
		return
	}
	mp.startFunc("tmath." + fn)
	mp.emit(token.LPAREN)
	mp.expr(x.X)
	mp.addToken(token.RPAREN)
	mp.endFunc()
}

func (mp *mathParse) expr(ex ast.Expr) {
	if ex == nil {
		return
	}
	if mp.curArgIsTensor() && mp.needsToTensor(ex) {
		mp.toTensor(ex)
		return
	}
	if isInt, ints := mp.curArgIsInt(); isInt && mp.needsInts(ex) {
		if ints {
			mp.emit(token.IDENT, "tensor.ToInts")
		} else {
			mp.emit(token.IDENT, "tensor.ToInt")
		}
		mp.emit(token.LPAREN)
		mp.anyExpr(ex)
		mp.emit(token.RPAREN)
		if ints {
			mp.emit(token.ELLIPSIS)
		}
		return
	}
	if mp.isGoExpr(ex) {
		mp.goExprOut(ex)
		return
	}
	switch x := ex.(type) {
	case *ast.BadExpr:
		fmt.Println("bad expr!")

	case *ast.Ident:
		mp.ident(x)

	case *ast.UnaryExpr:
		mp.unaryExpr(x)

	case *ast.Ellipsis:
		cfun := mp.funcs.Peek()
		if cfun != nil && cfun.Name == "tensor.AnySlice" {
			mp.emit(token.IDENT, "tensor.Ellipsis")
			mp.idx++
		} else {
			mp.addToken(token.ELLIPSIS)
		}

	case *ast.StarExpr:
		mp.addToken(token.MUL)
		mp.expr(x.X)

	case *ast.BinaryExpr:
		mp.binaryExpr(x)

	case *ast.BasicLit:
		mp.basicLit(x)

	case *ast.FuncLit:
		mp.funcLit(x)

	case *ast.ParenExpr:
		mp.addToken(token.LPAREN)
		mp.expr(x.X)
		mp.addToken(token.RPAREN)

	case *ast.SelectorExpr:
		mp.selectorExpr(x)

	case *ast.IndexExpr:
		mp.indexExpr(x)

	case *ast.IndexListExpr:
		if x.X == nil { // array literal
			mp.arrayLiteral(x)
		} else {
			mp.indexListExpr(x)
		}

	case *ast.SliceExpr:
		mp.sliceExpr(x)

	case *ast.CallExpr:
		mp.callExpr(x)

	case *ast.CompositeLit:
		mp.compositeLit(x)

	case *ast.TypeAssertExpr:
		if ix, ok := x.X.(*ast.IndexExpr); ok && mp.isGoIndex(ix) { // not an element of a tensor
			mp.goIndex(ix)
		} else {
			mp.anyExpr(x.X)
		}
		mp.copyNode(x)

	default: // types: plain Go
		mp.copyNode(x)
	}
}

// anyExpr transpiles an expression in a position that takes any value,
// such as the arg of a Go function, which does not convert it.
func (mp *mathParse) anyExpr(ex ast.Expr) {
	mp.startFunc("", true)
	mp.expr(ex)
	mp.endFunc()
}

// toTensor transpiles an expression that is not known to be a tensor
// where a tensor is needed, converting it with [tensor.ToTensor].
func (mp *mathParse) toTensor(ex ast.Expr) {
	mp.emit(token.IDENT, "tensor.ToTensor")
	mp.emit(token.LPAREN)
	mp.anyExpr(ex)
	mp.emit(token.RPAREN)
}

// cond transpiles a condition, of an if, for or a case of a switch without
// a tag: a Go condition as such, and others with [tensor.ToBool],
// which works for tensors and Go values. The && || and ! operators are
// those of Go, so that the second condition is only evaluated if it is
// needed, as in x != nil && x.max() > 0.
func (mp *mathParse) cond(ex ast.Expr) {
	if g, _ := mp.goExpr(ex); g {
		mp.goExprOut(ex)
		return
	}
	switch x := ex.(type) {
	case *ast.BinaryExpr:
		if x.Op == token.LAND || x.Op == token.LOR {
			mp.cond(x.X)
			mp.addToken(x.Op)
			mp.cond(x.Y)
			return
		}
	case *ast.ParenExpr:
		mp.addToken(token.LPAREN)
		mp.cond(x.X)
		mp.addToken(token.RPAREN)
		return
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			mp.addToken(token.NOT)
			mp.cond(x.X)
			return
		}
	}
	if x, ok := ex.(*ast.BinaryExpr); ok && (x.Op == token.EQL || x.Op == token.NEQ) && mp.canBeAny(x.X) && mp.canBeAny(x.Y) {
		// any Go values can be compared, as in err == io.EOF
		if x.Op == token.NEQ {
			mp.emit(token.NOT)
		}
		mp.emit(token.IDENT, "tensor.AnyEqual")
		mp.emit(token.LPAREN)
		mp.anyExpr(x.X)
		mp.addToken(token.COMMA) // replaces the operator
		mp.anyExpr(x.Y)
		mp.emit(token.RPAREN)
		return
	}
	mp.emit(token.IDENT, "tensor.ToBool")
	mp.emit(token.LPAREN)
	mp.anyExpr(ex)
	mp.emit(token.RPAREN)
}

// canBeAny returns whether the given expression can be any Go value: a
// variable, field or call that math mode does not know.
func (mp *mathParse) canBeAny(ex ast.Expr) bool {
	switch x := ast.Unparen(ex).(type) {
	case *ast.Ident, *ast.SelectorExpr, *ast.CallExpr, *ast.StarExpr, *ast.TypeAssertExpr, *ast.CompositeLit:
		return mp.needsToTensor(x)
	case *ast.UnaryExpr:
		return x.Op == token.AND
	}
	return false
}

// isTensorExpr returns whether the given expression is known to be a
// tensor: a tensor variable, an index of math mode, a call of a tensor
// function, or an operator of math mode.
func (mp *mathParse) isTensorExpr(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.Ident:
		return mp.state.math.isTensor(x.Name)
	case *ast.ParenExpr:
		return mp.isTensorExpr(x.X)
	case *ast.IndexExpr:
		_, isList := x.Index.(*ast.IndexListExpr)
		return isList && !mp.isGoExpr(x)
	case *ast.CallExpr:
		return mp.callIsTensor(x)
	case *ast.BinaryExpr:
		return !isBitOp(x.Op) && !mp.isGoExpr(ex)
	case *ast.UnaryExpr:
		return isTensorUnary(x.Op) && !mp.isGoExpr(ex)
	}
	return false
}

// isBitOp returns whether the given binary operator is one on the bits of Go
// ints, which are not operators of tensors.
func isBitOp(op token.Token) bool {
	switch op {
	case token.AND, token.OR, token.XOR, token.SHL, token.SHR, token.AND_NOT:
		return true
	}
	return false
}

// isTensorUnary returns whether the given unary operator is one of tensors.
func isTensorUnary(op token.Token) bool {
	return op == token.SUB || op == token.ADD || op == token.NOT
}

// needsToTensor returns whether the given expression, where a tensor is
// needed, is not known to be one, and needs [tensor.ToTensor].
func (mp *mathParse) needsToTensor(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.Ident:
		if mp.isConst(x.Name) {
			return false
		}
		return !mp.state.math.isTensor(x.Name)
	case *ast.ParenExpr:
		return mp.needsToTensor(x.X)
	case *ast.SelectorExpr:
		_, isProp := numpyProps[x.Sel.Name]
		return !isProp
	case *ast.CallExpr:
		return !mp.callIsTensor(x) || mp.isGoExpr(ex) // as len of a Go slice
	case *ast.IndexExpr:
		return mp.isGoExpr(ex)
	case *ast.BinaryExpr:
		return isBitOp(x.Op) || mp.isGoExpr(ex)
	case *ast.UnaryExpr:
		return !isTensorUnary(x.Op) || mp.isGoExpr(ex)
	case *ast.CompositeLit, *ast.TypeAssertExpr, *ast.StarExpr:
		return true
	}
	return false
}

// needsInts returns whether the given expression, where an int is needed,
// is not known to be one, and needs [tensor.ToInt] or [tensor.ToInts].
func (mp *mathParse) needsInts(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.BasicLit:
		return false
	case *ast.IndexListExpr:
		return x.X != nil // not an array literal
	case *ast.ParenExpr:
		return mp.needsInts(x.X)
	case *ast.UnaryExpr:
		if _, ok := x.X.(*ast.BasicLit); ok {
			return false
		}
	}
	return !mp.isGoExpr(ex)
}

// goType returns the Go type of the given expression, and whether it is a
// Go value, made only of known Go variables, literals and conversions (see
// [mathNames]), and whether it has any such variable or conversion. The
// type is "" if not known, and an untyped type for a constant, such as
// "untyped int". An operator on values of types that Go does not allow it
// on, such as an int and a float64, is not a Go value.
func (mp *mathParse) goType(ex ast.Expr) (typ string, isGo, hasName bool) {
	switch x := ex.(type) {
	case *ast.Ident:
		if n := mp.state.math.lookup(x.Name); n.kind == mathGo {
			return n.typ, true, true
		}
		if x.Name == "true" || x.Name == "false" {
			return "untyped bool", true, false
		}
	case *ast.BasicLit:
		return literalTypes[x.Kind], true, false
	case *ast.ParenExpr:
		return mp.goType(x.X)
	case *ast.UnaryExpr:
		switch x.Op {
		case token.SUB, token.ADD, token.XOR:
			return mp.goType(x.X)
		case token.NOT:
			_, g, h := mp.goType(x.X)
			return "bool", g, h
		}
	case *ast.BinaryExpr:
		if x.Op == token.ILLEGAL { // @ matmul
			return "", false, false
		}
		if _, isPow := x.Y.(*ast.StarExpr); isPow && x.Op == token.MUL {
			return "", false, false
		}
		if (x.Op == token.EQL || x.Op == token.NEQ) && (isNil(x.X) || isNil(x.Y)) {
			return "bool", true, true // whatever the other one is
		}
		tx, gx, hx := mp.goType(x.X)
		ty, gy, hy := mp.goType(x.Y)
		if !gx || !gy {
			return "", false, false
		}
		switch x.Op {
		case token.LAND, token.LOR:
			return "bool", true, hx || hy
		case token.SHL, token.SHR:
			return tx, true, hx || hy
		}
		typ, ok := commonType(tx, ty)
		if !ok {
			return "", false, false
		}
		switch x.Op {
		case token.EQL, token.NEQ, token.LSS, token.LEQ, token.GTR, token.GEQ:
			typ = "bool"
		}
		return typ, true, hx || hy
	case *ast.SelectorExpr: // a field or method of a Go value
		if mp.isFieldProp(x) {
			return "", false, false
		}
		if pkg, ok := x.X.(*ast.Ident); ok && !mp.state.math.isDeclared(pkg.Name) {
			switch {
			case pkg.Name == "time": // durations, as in 2*time.Second
				return "", true, true
			case (pkg.Name == "math" || pkg.Name == "math32") && isMathConst(x.Sel.Name):
				return "untyped float", true, true
			}
		}
		if _, g, h := mp.goType(x.X); g && h {
			return "", true, true
		}
	case *ast.IndexExpr: // an element of a Go value
		xt, g, h := mp.goType(x.X)
		if !g || !h {
			return "", false, false
		}
		il, ok := x.Index.(*ast.IndexListExpr)
		if !ok {
			return "", false, false
		}
		for _, ix := range il.Indices {
			if se, ok := ix.(*ast.SliceExpr); ok {
				return xt, len(il.Indices) == 1 && mp.isGoSlice(se), true
			}
			if _, g, _ := mp.goType(ix); !g {
				return "", false, false
			}
		}
		if len(il.Indices) > 1 {
			return "", false, false
		}
		return elemType(xt), true, true
	case *ast.CompositeLit:
		if x.Type == nil {
			return "", true, true
		}
		return typeString(x.Type), true, true
	case *ast.FuncLit:
		return funcType, true, true
	case *ast.CallExpr:
		if isConversion(x) {
			return x.Fun.(*ast.Ident).Name, true, true
		}
		// A call of a Go function value or method, or len or cap of a
		// Go value, with Go args.
		switch f := x.Fun.(type) {
		case *ast.Ident:
			if f.Name == "len" || f.Name == "cap" {
				if len(x.Args) != 1 {
					return "", false, false
				}
				_, g, h := mp.goType(x.Args[0])
				return "int", g && h, true
			}
			if f.Name == "append" && len(x.Args) > 0 {
				typ, g, _ := mp.goType(x.Args[0])
				for _, a := range x.Args[1:] {
					g = g && mp.isGoOrConst(a)
				}
				return typ, g, true
			}
			if !mp.state.math.isGo(f.Name) {
				return "", false, false
			}
		default:
			if _, g, h := mp.goType(f); !g || !h {
				return "", false, false
			}
		}
		for _, a := range x.Args {
			if _, g, _ := mp.goType(a); !g {
				return "", false, false
			}
		}
		return "", true, true
	}
	return "", false, false
}

// isMathConst returns whether the given name in the math or math32 package is
// that of an untyped constant.
func isMathConst(name string) bool {
	return name == "Pi" || name == "E" || strings.HasPrefix(name, "Max") && name != "Max" || strings.HasPrefix(name, "Smallest") || strings.HasPrefix(name, "Sqrt") && name != "Sqrt" || strings.HasPrefix(name, "Ln")
}

// isGoSlice returns whether the given slice of a Go value is one of Go, with
// bounds that are Go values, and not one that only tensors have, with
// a step or a negative bound.
func (mp *mathParse) isGoSlice(se *ast.SliceExpr) bool {
	if se.Max != nil {
		return false
	}
	for _, b := range []ast.Expr{se.Low, se.High} {
		if b == nil {
			continue
		}
		if un, ok := b.(*ast.UnaryExpr); ok && un.Op == token.SUB {
			return false
		}
		if g, _ := mp.goExpr(b); !g {
			return false
		}
	}
	return true
}

// fieldProps are the tensor properties and methods of math mode that are
// used as such on a field or element of a Go value, which can be a tensor,
// as in rs.Data.shape and rs.Data.max(0). Others, such as size, are more
// likely those of Go.
var fieldProps = map[string]bool{
	"shape": true, "ndim": true, "T": true, "reshape": true, "flatten": true, "squeeze": true,
}

// isFieldProp returns whether the given selector is a tensor property or
// method of a field or element of a Go value (see [fieldProps]).
func (mp *mathParse) isFieldProp(x *ast.SelectorExpr) bool {
	switch ast.Unparen(x.X).(type) {
	case *ast.SelectorExpr, *ast.IndexExpr:
	default:
		return false
	}
	if _, isStat := reductions[x.Sel.Name]; !isStat && !fieldProps[x.Sel.Name] {
		return false
	}
	typ, g, _ := mp.goType(x.X)
	return g && typ == ""
}

// isNil returns whether the given expression is nil.
func isNil(ex ast.Expr) bool {
	id, ok := ast.Unparen(ex).(*ast.Ident)
	return ok && id.Name == "nil"
}

// goExpr returns whether the given expression is a Go value, and whether
// it has any Go variable or conversion (see [mathParse.goType]).
func (mp *mathParse) goExpr(ex ast.Expr) (isGo, hasName bool) {
	_, g, h := mp.goType(ex)
	return g, h
}

// isGoExpr returns whether the given expression is a Go value with at least
// one Go variable or conversion, so that its operators are Go operators.
// Expressions of only literals are tensors.
func (mp *mathParse) isGoExpr(ex ast.Expr) bool {
	g, h := mp.goExpr(ex)
	return g && h
}

// goExprOut transpiles a Go expression as such, except for conversions
// (see [mathParse.conversion]).
func (mp *mathParse) goExprOut(ex ast.Expr) {
	switch x := ex.(type) {
	case *ast.ParenExpr:
		mp.addCur()
		mp.goExprOut(x.X)
		mp.addCur()
	case *ast.UnaryExpr:
		mp.addCur()
		mp.goExprOut(x.X)
	case *ast.BinaryExpr:
		mp.goExprOut(x.X)
		mp.addCur()
		mp.goExprOut(x.Y)
	case *ast.CallExpr:
		if isConversion(x) {
			mp.conversion(x)
			return
		}
		mp.goExprOut(x.Fun)
		mp.goExprsOut(x.Args)
		mp.copyNode(x)
	case *ast.SelectorExpr:
		mp.goExprOut(x.X)
		mp.copyNode(x)
	case *ast.IndexExpr:
		mp.goExprOut(x.X)
		if il, ok := x.Index.(*ast.IndexListExpr); ok {
			mp.goExprsOut(il.Indices)
		}
		mp.copyNode(x)
	case *ast.TypeAssertExpr:
		mp.expr(x)
	case *ast.FuncLit:
		mp.funcLit(x)
	case *ast.CompositeLit:
		mp.compositeLit(x)
	case *ast.SliceExpr: // in an index
		for _, b := range []ast.Expr{x.Low, x.High} {
			if b != nil {
				mp.copyTo(exprPos(b))
				mp.goExprOut(b)
			}
		}
	default:
		mp.copyNode(x)
	}
}

// goExprsOut transpiles the given Go expressions, such as the args of a
// call, with the source between them.
func (mp *mathParse) goExprsOut(exs []ast.Expr) {
	for _, ex := range exs {
		mp.copyTo(exprPos(ex))
		mp.goExprOut(ex)
	}
}

// isConversion returns whether the given call is a conversion to a Go
// basic type, such as float64(x).
func isConversion(x *ast.CallExpr) bool {
	id, ok := x.Fun.(*ast.Ident)
	return ok && basicTypes[id.Name] && len(x.Args) == 1
}

// conversion transpiles a conversion to a Go basic type: of a Go value as
// such, and of others with the To function of [tensor] for the type,
// such as [tensor.ToFloat64], which works for tensors and Go values.
func (mp *mathParse) conversion(x *ast.CallExpr) {
	typ := x.Fun.(*ast.Ident).Name
	arg := x.Args[0]
	if g, _ := mp.goExpr(arg); g {
		mp.addCur() // type
		mp.addCur() // (
		mp.goExprOut(arg)
		mp.addCur() // )
		return
	}
	mp.idx += 2 // type and (
	mp.convertTo(typ, arg)
	mp.idx++ // )
}

// convertTo transpiles an expression that is not a Go value converted to
// the given Go basic type, with the To function of [tensor] for the type.
func (mp *mathParse) convertTo(typ string, arg ast.Expr) {
	fn, wrap := "", typ
	switch typ {
	case "float64":
		fn, wrap = "tensor.ToFloat64", ""
	case "float32":
		fn = "tensor.ToFloat64"
	case "int":
		fn, wrap = "tensor.ToInt", ""
	case "bool":
		fn, wrap = "tensor.ToBool", ""
	case "string":
		fn, wrap = "tensor.ToString", ""
	default: // other ints
		fn = "tensor.ToInt"
	}
	if wrap != "" {
		mp.emit(token.IDENT, wrap)
		mp.emit(token.LPAREN)
	}
	mp.emit(token.IDENT, fn)
	mp.emit(token.LPAREN)
	mp.anyExpr(arg)
	mp.emit(token.RPAREN)
	if wrap != "" {
		mp.emit(token.RPAREN)
	}
}

func (mp *mathParse) exprList(ex []ast.Expr) {
	n := len(ex)
	if n == 0 {
		return
	}
	if n == 1 {
		mp.expr(ex[0])
		return
	}
	for i := range n {
		mp.expr(ex[i])
		if i < n-1 {
			mp.addToken(token.COMMA)
		}
	}
}

func (mp *mathParse) argsList(ex []ast.Expr) {
	n := len(ex)
	if cfun := mp.funcs.Peek(); cfun != nil {
		cfun.nargs = n + cfun.argOffset
	}
	if n == 0 {
		return
	}
	if n == 1 {
		mp.argExpr(ex[0])
		mp.trailingComma()
		return
	}
	for i := range n {
		// cfun := mp.funcs.Peek()
		// if i != cfun.curArg {
		// 	fmt.Println(cfun, "arg should be:", i, "is:", cfun.curArg)
		// }
		mp.argExpr(ex[i])
		if i < n-1 {
			mp.nextArg()
			mp.addToken(token.COMMA)
		}
	}
	mp.trailingComma()
}

// trailingComma copies a comma after the last arg or element of a list, which
// is needed if its closing bracket is on the next line.
func (mp *mathParse) trailingComma() {
	if mp.idx < len(mp.toks) && mp.toks[mp.idx].Tok == token.COMMA {
		mp.addCur()
	}
}

// argExpr transpiles an arg of a call. The sum of a string literal and other
// values, as in dir.Float64(name + "_Mean"), is a Go string for a Go
// function, with [tensor.ConcatString], and not a string tensor, which only
// the registered tensor functions take. [fmt.Println] and [fmt.Print] can
// print all of the values of a tensor, so their args are not changed.
func (mp *mathParse) argExpr(ex ast.Expr) {
	cfun := mp.funcs.Peek()
	if cfun == nil || cfun.Fun != nil || cfun.Name == "fmt.Println" || cfun.Name == "fmt.Print" || mp.isGoExpr(ex) {
		mp.expr(ex)
		return
	}
	if mp.lenInt(ex) {
		return
	}
	if mp.isBoolExpr(ex) {
		mp.cond(ex)
		return
	}
	if like, hasFloat := mp.typeOfExpr(ex); like != "" {
		mp.emit(token.IDENT, "tensor.AsTypeOf")
		mp.emit(token.LPAREN)
		mp.emit(token.IDENT, like)
		mp.emit(token.COMMA)
		mp.expr(ex)
		mp.emit(token.COMMA)
		mp.emit(token.IDENT, strconv.FormatBool(hasFloat))
		mp.emit(token.RPAREN)
		return
	}
	_, isSum := ex.(*ast.BinaryExpr)
	if isStr, ok := mp.isConcat(ex); !isSum || !isStr || !ok {
		mp.expr(ex)
		return
	}
	mp.emit(token.IDENT, "tensor.ConcatString")
	mp.emit(token.LPAREN)
	mp.concat(ex)
	mp.emit(token.RPAREN)
}

// typeOfExpr returns the code of a value that has the type that the given
// arithmetic expression has in Go: the only variable or field in it, that is
// not known to be a tensor or a Go value, with number constants, as in i + 1,
// or an int if it has a len, and whether any of the constants are floats.
// It returns "" otherwise.
func (mp *mathParse) typeOfExpr(ex ast.Expr) (like string, hasFloat bool) {
	if _, ok := ast.Unparen(ex).(*ast.BinaryExpr); !ok {
		return "", false
	}
	ok, hasLen := true, false
	var visit func(ex ast.Expr)
	visit = func(ex ast.Expr) {
		switch x := ex.(type) {
		case *ast.ParenExpr:
			visit(x.X)
		case *ast.UnaryExpr:
			ok = ok && x.Op == token.SUB
			visit(x.X)
		case *ast.BinaryExpr:
			switch x.Op {
			case token.ADD, token.SUB, token.MUL, token.QUO, token.REM:
			default:
				ok = false
			}
			visit(x.X)
			visit(x.Y)
		case *ast.CallExpr:
			id, isID := x.Fun.(*ast.Ident)
			hasLen = isID && id.Name == "len" && len(x.Args) == 1
			ok = ok && hasLen
		case *ast.BasicLit:
			hasFloat = hasFloat || x.Kind == token.FLOAT
			ok = ok && (x.Kind == token.INT || x.Kind == token.FLOAT)
		case *ast.Ident, *ast.SelectorExpr:
			for in := ex; ; {
				if sel, is := in.(*ast.SelectorExpr); is {
					in = sel.X
					continue
				}
				if _, is := in.(*ast.Ident); !is {
					ok = false
					return
				}
				break
			}
			nm := mp.sourceText(x.Pos(), x.End())
			if !mp.canBeAny(ex) || mp.isGoExpr(ex) || (like != "" && nm != like) {
				ok = false
				return
			}
			like = nm
		default:
			ok = false
		}
	}
	visit(ex)
	switch {
	case !ok:
		return "", false
	case hasLen && like == "":
		return "0", hasFloat
	}
	return like, hasFloat
}

// isBoolExpr returns whether the given expression is a Go bool, as an arg of a
// Go function: a comparison to nil, or a condition with one, or a condition
// of values that are not known to be tensors.
func (mp *mathParse) isBoolExpr(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.ParenExpr:
		return mp.isBoolExpr(x.X)
	case *ast.UnaryExpr:
		return x.Op == token.NOT && !mp.usesMath(x.X)
	case *ast.BinaryExpr:
		if x.Op == token.LAND || x.Op == token.LOR {
			return mp.isBoolExpr(x.X) || mp.isBoolExpr(x.Y) || !mp.usesMath(x)
		}
		return (x.Op == token.EQL || x.Op == token.NEQ) && (isNil(x.X) || isNil(x.Y))
	}
	return false
}

// lenInt transpiles the len of a value as a Go int, for a position that needs
// a Go value, such as an arg of a Go function, returning false if the given
// expression is not one. In the operators of math mode, it is a tensor, so
// that i / len(x) is not a division of ints.
func (mp *mathParse) lenInt(ex ast.Expr) bool {
	call, ok := ex.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "len" {
		return false
	}
	mp.idx++ // len
	mp.emit(token.IDENT, "tensor.AnyLen")
	mp.addToken(token.LPAREN)
	mp.anyExpr(call.Args[0])
	mp.addToken(token.RPAREN)
	return true
}

// isConcat returns whether the given expression is a sum with a string
// literal, and whether its other terms can be single values: a variable that
// is known to be a tensor cannot, except for a value of a range loop.
func (mp *mathParse) isConcat(ex ast.Expr) (isStr, ok bool) {
	if x, is := ex.(*ast.BinaryExpr); is && x.Op == token.ADD {
		xs, xok := mp.isConcat(x.X)
		ys, yok := mp.isConcat(x.Y)
		return xs || ys, xok && yok
	}
	if lit, is := ex.(*ast.BasicLit); is {
		return lit.Kind == token.STRING, true
	}
	if id, is := ex.(*ast.Ident); is {
		if nm := mp.state.math.lookup(id.Name); nm.kind == mathTensor {
			return false, nm.typ == scalarTensor
		}
	}
	return false, mp.needsToTensor(ex) || mp.isGoExpr(ex)
}

// concat transpiles the terms of a sum of [mathParse.isConcat] as args.
func (mp *mathParse) concat(ex ast.Expr) {
	if x, ok := ex.(*ast.BinaryExpr); ok && x.Op == token.ADD {
		mp.concat(x.X)
		mp.addToken(token.COMMA) // replaces +
		mp.concat(x.Y)
		return
	}
	mp.anyExpr(ex)
}

// atSource sets the position of the last output token to that of the
// source token at the given position of the parsed code, such as that of
// an operator for the call of its tmath function, so that the errors of
// the call are shown there.
func (mp *mathParse) atSource(pos token.Pos) {
	if len(mp.out) == 0 {
		return
	}
	for i := range mp.toks {
		if mp.astPos(i) == pos {
			mp.out[len(mp.out)-1].Pos = mp.toks[i].Pos
			return
		}
	}
}

func (mp *mathParse) binaryExpr(ex *ast.BinaryExpr) {
	if isBitOp(ex.Op) {
		mp.anyExpr(ex.X)
		mp.addToken(ex.Op)
		mp.anyExpr(ex.Y)
		return
	}
	if ex.Op == token.ILLEGAL { // @ = matmul
		mp.startFunc("matrix.Mul")
		mp.atSource(ex.OpPos)
		mp.emit(token.LPAREN)
		mp.atSource(ex.OpPos)
		mp.expr(ex.X)
		mp.emit(token.COMMA)
		mp.idx++
		mp.expr(ex.Y)
		mp.emit(token.RPAREN)
		mp.endFunc()
		return
	}

	fn := ""
	switch ex.Op {
	case token.ADD:
		fn = "Add"
	case token.SUB:
		fn = "Sub"
	case token.MUL:
		fn = "Mul"
		if un, ok := ex.Y.(*ast.StarExpr); ok { // ** power operator
			ex.Y = un.X
			fn = "Pow"
		}
	case token.QUO:
		fn = "Div"
	case token.REM:
		fn = "Mod"
	case token.EQL:
		fn = "Equal"
	case token.LSS:
		fn = "Less"
	case token.GTR:
		fn = "Greater"
	case token.NEQ:
		fn = "NotEqual"
	case token.LEQ:
		fn = "LessEqual"
	case token.GEQ:
		fn = "GreaterEqual"
	case token.LOR:
		fn = "Or"
	case token.LAND:
		fn = "And"
	default:
		fmt.Println("binary token:", ex.Op)
	}
	mp.startFunc("tmath." + fn)
	mp.atSource(ex.OpPos)
	mp.emit(token.LPAREN)
	mp.atSource(ex.OpPos) // the call, at its paren
	mp.expr(ex.X)
	mp.emit(token.COMMA)
	mp.idx++
	if fn == "Pow" {
		mp.idx++
	}
	mp.nextArg()
	mp.expr(ex.Y)
	mp.emit(token.RPAREN)
	mp.endFunc()
}

func (mp *mathParse) unaryExpr(ex *ast.UnaryExpr) {
	if se, ok := ex.X.(*ast.SliceExpr); ok && ex.Op == token.SUB && se.Low != nil {
		// -2: is parsed as -(2:), whose sign is that of the start
		mp.idx++
		mp.sliceExpr(se, "-")
		return
	}
	if lit, isbl := ex.X.(*ast.BasicLit); isbl {
		if mp.curArgIsTensor() && (ex.Op == token.SUB || ex.Op == token.ADD) {
			mp.idx++ // the sign goes in the literal
			mp.tensorLit(lit, ex.Op.String())
			return
		}
		mp.addToken(ex.Op)
		mp.expr(ex.X)
		return
	}
	fn := ""
	switch ex.Op {
	case token.NOT:
		fn = "Not"
	case token.SUB:
		fn = "Negate"
	case token.ADD:
		mp.idx++
		mp.expr(ex.X)
		return
	default: // * goes to StarExpr, & and <- are Go
		mp.addToken(ex.Op)
		if ix, ok := ex.X.(*ast.IndexExpr); ok && ex.Op == token.AND && mp.isGoIndex(ix) { // the address of an element
			mp.goIndex(ix)
			return
		}
		mp.anyExpr(ex.X)
		return
	}
	mp.startFunc("tmath." + fn)
	mp.addToken(token.LPAREN)
	mp.expr(ex.X)
	mp.emit(token.RPAREN)
	mp.endFunc()
}

// defineStmt transpiles a := definition. It defines Go variables if it is
// Go code: of several variables, of a value that only Go has, such as a
// composite literal, or of a Go expression (see [mathParse.goExpr]).
// It defines a tensor for an expression of math mode, and otherwise a
// variable of the type of the value, which math mode does not know, such as
// the result of a Go function (see [mathParse.defineValue]).
func (mp *mathParse) defineStmt(as *ast.AssignStmt) {
	if mp.isTensorsDefine(as) {
		mp.exprList(as.Lhs)
		mp.addToken(as.Tok)
		mp.expr(as.Rhs[0])
		for _, l := range as.Lhs {
			if id, ok := l.(*ast.Ident); ok {
				mp.state.math.declare(id.Name, mp.depth, mathTensor, "")
			}
		}
		return
	}
	if mp.isTensorsDefineList(as) {
		mp.defineList(as)
		return
	}
	if mp.isGoDefine(as) {
		if mp.isMultiCall(as) {
			mp.multiCall(as)
		} else {
			if id, ok := as.Lhs[0].(*ast.Ident); ok {
				if fl, isFunc := as.Rhs[0].(*ast.FuncLit); isFunc { // before its body
					mp.state.math.declareFunc(id.Name, mp.depth, fl.Type)
				}
			}
			mp.goStmt(as)
		}
		for i, l := range as.Lhs {
			id, ok := l.(*ast.Ident)
			if !ok {
				continue
			}
			kind, typ := mathUnknown, ""
			rhs := as.Rhs[0]
			if len(as.Lhs) == len(as.Rhs) {
				rhs = as.Rhs[i]
				if fl, isFunc := rhs.(*ast.FuncLit); isFunc {
					mp.state.math.declareFunc(id.Name, mp.depth, fl.Type)
					continue
				}
				typ, _, _ = mp.goType(rhs)
			}
			if mp.isGoValue(rhs) {
				kind = mathGo
			}
			mp.state.math.declare(id.Name, mp.depth, kind, defaultType(typ))
		}
		return
	}
	firstStmt := mp.idx == 0
	mp.copyTo(as.TokPos) // not as exprs, as for a variable named pi
	mp.addToken(as.Tok)
	kind := mp.defineValue(as.Lhs[0], as.Rhs[0])
	if id, ok := as.Lhs[0].(*ast.Ident); ok {
		mp.state.math.declare(id.Name, mp.depth, kind, "")
	}
	if firstStmt && mp.state.MathRecord {
		nvar, ok := as.Lhs[0].(*ast.Ident)
		if ok {
			mp.emit(token.SEMICOLON)
			mp.emit(token.IDENT, "tensorfs.Record("+nvar.Name+",`"+nvar.Name+"`)")
		}
	}
}

// defineValue transpiles the value of a := definition of one variable, and
// returns the kind of the variable. A value that is not known to be a tensor,
// such as the result of a Go function, or a field, is used as such, as it can
// be anything, including what cannot be a tensor: the variable is converted
// where a tensor is needed.
func (mp *mathParse) defineValue(lhs, rhs ast.Expr) mathKind {
	if ix, ok := rhs.(*ast.IndexExpr); ok && mp.isGoIndex(ix) {
		if id, ok := lhs.(*ast.Ident); ok && mp.usedAsGo(id.Name, false) { // an element that is not a number
			mp.goIndex(ix)
			return mathUnknown
		}
	}
	if !mp.needsToTensor(rhs) {
		mp.startFunc("tensor.Tensor")
		mp.emit(token.LPAREN)
		mp.expr(rhs)
		mp.emit(token.RPAREN)
		mp.endFunc()
		return mathTensor
	}
	if g, _ := mp.goExpr(rhs); g { // a constant
		mp.toTensor(rhs)
		return mathTensor
	}
	mp.anyExpr(rhs)
	return mathUnknown
}

// isTensorsDefineList returns whether the given := definition defines
// several variables, each with its own value, none of which is a Go
// value (see [mathParse.isGoDefine]), as in m, se := get("Mean"), get("SEM").
func (mp *mathParse) isTensorsDefineList(as *ast.AssignStmt) bool {
	if len(as.Lhs) < 2 || len(as.Lhs) != len(as.Rhs) {
		return false
	}
	for i, l := range as.Lhs {
		if _, ok := l.(*ast.Ident); !ok {
			return false
		}
		if mp.isGoDefine(&ast.AssignStmt{Lhs: as.Lhs[i : i+1], Tok: as.Tok, Rhs: as.Rhs[i : i+1]}) {
			return false
		}
	}
	return true
}

// defineList transpiles a := definition of several variables, each with its
// own value (see [mathParse.defineValue] and [mathParse.isTensorsDefineList]), recording them
// all in tensorfs if it is the first statement and math values are recorded.
func (mp *mathParse) defineList(as *ast.AssignStmt) {
	firstStmt := mp.idx == 0
	mp.copyTo(as.TokPos) // not as exprs, as for a variable named pi
	mp.addToken(as.Tok)
	kinds := make([]mathKind, len(as.Rhs))
	for i, r := range as.Rhs {
		if i > 0 {
			mp.addToken(token.COMMA)
		}
		kinds[i] = mp.defineValue(as.Lhs[i], r)
	}
	for i, l := range as.Lhs {
		id := l.(*ast.Ident)
		mp.state.math.declare(id.Name, mp.depth, kinds[i], "")
		if firstStmt && mp.state.MathRecord {
			mp.emit(token.SEMICOLON)
			mp.emit(token.IDENT, "tensorfs.Record("+id.Name+",`"+id.Name+"`)")
		}
	}
}

// isTensorsDefine returns whether the given := definition defines more
// than one tensor variable with the values of a function call that returns
// only tensors, as in xs, ys := meshgrid(x, y).
func (mp *mathParse) isTensorsDefine(as *ast.AssignStmt) bool {
	if len(as.Lhs) < 2 || len(as.Rhs) != 1 {
		return false
	}
	call, ok := ast.Unparen(as.Rhs[0]).(*ast.CallExpr)
	if !ok {
		return false
	}
	switch x := call.Fun.(type) {
	case *ast.Ident:
		_, ok := numpyFuncs[x.Name]
		return ok
	case *ast.SelectorExpr:
		if _, ok := isLinalg(x); ok {
			return true
		}
		if pkg, ok := x.X.(*ast.Ident); ok {
			fn, err := tensor.FuncByName(pkg.Name + "." + x.Sel.Name)
			if err != nil {
				return false
			}
			ft := reflect.TypeOf(fn.Fun)
			for i := range ft.NumOut() {
				if !ft.Out(i).Implements(reflect.TypeFor[tensor.Tensor]()) {
					return false
				}
			}
			return ft.NumOut() == len(as.Lhs)
		}
	}
	return false
}

// isGoDefine returns whether the given := definition defines Go variables.
func (mp *mathParse) isGoDefine(as *ast.AssignStmt) bool {
	if len(as.Lhs) != 1 || len(as.Rhs) != 1 {
		return true
	}
	switch r := ast.Unparen(as.Rhs[0]).(type) {
	case *ast.CompositeLit, *ast.FuncLit, *ast.TypeAssertExpr:
		return true
	case *ast.BasicLit:
		return r.Kind == token.STRING // there is no math that needs a tensor of it
	case *ast.UnaryExpr:
		if r.Op == token.AND || r.Op == token.ARROW {
			return true
		}
	case *ast.CallExpr:
		if id, ok := r.Fun.(*ast.Ident); ok && (id.Name == "make" || id.Name == "new") {
			return true
		}
	}
	return mp.isGoExpr(as.Rhs[0])
}

// isGoValue returns whether the given expression, the value of a Go
// definition, is a Go value: a Go expression, or a value that only Go has,
// such as a composite literal.
func (mp *mathParse) isGoValue(ex ast.Expr) bool {
	switch r := ast.Unparen(ex).(type) {
	case *ast.TypeAssertExpr:
		return true
	case *ast.UnaryExpr:
		if r.Op == token.AND || r.Op == token.ARROW {
			return true
		}
	case *ast.CallExpr:
		if id, ok := r.Fun.(*ast.Ident); ok && (id.Name == "make" || id.Name == "new") {
			return true
		}
	}
	g, _ := mp.goExpr(ex)
	return g
}

// isMultiCall returns whether the given statement assigns or defines
// several variables with the values of one call, as in x, err := f(a).
func (mp *mathParse) isMultiCall(as *ast.AssignStmt) bool {
	if len(as.Lhs) < 2 || len(as.Rhs) != 1 {
		return false
	}
	_, ok := as.Rhs[0].(*ast.CallExpr)
	return ok && !mp.isGoExpr(as.Rhs[0])
}

// multiCall transpiles a statement of [mathParse.isMultiCall], whose
// variables are those of Go, with the args of the call in math mode.
func (mp *mathParse) multiCall(as *ast.AssignStmt) {
	mp.copyTo(exprPos(as.Rhs[0]))
	mp.anyExpr(as.Rhs[0])
}

// isAssignList returns whether the given statement assigns several
// variables or fields, each with its own value, as in a, b = b, a + 1.
func (mp *mathParse) isAssignList(as *ast.AssignStmt) bool {
	if as.Tok != token.ASSIGN || len(as.Lhs) < 2 || len(as.Lhs) != len(as.Rhs) {
		return false
	}
	for _, l := range as.Lhs {
		switch l.(type) {
		case *ast.Ident, *ast.SelectorExpr, *ast.StarExpr:
		default:
			if !mp.isGoExpr(l) {
				return false
			}
		}
	}
	return true
}

// assignList transpiles a statement of [mathParse.isAssignList], as a Go
// assignment, with each value converted to a tensor or the basic Go type of
// its variable, if it is known to be one.
func (mp *mathParse) assignList(as *ast.AssignStmt) {
	mp.copyTo(exprPos(as.Rhs[0]))
	for i, r := range as.Rhs {
		if i > 0 {
			mp.addToken(token.COMMA)
		}
		var nm mathName
		if id, ok := as.Lhs[i].(*ast.Ident); ok {
			nm = mp.state.math.lookup(id.Name)
		}
		switch g, _ := mp.goExpr(r); {
		case isNil(r):
			mp.copyNode(r)
		case nm.kind == mathTensor && mp.needsToTensor(r):
			mp.toTensor(r)
		case nm.kind == mathTensor:
			mp.startFunc("")
			mp.expr(r)
			mp.endFunc()
		case nm.kind == mathGo && !g && basicTypes[nm.typ]:
			mp.convertTo(nm.typ, r)
		case g:
			mp.goExprOut(r)
		default:
			mp.anyExpr(r)
		}
	}
}

// assignFuncs are the names of the tmath functions of the assignment
// operators.
var assignFuncs = map[token.Token]string{
	token.ASSIGN:     "Assign",
	token.ADD_ASSIGN: "AddAssign",
	token.SUB_ASSIGN: "SubAssign",
	token.MUL_ASSIGN: "MulAssign",
	token.QUO_ASSIGN: "DivAssign",
	token.REM_ASSIGN: "ModAssign",
}

// assignStmt transpiles an assignment: of Go values as such, to a tensor
// variable or element as a tensor, and to other variables, which can be of
// any kind, with [tensor.SetVar] or [tmath.AddAssignVar] etc.
func (mp *mathParse) assignStmt(as *ast.AssignStmt) {
	fn := assignFuncs[as.Tok]
	switch {
	case mp.isGoStmt(as):
	case mp.isAssignList(as):
		mp.assignList(as)
		return
	case mp.isMultiCall(as):
		mp.multiCall(as)
		return
	case as.Tok == token.ASSIGN && len(as.Rhs) == 1 && isNil(as.Rhs[0]):
		mp.copyNode(as)
		return
	}
	if mp.isGoStmt(as) || len(as.Lhs) != 1 || len(as.Rhs) != 1 || fn == "" {
		mp.goStmt(as)
		return
	}
	if il, ok := as.Lhs[0].(*ast.IndexExpr); ok && as.Tok == token.ASSIGN {
		if call, ok := as.Rhs[0].(*ast.CallExpr); ok && mp.isGoIndex(il) { // m[k] = append(m[k], v)
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "append" {
				mp.goIndex(il)
				mp.copyTo(exprPos(call))
				mp.callGoFunc(call)
				return
			}
		}
		if _, ok := columnName(il); ok || mp.isNameIndex(il) {
			mp.columnAssign(il, as.Rhs[0])
			return
		}
	}
	if _, isIdent := as.Lhs[0].(*ast.Ident); !isIdent && mp.isGoExpr(as.Lhs[0]) { // an element or field of a Go value
		if g, _ := mp.goExpr(as.Rhs[0]); g {
			mp.goStmt(as)
		} else {
			mp.varAssign(as.Lhs[0], as.Tok, as.Rhs[0])
		}
		return
	}
	switch x := as.Lhs[0].(type) {
	case *ast.Ident:
		switch {
		case x.Name == "_":
			mp.copyTo(as.Rhs[0].Pos())
			mp.anyExpr(as.Rhs[0])
			return
		case mp.state.math.isTensor(x.Name):
			if as.Tok == token.ASSIGN {
				mp.copyTo(as.Rhs[0].Pos())
				mp.startFunc("")
				mp.exprList(as.Rhs)
				mp.endFunc()
				return
			}
		default:
			mp.varAssign(x, as.Tok, as.Rhs[0])
			return
		}
	case *ast.SelectorExpr, *ast.StarExpr:
		mp.varAssign(x, as.Tok, as.Rhs[0])
		return
	}
	mp.startFunc("tmath." + fn)
	mp.atSource(as.TokPos)
	mp.emit(token.LPAREN)
	mp.atSource(as.TokPos) // the call, at its paren
	mp.exprList(as.Lhs)
	mp.emit(token.COMMA)
	mp.idx++
	mp.nextArg()
	mp.exprList(as.Rhs)
	mp.emit(token.RPAREN)
	mp.endFunc()
}

// varAssign transpiles an assignment of the given operator (or ++ / --
// for a nil rhs) to a variable that can be either a tensor or a Go value,
// with [tensor.SetVar] or [tmath.AddAssignVar] etc.
func (mp *mathParse) varAssign(lhs ast.Expr, op token.Token, rhs ast.Expr) {
	if ix, ok := lhs.(*ast.IndexExpr); ok && op == token.ASSIGN && rhs != nil {
		if typ, _, _ := mp.goType(ix.X); strings.HasPrefix(typ, "map[") { // which has no pointers to elements
			mp.copyTo(exprPos(rhs))
			if el := elemType(typ); basicTypes[el] {
				mp.convertTo(el, rhs)
			} else {
				mp.anyExpr(rhs)
			}
			return
		}
	}
	fn := "tensor.SetVar"
	switch op {
	case token.INC:
		fn = "tmath.AddAssignVar"
	case token.DEC:
		fn = "tmath.SubAssignVar"
	case token.ASSIGN:
	default:
		fn = "tmath." + assignFuncs[op] + "Var"
	}
	mp.emit(token.IDENT, fn)
	mp.emit(token.LPAREN)
	mp.emit(token.AND)
	mp.copyNode(lhs)
	mp.emit(token.COMMA)
	mp.idx++ // the operator
	if rhs == nil {
		mp.emit(token.INT, "1").Pos = mp.toks[mp.idx-1].Pos
	} else {
		mp.anyExpr(rhs)
	}
	mp.emit(token.RPAREN)
}

func (mp *mathParse) basicLit(lit *ast.BasicLit) {
	if mp.curArgIsTensor() {
		mp.tensorLit(lit, "")
		return
	}
	mp.emit(lit.Kind, lit.Value)
	if mp.trace {
		fmt.Printf("%d\ttok: %s literal\n", mp.idx, lit.Value)
	}
	mp.idx++
}

// tensorLit transpiles a literal as a scalar tensor, with the given sign.
func (mp *mathParse) tensorLit(lit *ast.BasicLit, sign string) {
	switch lit.Kind {
	case token.INT:
		mp.emit(token.IDENT, "tensor.NewIntScalar("+sign+lit.Value+")")
		mp.idx++
	case token.FLOAT:
		mp.emit(token.IDENT, "tensor.NewFloat64Scalar("+sign+lit.Value+")")
		mp.idx++
	case token.CHAR:
		mp.emit(token.IDENT, "tensor.NewIntScalar("+sign+lit.Value+")")
		mp.idx++
	case token.STRING:
		mp.emit(token.IDENT, "tensor.NewStringScalar("+lit.Value+")")
		mp.idx++
	default:
		mp.addCur()
	}
}

// funWrap is a function wrapper for simple numpy property / functions
type funWrap struct {
	fun  string // function to call on tensor
	wrap string // code for wrapping function for results of call
}

// nis: NewIntScalar, niv: NewIntFromValues, etc
var numpyProps = map[string]funWrap{
	"ndim":  {"NumDims()", "nis"},
	"len":   {"Len()", "nis"},
	"size":  {"Len()", "nis"},
	"shape": {"Shape().Sizes", "niv"},
	"T":     {"", "tensor.Transpose"},
}

// tensorFunc outputs the wrapping function and whether it needs ellipsis
func (fw *funWrap) wrapFunc(mp *mathParse) bool {
	ellip := false
	var wrapFun string
	switch fw.wrap {
	case "nis":
		wrapFun = "tensor.NewIntScalar"
	case "nfs":
		wrapFun = "tensor.NewFloat64Scalar"
	case "nss":
		wrapFun = "tensor.NewStringScalar"
	case "niv":
		wrapFun = "tensor.NewIntFromValues"
		ellip = true
	case "nfv":
		wrapFun = "tensor.NewFloat64FromValues"
		ellip = true
	case "nsv":
		wrapFun = "tensor.NewStringFromValues"
		ellip = true
	default:
		wrapFun = fw.wrap
	}
	mp.startFunc(wrapFun, true) // don't lookup -- don't auto-convert args
	mp.emit(token.LPAREN)
	return ellip
}

// propExpr transpiles the expression that a property of [numpyProps] is of,
// which must be a tensor.
func (mp *mathParse) propExpr(ex ast.Expr) {
	if mp.needsToTensor(ex) {
		mp.toTensor(ex)
		return
	}
	mp.expr(ex)
}

func (mp *mathParse) selectorExpr(ex *ast.SelectorExpr) {
	fw, ok := numpyProps[ex.Sel.Name]
	if !ok {
		if mp.isGoElement(ex.X, ex.Sel.Name) {
			mp.goIndex(ex.X.(*ast.IndexExpr))
		} else {
			mp.anyExpr(ex.X)
		}
		mp.addToken(token.PERIOD)
		mp.emit(token.IDENT, ex.Sel.Name)
		mp.idx++
		return
	}
	ellip := fw.wrapFunc(mp)
	mp.propExpr(ex.X)
	if fw.fun != "" {
		mp.addToken(token.PERIOD)
		mp.emit(token.IDENT, fw.fun)
		mp.idx++
	} else {
		mp.idx += 2
	}
	if ellip {
		mp.emit(token.ELLIPSIS)
	}
	mp.emit(token.RPAREN)
	mp.endFunc()
}

func (mp *mathParse) indexListExpr(il *ast.IndexListExpr) {
	// fmt.Println("slice expr", se)
}

func (mp *mathParse) indexExpr(il *ast.IndexExpr) {
	if _, ok := il.Index.(*ast.IndexListExpr); ok {
		if _, ok := columnName(il); ok {
			mp.columnExpr(il)
			return
		}
		mp.basicSlicingExpr(il)
	}
}

// columnName returns the name of the column of an index by name, such as
// dt["mass"]: a single string literal index.
func columnName(il *ast.IndexExpr) (*ast.BasicLit, bool) {
	iil, ok := il.Index.(*ast.IndexListExpr)
	if !ok || len(iil.Indices) != 1 {
		return nil, false
	}
	lit, ok := iil.Indices[0].(*ast.BasicLit)
	if !ok || lit.Kind != token.STRING {
		return nil, false
	}
	return lit, true
}

// isNameIndex returns whether the given index is by a name that is a sum with
// a string literal, as in m["key"+x], which is that of a map or a table.
func (mp *mathParse) isNameIndex(il *ast.IndexExpr) bool {
	iil, ok := il.Index.(*ast.IndexListExpr)
	if !ok || len(iil.Indices) != 1 {
		return false
	}
	isStr, ok := mp.isConcat(iil.Indices[0])
	return isStr && ok
}

// columnExpr transpiles an index by name, such as dt["mass"], as the
// column of that name, with [tensor.ColumnByName].
func (mp *mathParse) columnExpr(il *ast.IndexExpr) {
	lit, _ := columnName(il)
	mp.startFunc("tensor.ColumnByName", true)
	mp.emit(token.LPAREN)
	mp.anyExpr(il.X)
	mp.addToken(token.COMMA) // replaces [
	mp.emit(token.STRING, lit.Value)
	mp.idx++
	mp.addToken(token.RPAREN) // replaces ]
	mp.endFunc()
}

// columnAssign transpiles an assignment to an index by name, such as
// dt["mass"] = x, which sets the column of that name, with
// [tensor.SetColumnByName].
func (mp *mathParse) columnAssign(il *ast.IndexExpr, rhs ast.Expr) {
	mp.emit(token.IDENT, "tensor.SetColumnByName")
	mp.emit(token.LPAREN)
	mp.anyExpr(il.X)
	mp.addToken(token.COMMA) // replaces [
	if lit, ok := columnName(il); ok {
		mp.emit(token.STRING, lit.Value)
		mp.idx++
	} else {
		mp.emit(token.IDENT, "tensor.ConcatString")
		mp.emit(token.LPAREN)
		mp.concat(il.Index.(*ast.IndexListExpr).Indices[0])
		mp.emit(token.RPAREN)
	}
	mp.idx++ // ]
	mp.emit(token.COMMA)
	mp.idx++ // =
	mp.anyExpr(rhs)
	mp.emit(token.RPAREN)
}

func (mp *mathParse) basicSlicingExpr(il *ast.IndexExpr) {
	iil := il.Index.(*ast.IndexListExpr)
	fun := "tensor.AnySlice"
	mp.startFunc(fun)
	mp.emit(token.LPAREN)
	mp.expr(il.X)
	mp.nextArg()
	mp.addToken(token.COMMA) // use the [ -- can't use ( to preserve X
	mp.exprList(iil.Indices)
	mp.addToken(token.RPAREN) // replaces ]
	mp.endFunc()
}

// sliceExpr transpiles a slice expression, such as 1:5:2, as a
// tensor.Slice, with the given sign for its start.
func (mp *mathParse) sliceExpr(se *ast.SliceExpr, startSign ...string) {
	if se.Low == nil && se.High == nil && se.Max == nil {
		mp.emit(token.IDENT, "tensor.FullAxis")
		mp.idx++
		return
	}
	mp.emit(token.IDENT, "tensor.Slice")
	mp.emit(token.LBRACE)
	prev := false
	if se.Low != nil {
		mp.emit(token.IDENT, "Start:")
		if len(startSign) == 1 {
			mp.emit(token.SUB)
		}
		mp.intExpr(se.Low)
		prev = true
		if se.High == nil && se.Max == nil {
			mp.idx++
		}
	}
	if se.High != nil {
		if prev {
			mp.emit(token.COMMA)
		}
		mp.emit(token.IDENT, "Stop:")
		mp.idx++
		mp.intExpr(se.High)
		prev = true
	}
	if se.Max != nil {
		if prev {
			mp.emit(token.COMMA)
		}
		mp.idx++
		if se.Low == nil && se.High == nil {
			mp.idx++
		}
		mp.emit(token.IDENT, "Step:")
		mp.intExpr(se.Max)
	}
	mp.emit(token.RBRACE)
}

// intExpr transpiles an expression where a Go int is needed, such as a
// bound of a slice: a literal or Go value as such, and others with
// [tensor.ToInt].
func (mp *mathParse) intExpr(ex ast.Expr) {
	if g, _ := mp.goExpr(ex); g {
		mp.anyExpr(ex)
		return
	}
	if mp.lenInt(ex) {
		return
	}
	mp.emit(token.IDENT, "tensor.ToInt")
	mp.emit(token.LPAREN)
	mp.anyExpr(ex)
	mp.emit(token.RPAREN)
}

func (mp *mathParse) arrayLiteral(il *ast.IndexListExpr) {
	kind := inferKindExprList(il.Indices)
	if kind == token.ILLEGAL {
		kind = token.FLOAT // default
	}
	// todo: look for sub-arrays etc.
	typ := "float64"
	fun := "Float64"
	switch kind {
	case token.FLOAT:
	case token.INT:
		typ = "int"
		fun = "Int"
	case token.STRING:
		typ = "string"
		fun = "String"
	case kindBool:
		typ = "bool"
		fun = "Bool"
	}
	if mp.inArray || mp.curArgIsInts() {
		mp.idx++ // opening brace we're not using
		mp.exprList(il.Indices)
		if mp.idx < len(mp.toks) && mp.toks[mp.idx].Tok == token.COMMA {
			mp.idx++
		}
		mp.idx++ // closing brace we're not using
		return
	}
	var sh []int
	mp.inArray = true
	mp.arrayShape(il.Indices, &sh)
	if len(sh) > 1 {
		mp.startFunc("tensor.Reshape")
		mp.emit(token.LPAREN)
	}
	mp.startFunc("tensor.New" + fun + "FromValues")
	mp.emit(token.LPAREN)
	mp.emit(token.IDENT, "[]"+typ)
	mp.addToken(token.LBRACE)
	mp.exprList(il.Indices)
	mp.trailingComma()
	mp.emit(token.RBRACE) // on the line of the last element
	mp.idx++
	mp.emitMulti(token.ELLIPSIS, token.RPAREN)
	mp.endFunc()
	if len(sh) > 1 {
		mp.emit(token.COMMA)
		nsh := len(sh)
		for i, s := range sh {
			mp.emit(token.INT, fmt.Sprintf("%d", s))
			if i < nsh-1 {
				mp.emit(token.COMMA)
			}
		}
		mp.emit(token.RPAREN)
		mp.endFunc()
	}
	mp.inArray = false
}

func (mp *mathParse) arrayShape(ex []ast.Expr, sh *[]int) {
	n := len(ex)
	if n == 0 {
		return
	}
	*sh = append(*sh, n)
	for i := range n {
		if il, ok := ex[i].(*ast.IndexListExpr); ok {
			mp.arrayShape(il.Indices, sh)
			return
		}
	}
}

// nofun = do not accept a function version, just a method
var numpyFuncs = map[string]funWrap{
	"array":    {"tensor.NewFromValues", ""},
	"zeros":    {"tensor.NewFloat64", ""},
	"full":     {"tensor.NewFloat64Full", ""},
	"ones":     {"tensor.NewFloat64Ones", ""},
	"rand":     {"tensor.NewFloat64Rand", ""},
	"arange":   {"tensor.NewIntRange", ""},
	"linspace": {"tensor.NewFloat64SpacedLinear", ""},
	"reshape":  {"tensor.Reshape", ""},
	"copy":     {"tensor.Clone", ""},
	"get":      {"tensorfs.Get", ""},
	"set":      {"tensorfs.Set", ""},
	"setcp":    {"tensorfs.SetCopy", ""},
	"exists":   {"tensorfs.ExistsTensor", ""},
	"pwd":      {"tensorfs.PwdTensor", ""},
	"join":     {"tensorfs.JoinPath", ""},
	"flatten":  {"tensor.Flatten", "nofun"},
	"squeeze":  {"tensor.Squeeze", "nofun"},

	"unique":        {"tensor.Unique", ""},
	"unique_counts": {"tensor.UniqueCounts", ""},
	"isin":          {"tmath.IsIn", ""},
	"where":         {"tmath.Where", ""},
	"argwhere":      {"tensor.ArgWhere", ""},
	"argmax":        {"tensor.ArgMax", ""},
	"argmin":        {"tensor.ArgMin", ""},
	"sort":          {"tensor.Sorted", ""},
	"argsort":       {"tensor.ArgSort", ""},

	"concatenate":  {"tensor.Concatenate", ""},
	"stack":        {"tensor.Stack", ""},
	"vstack":       {"tensor.VStack", ""},
	"hstack":       {"tensor.HStack", ""},
	"column_stack": {"tensor.ColumnStack", ""},
	"tile":         {"tensor.Tile", ""},
	"meshgrid":     {"tensor.Meshgrid", ""},

	"clip":    {"tmath.Clip", ""},
	"cumsum":  {"tmath.CumSum", ""},
	"cumprod": {"tmath.CumProd", ""},
	"diff":    {"tmath.Diff", ""},
	"maximum": {"tmath.Max", ""},
	"minimum": {"tmath.Min", ""},

	"eye":      {"matrix.Identity", ""},
	"identity": {"matrix.Identity", ""},
	"diag":     {"matrix.Diag", ""},
	"trace":    {"matrix.Trace", ""},
	"tri":      {"matrix.Tri", ""},
	"tril":     {"matrix.TriL", ""},
	"triu":     {"matrix.TriU", ""},
}

// linalgFuncs are the functions of the linalg package of NumPy, called as
// linalg.inv(a) etc.
var linalgFuncs = map[string]string{
	"inv":         "matrix.Inverse",
	"pinv":        "matrix.PseudoInverse",
	"det":         "matrix.Det",
	"solve":       "matrix.Solve",
	"lstsq":       "matrix.Solve",
	"svd":         "matrix.SVDFactors",
	"eig":         "matrix.Eig",
	"eigh":        "matrix.EigSym",
	"cholesky":    "matrix.Cholesky",
	"qr":          "matrix.QR",
	"lu":          "matrix.LU",
	"matrix_rank": "matrix.Rank",
	"norm":        "matrix.Norm",
}

func (mp *mathParse) callExpr(ex *ast.CallExpr) {
	if isConversion(ex) {
		mp.conversion(ex)
		return
	}
	if mp.isGoExpr(ex) { // a call of a Go function or method, as v.Len()
		mp.goExprOut(ex)
		return
	}
	switch x := ex.Fun.(type) {
	case *ast.Ident:
		if mp.state.math.canCall(x.Name) || (x.Name == "copy" && len(ex.Args) == 2) || x.Name == "append" || x.Name == "make" || x.Name == "new" || x.Name == "cap" {
			mp.callGoFunc(ex)
			return
		}
		if fw, ok := numpyProps[x.Name]; ok && len(ex.Args) == 1 && fw.wrap != "nofun" {
			mp.callPropFun(ex, fw)
			return
		}
		if stat, ok := isReduction(x.Name, len(ex.Args)); ok {
			mp.reduceFunc(stat, ex.Args)
			return
		}
		if (x.Name == "max" || x.Name == "min") && len(ex.Args) > 2 && !ex.Ellipsis.IsValid() {
			mp.maxFunc("tmath."+strings.ToUpper(x.Name[:1])+x.Name[1:], ex)
			return
		}
		mp.callName(x.Name, "")
	case *ast.SelectorExpr:
		fun := x.Sel.Name
		if lf, ok := isLinalg(x); ok {
			mp.startFunc(lf)
			mp.idx += 3
			mp.addToken(token.LPAREN)
			break
		}
		if fw, ok := numpyFuncs[fun]; ok {
			if strings.HasPrefix(fw.fun, "tensorfs.") { // which are not methods
				mp.callOther(ex)
			} else {
				mp.callPropSelFun(ex, x.X, fw)
			}
			return
		}
		if stat, ok := reductions[fun]; ok && len(ex.Args) <= 1 {
			mp.reduceMethod(stat, x.X, ex.Args)
			return
		}
		pkg, ok := x.X.(*ast.Ident)
		if !ok {
			mp.callOther(ex)
			return
		}
		mp.callName(fun, pkg.Name)
	default:
		mp.callOther(ex)
		return
	}
	mp.argsList(ex.Args)
	if ex.Ellipsis.IsValid() {
		mp.addCur()
	}
	mp.addToken(token.RPAREN)
	mp.endFunc()
}

// reductions are the statistics of the NumPy style reductions of all the
// values of a tensor to one, as in max(a) or a.max(), or of the values along
// an axis, as in sum(a, 0) or a.max(0), with [stats.Reduce]. With two args,
// max and min are the element-wise tmath functions (maximum and minimum).
var reductions = map[string]string{
	"max":    "StatMax",
	"min":    "StatMin",
	"sum":    "StatSum",
	"prod":   "StatProd",
	"mean":   "StatMean",
	"std":    "StatStd",
	"sem":    "StatSem",
	"median": "StatMedian",
	"count":  "StatCount",
}

// isReduction returns the statistic of the reduction function of the given
// name, if it is one with the given number of args: the tensor, and an
// optional axis, except for max and min, whose two args are tensors.
func isReduction(name string, nargs int) (string, bool) {
	stat, ok := reductions[name]
	if !ok {
		return "", false
	}
	if nargs == 1 || (nargs == 2 && name != "max" && name != "min") {
		return stat, true
	}
	return "", false
}

// isLinalg returns the Go function of the given selector of the function
// of the linalg package of NumPy, as linalg.inv, if it is one.
func isLinalg(x *ast.SelectorExpr) (string, bool) {
	pkg, ok := x.X.(*ast.Ident)
	if !ok || pkg.Name != "linalg" {
		return "", false
	}
	lf, ok := linalgFuncs[x.Sel.Name]
	return lf, ok
}

// reduceFunc transpiles a reduction function call, as max(a) or sum(a, 0),
// of the given statistic, with [stats.Reduce].
func (mp *mathParse) reduceFunc(stat string, args []ast.Expr) {
	mp.startFunc("stats.Reduce").nargs = len(args) + 1
	mp.idx++ // the name
	mp.addToken(token.LPAREN)
	mp.expr(args[0])
	mp.nextArg()
	mp.emit(token.COMMA)
	mp.emit(token.IDENT, "stats."+stat)
	if len(args) > 1 {
		mp.nextArg()
		mp.addToken(token.COMMA)
		mp.expr(args[1])
	}
	mp.addToken(token.RPAREN)
	mp.endFunc()
}

// reduceMethod transpiles a reduction method call on the given tensor, as
// a.max() or a.max(0), of the given statistic, with [stats.Reduce].
func (mp *mathParse) reduceMethod(stat string, recv ast.Expr, args []ast.Expr) {
	mp.startFunc("stats.Reduce").nargs = len(args) + 2
	mp.emit(token.LPAREN)
	mp.expr(recv)
	mp.nextArg()
	mp.emit(token.COMMA)
	mp.emit(token.IDENT, "stats."+stat)
	mp.idx += 2 // the . and the name
	if len(args) > 0 {
		mp.nextArg()
		mp.addToken(token.COMMA) // at the (
		mp.expr(args[0])
	} else {
		mp.idx++ // the (
	}
	mp.addToken(token.RPAREN)
	mp.endFunc()
}

// maxFunc transpiles a call of max or min, with the given name of the
// function, of more than two args, as calls for the first two, and then with
// each of the others.
func (mp *mathParse) maxFunc(fun string, ex *ast.CallExpr) {
	mp.idx += 2 // the name and (
	n := len(ex.Args)
	for range n - 2 {
		mp.emit(token.IDENT, fun)
		mp.emit(token.LPAREN)
	}
	mp.startFunc(fun)
	mp.emit(token.LPAREN)
	for i, a := range ex.Args {
		if i > 0 {
			mp.addToken(token.COMMA)
		}
		mp.expr(a)
		if i > 0 && i < n-1 {
			mp.emit(token.RPAREN)
		}
	}
	mp.trailingComma()
	mp.addToken(token.RPAREN)
	mp.endFunc()
}

// callGoFunc transpiles a call of a Go function of the code or a Go builtin,
// that has a name that math mode can also have a function of. The sizes of
// make are ints.
func (mp *mathParse) callGoFunc(ex *ast.CallExpr) {
	name := ex.Fun.(*ast.Ident).Name
	elem := "" // of the slice of append
	if name == "append" && len(ex.Args) > 1 && !ex.Ellipsis.IsValid() {
		typ, _, _ := mp.goType(ex.Args[0])
		elem = elemType(typ)
	}
	mp.addCur() // name
	mp.addToken(token.LPAREN)
	for i, a := range ex.Args {
		mp.copyTo(exprPos(a))
		switch {
		case i == 0 && (name == "make" || name == "new"): // the type
			mp.copyNode(a)
		case name == "make":
			mp.intExpr(a)
		case i == 0 && name == "append":
			if ix, ok := a.(*ast.IndexExpr); ok && mp.isGoIndex(ix) {
				mp.goIndex(ix)
			} else {
				mp.anyExpr(a)
			}
		case i > 0 && basicTypes[elem] && !mp.isGoOrConst(a):
			mp.convertTo(elem, a)
		default:
			pr, ok := mp.state.math.param(name, i)
			if ok && !ex.Ellipsis.IsValid() {
				mp.paramArg(pr, a)
			} else {
				mp.goArg(a)
			}
		}
	}
	mp.copyNode(ex)
}

// paramArg transpiles the given arg for the given parameter of a function of
// the code, converting it to its type if that is a tensor or a basic type.
func (mp *mathParse) paramArg(pr mathParam, a ast.Expr) {
	isGo := mp.isGoOrConst(a)
	switch {
	case pr.kind == mathTensor && (isGo || mp.needsToTensor(a)):
		mp.toTensor(a)
	case isGo || mp.canBeAny(a):
		mp.goArg(a)
	case pr.typ == "bool":
		mp.cond(a)
	case basicTypes[pr.typ]:
		mp.convertTo(pr.typ, a)
	case pr.goOnly:
		if ix, ok := a.(*ast.IndexExpr); ok && mp.isGoIndex(ix) {
			mp.goIndex(ix)
			return
		}
		mp.goArg(a)
	default:
		mp.goArg(a)
	}
}

// goArg transpiles the given expression as an arg of a Go function, or
// another Go value, such as that of a case of a switch.
func (mp *mathParse) goArg(ex ast.Expr) {
	mp.startFunc("", true)
	mp.argExpr(ex)
	mp.endFunc()
}

// isGoOrConst returns whether the given expression is a Go value, including a
// constant.
func (mp *mathParse) isGoOrConst(ex ast.Expr) bool {
	g, _ := mp.goExpr(ex)
	return g
}

// callOther transpiles a call of a function that is not named, such as
// a method of an expression or a function value, whose args can be any
// values.
func (mp *mathParse) callOther(ex *ast.CallExpr) {
	mp.startFunc("", true)
	if ix, ok := ex.Fun.(*ast.IndexExpr); ok { // a generic function, or an element that is a function
		mp.copyNode(ix)
	} else {
		mp.expr(ex.Fun)
	}
	mp.addToken(token.LPAREN)
	mp.argsList(ex.Args)
	if ex.Ellipsis.IsValid() {
		mp.addCur()
	}
	mp.addToken(token.RPAREN)
	mp.endFunc()
}

// callIsTensor returns whether the given call returns a tensor: a numpy
// style function or property, or a registered tensor function that returns
// one (see [tensor.Funcs]).
func (mp *mathParse) callIsTensor(ex *ast.CallExpr) bool {
	switch x := ex.Fun.(type) {
	case *ast.Ident:
		if isConversion(ex) || mp.state.math.isFunc(x.Name) {
			return false
		}
		if fw, ok := numpyProps[x.Name]; ok && fw.wrap != "nofun" {
			return true
		}
		if _, ok := numpyFuncs[x.Name]; ok {
			return true
		}
		if _, ok := isReduction(x.Name, len(ex.Args)); ok {
			return true
		}
		return funcReturnsTensor("tmath."+x.Name) || funcReturnsTensor("tmath."+strings.ToUpper(x.Name[:1])+x.Name[1:])
	case *ast.SelectorExpr:
		if _, ok := isLinalg(x); ok {
			return true
		}
		if _, ok := numpyFuncs[x.Sel.Name]; ok {
			return true
		}
		if _, ok := reductions[x.Sel.Name]; ok && len(ex.Args) <= 1 {
			return true
		}
		if pkg, ok := x.X.(*ast.Ident); ok {
			return funcReturnsTensor(pkg.Name + "." + x.Sel.Name)
		}
	}
	return false
}

// funcReturnsTensor returns whether the registered tensor function of the
// given name returns a tensor.
func funcReturnsTensor(name string) bool {
	fn, err := tensor.FuncByName(name)
	if err != nil {
		return false
	}
	ft := reflect.TypeOf(fn.Fun)
	return ft.NumOut() > 0 && ft.Out(0).Implements(reflect.TypeFor[tensor.Tensor]())
}

// this calls a "prop" function like ndim(a) on the object.
func (mp *mathParse) callPropFun(cf *ast.CallExpr, fw funWrap) {
	ellip := fw.wrapFunc(mp)
	mp.idx += 2
	_, isLit := ast.Unparen(cf.Args[0]).(*ast.BasicLit)
	if len(cf.Args) == 1 && fw.fun == "Len()" && (isLit || mp.needsToTensor(cf.Args[0])) {
		// it can be any Go value that has a len
		mp.emit(token.IDENT, "tensor.AnyLen")
		mp.emit(token.LPAREN)
		mp.anyExpr(cf.Args[0])
		mp.addToken(token.RPAREN)
	} else {
		for _, a := range cf.Args { // this is the tensor
			mp.propExpr(a)
		}
		mp.addToken(token.PERIOD)
		mp.emit(token.IDENT, fw.fun)
	}
	if ellip {
		mp.emit(token.ELLIPSIS)
	}
	mp.emit(token.RPAREN)
	mp.endFunc()
}

// this calls global function through selector like: a.reshape()
func (mp *mathParse) callPropSelFun(cf *ast.CallExpr, ex ast.Expr, fw funWrap) {
	mp.startFunc(fw.fun).argOffset = 1 // the receiver is the first arg
	mp.emit(token.LPAREN)              // use the (
	mp.expr(ex)
	mp.idx += 2
	if len(cf.Args) > 0 {
		mp.nextArg() // did first
		mp.addToken(token.COMMA)
		mp.argsList(cf.Args)
	} else {
		mp.idx++
	}
	mp.addToken(token.RPAREN)
	mp.endFunc()
}

// callName starts the call of a named function, of the given package if
// non-empty, up to its opening paren: a numpy style function, a registered
// tensor function (see [tensor.Funcs]), including those of tmath, which
// are used without a package and lowercase, or another Go function.
func (mp *mathParse) callName(funName, pkgName string) {
	if fw, ok := numpyFuncs[funName]; ok {
		mp.startFunc(fw.fun)
		mp.addToken(token.LPAREN) // use the (
		mp.idx++                  // paren too
		return
	}
	nameToks := 1
	name := funName
	var err error // validate name
	if pkgName != "" {
		nameToks = 3
		name = pkgName + "." + funName
		_, err = tensor.FuncByName(name)
	} else { // non-package qualified names are _only_ in tmath! can be lowercase
		_, err = tensor.FuncByName("tmath." + funName)
		if err != nil {
			upName := strings.ToUpper(funName[:1]) + funName[1:] // first letter uppercased
			if _, err = tensor.FuncByName("tmath." + upName); err == nil {
				funName = upName
			}
		}
		if err == nil { // registered, must be in tmath
			name = "tmath." + funName
		}
	}
	mp.startFunc(name)
	if err != nil { // not a registered tensor function: no arg conversions
		mp.funcs.Peek().Args = nil
	}
	mp.idx += nameToks
	mp.addToken(token.LPAREN)
}

// basic ident replacements
var consts = map[string]string{
	"newaxis": "tensor.NewAxis",
	"pi":      "tensor.NewFloat64Scalar(math.Pi)",
}

// isConst returns whether the given name is one of [consts], and not
// of a variable of the code.
func (mp *mathParse) isConst(name string) bool {
	_, ok := consts[name]
	return ok && !mp.state.math.isDeclared(name)
}

func (mp *mathParse) ident(id *ast.Ident) {
	if id == nil {
		return
	}
	if mp.isConst(id.Name) {
		mp.emit(token.IDENT, consts[id.Name])
		mp.idx++
		return
	}
	mp.addCur()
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

// isGoStmts returns whether the given code is valid Go statements.
func isGoStmts(code string) bool {
	_, err := parser.ParseFile(token.NewFileSet(), "", "package p; func _() {"+code+"\n}", parser.SkipObjectResolution)
	return err == nil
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
