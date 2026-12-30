// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"go/ast"
	"go/token"
	"slices"

	"cogentcore.org/lab/goal/transpile/goalparser"
)

// mathNames is what math mode knows about the variables and blocks of the
// code so far, from its syntax only, without type information.
//
// A variable is known to be a plain Go value if math mode declared it in a
// way that makes it one: the variables of a for loop header, var
// declarations of basic types, := of a conversion like int(x) or of an
// expression of other Go values, and basic-typed function parameters.
// Operators on Go values stay Go operators. A variable is known to be a
// tensor if math mode defined it with := as one. Other variables, such as
// those of Go code outside of math mode, can be either, and are converted
// at run time (see [tensor.ToTensor] and the other To functions).
//
// Each name has the brace depth of the block that it is declared in, and
// is forgotten at the end of that block.
type mathNames struct {
	names []mathName

	// funcs are the functions whose bodies are open.
	funcs []mathFunc
}

// mathKind is the kind of value of a variable, as math mode knows it.
type mathKind int

const (
	// mathUnknown is a variable that can be a tensor or a Go value.
	mathUnknown mathKind = iota

	// mathGo is a plain Go value.
	mathGo

	// mathTensor is a tensor.
	mathTensor
)

// mathName is a variable name and its kind of value.
type mathName struct {
	name  string
	depth int
	kind  mathKind

	// typ is the Go basic type of a Go variable, if known, such as int,
	// or [scalarTensor] for a tensor variable that is known to be a scalar.
	typ string

	// params are the parameters of a function, if known.
	params []mathParam
}

// mathParam is a parameter of a function of the code.
type mathParam struct {
	kind mathKind
	typ  string

	// variadic is whether it takes any number of args.
	variadic bool

	// goOnly is whether its type is one of Go that has no tensors or basic
	// values, such as a pointer to a struct.
	goOnly bool
}

// declareFunc records the given name as declared at the given depth as
// a function of the given type.
func (mn *mathNames) declareFunc(name string, depth int, ft *ast.FuncType) {
	if name == "_" {
		return
	}
	mn.declare(name, depth, mathGo, funcType)
	if ft == nil || ft.Params == nil {
		return
	}
	var params []mathParam
	for _, fd := range ft.Params.List {
		typ := fd.Type
		var pr mathParam
		if el, ok := typ.(*ast.Ellipsis); ok {
			typ, pr.variadic = el.Elt, true
		}
		pr.kind, pr.typ = typeKind(typ)
		switch x := typ.(type) {
		case *ast.SelectorExpr:
			if pr.kind == mathTensor && x.Sel.Name != "Tensor" { // a specific type of tensor
				pr.kind = mathUnknown
			}
			pr.goOnly = !mentionsTensor(typ)
		case *ast.Ident:
			pr.goOnly = !basicTypes[x.Name] && x.Name != "any"
		case *ast.InterfaceType:
		default:
			pr.goOnly = !mentionsTensor(typ)
		}
		for range max(len(fd.Names), 1) {
			params = append(params, pr)
		}
	}
	mn.names[len(mn.names)-1].params = params
}

// param returns the parameter of the function of the code of the given name
// for the arg of the given index, and whether it is known.
func (mn *mathNames) param(name string, arg int) (mathParam, bool) {
	params := mn.lookup(name).params
	n := len(params)
	switch {
	case arg < n:
		return params[arg], true
	case n > 0 && params[n-1].variadic:
		return params[n-1], true
	}
	return mathParam{}, false
}

// scalarTensor is the type of a tensor variable with a single value, which
// is that of a range loop.
const scalarTensor = "scalar"

// funcType is the type of a variable that is known to be a function, which
// hides a function of math mode of the same name.
const funcType = "func"

// isFunc returns whether the given name is a known function of the code.
func (mn *mathNames) isFunc(name string) bool { return mn.lookup(name).typ == funcType }

// canCall returns whether the given name is that of a variable or function of
// the code that can be called, so that it hides a function of math mode of the
// same name. A number or a tensor does not, as in sum := 0.0 and then sum(a).
func (mn *mathNames) canCall(name string) bool {
	nm := mn.lookup(name)
	return nm.typ == funcType || (nm.kind == mathUnknown && mn.isDeclared(name))
}

// isDeclared returns whether the given name is declared in the code.
func (mn *mathNames) isDeclared(name string) bool {
	return slices.ContainsFunc(mn.names, func(n mathName) bool { return n.name == name })
}

