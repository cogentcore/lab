// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"reflect"
	"slices"
	"strconv"
	"strings"

	"cogentcore.org/lab/goal/transpile/goalparser"
	"cogentcore.org/lab/tensor"
)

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

// returns the current argument for current function
func (gn *generator) curArg() *tensor.Arg {
	cfun := gn.funcs.Peek()
	if cfun == nil {
		return nil
	}
	if cfun.curArg < len(cfun.Args) {
		return cfun.Args[cfun.curArg]
	}
	return nil
}

func (gn *generator) nextArg() {
	cfun := gn.funcs.Peek()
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

func (gn *generator) curArgIsTensor() bool {
	carg := gn.curArg()
	if carg == nil {
		return false
	}
	return carg.IsTensor
}

func (gn *generator) curArgIsInts() bool {
	carg := gn.curArg()
	if carg == nil {
		return false
	}
	return carg.IsInt && carg.IsVariadic
}

// curArgIsInt returns whether the current arg is an int, and if so,
// whether it is the only arg of a variadic ...int parameter, which then
// takes a slice of ints.
func (gn *generator) curArgIsInt() (isInt, ints bool) {
	carg := gn.curArg()
	if carg == nil || !carg.IsInt {
		return false, false
	}
	cfun := gn.funcs.Peek()
	return true, carg.IsVariadic && cfun.nargs == len(cfun.Args)
}

// startFunc is called when starting the args of the function of the given
// name, which converts them to the types of its params. noLookup is for a
// function that does not convert its args. "" is a function of one tensor.
func (gn *generator) startFunc(name string, noLookup ...bool) *funcInfo {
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
	gn.funcs.Push(fi)
	return fi
}

func (gn *generator) endFunc() {
	gn.funcs.Pop()
}

// forStmt generates a for loop, whose init and post statements are plain
// Go, so that its variables are Go values, and whose condition is a
// condition (see [generator.cond]).
func (gn *generator) forStmt(x *ast.ForStmt) {
	gn.depth++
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
	}
	if x.Cond != nil {
		gn.copyTo(x.Cond.Pos())
		gn.cond(x.Cond)
	}
	if x.Post != nil {
		gn.copyTo(x.Post.Pos())
		if gn.isGoStmt(x.Post) {
			gn.goStmt(x.Post)
		} else {
			gn.mathStmt(x.Post)
		}
	}
	gn.block(x.Body)
	gn.endScope()
}

// rangeStmt generates a range loop. A range over a Go int is plain Go.
// Otherwise, it is over [tensor.Iter], which ranges over an int, or the
// indexes and values of a tensor or a slice, as scalar tensors of their
// type (string, int or float64), so that its index is a Go int and its
// value is a tensor, whatever the type of the values, as in NumPy.
// isTensorSum returns whether the given expression is a tensor variable, or
// has one in its operators.
func (gn *generator) isTensorSum(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.ParenExpr:
		return gn.isTensorSum(x.X)
	case *ast.BinaryExpr:
		return gn.isTensorSum(x.X) || gn.isTensorSum(x.Y)
	case *ast.Ident:
		return gn.names.isTensor(x.Name)
	}
	return false
}

