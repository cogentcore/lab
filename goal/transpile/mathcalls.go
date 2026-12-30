// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

// This file generates the function calls of math mode, with their args
// converted to the types of the params.

import (
	"fmt"
	"go/ast"
	"go/token"
	"strconv"
	"strings"

	"cogentcore.org/lab/goal/transpile/goalparser"
	"cogentcore.org/lab/tensor"
)

// funcInfo has info about a function whose args are being generated.
type funcInfo struct {
	tensor.Func

	// current arg index we are processing
	curArg int

	// nargs is the number of args of the call.
	nargs int

	// argOffset is the number of args of the function that are not in the
	// args list of the call, such as the receiver of a.reshape(3, 2).
	argOffset int

	// call is the call of a Go function, whose args are converted to the types
	// of its params if they are known (see [generator.typeParam]).
	call *ast.CallExpr
}

// curArg returns the current param of the current function, or nil if not known.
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

// nextArg goes to the next param of the current function.
func (gn *generator) nextArg() {
	cfun := gn.funcs.Peek()
	if cfun == nil || len(cfun.Args) == 0 {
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

// conversion generates a conversion to a Go basic type: of a Go value as
// such, and of others with the To function of [tensor] for the type,
// such as [tensor.ToFloat64], which works for tensors and Go values.
func (gn *generator) conversion(x *ast.CallExpr) {
	typ := x.Fun.(*ast.Ident).Name
	arg := x.Args[0]
	if gn.canConvert(arg, typ) {
		gn.nodes(arg)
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

func (gn *generator) argsList(ex []ast.Expr) {
	if cfun := gn.funcs.Peek(); cfun != nil {
		cfun.nargs = len(ex) + cfun.argOffset
	}
	for i, x := range ex {
		if i > 0 {
			gn.nextArg()
		}
		gn.copyTo(x.Pos())
		if cfun := gn.funcs.Peek(); cfun != nil && cfun.Fun == nil && cfun.call != nil {
			if pr, ok := gn.typeParam(cfun.call, i); ok && pr.kind != mathUnknown {
				gn.paramArg(pr, x)
				continue
			}
		}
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
	if gn.isTensorExpr(call.Args[0]) && gn.scopes != nil {
		gn.skipTo(call.Args[0].Pos())
		gn.anyExpr(call.Args[0])
		gn.emit(".Len()")
		gn.skipTo(call.End())
		return true
	}
	gn.emit("tensor.AnyLen")
	gn.skipTo(call.Lparen)
	gn.copyTo(call.Args[0].Pos())
	gn.anyExpr(call.Args[0])
	gn.copyNode(call)
	return true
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

func (gn *generator) callExpr(ex *ast.CallExpr) {
	if isConversion(ex) {
		gn.conversion(ex)
		return
	}
	if _, ok := gn.valueType(ex); ok || gn.isResultsCall(ex) {
		if gn.isGoCode(ex) {
			gn.node(ex)
			return
		}
		if gn.typeOf(ex.Fun).IsBuiltin() && !gn.typeOf(ex).tensor {
			if !gn.lenInt(ex) {
				gn.callGoFunc(ex)
			}
			return
		}
		if gn.isGoFunc(ex.Fun) {
			gn.callOther(ex)
			return
		}
	} else if gn.isGoExpr(ex) { // a call of a Go function or method, as v.Len()
		gn.node(ex)
		return
	}
	switch x := ex.Fun.(type) {
	case *ast.Ident:
		if gn.canCall(x) || (x.Name == "copy" && len(ex.Args) == 2) || x.Name == "append" || x.Name == "make" || x.Name == "new" || x.Name == "cap" {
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
		case i > 0 && basicTypes[elem] && !gn.fits(a, elem):
			gn.convertTo(elem, a)
		default:
			pr, ok := gn.typeParam(ex, i)
			if !ok {
				pr, ok = gn.names.param(name, i)
			}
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
	isGo := gn.fits(a, pr.typ)
	isStr, isSingle := gn.isConcat(a)
	switch {
	case gn.scopes != nil && (isNil(a) || pr.typ == "string" && !isGo && isStr && isSingle): // see argExpr
		gn.goArg(a)
	case pr.kind == mathTensor && (isGo || gn.needsToTensor(a)):
		gn.toTensor(a)
	case isGo || !gn.isTyped(a) && gn.canBeAny(a):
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

// callOther generates a call of a function that is not named, such as
// a method of an expression or a function value, whose args can be any
// values.
func (gn *generator) callOther(ex *ast.CallExpr) {
	gn.startFunc("", true).call = ex
	if _, _, _, _, ok := goalparser.Index(ex.Fun); ok { // a generic function, or an element that is a function
		gn.copyNode(ex.Fun)
	} else {
		gn.expr(ex.Fun)
	}
	gn.argsList(ex.Args)
	gn.copyNode(ex)
	gn.endFunc()
}

// callPropFun generates a call of a property as a function, as in ndim(a).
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

// callPropSelFun generates a method call that is a function, as in a.reshape(2, 3).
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
		fi.call = ex
	}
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