// endBlocks forgets the names and functions of the blocks that are deeper
// than the given depth, which have ended.
func (mn *mathNames) endBlocks(depth int) {
	mn.names = slices.DeleteFunc(mn.names, func(n mathName) bool { return n.depth > depth })
	mn.funcs = slices.DeleteFunc(mn.funcs, func(f mathFunc) bool { return f.depth > depth })
}

// lookup returns the innermost declaration of the given name, which is
// of unknown kind for one that math mode has not seen declared.
func (mn *mathNames) lookup(name string) mathName {
	for i := len(mn.names) - 1; i >= 0; i-- {
		if mn.names[i].name == name {
			return mn.names[i]
		}
	}
	return mathName{name: name}
}

// kind returns the kind of the innermost declaration of the given name.
func (mn *mathNames) kind(name string) mathKind { return mn.lookup(name).kind }

// isGo returns whether the given name is a known Go variable.
func (mn *mathNames) isGo(name string) bool { return mn.kind(name) == mathGo }

// isTensor returns whether the given name is a known tensor variable.
func (mn *mathNames) isTensor(name string) bool { return mn.kind(name) == mathTensor }

// declare records the given name as declared at the given depth with the
// given kind, and Go type if known, replacing a declaration at the same
// depth. Declaring it as unknown hides a declaration of an outer block.
func (mn *mathNames) declare(name string, depth int, kind mathKind, typ string) {
	if name == "_" {
		return
	}
	mn.names = slices.DeleteFunc(mn.names, func(n mathName) bool { return n.name == name && n.depth == depth })
	mn.names = append(mn.names, mathName{name: name, depth: depth, kind: kind, typ: typ})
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

// usedAsGo returns whether the given variable is used as a Go value that is
// not a tensor in the given statements, as in p.Name (see [tensorNames]),
// up to where another variable of that name is defined.
func (gn *generator) usedAsGo(name string, sts []ast.Stmt) bool {
	isName := func(ex ast.Expr) bool {
		id, ok := ex.(*ast.Ident)
		return ok && id.Name == name
	}
	used := false
	for _, st := range sts {
		goalparser.Inspect(st, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.TypeAssertExpr:
				used = used || isName(x.X)
			case *ast.SelectorExpr:
				used = used || isName(x.X) && !tensorNames()[x.Sel.Name]
			case *ast.CallExpr:
				used = used || isName(x.Fun)
				for i, a := range x.Args {
					used = used || isName(a) && gn.isGoOnlyArg(x, i)
				}
			case *goalparser.ShellStmt, *goalparser.ShellExpr, *goalparser.MathCommand, *goalparser.BadStmt:
				used = used || usedInText(name, gn.text(n.Pos(), n.End()))
			}
			return !used
		})
		if as, ok := st.(*ast.AssignStmt); used || ok && as.Tok == token.DEFINE && slices.ContainsFunc(as.Lhs, isName) {
			break
		}
	}
	return used
}

// usedInText is [generator.usedAsGo] for the text of a command, or of a
// statement with a syntax error, which have no syntax tree.
func usedInText(name, text string) bool {
	toks := TokensFromString(text)
	for i, t := range toks {
		if t.Tok != token.IDENT || t.Str != name || i+2 >= len(toks) || toks[i+1].Tok != token.PERIOD {
			continue
		}
		if sel := toks[i+2]; sel.Tok == token.LPAREN || sel.Tok == token.IDENT && !tensorNames()[sel.Str] {
			return true
		}
	}
	return false
}

// isGoOnlyArg returns whether the given arg of the given call is for a
// parameter of a function of the code that is not a tensor or a basic value,
// or is appended to a slice that is not known to be one of basic values.
func (gn *generator) isGoOnlyArg(call *ast.CallExpr, arg int) bool {
	fun, ok := call.Fun.(*ast.Ident)
	if !ok || call.Ellipsis.IsValid() && arg == len(call.Args)-1 {
		return false
	}
	if fun.Name == "append" && arg > 0 {
		id, ok := call.Args[0].(*ast.Ident)
		if !ok {
			return true
		}
		nm := gn.names.lookup(id.Name)
		return nm.kind != mathTensor && !basicTypes[elemType(nm.typ)]
	}
	pr, ok := gn.names.param(fun.Name, arg)
	return ok && pr.goOnly
}

// clone returns a copy of the names.
func (mn *mathNames) clone() mathNames {
	return mathNames{names: slices.Clone(mn.names), funcs: slices.Clone(mn.funcs)}
}
