// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"cmp"
	"fmt"
	"go/ast"
	"go/token"
	"slices"
	"strings"

	"cogentcore.org/core/base/stack"
	"cogentcore.org/lab/goal/transpile/goalparser"
)

// generator generates the Go code of the syntax tree of Goal source code, in
// the order of the source. The method for a node starts with the position
// of the output at the start of the node, and ends with it at the end of it.
type generator struct {
	*output

	state *State
	file  *goalparser.File

	// math is whether the current code is in math mode.
	math bool

	// caseExpr generates the expressions of the cases of the current switch
	// in math mode.
	caseExpr func(ex ast.Expr)

	// names is what is known about the variables of the code.
	names *mathNames

	// scopes has the types of the variables of the code, or nil if there are
	// no types: see [State.Types].
	scopes *typeScope

	// start is the start of the code of the current statement.
	start outputPos

	// typeSwitch is the header of the current type switch, in the source.
	typeSwitch string

	// depth is the depth of the current block, for names.
	depth int

	// funcs has info about the functions whose args are being generated in
	// math mode, with the current one at the top.
	funcs stack.Stack[*funcInfo]

	// inArray is whether an array literal of math mode is being generated.
	inArray bool

	// types are the index expressions that are types or generic functions,
	// as opposed to an element of a tensor.
	types map[ast.Expr]bool

	// breaks are the lines after which a chunk ends.
	breaks []int

	// scope are the statements that the names that the current statement
	// defines are for: those after it in its block, or the rest of the
	// statement that it is the first part of.
	scope []ast.Stmt

	// commandText has the parts of the source that are the text of commands,
	// not Go tokens, as start and end offsets.
	commandText [][2]int

	errs []generatorError
}

// generatorError is an error at a position in the source.
type generatorError struct {
	pos token.Pos
	msg string
}

// parserConfig returns the configuration of the parser, for code that starts
// in math mode or not.
func parserConfig(math bool) goalparser.Config {
	return goalparser.Config{Math: math, Line: lineKind, MathCommand: isTensorfsCommand}
}

// newGenerator returns a new generator for the given source, which starts in
// math mode or not.
func newGenerator(st *State, src string, math bool) *generator {
	f := goalparser.Parse(src, parserConfig(math))
	gn := &generator{
		output: newOutput(src, f.Removed()), state: st, file: f, names: &st.math,
		types: map[ast.Expr]bool{},
	}
	gn.caseExpr = gn.goArg
	if st.Types != nil {
		gn.scopes = &typeScope{Types: st.Types, objs: slices.Clone(st.scopeObjects)}
		for i := range gn.scopes.objs {
			gn.scopes.objs[i].isPrevious = true
		}
	}
	return gn
}

// generate generates the code of the source.
func (gn *generator) generate() {
	gn.declareDecls()
	for i, st := range gn.file.Stmts {
		gn.scope = gn.file.Stmts[i+1:]
		gn.copyTo(st.Pos())
		gn.stmt(st)
		if ds, ok := st.(*ast.DeclStmt); ok && !gn.file.IsMath(st) {
			gd, ok := ds.Decl.(*ast.GenDecl)
			if from, to := gn.lineOf(offset(st.Pos())), gn.lineOf(offset(st.End())-1); ok && gd.Tok != token.TYPE && from != to {
				gn.breaks = append(gn.breaks, to)
			}
		}
	}
	gn.finish()
	slices.SortStableFunc(gn.errs, func(a, b generatorError) int { return cmp.Compare(a.pos, b.pos) })
}

// addError adds an error at the given position in the source.
func (gn *generator) addError(pos token.Pos, msg string) {
	gn.errs = append(gn.errs, generatorError{pos, msg})
}

// usedText records that the given part of the source is the text of a command,
// for which the code is generated.
func (gn *generator) usedText(from, to token.Pos) {
	gn.commandText = append(gn.commandText, [2]int{offset(from), offset(to)})
	gn.moveTo(to)
}

