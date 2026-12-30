// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

// This file has what math mode knows about the types of expressions, from the
// code only: whether a value is a tensor or one of Go, as [mathNames] has for
// the variables. It does not generate any code. The types of Go, if there are
// any (see typecode.go), are used first.

import (
	"go/ast"
	"go/token"
	"reflect"
	"strings"

	"cogentcore.org/lab/goal/transpile/goalparser"
	"cogentcore.org/lab/tensor"
)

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

// isGoStmt returns whether the given statement only involves Go values:
// an increment of a Go variable, or an assignment of Go values to them.
func (gn *generator) isGoStmt(s ast.Stmt) bool {
	switch x := s.(type) {
	case *ast.IncDecStmt:
		id, ok := x.X.(*ast.Ident)
		return ok && gn.names.isGo(id.Name)
	case *ast.AssignStmt:
		if x.Tok == token.DEFINE || gn.isTypedAssign(x) { // see goAssign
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
	if mt, ok := gn.valueType(ex); ok {
		return mt.tensor
	}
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
	gn.logType(ex)
	if _, isFunc := ex.(*ast.FuncLit); !isFunc {
		if mt, ok := gn.valueType(ex); ok {
			return !mt.tensor
		}
	}
	return gn.notMathTensor(ex)
}

// notMathTensor returns whether the given expression is not known to be a tensor
// from the code only: one that math mode makes, or a function of tensors returns.
func (gn *generator) notMathTensor(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.Ident:
		if gn.isConst(x.Name) {
			return false
		}
		return !gn.names.isTensor(x.Name)
	case *ast.ParenExpr:
		return gn.notMathTensor(x.X)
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
	return !gn.isGoExpr(ex) || !gn.fits(ex, "int")
}

// goType returns the Go type of the given expression, and whether it is a
// Go value, made only of known Go variables, literals and conversions (see
// [mathNames]), and whether it has any such variable or conversion. The
// type is "" if not known, and an untyped type for a constant, such as
// "untyped int". An operator on values of types that Go does not allow it
// on, such as an int and a float64, is not a Go value.
func (gn *generator) goType(ex ast.Expr) (typ string, isGo, hasName bool) {
	if mt, ok := gn.valueType(ex); ok {
		if mt.tensor {
			return "", false, false
		}
		return typeName(mt.Type), true, true
	}
	if call, ok := ex.(*ast.CallExpr); ok && gn.isResultsCall(call) {
		return "", gn.isGoCode(ex), true
	}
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
	gn.logType(ex)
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

// isConversion returns whether the given call is a conversion to a Go
// basic type, such as float64(x).
func isConversion(x *ast.CallExpr) bool {
	id, ok := x.Fun.(*ast.Ident)
	return ok && basicTypes[id.Name] && len(x.Args) == 1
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
	return false, gn.notMathTensor(ex) || gn.isGoExpr(ex)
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

// isNameIndex returns whether the given index is by a name that is a sum with
// a string literal, as in m["key"+x], which is that of a map or a table.
func (gn *generator) isNameIndex(ix *ast.IndexExpr) bool {
	isStr, ok := gn.isConcat(ix.Index)
	return isStr && ok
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

// isGoOrConst returns whether the given expression is a Go value, including a
// constant.
func (gn *generator) isGoOrConst(ex ast.Expr) bool {
	g, _ := gn.goExpr(ex)
	return g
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

// isMapValue returns whether the given expression is a new map, whose elements
// are not tensors.
func isMapValue(ex ast.Expr) bool {
	var typ ast.Expr
	switch x := ex.(type) {
	case *ast.CompositeLit:
		typ = x.Type
	case *ast.CallExpr:
		if id, ok := x.Fun.(*ast.Ident); ok && id.Name == "make" && len(x.Args) > 0 {
			typ = x.Args[0]
		}
	}
	_, ok := typ.(*ast.MapType)
	return ok && !mentionsTensor(typ)
}

// literalType returns the Go type of the given value if it is a number,
// string or char literal, with an optional sign, and otherwise "".
func literalType(ex ast.Expr) string {
	if x, ok := ex.(*ast.UnaryExpr); ok && (x.Op == token.SUB || x.Op == token.ADD) {
		ex = x.X
	}
	if lit, ok := ex.(*ast.BasicLit); ok {
		return defaultType(literalTypes[lit.Kind])
	}
	return ""
}

// literalTypes are the untyped types of the literals of each token.
var literalTypes = map[token.Token]string{
	token.INT:    "untyped int",
	token.FLOAT:  "untyped float",
	token.STRING: "untyped string",
	token.CHAR:   "untyped rune",
}

// defaultType returns the default type of an untyped type, which is the
// type of a variable defined as such a value, and other types as such.
func defaultType(typ string) string {
	switch typ {
	case "untyped int":
		return "int"
	case "untyped float":
		return "float64"
	case "untyped string":
		return "string"
	case "untyped rune":
		return "rune"
	case "untyped bool":
		return "bool"
	}
	return typ
}

// isUntyped returns whether the given type is that of an untyped constant.
func isUntyped(typ string) bool { return strings.HasPrefix(typ, "untyped ") }

// isFloatType returns whether the given type is a float type.
func isFloatType(typ string) bool { return typ == "float64" || typ == "float32" }

// isNumberType returns whether the given type is a number type.
func isNumberType(typ string) bool {
	return basicTypes[typ] && typ != "bool" && typ != "string"
}

// commonType returns the type of the result of a Go arithmetic operator on
// values of the given types, and whether Go allows the operator on them,
// as far as math mode knows: types that it does not know ("") are taken
// to be allowed, and untyped constants are converted to the other type,
// to which a float constant can only be converted if it is a float type.
func commonType(a, b string) (string, bool) {
	switch {
	case isCompositeType(a) || isCompositeType(b): // no operators
		return "", false
	case a == b:
		return a, true
	case a == "" || b == "":
		return "", true
	case isUntyped(a) && isUntyped(b): // different untyped constants: numbers only
		if !isNumberType(defaultType(a)) || !isNumberType(defaultType(b)) {
			return "", false
		}
		if a == "untyped float" || b == "untyped float" {
			return "untyped float", true
		}
		return a, true
	case isUntyped(b):
		return a, untypedFits(b, a)
	case isUntyped(a):
		return b, untypedFits(a, b)
	}
	return "", false
}

// isCompositeType returns whether the given type is that of a slice, array,
// map or function, as returned by typeString.
func isCompositeType(typ string) bool {
	return strings.HasPrefix(typ, "[") || strings.HasPrefix(typ, "map[") || typ == funcType
}

// typeString returns the name of the given type expression, if it is that of
// a basic type, or a slice, array or map of them, with "" for others.
func typeString(ex ast.Expr) string {
	switch x := ex.(type) {
	case *ast.Ident:
		if basicTypes[x.Name] {
			return x.Name
		}
	case *ast.ArrayType:
		return "[]" + typeString(x.Elt)
	case *ast.MapType:
		return "map[" + typeString(x.Key) + "]" + typeString(x.Value)
	case *ast.FuncType:
		return funcType
	}
	return ""
}

// elemType returns the type of the elements of a value of the given type of
// typeString, or "" if not known.
func elemType(typ string) string {
	if typ == "string" {
		return "uint8"
	}
	if !isCompositeType(typ) {
		return ""
	}
	_, el, _ := strings.Cut(typ, "]")
	return el
}

// keyType returns the type of the key of a range over a value of the given
// type of typeString, or "" if not known.
func keyType(typ string) string {
	if m, ok := strings.CutPrefix(typ, "map["); ok {
		k, _, _ := strings.Cut(m, "]")
		return k
	}
	if typ == "string" || strings.HasPrefix(typ, "[") || strings.HasSuffix(typ, "int") {
		return "int"
	}
	return ""
}

// mentionsTensor returns whether the given type expression has a type of the
// packages of tensors in it.
func mentionsTensor(ex ast.Expr) bool {
	found := false
	ast.Inspect(ex, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && (id.Name == "tensor" || id.Name == "table" || id.Name == "tensorfs") {
			found = true
		}
		return !found
	})
	return found
}

// untypedFits returns whether a constant of the given untyped type can be
// converted to the given type.
func untypedFits(untyped, typ string) bool {
	switch untyped {
	case "untyped int", "untyped rune":
		return isNumberType(typ)
	case "untyped float":
		return isFloatType(typ)
	case "untyped string":
		return typ == "string"
	case "untyped bool":
		return typ == "bool"
	}
	return false
}

// usesMath returns whether the given expression has something that only math
// mode has: an array literal, slicing, a matrix product or power, a function
// of math mode, or a tensor variable.
func (gn *generator) usesMath(ex ast.Expr) bool {
	uses := false
	var visit func(ex ast.Expr)
	visit = func(ex ast.Expr) {
		switch x := ex.(type) {
		case *ast.Ident:
			uses = uses || gn.isConst(x.Name) || gn.names.isTensor(x.Name)
		case *ast.ParenExpr:
			visit(x.X)
		case *ast.UnaryExpr:
			visit(x.X)
		case *ast.StarExpr:
			visit(x.X)
		case *ast.BinaryExpr:
			uses = uses || x.Op == goalparser.MatMul || x.Op == goalparser.Pow
			visit(x.X)
			visit(x.Y)
		case *ast.SelectorExpr:
			visit(x.X)
		case *goalparser.RangeExpr, *goalparser.ArrayLit, *ast.IndexListExpr:
			uses = true
		case *ast.IndexExpr:
			visit(x.X)
			visit(x.Index)
		case *ast.CallExpr:
			if id, ok := x.Fun.(*ast.Ident); ok {
				uses = uses || gn.callIsTensor(x) && id.Name != "len" && id.Name != "copy" && !gn.names.isGo(id.Name)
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

// isGoElement returns whether the given expression is an element of a slice
// or map of Go values that are not numbers, as objs[i] of objs[i].Name,
// given that the given name is selected from it.
func (gn *generator) isGoElement(ex ast.Expr, sel string) bool {
	return !tensorNames()[sel] && gn.isGoIndex(ex)
}

// isGoIndex returns whether the given expression is an index expression that
// can be one of Go ([ast.IndexExpr]): of a variable or field that is not
// known to be a tensor, with one index.
func (gn *generator) isGoIndex(ex ast.Expr) bool {
	x, ok := ex.(*ast.IndexExpr)
	if !ok {
		return false
	}
	switch x.Index.(type) {
	case *goalparser.RangeExpr, *ast.Ellipsis, *goalparser.ArrayLit:
		return false
	}
	if _, ok := x.X.(*ast.IndexExpr); ok {
		return gn.isGoIndex(x.X)
	}
	if xt, ok := gn.valueType(x.X); ok && !xt.tensor && !canIndex(xt.Type) {
		return false
	}
	return !gn.isTensorExpr(x.X)
}

// goIterFuncs are the packages with functions that return Go iterators or
// slices to range over, as in range maps.All(m).
var goIterFuncs = map[string]bool{"maps": true, "slices": true}

// isGoRange returns whether the given range loop, over a value that is not
// known to be a Go value, is over Go values that are not numbers or strings.
func (gn *generator) isGoRange(x *ast.RangeStmt) bool {
	if _, _, _, _, ok := goalparser.Index(x.X); ok {
		if !gn.isGoIndex(x.X) {
			return false
		}
	} else if gn.isTensorExpr(x.X) {
		return false
	}
	switch r := x.X.(type) {
	case *ast.CallExpr:
		if sel, ok := r.Fun.(*ast.SelectorExpr); ok {
			if pkg, ok := sel.X.(*ast.Ident); ok && (goIterFuncs[pkg.Name] || strings.HasSuffix(sel.Sel.Name, "Seq")) {
				return true
			}
		}
	case *ast.UnaryExpr, *ast.BinaryExpr, *goalparser.ArrayLit:
		return false
	}
	for _, v := range []ast.Expr{x.Key, x.Value} {
		if id, ok := v.(*ast.Ident); ok && id.Name != "_" && gn.usedAsGo(id.Name, x.Body.List) {
			return true
		}
	}
	return false
}

// kindBool is the kind of the bool constants, true and false, which are
// identifiers rather than literals.
const kindBool = token.IDENT

// inferKindExpr infers the basic Kind level type from given expression
func inferKindExpr(ex ast.Expr) token.Token {
	if ex == nil {
		return token.ILLEGAL
	}
	switch x := ex.(type) {
	case *ast.BadExpr:
		return token.ILLEGAL

	case *ast.Ident:
		// todo: get type of object is not possible!
		if x.Name == "true" || x.Name == "false" {
			return kindBool
		}

	case *ast.UnaryExpr:
		return inferKindExpr(x.X)

	case *ast.BinaryExpr:
		ta := inferKindExpr(x.X)
		tb := inferKindExpr(x.Y)
		if ta == tb {
			return ta
		}
		if ta != token.ILLEGAL {
			return ta
		} else {
			return tb
		}

	case *ast.BasicLit:
		return x.Kind // key grounding

	case *ast.FuncLit:

	case *ast.ParenExpr:
		return inferKindExpr(x.X)

	case *ast.SelectorExpr:

	case *ast.TypeAssertExpr:

	case *goalparser.ArrayLit:
		return inferKindExprList(x.Elts)

	case *ast.CallExpr:

	}
	return token.ILLEGAL
}

// inferKindExprList infers the basic Kind level type of the given
// expressions, such as the elements of an array literal: the first one
// that is known, except that float takes precedence over int.
func inferKindExprList(ex []ast.Expr) token.Token {
	kind := token.ILLEGAL
	for _, x := range ex {
		t := inferKindExpr(x)
		switch {
		case t == token.FLOAT && kind == token.INT:
			kind = t
		case kind == token.ILLEGAL:
			kind = t
		}
	}
	return kind
}
