// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

// This file has what the types of Go, from [generator.typeOf], decide for the
// code of math mode, if there are types: see [State.Types]. What they do not
// know is left to what is known from the code only, in mathtypes.go.

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"

	"cogentcore.org/lab/goal/transpile/goalparser"
	"cogentcore.org/lab/tensor"
)

// valueType returns the type of the given expression, and whether it is known
// to be a value of a type. The type of a constant that has only literals is
// not that of a value, as math mode takes it to be what it is used as.
func (gn *generator) valueType(ex ast.Expr) (mathType, bool) {
	if gn.scopes == nil || isLiterals(ex) {
		return mathType{}, false
	}
	mt := gn.typeOf(ex)
	if !mt.known() || mt.IsType() || mt.IsBuiltin() || mt.IsNil() || mt.IsVoid() {
		return mathType{}, false
	}
	if _, ok := mt.Type.(*types.Tuple); ok {
		return mathType{}, false
	}
	return mt, true
}

// isLiterals returns whether the given expression has only literals, of numbers,
// strings and bools, and operators on them.
func isLiterals(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *ast.BasicLit:
		return true
	case *ast.Ident:
		return x.Name == "true" || x.Name == "false"
	case *ast.ParenExpr:
		return isLiterals(x.X)
	case *ast.UnaryExpr:
		return isLiterals(x.X)
	case *ast.BinaryExpr:
		return isLiterals(x.X) && isLiterals(x.Y)
	}
	return false
}

// isGoCode returns whether the given expression is the same in Go as in math
// mode, so that its code is its source: one that Go allows. That is not so for
// the comparison of tensors, and for a division of literals where any value can
// be, as in fmt.Println(1/2), which are those of tensors in math mode.
func (gn *generator) isGoCode(ex ast.Expr) bool {
	if gn.scopes == nil || isLiterals(ex) {
		return false
	}
	isMath := false
	goalparser.Inspect(ex, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.BinaryExpr:
			if (x.Op == token.EQL || x.Op == token.NEQ) && !isNil(x.X) && !isNil(x.Y) {
				isMath = isMath || gn.typeOf(x.X).tensor || gn.typeOf(x.Y).tensor
			}
		case *ast.CallExpr:
			for _, a := range x.Args {
				isMath = isMath || isLiterals(a) && hasDivision(a)
			}
		}
		return !isMath
	})
	if isMath {
		return false
	}
	info, err := gn.scopes.checkErr(goSyntax(ex))
	if err != nil {
		return false
	}
	for _, tv := range info.Types { // which has no errors for what is not known
		if tv.Type == types.Typ[types.Invalid] {
			return false
		}
	}
	return true
}

// hasDivision returns whether the given expression has a division.
func hasDivision(ex ast.Expr) bool {
	has := false
	ast.Inspect(ex, func(n ast.Node) bool {
		x, ok := n.(*ast.BinaryExpr)
		has = has || ok && x.Op == token.QUO
		return !has
	})
	return has
}

// goSyntax returns the given expression with the slices of Go as such, and
// without the bodies of functions, for the type checker. It copies what it
// changes.
func goSyntax(ex ast.Expr) ast.Expr {
	list := func(exs []ast.Expr) []ast.Expr {
		exs = slices.Clone(exs)
		for i, x := range exs {
			exs[i] = goSyntax(x)
		}
		return exs
	}
	switch x := ex.(type) {
	case *ast.ParenExpr:
		cp := *x
		cp.X = goSyntax(x.X)
		return &cp
	case *ast.UnaryExpr:
		cp := *x
		cp.X = goSyntax(x.X)
		return &cp
	case *ast.StarExpr:
		cp := *x
		cp.X = goSyntax(x.X)
		return &cp
	case *ast.BinaryExpr:
		cp := *x
		cp.X, cp.Y = goSyntax(x.X), goSyntax(x.Y)
		return &cp
	case *ast.SelectorExpr:
		cp := *x
		cp.X = goSyntax(x.X)
		return &cp
	case *ast.TypeAssertExpr:
		cp := *x
		cp.X = goSyntax(x.X)
		return &cp
	case *ast.KeyValueExpr:
		cp := *x
		cp.Key, cp.Value = goSyntax(x.Key), goSyntax(x.Value)
		return &cp
	case *ast.CompositeLit:
		cp := *x
		cp.Elts = list(x.Elts)
		return &cp
	case *ast.CallExpr:
		cp := *x
		cp.Fun, cp.Args = goSyntax(x.Fun), list(x.Args)
		return &cp
	case *ast.FuncLit:
		return &ast.FuncLit{Type: x.Type, Body: &ast.BlockStmt{List: []ast.Stmt{&ast.ForStmt{Body: &ast.BlockStmt{}}}}}
	case *ast.IndexExpr:
		if rng, ok := x.Index.(*goalparser.RangeExpr); ok && rng.Step == nil {
			sl := &ast.SliceExpr{X: goSyntax(x.X), Lbrack: x.Lbrack, Rbrack: x.Rbrack}
			if rng.Low != nil {
				sl.Low = goSyntax(rng.Low)
			}
			if rng.High != nil {
				sl.High = goSyntax(rng.High)
			}
			return sl
		}
		cp := *x
		cp.X, cp.Index = goSyntax(x.X), goSyntax(x.Index)
		return &cp
	}
	return ex
}