// copyNode copies the source up to the end of the given node, as Go code.
func (gn *generator) copyNode(n ast.Node) { gn.copyTo(n.End()) }

// stmtList generates the given statements.
func (gn *generator) stmtList(sts []ast.Stmt) {
	for i, st := range sts {
		gn.scope = sts[i+1:]
		gn.copyTo(st.Pos())
		gn.stmt(st)
	}
}

// stmt generates the given statement, in the mode that it is in.
func (gn *generator) stmt(st ast.Stmt) {
	start := gn.start
	gn.start = gn.outputPos()
	defer func() { gn.start = start }()
	switch x := st.(type) {
	case *goalparser.ShellStmt:
		gn.shellStmt(x)
	case *goalparser.CommandDef:
		gn.emit(fmt.Sprintf("goalrun.AddCommand(%q, func(args ...string) ", x.Name))
		gn.skipTo(x.Body.Lbrace)
		gn.depth++
		if gn.scopes != nil {
			gn.scopes.declareStmts("args := []string{}", gn.depth)
		}
		gn.block(x.Body)
		gn.endScope()
		if x.Body.Rbrace.IsValid() {
			gn.emit(")")
		}
	case *goalparser.GoLine:
		if len(x.List) > 0 {
			gn.skipTo(x.List[0].Pos())
			gn.stmtList(x.List)
		}
		gn.skipTo(x.End())
	case *goalparser.MathCommand:
		gn.mathCommand(x)
	case *goalparser.PackageClause:
		gn.copyNode(x)
	case *goalparser.StrayToken: // see State.updateBrackets for its error
		gn.copyNode(x)
	case *goalparser.BadStmt:
		gn.badStmt(x)
	default:
		math := gn.math
		gn.math = gn.file.IsMath(st)
		gn.node(st)
		gn.math = math
		switch x := st.(type) {
		case *ast.AssignStmt:
			if x.Tok == token.DEFINE {
				gn.declareTypes("")
			}
		case *ast.DeclStmt:
			if gd, ok := x.Decl.(*ast.GenDecl); ok && !gn.isDeclared(gd) {
				gn.declareTypes("")
			}
		}
	}
}

// isDeclared returns whether [generator.declareDecls] declared what the given
// declaration does.
func (gn *generator) isDeclared(gd *ast.GenDecl) bool {
	if gn.scopes == nil || gn.depth > 0 {
		return false
	}
	return gd.Tok == token.IMPORT || gd.Tok == token.TYPE && slices.ContainsFunc(gd.Specs, func(sp ast.Spec) bool {
		ts, ok := sp.(*ast.TypeSpec)
		return ok && gn.scopes.declared[ts.Name.Name]
	})
}

// declareTypes declares the types of the variables that the current statement
// declares, in the code that is generated for it so far, which the given text
// completes.
func (gn *generator) declareTypes(end string) {
	if gn.scopes == nil || gn.depth == 0 && !gn.state.FuncToVar { // has those of the package
		return
	}
	gn.scopes.declareStmts(gn.textFrom(gn.start)+end, gn.depth)
}

// badStmt generates a statement with a syntax error, which is copied as it is,
// except for the statements of the blocks in it. The error is one of math mode,
// as Go has its own errors for those of Go code.
func (gn *generator) badStmt(x *goalparser.BadStmt) {
	math := gn.file.IsMath(x)
	if math {
		var names []string
		for _, t := range TokensFromString(gn.text(x.Pos(), x.End())) {
			if t.Tok == token.IDENT {
				names = append(names, t.Str)
				continue
			}
			if t.Tok == token.DEFINE {
				for _, nm := range names {
					gn.names.declare(nm, gn.depth, mathUnknown, "")
				}
			}
			if t.Tok != token.COMMA {
				break
			}
		}
	}
	if (math || !x.Err.Go) && !isGoStmts(gn.text(x.Pos(), x.End())) {
		gn.addError(x.Err.Pos, x.Err.Msg)
	}
	for _, b := range x.Blocks {
		gn.cases(b, gn.goArg) // it can be that of a switch
	}
	gn.copyNode(x)
}

