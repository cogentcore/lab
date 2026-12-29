// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strings"

	"cogentcore.org/lab/goal/transpile/goalparser"
)

// mathNode is [generator.node] for a node in math mode: a statement, or a
// part of a Go expression. It returns whether to generate the nodes in it.
func (gn *generator) mathNode(n ast.Node) bool {
	switch x := n.(type) {
	case *ast.ExprStmt:
		gn.part(x.X, gn.expr)
	case *ast.SendStmt:
		gn.part(x.Chan, gn.expr)
		gn.part(x.Value, gn.expr)
	case *ast.GoStmt:
		gn.part(x.Call, gn.expr)
	case *ast.DeferStmt:
		gn.part(x.Call, gn.expr)
	case *ast.GenDecl:
		gn.genDecl(x)
	case *ast.IncDecStmt:
		gn.incDecStmt(x)
	case *ast.AssignStmt:
		if x.Tok == token.DEFINE {
			gn.defineStmt(x)
		} else {
			gn.assignStmt(x)
		}
	case *ast.ReturnStmt:
		gn.returnStmt(x)

	case *ast.TypeAssertExpr:
		if gn.isTyped(x) || gn.isGoCode(x) {
			return gn.goPart(x)
		}
		gn.copyTo(x.Pos())
		gn.expr(x)
	case *ast.CompositeLit:
		gn.copyTo(x.Pos())
		gn.compositeLit(x)
	case *ast.CallExpr:
		if !isConversion(x) {
			return gn.goPart(x)
		}
		gn.copyTo(x.Pos())
		gn.conversion(x)
	case ast.Expr:
		return gn.goPart(x)
	default:
		return true
	}
	return false
}

// mathExpr generates the math expressions in Go code, as in #a * b#.
func (gn *generator) mathExpr(x *goalparser.MathExpr) {
	math := gn.math
	gn.math = true
	gn.skipTo(x.List[0].Pos())
	gn.exprList(x.List)
	gn.skipTo(x.End())
	gn.math = math
}

// isOneLine returns whether the given block is complete and on one line.
func (gn *generator) isOneLine(b *ast.BlockStmt) bool {
	return b.Rbrace.IsValid() && !strings.Contains(gn.text(b.Lbrace, b.Rbrace), "\n")
}

// isGoStmts returns whether the given code is valid Go statements.
func isGoStmts(code string) bool {
	_, err := parser.ParseFile(token.NewFileSet(), "", "package p; func _() {"+code+"\n}", parser.SkipObjectResolution)
	return err == nil
}

// genDecl generates a var, const or type declaration, which is plain Go.
// The variables of basic types, and of untyped Go values, are Go values.
func (gn *generator) genDecl(gd *ast.GenDecl) {
	if gd.Tok == token.TYPE || gd.Tok == token.IMPORT {
		gn.copyNode(gd)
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
				if vt, g, _ := gn.goType(vs.Values[i]); g {
					kind, typ = mathGo, defaultType(vt)
				}
			}
			gn.names.declare(nm.Name, gn.depth, kind, typ)
		}
		for _, v := range vs.Values {
			gn.nodes(v)
		}
	}
	gn.copyNode(gd)
}

// forHeader generates the header of a for loop, whose init and post statements are plain
// Go, so that its variables are Go values, and whose condition is a
// condition (see [generator.cond]).
func (gn *generator) forHeader(x *ast.ForStmt) {
	if x.Init != nil {
		as, ok := x.Init.(*ast.AssignStmt)
		if ok && as.Tok == token.DEFINE {
			for i, l := range as.Lhs {
				if id, ok := l.(*ast.Ident); ok {
					typ := ""
					if len(as.Lhs) == len(as.Rhs) {
						typ, _, _ = gn.goType(as.Rhs[i])
					}
					gn.names.declare(id.Name, gn.depth, mathGo, defaultType(typ))
				}
			}
		}
		if ok && len(as.Rhs) == 1 && gn.isTensorSum(as.Rhs[0]) { // i := n - 1
			gn.copyTo(as.Rhs[0].Pos())
			gn.intExpr(as.Rhs[0])
		} else {
			gn.goStmt(x.Init)
		}
		gn.declareTypes("; ; {}")
	}
	gn.part(x.Cond, gn.cond)
	if x.Post != nil {
		gn.copyTo(x.Post.Pos())
		if gn.isGoStmt(x.Post) {
			gn.goStmt(x.Post)
		} else {
			gn.node(x.Post)
		}
	}
}

