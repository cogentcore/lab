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

// mathNames is what math mode knows about the variables and blocks of the
// code so far, from its syntax only, as math mode transpiles one line at a
// time without type information.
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

	// switches are the switch statements whose blocks are open.
	switches []mathSwitch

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

// mathSwitch is a switch statement whose block is open.
type mathSwitch struct {
	depth int

	// tagless is whether it has no tag, so that its cases are conditions.
	tagless bool
}

// endBlocks forgets the names and switches of the blocks that are deeper
// than the given brace depth, which have ended.
func (mn *mathNames) endBlocks(depth int) {
	mn.names = slices.DeleteFunc(mn.names, func(n mathName) bool { return n.depth > depth })
	mn.switches = slices.DeleteFunc(mn.switches, func(s mathSwitch) bool { return s.depth > depth })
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

// addSwitch records a switch whose block is at the given depth.
func (mn *mathNames) addSwitch(depth int, tagless bool) {
	mn.switches = append(mn.switches, mathSwitch{depth: depth, tagless: tagless})
}

// taglessSwitch returns whether the switch whose block is at the given
// depth has no tag.
func (mn *mathNames) taglessSwitch(depth int) bool {
	for i := len(mn.switches) - 1; i >= 0; i-- {
		if mn.switches[i].depth == depth {
			return mn.switches[i].tagless
		}
	}
	return false
}

// forgetDefines records the names that the given line of Go code, outside
// of math mode, defines with :=, as unknown, as they can be of any kind,
// except for a name defined as a literal, such as n := 10, which is Go.
func (st *State) forgetDefines(toks Tokens) {
	for i, t := range toks {
		if t.Tok == token.DEFINE {
			kind, typ := mathUnknown, ""
			if i == 1 {
				if lt := literalType(toks[2:]); lt != "" {
					kind, typ = mathGo, lt
				} else if len(toks) > 2 && toks[2].Tok == token.FUNC {
					if mn := &st.math; mn.isFunc(toks[0].Str) && mn.lookup(toks[0].Str).depth == st.BraceDepth {
						return // recorded with its parameters by recordFunc
					}
					kind, typ = mathGo, funcType
				} else if isMapValue(toks[2:]) {
					kind = mathGo
				}
			}
			for _, nt := range toks[:i] {
				if nt.Tok == token.IDENT {
					st.math.declare(nt.Str, st.BraceDepth, kind, typ)
				}
			}
			return
		}
		if t.Tok != token.IDENT && t.Tok != token.COMMA {
			return
		}
	}
}

// isMapValue returns whether the value of the given tokens is a new map,
// whose elements are not tensors.
func isMapValue(toks Tokens) bool {
	if len(toks) > 2 && toks[0].Str == "make" && toks[1].Tok == token.LPAREN {
		toks = toks[2:]
	}
	return len(toks) > 0 && toks[0].Tok == token.MAP &&
		!slices.ContainsFunc(toks, func(t *Token) bool { return t.Str == "tensor" || t.Str == "table" })
}

// literalType returns the Go type of the value of the given tokens if they
// are a number, string or char literal, with an optional sign and comment,
// and otherwise "".
func literalType(toks Tokens) string {
	if len(toks) > 0 && (toks[0].Tok == token.SUB || toks[0].Tok == token.ADD) {
		toks = toks[1:]
	}
	if len(toks) == 2 && toks[1].Tok == token.COMMENT {
		toks = toks[:1]
	}
	if len(toks) != 1 {
		return ""
	}
	return defaultType(literalTypes[toks[0].Tok])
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
	i, ft := funcHeader(toks)
	if ft == nil {
		return
	}
	st.math.endBlocks(st.BraceDepth)
	if toks[i+1].Tok == token.IDENT {
		st.math.declareFunc(toks[i+1].Str, st.BraceDepth, ft)
	} else if i == 2 && toks[1].Tok == token.DEFINE {
		st.math.declareFunc(toks[0].Str, st.BraceDepth, ft)
	}
	st.math.addFunc(ft, st.BraceDepth+1)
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