// block generates a block of statements, up to its closing brace, which it does
// not have if the source ends in it.
func (gn *generator) block(b *ast.BlockStmt) {
	if b == nil {
		return
	}
	gn.copyTo(b.Lbrace + 1)
	gn.depth++
	gn.stmtList(b.List)
	gn.endScope()
	if b.Rbrace.IsValid() {
		gn.copyTo(b.Rbrace + 1)
	}
}

// endScope ends the scope of the names of the current depth.
func (gn *generator) endScope() {
	gn.depth--
	gn.names.endBlocks(gn.depth)
	if gn.scopes != nil {
		gn.scopes.endBlocks(gn.depth)
	}
}

// funcName generates the start of a function declaration, up to its params,
// which defines a variable with FuncToVar.
func (gn *generator) funcName(fd *ast.FuncDecl) {
	if fd.Recv == nil {
		gn.names.declareFunc(fd.Name.Name, gn.depth, fd.Type)
		if gn.scopes != nil && gn.state.FuncToVar && !gn.scopes.declared[fd.Name.Name] {
			gn.scopes.declareStmts(fd.Name.Name+" := "+gn.text(fd.Type.Pos(), fd.Type.Pos()+4)+gn.text(fd.Type.Params.Pos(), fd.Type.End())+"{}", gn.depth)
		}
		if gn.state.FuncToVar && fd.Type.TypeParams == nil {
			gn.emitAt(fd.Name.Name, fd.Name.Pos())
			gn.emit(" := func")
			gn.skipTo(fd.Type.Params.Pos())
		}
	}
}

// node generates a node of the syntax tree, which is copied as it is, except
// for what is not Go in it. In math mode, this is for statements, and for the
// expressions that are known to be Go, in which only conversions are
// generated: see [generator.expr] for others.
func (gn *generator) node(n ast.Node) {
	goalparser.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *goalparser.ShellStmt, *goalparser.CommandDef, *goalparser.GoLine, *goalparser.MathCommand,
			*goalparser.PackageClause, *goalparser.StrayToken, *goalparser.BadStmt:
			gn.copyTo(n.Pos())
			gn.stmt(n.(ast.Stmt))
		case *goalparser.ShellExpr:
			gn.copyTo(x.Pos())
			gn.shellExpr(x)
		case *goalparser.MathExpr:
			gn.copyTo(x.Pos())
			gn.mathExpr(x)

		case *ast.FuncDecl:
			gn.funcName(x)
			if gn.scopes != nil {
				gn.scopes.funcDecl = gn.scopes.declaredFunc(x)
			}
			gn.function(x.Recv, x.Type, x.Body)
		case *ast.FuncLit:
			gn.function(nil, x.Type, x.Body)
		case *ast.BlockStmt:
			gn.block(x)
		case *ast.LabeledStmt:
			gn.copyTo(x.Stmt.Pos())
			gn.stmt(x.Stmt)
		case *ast.IfStmt:
			rest := *x
			rest.Init = nil
			gn.depth++
			gn.initStmt(x.Init, &rest, "; true {}")
			gn.part(x.Cond, gn.cond)
			gn.block(x.Body)
			if x.Else != nil {
				gn.copyTo(x.Else.Pos())
				gn.stmt(x.Else)
			}
			gn.endScope()
		case *ast.ForStmt:
			gn.depth++
			if gn.math {
				gn.forHeader(x)
			} else {
				gn.nodes(x.Init)
				gn.declareTypes("; ; {}")
				gn.nodes(x.Cond, x.Post)
			}
			gn.block(x.Body)
			gn.endScope()
		case *ast.RangeStmt:
			if gn.math {
				gn.rangeHeader(x)
			} else {
				gn.node(x.X)
				gn.depth++
				if x.Tok == token.DEFINE {
					gn.hideNames(x.Key, x.Value)
				}
			}
			if x.Tok == token.DEFINE {
				gn.copyTo(x.Body.Lbrace)
				gn.declareTypes("{}")
			}
			gn.block(x.Body)
			gn.endScope()
		case *ast.SwitchStmt:
			rest := *x
			rest.Init = nil
			gn.depth++
			gn.initStmt(x.Init, &rest, "; {}")
			gn.part(x.Tag, gn.switchTag)
			prev := gn.typeSwitch
			gn.typeSwitch = ""
			if x.Tag == nil {
				gn.cases(x.Body, gn.cond)
			} else {
				gn.cases(x.Body, gn.goArg)
			}
			gn.typeSwitch = prev
			gn.endScope()
		case *ast.TypeSwitchStmt:
			rest := *x
			rest.Init = nil
			gn.depth++
			gn.initStmt(x.Init, &rest, "; {}")
			gn.goHeader(x.Assign)
			prev := gn.typeSwitch
			gn.typeSwitch = gn.text(x.Assign.Pos(), x.Assign.End())
			gn.cases(x.Body, func(ex ast.Expr) { gn.copyNode(ex) })
			gn.typeSwitch = prev
			gn.endScope()
		case *ast.SelectStmt:
			prev := gn.typeSwitch
			gn.typeSwitch = ""
			gn.cases(x.Body, nil)
			gn.typeSwitch = prev
		case *ast.CaseClause:
			for _, ex := range x.List {
				gn.part(ex, gn.caseExpr)
			}
			if gn.scopes != nil && gn.typeSwitch != "" {
				gn.scopes.declareStmts("switch "+gn.typeSwitch+" {"+gn.text(x.Pos(), x.Colon)+":}", gn.depth+1)
			}
			gn.clauseBody(x.Colon, x.Body)
		case *ast.CommClause:
			gn.depth++
			gn.goHeader(x.Comm)
			gn.depth--
			if gn.scopes != nil && x.Comm != nil {
				gn.scopes.declareStmts("select {"+gn.text(x.Pos(), x.Colon)+":}", gn.depth+1)
			}
			gn.clauseBody(x.Colon, x.Body)

		default:
			if gn.math {
				return gn.mathNode(n)
			}
			return gn.goNode(n)
		}
		return false
	})
	if n.End() > gn.pos() {
		gn.copyNode(n)
	}
}