// rangeHeader generates the header of a range loop, and starts the scope of
// its variables. A range over a Go int is plain Go.
// Otherwise, it is over [tensor.Iter], which ranges over an int, or the
// indexes and values of a tensor or a slice, as scalar tensors of their
// type (string, int or float64), so that its index is a Go int and its
// value is a tensor, whatever the type of the values, as in NumPy.
func (gn *generator) rangeHeader(x *ast.RangeStmt) {
	gn.copyTo(x.X.Pos())
	goRange := gn.isGoExpr(x.X)
	if lit, ok := x.X.(*ast.BasicLit); ok && lit.Kind == token.INT {
		goRange = true
	}
	xtyp, _, _ := gn.goType(x.X)
	if mt, ok := gn.valueType(x.X); ok {
		_, isBasic := mt.Type.(*types.Basic) // for which Go has the error, if any
		goRange = !mt.tensor && (isBasic || canRange(mt.Type))
	}
	if goRange {
		gn.node(x.X)
	} else if _, ok := gn.valueType(x.X); !ok && gn.isGoRange(x) {
		goRange = true
		if gn.isGoIndex(x.X) {
			gn.goIndex(x.X.(*ast.IndexExpr))
		} else {
			gn.anyExpr(x.X)
		}
	} else {
		gn.emit("tensor.Iter(")
		gn.anyExpr(x.X)
		gn.emit(")")
	}
	gn.depth++
	if x.Tok == token.DEFINE {
		if id, ok := x.Key.(*ast.Ident); ok {
			typ := "int"
			if goRange {
				typ = keyType(xtyp)
			}
			gn.names.declare(id.Name, gn.depth, mathGo, typ)
		}
		if id, ok := x.Value.(*ast.Ident); ok {
			if goRange { // of a Go slice etc
				gn.names.declare(id.Name, gn.depth, mathGo, elemType(xtyp))
			} else { // a scalar tensor of tensor.Iter
				gn.names.declare(id.Name, gn.depth, mathTensor, scalarTensor)
			}
		}
	}
}

// switchTag generates the value of a switch, which has to be a Go value.
func (gn *generator) switchTag(tag ast.Expr) {
	if gn.isTensorExpr(tag) {
		gn.addError(tag.Pos(), "the cases of a switch are Go values, so a tensor must be converted to one, as in switch int(x)")
	}
	gn.anyExpr(tag)
}

// cond generates a condition, of an if, for or a case of a switch without
// a tag: a Go condition as such, and others with [tensor.ToBool],
// which works for tensors and Go values. The && || and ! operators are
// those of Go, so that the second condition is only evaluated if it is
// needed, as in x != nil && x.max() > 0.
func (gn *generator) cond(ex ast.Expr) {
	if gn.fits(ex, "bool") {
		gn.node(ex)
		return
	}
	switch x := ex.(type) {
	case *ast.BinaryExpr:
		if x.Op == token.LAND || x.Op == token.LOR {
			gn.cond(x.X)
			gn.copyTo(x.Y.Pos())
			gn.cond(x.Y)
			return
		}
		if (x.Op == token.EQL || x.Op == token.NEQ) && gn.canBeAny(x.X) && gn.canBeAny(x.Y) {
			// any Go values can be compared, as in err == io.EOF
			fun := "tensor.AnyEqual("
			if x.Op == token.NEQ {
				fun = "!" + fun
			}
			gn.emitAt(fun, x.OpPos)
			gn.anyExpr(x.X)
			gn.next(x.Y)
			gn.anyExpr(x.Y)
			gn.emit(")")
			return
		}
	case *ast.ParenExpr:
		gn.copyTo(x.X.Pos())
		gn.cond(x.X)
		gn.copyNode(x)
		return
	case *ast.UnaryExpr:
		if x.Op == token.NOT {
			gn.copyTo(x.X.Pos())
			gn.cond(x.X)
			return
		}
	}
	gn.emit("tensor.ToBool(")
	gn.anyExpr(ex)
	gn.emit(")")
}