// goPart is [generator.mathNode] for an expression in one of Go, whose type is
// known. It generates the parts that are not Go: a tensor of math mode, or a
// call with args that have to be converted. It returns whether to generate the
// nodes in it.
func (gn *generator) goPart(ex ast.Expr) bool {
	mt, ok := gn.valueType(ex)
	if !ok || gn.isGoCode(ex) {
		return true
	}
	if mt.tensor {
		gn.copyTo(ex.Pos())
		gn.anyExpr(ex)
		return false
	}
	if x, ok := ex.(*ast.CallExpr); ok {
		gn.copyTo(ex.Pos())
		gn.callExpr(x)
		return false
	}
	if x, ok := ex.(*ast.IndexExpr); ok && isIntIndexed(gn.typeOf(x.X).Type) {
		gn.copyTo(ex.Pos())
		gn.goIntIndex(x)
		return false
	}
	return true
}

// isIntIndexed returns whether a value of the given type has elements that can
// not be those of a tensor, so that an index that is a tensor is an int: a string,
// or a slice or array of other values than numbers, strings and bools.
func isIntIndexed(typ types.Type) bool {
	if typ == nil {
		return false
	}
	var el types.Type
	switch t := typ.Underlying().(type) {
	case *types.Basic:
		return t.Info()&types.IsString != 0
	case *types.Slice:
		el = t.Elem()
	case *types.Array:
		el = t.Elem()
	default:
		return false
	}
	_, isBasic := el.Underlying().(*types.Basic)
	return !isBasic && !types.IsInterface(el)
}

// goIntIndex generates an element or slice of Go of a value that
// [isIntIndexed], with the indexes that are tensors converted to an int.
func (gn *generator) goIntIndex(x *ast.IndexExpr) {
	gn.node(x.X)
	index := []ast.Expr{x.Index}
	if rng, ok := x.Index.(*goalparser.RangeExpr); ok {
		index = []ast.Expr{rng.Low, rng.High}
	}
	for _, ix := range index {
		if ix == nil {
			continue
		}
		gn.copyTo(ix.Pos())
		if gn.isTensorExpr(ix) {
			gn.intExpr(ix)
		} else {
			gn.node(ix)
		}
	}
	gn.copyNode(x)
}

// typeName returns the name of the given type as [typeString] has it: that of a
// basic type, or a slice, array or map of them, "func" for a function, and ""
// for others.
func typeName(typ types.Type) string {
	switch t := types.Unalias(typ).(type) {
	case *types.Basic:
		return types.Typ[t.Kind()].Name()
	case *types.Slice:
		return "[]" + typeName(t.Elem())
	case *types.Array:
		return "[]" + typeName(t.Elem())
	case *types.Map:
		return "map[" + typeName(t.Key()) + "]" + typeName(t.Elem())
	case *types.Signature:
		return funcType
	}
	return ""
}

// isTensorType returns whether the given type is tensor.Tensor, which the values
// of math mode have.
func (gn *generator) isTensorType(typ types.Type) bool {
	return typ != nil && gn.scopes.tensor != nil && types.IsInterface(typ) && types.Identical(typ.Underlying(), gn.scopes.tensor)
}

// typeKindOf is [typeKind] for a type of Go.
func (gn *generator) typeKindOf(typ types.Type) (mathKind, string) {
	if gn.isTensorType(typ) {
		return mathTensor, ""
	}
	if nm := typeName(typ); basicTypes[nm] {
		return mathGo, nm
	}
	return mathUnknown, ""
}

// fits returns whether the given expression is a Go value that can be used as
// one of the given Go basic type, without converting it.
func (gn *generator) fits(ex ast.Expr, typ string) bool {
	mt, ok := gn.valueType(ex)
	if !ok || !basicTypes[typ] {
		return gn.isGoOrConst(ex)
	}
	return !mt.tensor && gn.assignable(ex, mt, types.Universe.Lookup(typ).Type())
}