// nodes generates the given nodes, any of which can be nil.
func (gn *generator) nodes(nodes ...ast.Node) {
	for _, n := range nodes {
		if n != nil {
			gn.copyTo(n.Pos())
			gn.node(n)
		}
	}
}

// part generates an expression of a statement, if any, with the given function
// in math mode.
func (gn *generator) part(ex ast.Expr, math func(ex ast.Expr)) {
	switch {
	case ex == nil:
	case gn.math:
		gn.copyTo(ex.Pos())
		math(ex)
	default:
		gn.node(ex)
	}
}

// initStmt generates the first statement of the header of a statement, if any,
// given the rest of that statement, and the code that completes it for
// [generator.declareTypes].
func (gn *generator) initStmt(init, rest ast.Stmt, end string) {
	if init != nil {
		gn.scope = []ast.Stmt{rest}
		gn.nodes(init)
		gn.declareTypes(end)
	}
}

// goHeader generates the statement of a type switch or of a case of a select,
// if any, which is Go in math mode too.
func (gn *generator) goHeader(st ast.Stmt) {
	if !gn.math {
		gn.nodes(st)
	} else if as, ok := st.(*ast.AssignStmt); ok && as.Tok == token.DEFINE {
		gn.goDefine(as)
	}
}

// cases generates the body of a switch or select statement, with the given
// function for the expressions of its cases in math mode.
func (gn *generator) cases(body *ast.BlockStmt, expr func(ex ast.Expr)) {
	prev := gn.caseExpr
	gn.caseExpr = expr
	gn.block(body)
	gn.caseExpr = prev
}

// clauseBody generates the statements of a case, after its colon.
func (gn *generator) clauseBody(colon token.Pos, body []ast.Stmt) {
	gn.copyTo(colon + 1)
	gn.depth++
	gn.stmtList(body)
	gn.endScope()
}