// returnStmt generates a return statement, with each value converted to the
// type of the result of the function.
func (gn *generator) returnStmt(x *ast.ReturnStmt) {
	var res []mathResult
	if n := len(gn.names.funcs); n > 0 {
		res = gn.names.funcs[n-1].results
	}
	for i, r := range x.Results {
		gn.copyTo(r.Pos())
		if len(res) == len(x.Results) {
			gn.value(res[i].kind, res[i].typ, r)
		} else {
			gn.expr(r)
		}
	}
	gn.copyNode(x)
}

// value generates a value for a variable or result of the given kind and type,
// converted to it if it is a tensor or a basic Go type.
func (gn *generator) value(kind mathKind, typ string, ex ast.Expr) {
	isGo := gn.fits(ex, typ)
	switch {
	case isNil(ex):
		gn.copyNode(ex)
	case kind == mathTensor && gn.needsToTensor(ex):
		gn.toTensor(ex)
	case kind == mathTensor:
		gn.tensorExpr(ex)
	case isGo:
		gn.node(ex)
	case typ == "bool":
		gn.cond(ex)
	case kind == mathGo && basicTypes[typ]:
		gn.convertTo(typ, ex)
	default:
		gn.anyExpr(ex)
	}
}

// tensorExpr generates an expression in a position that takes a tensor.
func (gn *generator) tensorExpr(ex ast.Expr) {
	gn.startFunc("")
	gn.expr(ex)
	gn.endFunc()
}

// toTensor generates an expression that is not known to be a tensor
// where a tensor is needed, converting it with [tensor.ToTensor].
func (gn *generator) toTensor(ex ast.Expr) {
	gn.emit("tensor.ToTensor(")
	gn.anyExpr(ex)
	gn.emit(")")
}

// anyExpr generates an expression in a position that takes any value,
// such as the arg of a Go function, which does not convert it.
func (gn *generator) anyExpr(ex ast.Expr) {
	gn.startFunc("", true)
	gn.expr(ex)
	gn.endFunc()
}

// intExpr generates an expression where a Go int is needed, such as a
// bound of a slice: a literal or Go value as such, and others with
// [tensor.ToInt].
func (gn *generator) intExpr(ex ast.Expr) {
	if gn.fits(ex, "int") {
		gn.anyExpr(ex)
		return
	}
	if gn.lenInt(ex) {
		return
	}
	gn.emit("tensor.ToInt(")
	gn.anyExpr(ex)
	gn.emit(")")
}