// assignable returns whether the given expression, of the given type, can be
// assigned to a variable of the given type.
func (gn *generator) assignable(ex ast.Expr, mt mathType, typ types.Type) bool {
	switch {
	case isNil(ex):
		return typeName(typ) == ""
	case mt.Type == nil: // a tensor of math mode
		return gn.isTensorType(typ)
	case mt.Value != nil && !types.IsInterface(typ): // a constant has to fit in the type
		env := types.NewPackage("p", "p")
		env.Scope().Insert(types.NewConst(token.NoPos, env, "c", mt.Type, mt.Value))
		env.Scope().Insert(types.NewVar(token.NoPos, env, "f", types.NewSignatureType(nil, nil, nil, types.NewTuple(types.NewVar(token.NoPos, env, "", typ)), nil, false)))
		call := &ast.CallExpr{Fun: ast.NewIdent("f"), Args: []ast.Expr{ast.NewIdent("c")}}
		return types.CheckExpr(token.NewFileSet(), env, token.NoPos, call, nil) == nil
	}
	return types.AssignableTo(mt.Type, typ)
}

// constType returns the type of the given expression, including one that has only
// literals, for [generator.assignable].
func (gn *generator) constType(ex ast.Expr) (mathType, bool) {
	if gn.scopes != nil && (isLiterals(ex) || isNil(ex)) {
		return gn.goTypeOf(ex), true
	}
	return gn.valueType(ex)
}

// goAssign generates an assignment of a value to a Go variable, field or
// element whose type is known, and returns whether it did: as such if Go allows
// it, and with a conversion to its type for = if that is a basic type or
// tensor.Tensor, except for a tensor that is assigned to a basic type.
func (gn *generator) goAssign(as *ast.AssignStmt) bool {
	if gn.scopes == nil || len(as.Lhs) != len(as.Rhs) || as.Tok == token.DEFINE {
		return false
	}
	isGo := true
	typs := make([]types.Type, len(as.Lhs))
	for i, l := range as.Lhs {
		if id, ok := l.(*ast.Ident); ok && id.Name == "_" {
			if len(as.Lhs) == 1 {
				return false
			}
			continue
		}
		if ix, ok := l.(*ast.IndexExpr); ok && gn.typeOf(ix.X).tensor {
			return false
		}
		if _, ok := l.(*ast.IndexListExpr); ok {
			return false
		}
		lt, ok := gn.valueType(l)
		if !ok || lt.Type == nil {
			return false
		}
		typs[i] = lt.Type
		r := as.Rhs[i]
		rt, ok := gn.constType(r)
		if ok && as.Tok != token.ASSIGN {
			if lt.tensor || rt.tensor {
				return false
			}
			op := as.Tok - token.ADD_ASSIGN + token.ADD
			bin := &ast.BinaryExpr{X: l, Op: op, Y: r}
			rt = gn.typeOf(bin)
			ok = rt.known() && !rt.tensor
		}
		isGo = isGo && ok && gn.assignable(r, rt, lt.Type)
	}
	if !isGo {
		if as.Tok != token.ASSIGN {
			return false
		}
		if len(as.Lhs) == 1 {
			kind, _ := gn.typeKindOf(typs[0])
			if kind == mathUnknown {
				return false
			}
			// A tensor has to have only one value, which tensor.SetVar checks.
			if rt, ok := gn.constType(as.Rhs[0]); kind == mathGo && (!ok || rt.tensor) {
				return false
			}
		}
	}
	for _, l := range as.Lhs {
		gn.copyTo(l.Pos())
		if gn.isGoIndex(l) { // its index can be a tensor
			gn.goIndex(l.(*ast.IndexExpr))
		} else {
			gn.node(l)
		}
	}
	for i, r := range as.Rhs {
		gn.copyTo(r.Pos())
		kind, typ := mathUnknown, ""
		if !isGo && typs[i] != nil {
			kind, typ = gn.typeKindOf(typs[i])
		}
		if isGo {
			gn.node(r)
		} else {
			gn.value(kind, typ, r)
		}
	}
	return true
}

// typeParam returns the parameter that the given arg of the given call is for,
// if the type of the function is known.
func (gn *generator) typeParam(call *ast.CallExpr, arg int) (mathParam, bool) {
	if gn.scopes == nil || call.Ellipsis.IsValid() {
		return mathParam{}, false
	}
	ft := gn.typeOf(call.Fun)
	if !ft.known() || ft.Type == nil || ft.IsType() || ft.IsBuiltin() {
		return mathParam{}, false
	}
	sig, ok := ft.Type.Underlying().(*types.Signature)
	if !ok || sig.TypeParams() != nil {
		return mathParam{}, false
	}
	n := sig.Params().Len()
	if n == 0 || arg >= n && !sig.Variadic() {
		return mathParam{}, false
	}
	typ := sig.Params().At(min(arg, n-1)).Type()
	pr := mathParam{}
	if sig.Variadic() && arg >= n-1 {
		pr.variadic = true
		typ = typ.(*types.Slice).Elem()
	}
	pr.kind, pr.typ = gn.typeKindOf(typ)
	pr.goOnly = pr.kind == mathUnknown && !gn.scopes.isTensor(typ) && !types.IsInterface(typ)
	return pr, true
}