func (gn *generator) rangeStmt(x *ast.RangeStmt) {
	gn.copyTo(x.X.Pos())
	goRange := gn.isGoExpr(x.X)
	if lit, ok := x.X.(*ast.BasicLit); ok && lit.Kind == token.INT {
		goRange = true
	}
	xtyp, _, _ := gn.goType(x.X)
	if goRange {
		gn.goExprOut(x.X)
	} else if gn.isGoRange(x) {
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
	gn.block(x.Body)
	gn.endScope()
}

// declStmt generates a var, const or type declaration, which is plain Go.
// The variables of basic types, and of untyped Go values, are Go values.
func (gn *generator) declStmt(ds *ast.DeclStmt) {
	gd, ok := ds.Decl.(*ast.GenDecl)
	if !ok || gd.Tok == token.TYPE || gd.Tok == token.IMPORT {
		gn.copyNode(ds)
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
			gn.copyTo(v.Pos())
			gn.goExprOut(v)
		}
	}
	gn.copyNode(ds)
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

// funcLit generates a function literal. The body of one over several lines
// is in math mode, with its parameters declared in it, and one on a single
// line is plain Go, such as the function of a sort.
func (gn *generator) funcLit(fl *ast.FuncLit) {
	if gn.isOneLine(fl.Body) {
		gn.copyNode(fl)
		return
	}
	gn.names.declareParams(fl.Type.Params, gn.depth+1)
	gn.names.addFunc(fl.Type, gn.depth+1)
	inArray := gn.inArray
	gn.inArray = false
	gn.startFunc("", true) // the args of the function it is in are not those of its calls
	gn.block(fl.Body)
	gn.endFunc()
	gn.inArray = inArray
}

// isGoStmt returns whether the given statement only involves Go values:
// an increment of a Go variable, or an assignment of Go values to them.
func (gn *generator) isGoStmt(s ast.Stmt) bool {
	switch x := s.(type) {
	case *ast.IncDecStmt:
		id, ok := x.X.(*ast.Ident)
		return ok && gn.names.isGo(id.Name)
	case *ast.AssignStmt:
		if x.Tok == token.DEFINE {
			return false
		}
		for i, l := range x.Lhs {
			id, ok := l.(*ast.Ident)
			if !ok || (id.Name != "_" && !gn.names.isGo(id.Name)) {
				return false
			}
			if len(x.Lhs) != len(x.Rhs) {
				continue
			}
			rt, g, _ := gn.goType(x.Rhs[i])
			if !g {
				return false
			}
			if _, ok := commonType(gn.names.lookup(id.Name).typ, rt); !ok && id.Name != "_" {
				return false
			}
		}
		for _, r := range x.Rhs {
			if g, _ := gn.goExpr(r); !g {
				return false
			}
		}
		return true
	}
	return false
}

// goStmt generates a statement as plain Go, in which only the
// conversions are transpiled (see [generator.goExprOut]).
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
			gn.copyTo(r.Pos())
			gn.goExprOut(r)
		}
	}
	gn.copyNode(s)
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
	if gn.isGoExpr(ex) {
		gn.goExprOut(ex)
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
		gn.funcLit(x)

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

// anyExpr generates an expression in a position that takes any value,
// such as the arg of a Go function, which does not convert it.
func (gn *generator) anyExpr(ex ast.Expr) {
	gn.startFunc("", true)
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

// cond generates a condition, of an if, for or a case of a switch without
// a tag: a Go condition as such, and others with [tensor.ToBool],
// which works for tensors and Go values. The && || and ! operators are
// those of Go, so that the second condition is only evaluated if it is
// needed, as in x != nil && x.max() > 0.
func (gn *generator) cond(ex ast.Expr) {
	if g, _ := gn.goExpr(ex); g {
		gn.goExprOut(ex)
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

// canBeAny returns whether the given expression can be any Go value: a
// variable, field or call that math mode does not know.
func (gn *generator) canBeAny(ex ast.Expr) bool {
	switch x := ast.Unparen(ex).(type) {
	case *ast.Ident, *ast.SelectorExpr, *ast.CallExpr, *ast.StarExpr, *ast.TypeAssertExpr, *ast.CompositeLit:
		return gn.needsToTensor(x)
	case *ast.UnaryExpr:
		return x.Op == token.AND
	}
	return false
}

// isTensorExpr returns whether the given expression is known to be a
// tensor: a tensor variable, an index of math mode, a call of a tensor
// function, or an operator of math mode.
func (gn *generator) isTensorExpr(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.Ident:
		return gn.names.isTensor(x.Name)
	case *ast.ParenExpr:
		return gn.isTensorExpr(x.X)
	case *ast.IndexExpr, *ast.IndexListExpr:
		return !gn.isGoExpr(ex)
	case *ast.CallExpr:
		return gn.callIsTensor(x)
	case *ast.BinaryExpr:
		return !isBitOp(x.Op) && !gn.isGoExpr(ex)
	case *ast.UnaryExpr:
		return isTensorUnary(x.Op) && !gn.isGoExpr(ex)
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
func (gn *generator) needsToTensor(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.Ident:
		if gn.isConst(x.Name) {
			return false
		}
		return !gn.names.isTensor(x.Name)
	case *ast.ParenExpr:
		return gn.needsToTensor(x.X)
	case *ast.SelectorExpr:
		_, isProp := numpyProps[x.Sel.Name]
		return !isProp
	case *ast.CallExpr:
		return !gn.callIsTensor(x) || gn.isGoExpr(ex) // as len of a Go slice
	case *ast.IndexExpr, *ast.IndexListExpr:
		return gn.isGoExpr(ex)
	case *ast.BinaryExpr:
		return isBitOp(x.Op) || gn.isGoExpr(ex)
	case *ast.UnaryExpr:
		return !isTensorUnary(x.Op) || gn.isGoExpr(ex)
	case *ast.CompositeLit, *ast.TypeAssertExpr, *ast.StarExpr:
		return true
	}
	return false
}

// needsInts returns whether the given expression, where an int is needed,
// is not known to be one, and needs [tensor.ToInt] or [tensor.ToInts].
func (gn *generator) needsInts(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.BasicLit:
		return false
	case *goalparser.ArrayLit:
		return false
	case *ast.ParenExpr:
		return gn.needsInts(x.X)
	case *ast.UnaryExpr:
		if _, ok := x.X.(*ast.BasicLit); ok {
			return false
		}
	}
	return !gn.isGoExpr(ex)
}

// goType returns the Go type of the given expression, and whether it is a
// Go value, made only of known Go variables, literals and conversions (see
// [mathNames]), and whether it has any such variable or conversion. The
// type is "" if not known, and an untyped type for a constant, such as
// "untyped int". An operator on values of types that Go does not allow it
// on, such as an int and a float64, is not a Go value.
func (gn *generator) goType(ex ast.Expr) (typ string, isGo, hasName bool) {
	switch x := ex.(type) {
	case *ast.Ident:
		if n := gn.names.lookup(x.Name); n.kind == mathGo {
			return n.typ, true, true
		}
		if x.Name == "true" || x.Name == "false" {
			return "untyped bool", true, false
		}
	case *ast.BasicLit:
		return literalTypes[x.Kind], true, false
	case *ast.ParenExpr:
		return gn.goType(x.X)
	case *ast.UnaryExpr:
		switch x.Op {
		case token.SUB, token.ADD, token.XOR:
			return gn.goType(x.X)
		case token.NOT:
			_, g, h := gn.goType(x.X)
			return "bool", g, h
		}
	case *ast.BinaryExpr:
		if x.Op == goalparser.MatMul || x.Op == goalparser.Pow {
			return "", false, false
		}
		if (x.Op == token.EQL || x.Op == token.NEQ) && (isNil(x.X) || isNil(x.Y)) {
			return "bool", true, true // whatever the other one is
		}
		tx, gx, hx := gn.goType(x.X)
		ty, gy, hy := gn.goType(x.Y)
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
		if gn.isFieldProp(x) {
			return "", false, false
		}
		if pkg, ok := x.X.(*ast.Ident); ok && !gn.names.isDeclared(pkg.Name) {
			switch {
			case pkg.Name == "time": // durations, as in 2*time.Second
				return "", true, true
			case (pkg.Name == "math" || pkg.Name == "math32") && isMathConst(x.Sel.Name):
				return "untyped float", true, true
			}
		}
		if _, g, h := gn.goType(x.X); g && h {
			return "", true, true
		}
	case *ast.IndexExpr: // an element of a Go value
		xt, g, h := gn.goType(x.X)
		if !g || !h {
			return "", false, false
		}
		if rng, ok := x.Index.(*goalparser.RangeExpr); ok {
			return xt, gn.isGoSlice(rng), true
		}
		if _, g, _ := gn.goType(x.Index); !g {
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
				_, g, h := gn.goType(x.Args[0])
				return "int", g && h, true
			}
			if f.Name == "append" && len(x.Args) > 0 {
				typ, g, _ := gn.goType(x.Args[0])
				for _, a := range x.Args[1:] {
					g = g && gn.isGoOrConst(a)
				}
				return typ, g, true
			}
			if !gn.names.isGo(f.Name) {
				return "", false, false
			}
		default:
			if _, g, h := gn.goType(f); !g || !h {
				return "", false, false
			}
		}
		for _, a := range x.Args {
			if _, g, _ := gn.goType(a); !g {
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
func (gn *generator) isGoSlice(x *goalparser.RangeExpr) bool {
	if x.Step != nil {
		return false
	}
	for _, b := range []ast.Expr{x.Low, x.High} {
		if b == nil {
			continue
		}
		if un, ok := b.(*ast.UnaryExpr); ok && un.Op == token.SUB {
			return false
		}
		if g, _ := gn.goExpr(b); !g {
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
func (gn *generator) isFieldProp(x *ast.SelectorExpr) bool {
	switch ast.Unparen(x.X).(type) {
	case *ast.SelectorExpr, *ast.IndexExpr:
	default:
		return false
	}
	if _, isStat := reductions[x.Sel.Name]; !isStat && !fieldProps[x.Sel.Name] {
		return false
	}
	typ, g, _ := gn.goType(x.X)
	return g && typ == ""
}

// isNil returns whether the given expression is nil.
func isNil(ex ast.Expr) bool {
	id, ok := ast.Unparen(ex).(*ast.Ident)
	return ok && id.Name == "nil"
}

// goExpr returns whether the given expression is a Go value, and whether
// it has any Go variable or conversion (see [generator.goType]).
func (gn *generator) goExpr(ex ast.Expr) (isGo, hasName bool) {
	_, g, h := gn.goType(ex)
	return g, h
}

// isGoExpr returns whether the given expression is a Go value with at least
// one Go variable or conversion, so that its operators are Go operators.
// Expressions of only literals are tensors.
func (gn *generator) isGoExpr(ex ast.Expr) bool {
	g, h := gn.goExpr(ex)
	return g && h
}

// goExprOut generates a Go expression as such, except for conversions
// (see [generator.conversion]).
func (gn *generator) goExprOut(ex ast.Expr) {
	switch x := ex.(type) {
	case *ast.ParenExpr:
		gn.goExprsOut(x.X)
	case *ast.UnaryExpr:
		gn.goExprsOut(x.X)
	case *ast.BinaryExpr:
		gn.goExprsOut(x.X, x.Y)
	case *ast.CallExpr:
		if isConversion(x) {
			gn.conversion(x)
			return
		}
		gn.goExprsOut(x.Fun)
		gn.goExprsOut(x.Args...)
	case *ast.SelectorExpr:
		gn.goExprsOut(x.X)
	case *ast.IndexExpr:
		gn.goExprsOut(x.X, x.Index)
	case *ast.IndexListExpr:
		gn.goExprsOut(x.X)
		gn.goExprsOut(x.Indices...)
	case *ast.TypeAssertExpr:
		gn.expr(x)
	case *ast.FuncLit:
		gn.funcLit(x)
	case *ast.CompositeLit:
		gn.compositeLit(x)
	case *goalparser.RangeExpr: // in an index
		gn.goExprsOut(x.Low, x.High)
	}
	gn.copyNode(ex)
}

// goExprsOut generates the given parts of a Go expression, such as the args of
// a call, with the source between them. Any of them can be nil.
func (gn *generator) goExprsOut(exs ...ast.Expr) {
	for _, ex := range exs {
		if ex != nil {
			gn.copyTo(ex.Pos())
			gn.goExprOut(ex)
		}
	}
}

// isConversion returns whether the given call is a conversion to a Go
// basic type, such as float64(x).
func isConversion(x *ast.CallExpr) bool {
	id, ok := x.Fun.(*ast.Ident)
	return ok && basicTypes[id.Name] && len(x.Args) == 1
}

// conversion generates a conversion to a Go basic type: of a Go value as
// such, and of others with the To function of [tensor] for the type,
// such as [tensor.ToFloat64], which works for tensors and Go values.
func (gn *generator) conversion(x *ast.CallExpr) {
	typ := x.Fun.(*ast.Ident).Name
	arg := x.Args[0]
	if g, _ := gn.goExpr(arg); g {
		gn.goExprsOut(arg)
		gn.copyNode(x)
		return
	}
	fun := convertFunc(typ)
	gn.emit(fun)
	gn.skipTo(arg.Pos())
	gn.anyExpr(arg)
	gn.emit(strings.Repeat(")", strings.Count(fun, "(")))
	gn.skipTo(x.End())
}

// convertTo generates an expression that is not a Go value converted to
// the given Go basic type, with the To function of [tensor] for the type.
func (gn *generator) convertTo(typ string, arg ast.Expr) {
	fun := convertFunc(typ)
	gn.emit(fun)
	gn.anyExpr(arg)
	gn.emit(strings.Repeat(")", strings.Count(fun, "(")))
}

func (gn *generator) exprList(ex []ast.Expr) {
	for _, x := range ex {
		gn.copyTo(x.Pos())
		gn.expr(x)
	}
}

func (gn *generator) argsList(ex []ast.Expr) {
	if cfun := gn.funcs.Peek(); cfun != nil {
		cfun.nargs = len(ex) + cfun.argOffset
	}
	for i, x := range ex {
		if i > 0 {
			gn.nextArg()
		}
		gn.copyTo(x.Pos())
		gn.argExpr(x)
	}
}

// argExpr generates an arg of a call. The sum of a string literal and other
// values, as in dir.Float64(name + "_Mean"), is a Go string for a Go
// function, with [tensor.ConcatString], and not a string tensor, which only
// the registered tensor functions take. [fmt.Println] and [fmt.Print] can
// print all of the values of a tensor, so their args are not changed.
func (gn *generator) argExpr(ex ast.Expr) {
	cfun := gn.funcs.Peek()
	if cfun == nil || cfun.Fun != nil || cfun.Name == "fmt.Println" || cfun.Name == "fmt.Print" || gn.isGoExpr(ex) {
		gn.expr(ex)
		return
	}
	if gn.lenInt(ex) {
		return
	}
	if gn.isBoolExpr(ex) {
		gn.cond(ex)
		return
	}
	if like, hasFloat := gn.typeOfExpr(ex); like != "" {
		gn.emit("tensor.AsTypeOf(" + like + ", ")
		gn.expr(ex)
		gn.emit(", " + strconv.FormatBool(hasFloat) + ")")
		return
	}
	_, isSum := ex.(*ast.BinaryExpr)
	if isStr, ok := gn.isConcat(ex); !isSum || !isStr || !ok {
		gn.expr(ex)
		return
	}
	gn.emit("tensor.ConcatString(")
	gn.concat(ex)
	gn.emit(")")
}

// typeOfExpr returns the code of a value that has the type that the given
// arithmetic expression has in Go: the only variable or field in it, that is
// not known to be a tensor or a Go value, with number constants, as in i + 1,
// or an int if it has a len, and whether any of the constants are floats.
// It returns "" otherwise.
func (gn *generator) typeOfExpr(ex ast.Expr) (like string, hasFloat bool) {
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
			nm := gn.text(x.Pos(), x.End())
			if !gn.canBeAny(ex) || gn.isGoExpr(ex) || (like != "" && nm != like) {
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
func (gn *generator) isBoolExpr(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.ParenExpr:
		return gn.isBoolExpr(x.X)
	case *ast.UnaryExpr:
		return x.Op == token.NOT && !gn.usesMath(x.X)
	case *ast.BinaryExpr:
		if x.Op == token.LAND || x.Op == token.LOR {
			return gn.isBoolExpr(x.X) || gn.isBoolExpr(x.Y) || !gn.usesMath(x)
		}
		return (x.Op == token.EQL || x.Op == token.NEQ) && (isNil(x.X) || isNil(x.Y))
	}
	return false
}

// lenInt generates the len of a value as a Go int, for a position that needs
// a Go value, such as an arg of a Go function, returning false if the given
// expression is not one. In the operators of math mode, it is a tensor, so
// that i / len(x) is not a division of ints.
func (gn *generator) lenInt(ex ast.Expr) bool {
	call, ok := ex.(*ast.CallExpr)
	if !ok || len(call.Args) != 1 {
		return false
	}
	if id, ok := call.Fun.(*ast.Ident); !ok || id.Name != "len" {
		return false
	}
	gn.emit("tensor.AnyLen")
	gn.skipTo(call.Lparen)
	gn.copyTo(call.Args[0].Pos())
	gn.anyExpr(call.Args[0])
	gn.copyNode(call)
	return true
}

// isConcat returns whether the given expression is a sum with a string
// literal, and whether its other terms can be single values: a variable that
// is known to be a tensor cannot, except for a value of a range loop.
func (gn *generator) isConcat(ex ast.Expr) (isStr, ok bool) {
	if x, is := ex.(*ast.BinaryExpr); is && x.Op == token.ADD {
		xs, xok := gn.isConcat(x.X)
		ys, yok := gn.isConcat(x.Y)
		return xs || ys, xok && yok
	}
	if lit, is := ex.(*ast.BasicLit); is {
		return lit.Kind == token.STRING, true
	}
	if id, is := ex.(*ast.Ident); is {
		if nm := gn.names.lookup(id.Name); nm.kind == mathTensor {
			return false, nm.typ == scalarTensor
		}
	}
	return false, gn.needsToTensor(ex) || gn.isGoExpr(ex)
}

// concat generates the terms of a sum of [generator.isConcat] as args.
func (gn *generator) concat(ex ast.Expr) {
	if x, ok := ex.(*ast.BinaryExpr); ok && x.Op == token.ADD {
		gn.concat(x.X)
		gn.next(x.Y)
		gn.concat(x.Y)
		return
	}
	gn.anyExpr(ex)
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
		if id, ok := lhs.(*ast.Ident); ok && gn.usedAsGo(id.Name, false) { // an element that is not a number
			gn.goIndex(rhs.(*ast.IndexExpr))
			return mathUnknown
		}
	}
	if !gn.needsToTensor(rhs) {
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

// isTensorsDefineList returns whether the given := definition defines
// several variables, each with its own value, none of which is a Go
// value (see [generator.isGoDefine]), as in m, se := get("Mean"), get("SEM").
func (gn *generator) isTensorsDefineList(as *ast.AssignStmt) bool {
	if len(as.Lhs) < 2 || len(as.Lhs) != len(as.Rhs) {
		return false
	}
	for i, l := range as.Lhs {
		if _, ok := l.(*ast.Ident); !ok {
			return false
		}
		if gn.isGoDefine(&ast.AssignStmt{Lhs: as.Lhs[i : i+1], Tok: as.Tok, Rhs: as.Rhs[i : i+1]}) {
			return false
		}
	}
	return true
}

// isTensorsDefine returns whether the given := definition defines more
// than one tensor variable with the values of a function call that returns
// only tensors, as in xs, ys := meshgrid(x, y).
func (gn *generator) isTensorsDefine(as *ast.AssignStmt) bool {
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
func (gn *generator) isGoDefine(as *ast.AssignStmt) bool {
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
	return gn.isGoExpr(as.Rhs[0])
}

// isGoValue returns whether the given expression, the value of a Go
// definition, is a Go value: a Go expression, or a value that only Go has,
// such as a composite literal.
func (gn *generator) isGoValue(ex ast.Expr) bool {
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
	g, _ := gn.goExpr(ex)
	return g
}

// isMultiCall returns whether the given statement assigns or defines
// several variables with the values of one call, as in x, err := f(a).
func (gn *generator) isMultiCall(as *ast.AssignStmt) bool {
	if len(as.Lhs) < 2 || len(as.Rhs) != 1 {
		return false
	}
	_, ok := as.Rhs[0].(*ast.CallExpr)
	return ok && !gn.isGoExpr(as.Rhs[0])
}

// multiCall generates a statement of [generator.isMultiCall], whose
// variables are those of Go, with the args of the call in math mode.
func (gn *generator) multiCall(as *ast.AssignStmt) {
	gn.copyTo(as.Rhs[0].Pos())
	gn.anyExpr(as.Rhs[0])
}

// isAssignList returns whether the given statement assigns several
// variables or fields, each with its own value, as in a, b = b, a + 1.
func (gn *generator) isAssignList(as *ast.AssignStmt) bool {
	if as.Tok != token.ASSIGN || len(as.Lhs) < 2 || len(as.Lhs) != len(as.Rhs) {
		return false
	}
	for _, l := range as.Lhs {
		switch l.(type) {
		case *ast.Ident, *ast.SelectorExpr, *ast.StarExpr:
		default:
			if !gn.isGoExpr(l) {
				return false
			}
		}
	}
	return true
}

// assignList generates a statement of [generator.isAssignList], as a Go
// assignment, with each value converted to a tensor or the basic Go type of
// its variable, if it is known to be one.
func (gn *generator) assignList(as *ast.AssignStmt) {
	for i, r := range as.Rhs {
		gn.copyTo(r.Pos())
		var nm mathName
		if id, ok := as.Lhs[i].(*ast.Ident); ok {
			nm = gn.names.lookup(id.Name)
		}
		switch g, _ := gn.goExpr(r); {
		case isNil(r):
			gn.copyNode(r)
		case nm.kind == mathTensor && gn.needsToTensor(r):
			gn.toTensor(r)
		case nm.kind == mathTensor:
			gn.startFunc("")
			gn.expr(r)
			gn.endFunc()
		case nm.kind == mathGo && !g && basicTypes[nm.typ]:
			gn.convertTo(nm.typ, r)
		case g:
			gn.goExprOut(r)
		default:
			gn.anyExpr(r)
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

// assignStmt generates an assignment: of Go values as such, to a tensor
// variable or element as a tensor, and to other variables, which can be of
// any kind, with [tensor.SetVar] or [tmath.AddAssignVar] etc.
func (gn *generator) assignStmt(as *ast.AssignStmt) {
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
		if g, _ := gn.goExpr(rhs); g {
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
				gn.startFunc("")
				gn.expr(rhs)
				gn.endFunc()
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
func (fw *funWrap) wrapFunc(gn *generator) bool {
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
	gn.startFunc(wrapFun, true) // don't lookup -- don't auto-convert args
	gn.emit(wrapFun + "(")
	return ellip
}

// propExpr generates the expression that a property of [numpyProps] is of,
// which must be a tensor.
func (gn *generator) propExpr(ex ast.Expr) {
	if gn.needsToTensor(ex) {
		gn.toTensor(ex)
		return
	}
	gn.expr(ex)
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

// isNameIndex returns whether the given index is by a name that is a sum with
// a string literal, as in m["key"+x], which is that of a map or a table.
func (gn *generator) isNameIndex(ix *ast.IndexExpr) bool {
	isStr, ok := gn.isConcat(ix.Index)
	return isStr && ok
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

// intExpr generates an expression where a Go int is needed, such as a
// bound of a slice: a literal or Go value as such, and others with
// [tensor.ToInt].
func (gn *generator) intExpr(ex ast.Expr) {
	if g, _ := gn.goExpr(ex); g {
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

// arrayShape returns the sizes of the array literal of the given elements.
func arrayShape(elts []ast.Expr) []int {
	sh := []int{len(elts)}
	for _, ex := range elts {
		if al, ok := ex.(*goalparser.ArrayLit); ok {
			return append(sh, arrayShape(al.Elts)...)
		}
	}
	return sh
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

func (gn *generator) callExpr(ex *ast.CallExpr) {
	if isConversion(ex) {
		gn.conversion(ex)
		return
	}
	if gn.isGoExpr(ex) { // a call of a Go function or method, as v.Len()
		gn.goExprOut(ex)
		return
	}
	switch x := ex.Fun.(type) {
	case *ast.Ident:
		if gn.names.canCall(x.Name) || (x.Name == "copy" && len(ex.Args) == 2) || x.Name == "append" || x.Name == "make" || x.Name == "new" || x.Name == "cap" {
			gn.callGoFunc(ex)
			return
		}
		if fw, ok := numpyProps[x.Name]; ok && len(ex.Args) == 1 && fw.wrap != "nofun" {
			gn.callPropFun(ex, fw)
			return
		}
		if stat, ok := isReduction(x.Name, len(ex.Args)); ok {
			gn.reduceFunc(stat, ex)
			return
		}
		if (x.Name == "max" || x.Name == "min") && len(ex.Args) > 2 && !ex.Ellipsis.IsValid() {
			gn.maxFunc("tmath."+strings.ToUpper(x.Name[:1])+x.Name[1:], ex)
			return
		}
		gn.callName(ex, x.Name, "")
	case *ast.SelectorExpr:
		fun := x.Sel.Name
		if lf, ok := isLinalg(x); ok {
			gn.callFunc(ex, lf)
			break
		}
		if fw, ok := numpyFuncs[fun]; ok {
			if strings.HasPrefix(fw.fun, "tensorfs.") { // which are not methods
				gn.callOther(ex)
			} else {
				gn.callPropSelFun(ex, x.X, fw)
			}
			return
		}
		if stat, ok := reductions[fun]; ok && len(ex.Args) <= 1 {
			gn.reduceMethod(stat, x.X, ex)
			return
		}
		pkg, ok := x.X.(*ast.Ident)
		if !ok {
			gn.callOther(ex)
			return
		}
		gn.callName(ex, fun, pkg.Name)
	default:
		gn.callOther(ex)
		return
	}
	gn.argsList(ex.Args)
	gn.copyNode(ex)
	gn.endFunc()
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

// reduceFunc generates a reduction function call, as max(a) or sum(a, 0),
// of the given statistic, with [stats.Reduce].
func (gn *generator) reduceFunc(stat string, ex *ast.CallExpr) {
	gn.startCall("stats.Reduce").nargs = len(ex.Args) + 1
	gn.skipTo(ex.Args[0].Pos())
	gn.reduceArgs(stat, ex, ex.Args[0], ex.Args[1:])
}

// reduceMethod generates a reduction method call on the given tensor, as
// a.max() or a.max(0), of the given statistic, with [stats.Reduce].
func (gn *generator) reduceMethod(stat string, recv ast.Expr, ex *ast.CallExpr) {
	gn.startCall("stats.Reduce").nargs = len(ex.Args) + 2
	gn.reduceArgs(stat, ex, recv, ex.Args)
}

// maxFunc generates a call of max or min, with the given name of the
// function, of more than two args, as calls for the first two, and then with
// each of the others.
func (gn *generator) maxFunc(fun string, ex *ast.CallExpr) {
	n := len(ex.Args)
	gn.emit(strings.Repeat(fun+"(", n-2))
	gn.startCall(fun)
	gn.skipTo(ex.Args[0].Pos())
	for i, a := range ex.Args {
		gn.copyTo(a.Pos())
		gn.expr(a)
		if i > 0 && i < n-1 {
			gn.emit(")")
		}
	}
	gn.copyNode(ex)
	gn.endFunc()
}

// callGoFunc generates a call of a Go function of the code or a Go builtin,
// that has a name that math mode can also have a function of. The sizes of
// make are ints.
func (gn *generator) callGoFunc(ex *ast.CallExpr) {
	name := ex.Fun.(*ast.Ident).Name
	elem := "" // of the slice of append
	if name == "append" && len(ex.Args) > 1 && !ex.Ellipsis.IsValid() {
		typ, _, _ := gn.goType(ex.Args[0])
		elem = elemType(typ)
	}
	for i, a := range ex.Args {
		gn.copyTo(a.Pos())
		switch {
		case i == 0 && (name == "make" || name == "new"): // the type
			gn.copyNode(a)
		case name == "make":
			gn.intExpr(a)
		case i == 0 && name == "append":
			if gn.isGoIndex(a) {
				gn.goIndex(a.(*ast.IndexExpr))
			} else {
				gn.anyExpr(a)
			}
		case i > 0 && basicTypes[elem] && !gn.isGoOrConst(a):
			gn.convertTo(elem, a)
		default:
			pr, ok := gn.names.param(name, i)
			if ok && !ex.Ellipsis.IsValid() {
				gn.paramArg(pr, a)
			} else {
				gn.goArg(a)
			}
		}
	}
	gn.copyNode(ex)
}

// paramArg generates the given arg for the given parameter of a function of
// the code, converting it to its type if that is a tensor or a basic type.
func (gn *generator) paramArg(pr mathParam, a ast.Expr) {
	isGo := gn.isGoOrConst(a)
	switch {
	case pr.kind == mathTensor && (isGo || gn.needsToTensor(a)):
		gn.toTensor(a)
	case isGo || gn.canBeAny(a):
		gn.goArg(a)
	case pr.typ == "bool":
		gn.cond(a)
	case basicTypes[pr.typ]:
		gn.convertTo(pr.typ, a)
	case pr.goOnly && gn.isGoIndex(a):
		gn.goIndex(a.(*ast.IndexExpr))
	default:
		gn.goArg(a)
	}
}

// goArg generates the given expression as an arg of a Go function, or
// another Go value, such as that of a case of a switch.
func (gn *generator) goArg(ex ast.Expr) {
	gn.startFunc("", true)
	gn.argExpr(ex)
	gn.endFunc()
}

// isGoOrConst returns whether the given expression is a Go value, including a
// constant.
func (gn *generator) isGoOrConst(ex ast.Expr) bool {
	g, _ := gn.goExpr(ex)
	return g
}

// callOther generates a call of a function that is not named, such as
// a method of an expression or a function value, whose args can be any
// values.
func (gn *generator) callOther(ex *ast.CallExpr) {
	gn.startFunc("", true)
	if _, _, _, _, ok := goalparser.Index(ex.Fun); ok { // a generic function, or an element that is a function
		gn.copyNode(ex.Fun)
	} else {
		gn.expr(ex.Fun)
	}
	gn.argsList(ex.Args)
	gn.copyNode(ex)
	gn.endFunc()
}

// callIsTensor returns whether the given call returns a tensor: a numpy
// style function or property, or a registered tensor function that returns
// one (see [tensor.Funcs]).
func (gn *generator) callIsTensor(ex *ast.CallExpr) bool {
	switch x := ex.Fun.(type) {
	case *ast.Ident:
		if isConversion(ex) || gn.names.isFunc(x.Name) {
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
func (gn *generator) callPropFun(cf *ast.CallExpr, fw funWrap) {
	arg := cf.Args[0]
	ellip := fw.wrapFunc(gn)
	gn.skipTo(arg.Pos())
	_, isLit := ast.Unparen(arg).(*ast.BasicLit)
	if fw.fun == "Len()" && (isLit || gn.needsToTensor(arg)) {
		// it can be any Go value that has a len
		gn.emit("tensor.AnyLen(")
		gn.anyExpr(arg)
		gn.emit(")")
	} else {
		gn.propExpr(arg)
		if fw.fun != "" {
			gn.emit("." + fw.fun)
		}
	}
	if ellip {
		gn.emit("...")
	}
	gn.emit(")")
	gn.skipTo(cf.End())
	gn.endFunc()
}

// this calls global function through selector like: a.reshape()
func (gn *generator) callPropSelFun(cf *ast.CallExpr, ex ast.Expr, fw funWrap) {
	gn.startCall(fw.fun).argOffset = 1 // the receiver is the first arg
	gn.expr(ex)
	if len(cf.Args) > 0 {
		gn.nextArg() // did first
		gn.next(cf.Args[0])
		gn.argsList(cf.Args)
		gn.copyNode(cf)
	} else {
		gn.emit(")")
		gn.skipTo(cf.End())
	}
	gn.endFunc()
}

// callName starts the call of a named function, of the given package if
// non-empty, up to its opening paren: a numpy style function, a registered
// tensor function (see [tensor.Funcs]), including those of tmath, which
// are used without a package and lowercase, or another Go function.
func (gn *generator) callName(ex *ast.CallExpr, funName, pkgName string) {
	if fw, ok := numpyFuncs[funName]; ok {
		gn.callFunc(ex, fw.fun)
		return
	}
	name := funName
	var err error // validate name
	if pkgName != "" {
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
	fi := gn.callFunc(ex, name)
	if err != nil { // not a registered tensor function: no arg conversions
		fi.Args = nil
	}
}

// basic ident replacements
var consts = map[string]string{
	"newaxis": "tensor.NewAxis",
	"pi":      "tensor.NewFloat64Scalar(math.Pi)",
}

// isConst returns whether the given name is one of [consts], and not
// of a variable of the code.
func (gn *generator) isConst(name string) bool {
	_, ok := consts[name]
	return ok && !gn.names.isDeclared(name)
}

func (gn *generator) ident(id *ast.Ident) {
	if gn.isConst(id.Name) {
		gn.emit(consts[id.Name])
		gn.skipTo(id.End())
		return
	}
	gn.copyNode(id)
}

// mathTokens returns the given source tokens of math mode without the
// comments, and the # of math mode, which has no effect in math mode.
func mathTokens(toks Tokens) Tokens {
	return slices.DeleteFunc(slices.Clone(toks), func(t *Token) bool {
		return t.Tok == token.COMMENT || (t.Tok == token.ILLEGAL && t.Str == "#")
	})
}

// isGoStmts returns whether the given code is valid Go statements.
func isGoStmts(code string) bool {
	_, err := parser.ParseFile(token.NewFileSet(), "", "package p; func _() {"+code+"\n}", parser.SkipObjectResolution)
	return err == nil
}

// returnStmt generates a return statement, with each value converted to the
// type of the result of the function if it is a basic Go type or a tensor.
func (gn *generator) returnStmt(x *ast.ReturnStmt) {
	var res []mathResult
	if n := len(gn.names.funcs); n > 0 {
		res = gn.names.funcs[n-1].results
	}
	for i, r := range x.Results {
		gn.copyTo(r.Pos())
		if len(res) != len(x.Results) {
			gn.expr(r)
			continue
		}
		g, _ := gn.goExpr(r)
		switch {
		case isNil(r):
			gn.copyNode(r)
		case res[i].kind == mathTensor:
			if gn.needsToTensor(r) || g {
				gn.toTensor(r)
			} else {
				gn.startFunc("")
				gn.expr(r)
				gn.endFunc()
			}
		case g:
			gn.goExprOut(r)
		case res[i].typ == "bool":
			gn.cond(r)
		case res[i].kind == mathGo && basicTypes[res[i].typ]:
			gn.convertTo(res[i].typ, r)
		default:
			gn.anyExpr(r)
		}
	}
	gn.copyNode(x)
}

// caseBody generates the body of a switch or select statement, with the given
// function for the expressions of each case.
func (gn *generator) caseBody(b *ast.BlockStmt, expr func(ex ast.Expr)) {
	gn.copyTo(b.Lbrace + 1)
	for _, st := range b.List {
		gn.copyTo(st.Pos())
		cc, isCase := st.(*ast.CaseClause)
		comm, isComm := st.(*ast.CommClause)
		switch {
		case !gn.file.IsMath(st):
			gn.stmt(st)
		case isCase:
			gn.caseClause(cc, expr)
		case isComm:
			gn.depth++
			if as, ok := comm.Comm.(*ast.AssignStmt); ok && as.Tok == token.DEFINE {
				for _, l := range as.Lhs {
					if id, ok := l.(*ast.Ident); ok {
						gn.names.declare(id.Name, gn.depth, mathUnknown, "")
					}
				}
			}
			gn.depth--
			gn.clauseBody(comm.Colon, comm.Body)
		default:
			gn.stmt(st)
		}
	}
	if b.Rbrace.IsValid() {
		gn.copyTo(b.Rbrace + 1)
	}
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
			gn.funcLit(x)
			continue
		}
		switch {
		case !gn.usesMath(e):
			gn.goExprOut(e)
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

// mathExpr generates the math expressions in Go code, as in #a * b#.
func (gn *generator) mathExpr(x *goalparser.MathExpr) {
	gn.skipTo(x.List[0].Pos())
	gn.exprList(x.List)
	gn.skipTo(x.End())
}

// startCall starts a call of the given function, as [generator.startFunc].
func (gn *generator) startCall(name string) *funcInfo {
	gn.emit(name + "(")
	return gn.startFunc(name)
}

// startOpCall starts the call of the given function for the operator at the
// given position.
func (gn *generator) startOpCall(name string, op token.Pos) {
	gn.emitAt(name+"(", op)
	gn.startFunc(name)
}

// next generates a comma, and moves to the given next arg.
func (gn *generator) next(ex ast.Expr) {
	gn.emit(", ")
	gn.skipTo(ex.Pos())
}

// mathStmt generates a statement in math mode.
func (gn *generator) mathStmt(st ast.Stmt) {
	switch x := st.(type) {
	case *ast.DeclStmt:
		gn.declStmt(x)

	case *ast.LabeledStmt:
		gn.copyTo(x.Stmt.Pos())
		gn.stmt(x.Stmt)

	case *ast.ExprStmt:
		gn.expr(x.X)

	case *ast.SendStmt:
		gn.expr(x.Chan)
		gn.copyTo(x.Value.Pos())
		gn.expr(x.Value)

	case *ast.IncDecStmt:
		gn.incDecStmt(x)

	case *ast.AssignStmt:
		switch x.Tok {
		case token.DEFINE:
			gn.defineStmt(x)
		default:
			gn.assignStmt(x)
		}

	case *ast.GoStmt:
		gn.copyTo(x.Call.Pos())
		gn.callExpr(x.Call)

	case *ast.DeferStmt:
		gn.copyTo(x.Call.Pos())
		gn.callExpr(x.Call)

	case *ast.ReturnStmt:
		gn.returnStmt(x)

	case *ast.BlockStmt:
		gn.block(x)

	case *ast.IfStmt:
		gn.depth++
		gn.initStmt(x.Init)
		gn.copyTo(x.Cond.Pos())
		gn.cond(x.Cond)
		gn.block(x.Body)
		if x.Else != nil {
			gn.copyTo(x.Else.Pos())
			gn.stmt(x.Else)
		}
		gn.endScope()

	case *ast.ForStmt:
		gn.forStmt(x)

	case *ast.RangeStmt:
		gn.rangeStmt(x)

	case *ast.SwitchStmt:
		gn.depth++
		gn.initStmt(x.Init)
		if x.Tag != nil {
			if gn.isTensorExpr(x.Tag) {
				gn.addError(x.Tag.Pos(), "the cases of a switch are Go values, so a tensor must be converted to one, as in switch int(x)")
			}
			gn.copyTo(x.Tag.Pos())
			gn.anyExpr(x.Tag)
		}
		gn.caseBody(x.Body, func(ex ast.Expr) {
			if x.Tag == nil {
				gn.cond(ex)
			} else {
				gn.goArg(ex)
			}
		})
		gn.endScope()

	case *ast.TypeSwitchStmt:
		gn.depth++
		gn.initStmt(x.Init)
		if as, ok := x.Assign.(*ast.AssignStmt); ok {
			gn.names.declare(as.Lhs[0].(*ast.Ident).Name, gn.depth, mathUnknown, "")
		}
		gn.caseBody(x.Body, func(ex ast.Expr) { gn.copyNode(ex) })
		gn.endScope()

	case *ast.SelectStmt:
		gn.caseBody(x.Body, nil)

	case *ast.CaseClause: // not in a switch
		gn.caseClause(x, gn.goArg)

	default: // plain Go
		gn.copyNode(x)
	}
}

// initStmt generates the first statement of the header of a statement, if any.
func (gn *generator) initStmt(st ast.Stmt) {
	if st != nil {
		gn.copyTo(st.Pos())
		gn.mathStmt(st)
	}
}

// isOneLine returns whether the given block is complete and on one line.
func (gn *generator) isOneLine(b *ast.BlockStmt) bool {
	return b.Rbrace.IsValid() && !strings.Contains(gn.text(b.Lbrace, b.Rbrace), "\n")
}

// convertFunc returns the start of the call that converts a value to the given
// Go basic type.
func convertFunc(typ string) string {
	switch typ {
	case "float64":
		return "tensor.ToFloat64("
	case "float32":
		return "float32(tensor.ToFloat64("
	case "int":
		return "tensor.ToInt("
	case "bool":
		return "tensor.ToBool("
	case "string":
		return "tensor.ToString("
	}
	return typ + "(tensor.ToInt(" // other ints
}

// opFuncs are the tmath functions of the binary operators.
var opFuncs = map[token.Token]string{
	token.ADD:         "tmath.Add",
	token.SUB:         "tmath.Sub",
	token.MUL:         "tmath.Mul",
	goalparser.Pow:    "tmath.Pow",
	goalparser.MatMul: "matrix.Mul",
	token.QUO:         "tmath.Div",
	token.REM:         "tmath.Mod",
	token.EQL:         "tmath.Equal",
	token.LSS:         "tmath.Less",
	token.GTR:         "tmath.Greater",
	token.NEQ:         "tmath.NotEqual",
	token.LEQ:         "tmath.LessEqual",
	token.GEQ:         "tmath.GreaterEqual",
	token.LOR:         "tmath.Or",
	token.LAND:        "tmath.And",
}

// isColumn returns whether the given expression is an index by the name of a
// column, such as dt["mass"]: a single string literal.
func isColumn(ex ast.Expr) bool {
	x, ok := ex.(*ast.IndexExpr)
	if !ok {
		return false
	}
	lit, ok := x.Index.(*ast.BasicLit)
	return ok && lit.Kind == token.STRING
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

// callFunc starts the given call as one of the given function, up to its
// opening paren.
func (gn *generator) callFunc(ex *ast.CallExpr, name string) *funcInfo {
	if gn.text(gn.pos(), ex.Fun.End()) != name {
		gn.emit(name)
		gn.skipTo(ex.Lparen)
	}
	gn.copyTo(ex.Lparen + 1)
	return gn.startFunc(name)
}

// reduceArgs generates the args of a call of [stats.Reduce] for the given call,
// for the given tensor, statistic, and optional axis.
func (gn *generator) reduceArgs(stat string, ex *ast.CallExpr, tsr ast.Expr, axis []ast.Expr) {
	gn.expr(tsr)
	gn.nextArg()
	gn.emit(", stats." + stat)
	if len(axis) > 0 {
		gn.nextArg()
		gn.next(axis[0])
		gn.expr(axis[0])
	}
	gn.emit(")")
	gn.skipTo(ex.End())
	gn.endFunc()
}

// caseClause generates a case of a switch, with the given function for its
// expressions.
func (gn *generator) caseClause(cc *ast.CaseClause, expr func(ex ast.Expr)) {
	for _, ex := range cc.List {
		gn.copyTo(ex.Pos())
		expr(ex)
	}
	gn.clauseBody(cc.Colon, cc.Body)
}

// mathFuncDecl generates a function declaration in math mode, with its parameters
// declared in its body. One on a single line is plain Go.
func (gn *generator) mathFuncDecl(fd *ast.FuncDecl) {
	gn.funcName(fd)
	if fd.Body == nil || gn.isOneLine(fd.Body) {
		gn.copyNode(fd)
		return
	}
	gn.names.declareParams(fd.Recv, gn.depth+1)
	gn.names.declareParams(fd.Type.Params, gn.depth+1)
	gn.names.addFunc(fd.Type, gn.depth+1)
	gn.block(fd.Body)
}