// defineStmt generates a := definition. It defines Go variables if it is
// Go code: of several variables, of a value that only Go has, such as a
// composite literal, or of a Go expression (see [generator.goExpr]).
// It defines a tensor for an expression of math mode, and otherwise a
// variable of the type of the value, which math mode does not know, such as
// the result of a Go function (see [generator.defineValue]).
func (gn *generator) defineStmt(as *ast.AssignStmt) {
	if gn.isTensorsDefine(as) {
		gn.copyTo(as.Rhs[0].Pos())
		gn.expr(as.Rhs[0])
		for _, l := range as.Lhs {
			if id, ok := l.(*ast.Ident); ok {
				gn.names.declare(id.Name, gn.depth, mathTensor, "")
			}
		}
		return
	}
	if gn.isGoDefine(as) && !gn.isTensorsDefineList(as) {
		if gn.isMultiCall(as) {
			gn.multiCall(as)
		} else {
			if id, ok := as.Lhs[0].(*ast.Ident); ok {
				if fl, isFunc := as.Rhs[0].(*ast.FuncLit); isFunc { // before its body
					gn.names.declareFunc(id.Name, gn.depth, fl.Type)
				}
			}
			gn.goStmt(as)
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
					gn.names.declareFunc(id.Name, gn.depth, fl.Type)
					continue
				}
				typ, _, _ = gn.goType(rhs)
			}
			if gn.isGoValue(rhs) {
				kind = mathGo
			}
			gn.names.declare(id.Name, gn.depth, kind, defaultType(typ))
		}
		return
	}
	isRecord := gn.state.MathRecord && gn.isFirst(as.Pos())
	kinds := make([]mathKind, len(as.Rhs))
	for i, r := range as.Rhs {
		gn.copyTo(r.Pos())
		kinds[i] = gn.defineValue(as.Lhs[i], r)
	}
	for i, l := range as.Lhs {
		id, ok := l.(*ast.Ident)
		if !ok {
			continue
		}
		gn.names.declare(id.Name, gn.depth, kinds[i], "")
		if isRecord {
			gn.emit("; tensorfs.Record(" + id.Name + ", `" + id.Name + "`)")
		}
	}
}

// defineValue generates the value of a := definition of one variable, and
// returns the kind of the variable. A value that is not known to be a tensor,
// such as the result of a Go function, or a field, is used as such, as it can
// be anything, including what cannot be a tensor: the variable is converted
// where a tensor is needed.
func (gn *generator) defineValue(lhs, rhs ast.Expr) mathKind {
	if gn.isGoIndex(rhs) {
		if id, ok := lhs.(*ast.Ident); ok && gn.usedAsGo(id.Name, gn.scope) { // an element that is not a number
			gn.goIndex(rhs.(*ast.IndexExpr))
			return mathUnknown
		}
	}
	if !gn.notMathTensor(rhs) {
		gn.startCall("tensor.Tensor")
		gn.expr(rhs)
		gn.emit(")")
		gn.endFunc()
		return mathTensor
	}
	if g, _ := gn.goExpr(rhs); g { // a constant
		gn.toTensor(rhs)
		return mathTensor
	}
	gn.anyExpr(rhs)
	return mathUnknown
}

// multiCall generates a statement of [generator.isMultiCall], whose
// variables are those of Go, with the args of the call in math mode.
func (gn *generator) multiCall(as *ast.AssignStmt) {
	gn.copyTo(as.Rhs[0].Pos())
	gn.anyExpr(as.Rhs[0])
}

// assignStmt generates an assignment: of Go values as such, to a tensor
// variable or element as a tensor, and to other variables, which can be of
// any kind, with [tensor.SetVar] or [tmath.AddAssignVar] etc.
func (gn *generator) assignStmt(as *ast.AssignStmt) {
	if gn.goAssign(as) {
		return
	}
	fn := assignFuncs[as.Tok]
	switch {
	case gn.isGoStmt(as):
	case gn.isAssignList(as):
		gn.assignList(as)
		return
	case gn.isMultiCall(as):
		gn.multiCall(as)
		return
	case as.Tok == token.ASSIGN && len(as.Rhs) == 1 && isNil(as.Rhs[0]):
		gn.copyNode(as)
		return
	}
	if gn.isGoStmt(as) || len(as.Lhs) != 1 || len(as.Rhs) != 1 || fn == "" {
		gn.goStmt(as)
		return
	}
	lhs, rhs := as.Lhs[0], as.Rhs[0]
	if il, ok := lhs.(*ast.IndexExpr); ok && as.Tok == token.ASSIGN {
		if call, ok := rhs.(*ast.CallExpr); ok && gn.isGoIndex(il) { // m[k] = append(m[k], v)
			if id, ok := call.Fun.(*ast.Ident); ok && id.Name == "append" {
				gn.goIndex(il)
				gn.copyTo(call.Pos())
				gn.callGoFunc(call)
				return
			}
		}
		if isColumn(il) || gn.isNameIndex(il) {
			gn.columnAssign(il, rhs)
			return
		}
	}
	if _, isIdent := lhs.(*ast.Ident); !isIdent && gn.isGoExpr(lhs) { // an element or field of a Go value
		if g, _ := gn.goExpr(rhs); g && !gn.isTypedAssign(as) {
			gn.goStmt(as)
		} else {
			gn.varAssign(lhs, as.Tok, as.TokPos, rhs)
		}
		return
	}
	switch x := lhs.(type) {
	case *ast.Ident:
		switch {
		case x.Name == "_":
			gn.copyTo(rhs.Pos())
			gn.anyExpr(rhs)
			return
		case gn.names.isTensor(x.Name):
			if as.Tok == token.ASSIGN {
				gn.copyTo(rhs.Pos())
				gn.tensorExpr(rhs)
				return
			}
		default:
			gn.varAssign(x, as.Tok, as.TokPos, rhs)
			return
		}
	case *ast.SelectorExpr, *ast.StarExpr:
		gn.varAssign(x, as.Tok, as.TokPos, rhs)
		return
	}
	gn.startOpCall("tmath."+fn, as.TokPos)
	gn.expr(lhs)
	gn.next(rhs)
	gn.nextArg()
	gn.expr(rhs)
	gn.emit(")")
	gn.endFunc()
}