// canIndex returns whether Go can index values of the given type. Others are
// those of math mode, as a column of a table.
func canIndex(typ types.Type) bool {
	switch t := typ.Underlying().(type) {
	case *types.Basic:
		return t.Info()&types.IsString != 0 || t.Kind() == types.Invalid
	case *types.Pointer:
		_, ok := t.Elem().Underlying().(*types.Array)
		return ok
	case *types.Interface:
		_, ok := types.Unalias(typ).(*types.TypeParam)
		return ok
	case *types.Slice, *types.Array, *types.Map, *types.Signature:
		return true
	}
	return false
}

// canRange returns whether Go can range over values of the given type.
func canRange(typ types.Type) bool {
	switch t := typ.Underlying().(type) {
	case *types.Basic:
		return t.Info()&(types.IsInteger|types.IsString) != 0
	case *types.Pointer:
		_, ok := t.Elem().Underlying().(*types.Array)
		return ok
	case *types.Slice, *types.Array, *types.Map, *types.Chan, *types.Signature:
		return true
	}
	return false
}

// canConvert returns whether the given Go value can be converted to the given
// basic type as in Go. An int is not converted to a string as in Go, which
// would be the character of that number.
func (gn *generator) canConvert(ex ast.Expr, typ string) bool {
	mt, ok := gn.valueType(ex)
	if !ok {
		return gn.isGoOrConst(ex)
	}
	if mt.tensor {
		return false
	}
	if b, ok := mt.Type.Underlying().(*types.Basic); ok && typ == "string" && b.Info()&types.IsInteger != 0 {
		return b.Kind() == types.Int32 || b.Kind() == types.Uint8 || b.Kind() == types.UntypedRune
	}
	return types.ConvertibleTo(mt.Type, types.Universe.Lookup(typ).Type())
}

// isElem returns whether the given element of a composite literal, whose
// elements are of the given kind and type, is one of Go as such.
func (gn *generator) isElem(ex ast.Expr, kind mathKind, typ string) bool {
	mt, ok := gn.valueType(ex)
	if !ok {
		return !gn.usesMath(ex)
	}
	return !mt.tensor && (kind == mathUnknown || kind == mathGo && gn.fits(ex, typ))
}

// isGoFunc returns whether the given function of a call is known to be a Go
// function or method that is not one of tensors (see [tensor.Funcs]).
func (gn *generator) isGoFunc(fun ast.Expr) bool {
	ft, ok := gn.valueType(fun)
	if !ok || ft.tensor || ft.Type == nil {
		return false
	}
	if _, ok := ft.Type.Underlying().(*types.Signature); !ok {
		return false
	}
	sel, ok := fun.(*ast.SelectorExpr)
	if !ok {
		return true
	}
	if id, ok := sel.X.(*ast.Ident); ok {
		if _, ok := gn.scopes.lookup(id.Name).(*types.PkgName); ok {
			_, err := tensor.FuncByName(id.Name + "." + sel.Sel.Name)
			return err != nil && id.Name != "fmt"
		}
	}
	return true
}

// canCall is [mathNames.canCall] for the function of a call.
func (gn *generator) canCall(id *ast.Ident) bool {
	if gn.scopes == nil {
		return gn.names.canCall(id.Name)
	}
	switch o := gn.scopes.lookup(id.Name).(type) {
	case nil, *types.PkgName:
		return false
	case *types.TypeName, *types.Func:
		return true
	default:
		if o.Type() == types.Typ[types.Invalid] {
			return gn.names.canCall(id.Name)
		}
		_, ok := o.Type().Underlying().(*types.Signature)
		return ok
	}
}

// isTyped returns whether the type of the given value is known.
func (gn *generator) isTyped(ex ast.Expr) bool {
	_, ok := gn.valueType(ex)
	return ok
}

// isResultsCall returns whether the given call is of a Go function that is known
// to have no results, or several.
func (gn *generator) isResultsCall(call *ast.CallExpr) bool {
	if gn.scopes == nil {
		return false
	}
	mt := gn.typeOf(call)
	_, ok := mt.Type.(*types.Tuple)
	return ok || mt.IsVoid()
}

// isTypedAssign returns whether the types of all of the variables and values of
// the given assignment are known, so that [generator.goAssign] has decided
// whether it is one of Go.
func (gn *generator) isTypedAssign(as *ast.AssignStmt) bool {
	if gn.scopes == nil || len(as.Lhs) != len(as.Rhs) {
		return false
	}
	for i, l := range as.Lhs {
		if id, ok := l.(*ast.Ident); (!ok || id.Name != "_") && !gn.isTyped(l) {
			return false
		}
		if _, ok := gn.constType(as.Rhs[i]); !ok {
			return false
		}
	}
	return true
}