// function generates the body of a function, after its receiver and params,
// which are declared in it. In math mode, one on a single line is plain Go, such
// as the function of a sort.
func (gn *generator) function(recv *ast.FieldList, ft *ast.FuncType, body *ast.BlockStmt) {
	if body == nil || gn.math && gn.isOneLine(body) {
		return
	}
	gn.depth++
	if gn.math {
		gn.names.declareParams(recv, gn.depth)
		gn.names.declareParams(ft.Params, gn.depth)
	} else {
		for _, fl := range []*ast.FieldList{recv, ft.Params, ft.Results} {
			if fl == nil {
				continue
			}
			for _, fd := range fl.List {
				for _, id := range fd.Names {
					gn.hideNames(id)
				}
			}
		}
	}
	gn.names.addFunc(ft, gn.depth)
	if gn.scopes != nil {
		if sig := gn.scopes.funcDecl; sig != nil {
			gn.scopes.funcDecl = nil
			gn.scopes.declareSignature(sig, gn.depth)
		} else {
			gn.scopes.declareFunc(recv, ft, gn.depth)
		}
	}
	inArray := gn.inArray
	gn.inArray = false
	gn.startFunc("", true) // the args of the function it is in are not those of its calls
	gn.block(body)
	gn.endFunc()
	gn.inArray = inArray
	gn.endScope()
}

////////  Go code

// goNode is [generator.node] for a node of Go code that can have what is not
// Go: the elements of a tensor. It also records the variables that it defines.
// It returns whether to generate the nodes in it.
func (gn *generator) goNode(n ast.Node) bool {
	switch x := n.(type) {
	case *ast.ValueSpec:
		for _, id := range x.Names {
			gn.hideNames(id)
		}
	case *ast.AssignStmt:
		if x.Tok == token.DEFINE {
			gn.goDefine(x)
		}
		if len(x.Lhs) == 1 && len(x.Rhs) == 1 {
			if fun, ok := setFuncs[x.Tok]; ok && gn.isTensorIndex(x.Lhs[0]) {
				gn.tensorIndex(x.Lhs[0].(*ast.IndexListExpr), fun, x.Rhs[0])
				return false
			}
		}
	case *ast.UnaryExpr:
		if x.Op == token.AND && gn.isTensorIndex(x.X) {
			gn.copyTo(x.Pos())
			gn.skipTo(x.X.Pos())
			gn.tensorIndex(x.X.(*ast.IndexListExpr), "ValuePtr", nil)
			return false
		}
	case *ast.IndexListExpr:
		if gn.isTensorIndex(x) {
			gn.tensorIndex(x, "Value", nil)
			return false
		}
	case *ast.CallExpr:
		gn.types[ast.Unparen(x.Fun)] = true
		if id, ok := x.Fun.(*ast.Ident); ok && (id.Name == "make" || id.Name == "new") && len(x.Args) > 0 {
			gn.types[x.Args[0]] = true
		}
	case *ast.CompositeLit:
		gn.types[x.Type] = true
	case *ast.StarExpr:
		gn.types[x.X] = gn.types[x]
	}
	return true
}

// hideNames records that the given variables of Go code are not those of the
// same name that are known.
func (gn *generator) hideNames(exs ...ast.Expr) {
	for _, ex := range exs {
		if id, ok := ex.(*ast.Ident); ok && gn.names.isDeclared(id.Name) {
			gn.names.declare(id.Name, gn.depth, mathUnknown, "")
		}
	}
}

// goDefine records the names that the given statement of Go code defines as
// unknown, as they can be of any kind, except for a name defined as a
// literal, such as n := 10, a function or a map, which are Go.
func (gn *generator) goDefine(as *ast.AssignStmt) {
	kind, typ := mathUnknown, ""
	if len(as.Lhs) == 1 && len(as.Rhs) == 1 {
		id, ok := as.Lhs[0].(*ast.Ident)
		if fl, isFunc := as.Rhs[0].(*ast.FuncLit); ok && isFunc {
			gn.names.declareFunc(id.Name, gn.depth, fl.Type)
			return
		}
		if lt := literalType(as.Rhs[0]); lt != "" {
			kind, typ = mathGo, lt
		} else if isMapValue(as.Rhs[0]) {
			kind = mathGo
		}
	}
	for _, l := range as.Lhs {
		if id, ok := l.(*ast.Ident); ok {
			gn.names.declare(id.Name, gn.depth, kind, typ)
		}
	}
}