// assignList generates a statement of [generator.isAssignList], as a Go
// assignment, with each value converted to the type of its variable.
func (gn *generator) assignList(as *ast.AssignStmt) {
	for i, r := range as.Rhs {
		gn.copyTo(r.Pos())
		var nm mathName
		if id, ok := as.Lhs[i].(*ast.Ident); ok {
			nm = gn.names.lookup(id.Name)
		}
		gn.value(nm.kind, nm.typ, r)
	}
}

// varAssign generates an assignment of the given operator (or ++ / --
// for a nil rhs) to a variable that can be either a tensor or a Go value,
// with [tensor.SetVar] or [tmath.AddAssignVar] etc.
func (gn *generator) varAssign(lhs ast.Expr, op token.Token, opPos token.Pos, rhs ast.Expr) {
	if ix, ok := lhs.(*ast.IndexExpr); ok && op == token.ASSIGN && rhs != nil {
		if typ, _, _ := gn.goType(ix.X); strings.HasPrefix(typ, "map[") { // which has no pointers to elements
			gn.copyTo(rhs.Pos())
			if el := elemType(typ); basicTypes[el] {
				gn.convertTo(el, rhs)
			} else {
				gn.anyExpr(rhs)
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
	gn.emit(fn + "(&")
	gn.copyNode(lhs)
	if rhs == nil {
		gn.emitAt(", 1", opPos)
		gn.skipTo(opPos + 2)
	} else {
		gn.next(rhs)
		gn.anyExpr(rhs)
	}
	gn.emit(")")
}

// columnAssign generates an assignment to an index by name, such as
// dt["mass"] = x, which sets the column of that name, with
// [tensor.SetColumnByName].
func (gn *generator) columnAssign(ix *ast.IndexExpr, rhs ast.Expr) {
	gn.emit("tensor.SetColumnByName(")
	gn.anyExpr(ix.X)
	gn.next(ix.Index)
	if isColumn(ix) {
		gn.copyNode(ix.Index)
	} else {
		gn.emit("tensor.ConcatString(")
		gn.concat(ix.Index)
		gn.emit(")")
	}
	gn.next(rhs)
	gn.anyExpr(rhs)
	gn.emit(")")
}

func (gn *generator) incDecStmt(x *ast.IncDecStmt) {
	fn := "Inc"
	if x.Tok == token.DEC {
		fn = "Dec"
	}
	if _, isIdent := x.X.(*ast.Ident); !isIdent && gn.isGoExpr(x.X) { // an element or field of a Go value
		gn.copyNode(x)
		return
	}
	switch lx := x.X.(type) {
	case *ast.Ident:
		if gn.isGoExpr(lx) {
			gn.copyNode(x)
			return
		}
		switch gn.names.kind(lx.Name) {
		case mathGo:
			gn.copyNode(x)
			return
		case mathUnknown:
			gn.varAssign(x.X, x.Tok, x.TokPos, nil)
			return
		}
	case *ast.SelectorExpr, *ast.StarExpr:
		gn.varAssign(x.X, x.Tok, x.TokPos, nil)
		return
	}
	gn.startCall("tmath." + fn)
	gn.expr(x.X)
	gn.emit(")")
	gn.skipTo(x.End())
	gn.endFunc()
}

// goStmt generates a statement as plain Go, in which only the
// conversions are transpiled (see [generator.node]).
func (gn *generator) goStmt(s ast.Stmt) {
	if as, ok := s.(*ast.AssignStmt); ok {
		if as.Tok == token.ASSIGN {
			for _, l := range as.Lhs {
				if gn.isGoIndex(l) { // its index can be a tensor
					gn.copyTo(l.Pos())
					gn.goIndex(l.(*ast.IndexExpr))
				}
			}
		}
		for _, r := range as.Rhs {
			gn.nodes(r)
		}
	}
	gn.copyNode(s)
}

func (gn *generator) expr(ex ast.Expr) {
	if gn.curArgIsTensor() && gn.needsToTensor(ex) {
		gn.toTensor(ex)
		return
	}
	if isInt, ints := gn.curArgIsInt(); isInt && gn.needsInts(ex) {
		if ints {
			gn.emit("tensor.ToInts(")
		} else {
			gn.emit("tensor.ToInt(")
		}
		gn.anyExpr(ex)
		gn.emit(")")
		if ints {
			gn.emit("...")
		}
		return
	}
	if gn.isGoExpr(ex) || gn.isGoCode(ex) {
		gn.node(ex)
		return
	}
	switch x := ex.(type) {
	case *ast.Ident:
		gn.ident(x)

	case *ast.UnaryExpr:
		gn.unaryExpr(x)

	case *ast.Ellipsis:
		cfun := gn.funcs.Peek()
		if cfun != nil && cfun.Name == "tensor.AnySlice" {
			gn.emit("tensor.Ellipsis")
			gn.skipTo(x.End())
		} else {
			gn.copyNode(x)
		}

	case *ast.StarExpr:
		gn.copyTo(x.X.Pos())
		gn.expr(x.X)

	case *ast.BinaryExpr:
		gn.binaryExpr(x)

	case *ast.BasicLit:
		gn.basicLit(x)

	case *ast.FuncLit:
		gn.node(x)

	case *ast.ParenExpr:
		gn.copyTo(x.X.Pos())
		gn.expr(x.X)
		gn.copyNode(x)

	case *ast.SelectorExpr:
		gn.selectorExpr(x)

	case *ast.IndexExpr, *ast.IndexListExpr:
		gn.indexExpr(x)

	case *goalparser.ArrayLit:
		gn.arrayLiteral(x)

	case *goalparser.RangeExpr:
		gn.rangeExpr(x)

	case *ast.CallExpr:
		gn.callExpr(x)

	case *ast.CompositeLit:
		gn.compositeLit(x)

	case *ast.TypeAssertExpr:
		if gn.isGoIndex(x.X) { // not an element of a tensor
			gn.goIndex(x.X.(*ast.IndexExpr))
		} else {
			gn.anyExpr(x.X)
		}
		gn.copyNode(x)

	default: // types: plain Go
		gn.copyNode(x)
	}
}

func (gn *generator) exprList(ex []ast.Expr) {
	for _, x := range ex {
		gn.copyTo(x.Pos())
		gn.expr(x)
	}
}

func (gn *generator) ident(id *ast.Ident) {
	if gn.isConst(id.Name) {
		gn.emit(consts[id.Name])
		gn.skipTo(id.End())
		return
	}
	gn.copyNode(id)
}

func (gn *generator) basicLit(lit *ast.BasicLit) {
	if gn.curArgIsTensor() {
		gn.tensorLit(lit)
		return
	}
	gn.copyNode(lit)
}

// tensorLit generates a literal as a scalar tensor, with the sign that is
// before it, if any.
func (gn *generator) tensorLit(lit *ast.BasicLit) {
	fun := ""
	switch lit.Kind {
	case token.INT, token.CHAR:
		fun = "tensor.NewIntScalar("
	case token.FLOAT:
		fun = "tensor.NewFloat64Scalar("
	case token.STRING:
		fun = "tensor.NewStringScalar("
	default:
		gn.copyNode(lit)
		return
	}
	gn.emit(fun)
	gn.copyNode(lit)
	gn.emit(")")
}

func (gn *generator) unaryExpr(ex *ast.UnaryExpr) {
	if lit, isbl := ex.X.(*ast.BasicLit); isbl {
		if gn.curArgIsTensor() && (ex.Op == token.SUB || ex.Op == token.ADD) {
			gn.tensorLit(lit) // with the sign in it
			return
		}
		gn.copyTo(ex.X.Pos())
		gn.expr(ex.X)
		return
	}
	fn := ""
	switch ex.Op {
	case token.NOT:
		fn = "Not"
	case token.SUB:
		fn = "Negate"
	case token.ADD:
		gn.skipTo(ex.X.Pos())
		gn.expr(ex.X)
		return
	default: // * goes to StarExpr, & and <- are Go
		gn.copyTo(ex.X.Pos())
		if ex.Op == token.AND && gn.isGoIndex(ex.X) { // the address of an element
			gn.goIndex(ex.X.(*ast.IndexExpr))
			return
		}
		gn.anyExpr(ex.X)
		return
	}
	gn.startCall("tmath." + fn)
	gn.skipTo(ex.X.Pos())
	gn.expr(ex.X)
	gn.emit(")")
	gn.endFunc()
}

func (gn *generator) binaryExpr(ex *ast.BinaryExpr) {
	if isBitOp(ex.Op) {
		gn.anyExpr(ex.X)
		gn.copyTo(ex.Y.Pos())
		gn.anyExpr(ex.Y)
		return
	}
	gn.startOpCall(opFuncs[ex.Op], ex.OpPos)
	gn.expr(ex.X)
	gn.next(ex.Y)
	gn.nextArg()
	gn.expr(ex.Y)
	gn.emit(")")
	gn.endFunc()
}

// next generates a comma, and moves to the given next arg.
func (gn *generator) next(ex ast.Expr) {
	gn.emit(", ")
	gn.skipTo(ex.Pos())
}

func (gn *generator) selectorExpr(ex *ast.SelectorExpr) {
	fw, ok := numpyProps[ex.Sel.Name]
	if !ok {
		if gn.isGoElement(ex.X, ex.Sel.Name) {
			gn.goIndex(ex.X.(*ast.IndexExpr))
		} else {
			gn.anyExpr(ex.X)
		}
		gn.copyNode(ex)
		return
	}
	ellip := fw.wrapFunc(gn)
	gn.propExpr(ex.X)
	if fw.fun != "" {
		gn.emitAt("."+fw.fun, ex.Sel.Pos())
	}
	if ellip {
		gn.emit("...")
	}
	gn.emit(")")
	gn.skipTo(ex.End())
	gn.endFunc()
}

// indexExpr generates an index expression: of a column by name, such as
// dt["mass"], with [tensor.ColumnByName], and otherwise with
// [tensor.AnySlice].
func (gn *generator) indexExpr(ex ast.Expr) {
	x, _, indexes, _, _ := goalparser.Index(ex)
	if isColumn(ex) {
		gn.emit("tensor.ColumnByName(")
		gn.anyExpr(x)
		gn.next(indexes[0])
		gn.copyNode(indexes[0])
	} else {
		gn.startCall("tensor.AnySlice")
		gn.expr(x)
		gn.next(indexes[0])
		gn.nextArg()
		gn.exprList(indexes)
		gn.endFunc()
	}
	gn.emit(")")
	gn.skipTo(ex.End())
}

// rangeExpr generates a range of indexes, such as 1:5:2, as a tensor.Slice.
func (gn *generator) rangeExpr(x *goalparser.RangeExpr) {
	if x.Low == nil && x.High == nil && x.Step == nil {
		gn.emit("tensor.FullAxis")
		gn.skipTo(x.End())
		return
	}
	gn.emit("tensor.Slice{")
	sep := ""
	for i, ex := range []ast.Expr{x.Low, x.High, x.Step} {
		if ex == nil {
			continue
		}
		gn.emit(sep)
		sep = ", "
		gn.skipTo(ex.Pos())
		gn.emit([]string{"Start: ", "Stop: ", "Step: "}[i])
		gn.intExpr(ex)
	}
	gn.emit("}")
	gn.skipTo(x.End())
}

// goIndex generates an index expression as one of Go (see
// [generator.isGoIndex]), in which only an index that is a tensor
// is converted.
func (gn *generator) goIndex(x *ast.IndexExpr) {
	if gn.isGoIndex(x.X) {
		gn.goIndex(x.X.(*ast.IndexExpr))
	} else {
		gn.anyExpr(x.X)
	}
	gn.copyTo(x.Index.Pos())
	if gn.isTensorExpr(x.Index) {
		gn.intExpr(x.Index)
	} else {
		gn.anyExpr(x.Index)
	}
	gn.copyNode(x)
}

func (gn *generator) arrayLiteral(al *goalparser.ArrayLit) {
	if gn.inArray || gn.curArgIsInts() { // only its elements
		gn.skipTo(al.Elts[0].Pos())
		gn.exprList(al.Elts)
		gn.skipTo(al.End())
		return
	}
	// todo: look for sub-arrays etc.
	typ, fun := "float64", "Float64"
	switch inferKindExprList(al.Elts) {
	case token.INT:
		typ, fun = "int", "Int"
	case token.STRING:
		typ, fun = "string", "String"
	case kindBool:
		typ, fun = "bool", "Bool"
	}
	sh := arrayShape(al.Elts)
	if len(sh) > 1 {
		gn.emit("tensor.Reshape(")
	}
	gn.inArray = true
	gn.startCall("tensor.New" + fun + "FromValues")
	gn.emit("[]" + typ + "{")
	gn.skipTo(al.Elts[0].Pos())
	gn.exprList(al.Elts)
	gn.emit("}...)")
	gn.endFunc()
	if len(sh) > 1 {
		for _, s := range sh {
			gn.emit(fmt.Sprintf(", %d", s))
		}
		gn.emit(")")
	}
	gn.skipTo(al.End())
	gn.inArray = false
}

// compositeLit generates a composite literal, which is Go, with math mode
// for the elements that only it has, such as zeros(3), which are converted
// to the type of the elements if it is a basic Go type or a tensor.
func (gn *generator) compositeLit(cl *ast.CompositeLit) {
	kind, typ := mathUnknown, ""
	switch t := cl.Type.(type) {
	case *ast.ArrayType:
		kind, typ = typeKind(t.Elt)
	case *ast.MapType:
		kind, typ = typeKind(t.Value)
	}
	for _, e := range cl.Elts {
		if kv, ok := e.(*ast.KeyValueExpr); ok {
			e = kv.Value
		}
		gn.copyTo(e.Pos())
		switch x := e.(type) {
		case *ast.CompositeLit:
			gn.compositeLit(x)
			continue
		case *ast.FuncLit:
			gn.node(x)
			continue
		}
		switch {
		case gn.isElem(e, kind, typ):
			gn.node(e)
		case kind == mathGo && basicTypes[typ]:
			gn.convertTo(typ, e)
		case kind == mathTensor && gn.needsToTensor(e):
			gn.toTensor(e)
		default:
			gn.anyExpr(e)
		}
	}
	gn.copyNode(cl)
}