// predeclaredTypes are the names of the predeclared types of Go.
var predeclaredTypes = map[string]bool{
	"any": true, "bool": true, "byte": true, "comparable": true, "complex64": true, "complex128": true,
	"error": true, "float32": true, "float64": true, "int": true, "int8": true, "int16": true,
	"int32": true, "int64": true, "rune": true, "string": true, "uint": true, "uint8": true,
	"uint16": true, "uint32": true, "uint64": true, "uintptr": true,
}

// isTensorIndex returns whether the given expression of Go code is an element
// of a tensor with several indexes, which Go does not have, as opposed to
// an instance of a generic function or type: one that is called, or has a
// composite literal, or any of whose args is known to be a type, as int, or
// a pointer, slice, map, func, chan, struct or interface type.
func (gn *generator) isTensorIndex(ex ast.Expr) bool {
	x, ok := ex.(*ast.IndexListExpr)
	if !ok || !gn.file.IsIndex(x) || gn.types[x] {
		return false
	}
	for _, ix := range x.Indices {
		switch t := ix.(type) {
		case *ast.StarExpr, *ast.ArrayType, *ast.MapType, *ast.FuncType, *ast.ChanType, *ast.StructType, *ast.InterfaceType:
			return false
		case *ast.Ident:
			if predeclaredTypes[t.Name] {
				return false
			}
		}
	}
	return true
}

// setFuncs are the methods of a tensor for the assignments to an element.
var setFuncs = map[token.Token]string{
	token.ASSIGN:     "Set",
	token.ADD_ASSIGN: "SetAdd",
	token.SUB_ASSIGN: "SetSub",
	token.MUL_ASSIGN: "SetMul",
	token.QUO_ASSIGN: "SetDiv",
}

// tensorIndex generates an element of a tensor in Go code, with several
// indexes, as a call of the given method, with the value that it is set to,
// if any. For 2 to 5 indexes it uses the fixed-arity methods, such as
//
//	x[i, j, k]      -> x.Value3D(int(i), int(j), int(k))
//	x[i, j, k] = v  -> x.Set3D(v, int(i), int(j), int(k))
//	x[i, j, k] += v -> x.SetAdd3D(v, int(i), int(j), int(k))
//	&x[i, j, k]     -> x.ValuePtr3D(int(i), int(j), int(k))
//
// and the variadic Value, Set etc for more indexes. The indexes are converted
// to int, as they can be of any integer type.
func (gn *generator) tensorIndex(x *ast.IndexListExpr, fun string, value ast.Expr) {
	gn.node(x.X)
	if n := len(x.Indices); n <= 5 {
		fun += fmt.Sprintf("%dD", n)
	}
	gn.emit("." + fun + "(")
	if value != nil {
		pos := gn.pos()
		gn.moveTo(value.Pos())
		gn.node(value)
		gn.emit(", ")
		gn.moveTo(pos)
	}
	for i, ix := range x.Indices {
		if i > 0 {
			gn.emit(", ")
		}
		gn.skipTo(ix.Pos())
		gn.emit("int(")
		gn.node(ix)
		gn.emit(")")
	}
	gn.emit(")")
	gn.skipTo(x.End())
	if value != nil {
		gn.skipTo(value.Pos())
		gn.moveTo(value.End())
	}
}

// isFirst returns whether the statement at the given position is the first of
// its line, or after the colon of a case.
func (gn *generator) isFirst(pos token.Pos) bool {
	code := strings.TrimRight(gn.src[:offset(pos)], " \t#")
	return code == "" || code[len(code)-1] == '\n' || code[len(code)-1] == ':'
}
