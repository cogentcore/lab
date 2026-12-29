// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"cmp"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"slices"
	"strconv"

	"cogentcore.org/lab/goal/transpile/goalparser"
)

// Types has the types of the declarations of a package, from the Go type
// checker, for the types of the expressions in its functions.
type Types struct {
	// Package has the declarations of the package.
	Package *types.Package

	// Imports are the packages that the file imports, by their names in it.
	Imports map[string]*types.Package

	// ScriptImports are the imports that were found for the file, if it is a
	// script, which [State.GoFile] then does not have to find again.
	ScriptImports []string

	// tensor is the type of the tensor.Tensor interface.
	tensor *types.Interface

	// importer is for the packages that the code imports.
	importer types.Importer
}

// NewTypes returns the types of the declarations of the package of the given
// path, which has the given files, for transpiling the file that has the Go
// code of file, with the given importer for the packages that they import.
// The bodies of functions are not used, so they can have errors. Other errors
// are ignored: what has one has no type.
func NewTypes(path string, fset *token.FileSet, files []*ast.File, file *ast.File, imp types.Importer) *Types {
	conf := types.Config{Importer: imp, IgnoreFuncBodies: true, FakeImportC: true, Error: func(error) {}}
	pkg, _ := conf.Check(path, fset, files, nil)
	ts := &Types{Package: pkg, Imports: map[string]*types.Package{}, importer: imp}
	for _, is := range file.Imports {
		p, err := strconv.Unquote(is.Path.Value)
		if err != nil {
			continue
		}
		name := ""
		if is.Name != nil {
			name = is.Name.Name
		}
		ts.Import(name, p)
	}
	if tp, err := imp.Import("cogentcore.org/lab/tensor"); err == nil && tp != nil {
		if tn := tp.Scope().Lookup("Tensor"); tn != nil {
			ts.tensor, _ = tn.Type().Underlying().(*types.Interface)
		}
	}
	return ts
}

// Import makes the package of the given path known by the given name, or by its
// own if that is empty. What is in a package that has no types has no type.
func (ts *Types) Import(name, path string) {
	if name == "_" || name == "." {
		return
	}
	p := ts.importPackage(path)
	if p == nil {
		return
	}
	if name == "" {
		name = p.Name()
	}
	ts.Imports[name] = p
}

// importPackage returns the package of the given path. If it has no types, that
// is the one that the type checker makes for an import with an error, for which
// what is in it is not an error, so that a struct with a field of a type of it
// has the types of its other fields.
func (ts *Types) importPackage(path string) *types.Package {
	if p, err := ts.importer.Import(path); err == nil && p != nil {
		return p
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", "package p; import "+strconv.Quote(path), 0)
	if err != nil {
		return nil
	}
	info := &types.Info{Implicits: map[ast.Node]types.Object{}}
	conf := types.Config{Error: func(error) {}} // without an importer, there is always an error
	conf.Check("p", fset, []*ast.File{f}, info)
	if pn, ok := info.Implicits[f.Imports[0]].(*types.PkgName); ok {
		return pn.Imported()
	}
	return nil
}

// isTensor returns whether the given type is one of a tensor.
func (ts *Types) isTensor(typ types.Type) bool {
	return typ != nil && ts.tensor != nil && types.Implements(typ, ts.tensor)
}

// typeScope has the types of the variables that are declared at the current
// position in the code. The Go type checker gives the types of new variables,
// from the Go code that is generated for the statement that declares them,
// so they are what the variables have in the end, in math mode too.
type typeScope struct {
	*Types

	// objs are the local variables, types and constants, in order.
	objs []scopeObject

	// funcDecl is the type of the function declaration whose body is next, if
	// known.
	funcDecl *types.Signature

	// declared are the names that [typeScope.declareDecls] declared.
	declared map[string]bool
}

// scopeObject is an object that is declared in the block of the given depth.
type scopeObject struct {
	types.Object
	depth int

	// isPrevious is whether it is of code before the current one, of which an
	// interpreter can declare the names again.
	isPrevious bool
}

// lookup returns the innermost declaration of the given name, or nil.
func (sc *typeScope) lookup(name string) types.Object {
	for _, o := range slices.Backward(sc.objs) {
		if o.Name() == name {
			return o.Object
		}
	}
	if sc.Package != nil {
		if o := sc.Package.Scope().Lookup(name); o != nil {
			return o
		}
	}
	if p := sc.Imports[name]; p != nil {
		return types.NewPkgName(token.NoPos, sc.Package, name, p)
	}
	return nil
}

// declare records the given object as declared at the given depth. One without a
// type, as its value has an error, has the invalid type, which hides an outer
// one of its name.
func (sc *typeScope) declare(o types.Object, depth int) {
	if o == nil || o.Name() == "_" {
		return
	}
	if o.Type() == nil {
		o = types.NewVar(o.Pos(), o.Pkg(), o.Name(), types.Typ[types.Invalid])
	}
	if depth == 0 { // the previous one is not used anymore
		sc.objs = slices.DeleteFunc(sc.objs, func(so scopeObject) bool { return so.depth == 0 && so.Name() == o.Name() })
	}
	sc.objs = append(sc.objs, scopeObject{Object: o, depth: depth})
}

// endBlocks forgets the objects of the blocks that are deeper than the
// given depth, which have ended.
func (sc *typeScope) endBlocks(depth int) {
	sc.objs = slices.DeleteFunc(sc.objs, func(o scopeObject) bool { return o.depth > depth })
}

// check checks the given Go expression, with the types of the names in it,
// and those of the given extra objects.
func (sc *typeScope) check(ex ast.Expr, extra ...types.Object) *types.Info {
	info, _ := sc.checkErr(ex, extra...)
	return info
}

// newPackage returns a new package for checking code of the current one.
func (sc *typeScope) newPackage() *types.Package {
	path, name := "main", "main"
	if sc.Package != nil { // for its unexported fields
		path, name = sc.Package.Path(), cmp.Or(sc.Package.Name(), name)
	}
	return types.NewPackage(path, name)
}

// addTo adds what the given name is declared as, if anything, to the given package.
func (sc *typeScope) addTo(env *types.Package, name string) {
	if env.Scope().Lookup(name) != nil {
		return
	}
	o := sc.lookup(name)
	if o == nil {
		return
	}
	if pn, ok := o.(*types.PkgName); ok { // has to be one of env
		o = types.NewPkgName(token.NoPos, env, pn.Name(), pn.Imported())
	}
	env.Scope().Insert(o)
}

// errNotGo is the error of [typeScope.checkErr] for what only math mode has.
var errNotGo = errors.New("not a Go expression")

// checkErr is [typeScope.check], also returning the error of the type checker.
func (sc *typeScope) checkErr(ex ast.Expr, extra ...types.Object) (*types.Info, error) {
	env := sc.newPackage()
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}}
	isGo := true
	for _, o := range extra {
		env.Scope().Insert(o)
	}
	goalparser.Inspect(ex, func(n ast.Node) bool {
		if goalparser.IsGoal(n) {
			isGo = false
		}
		if id, ok := n.(*ast.Ident); ok {
			sc.addTo(env, id.Name)
		}
		return true
	})
	if !isGo { // which has no type in Go
		return info, errNotGo
	}
	// An error, as for a variable that is not used, stops the checker, but what
	// is before it has its types.
	err := types.CheckExpr(token.NewFileSet(), env, token.NoPos, ex, info)
	if te, ok := err.(types.Error); ok && !te.Soft {
		for id, o := range info.Defs {
			if _, ok := o.(*types.TypeName); ok { // it may not be complete, which types panics for
				info.Defs[id] = types.NewTypeName(o.Pos(), o.Pkg(), o.Name(), types.Typ[types.Invalid])
			}
		}
	}
	return info, err
}

// declareStmts declares the variables of the given generated Go statements at
// the given depth: those that are not in a block of them, except for the
// variables of the header of one, such as a range loop.
func (sc *typeScope) declareStmts(code string, depth int) {
	f, _ := parser.ParseFile(token.NewFileSet(), "", "package p; func _() {"+code+"\n}", parser.SkipObjectResolution)
	if f == nil || len(f.Decls) == 0 {
		return
	}
	fd, ok := f.Decls[0].(*ast.FuncDecl)
	if !ok || fd.Body == nil {
		return
	}
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		if fl, ok := n.(*ast.FuncLit); ok { // its variables are its own
			fl.Body.List = nil
		}
		return true
	})
	info := sc.check(&ast.FuncLit{Type: fd.Type, Body: fd.Body})
	ast.Inspect(fd.Body, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncType, *ast.StructType, *ast.InterfaceType:
			return false
		case *ast.CaseClause: // the variable of a type switch
			sc.declare(info.Implicits[x], depth)
		case *ast.AssignStmt:
			if len(x.Lhs) > 1 { // only the new ones are declared
				for _, l := range x.Lhs {
					if id, ok := l.(*ast.Ident); ok && sc.isDeclaredAt(id.Name, depth) {
						delete(info.Defs, id)
					}
				}
			}
		case *ast.Ident:
			sc.declare(info.Defs[x], depth)
		}
		return true
	})
}

// isDeclaredAt returns whether the given name is declared at the given depth.
func (sc *typeScope) isDeclaredAt(name string, depth int) bool {
	return slices.ContainsFunc(sc.objs, func(o scopeObject) bool { return o.depth == depth && o.Name() == name && !o.isPrevious })
}

// declareFunc declares the params and results of a function at the given depth.
func (sc *typeScope) declareFunc(recv *ast.FieldList, ft *ast.FuncType, depth int) {
	params := &ast.FieldList{}
	for _, fl := range []*ast.FieldList{recv, ft.Params} {
		if fl == nil {
			continue
		}
		for _, fd := range fl.List {
			if len(fd.Names) > 0 {
				params.List = append(params.List, fd)
			}
		}
	}
	lit := &ast.FuncLit{Type: &ast.FuncType{Params: params, Results: ft.Results}, Body: &ast.BlockStmt{}}
	info := sc.check(lit)
	fls := []*ast.FieldList{params, ft.Results}
	for _, fl := range fls {
		if fl == nil {
			continue
		}
		for _, fd := range fl.List {
			for _, id := range fd.Names {
				sc.declare(info.Defs[id], depth)
			}
		}
	}
}

// receiverType returns the name of the type of the receiver of the given method.
func receiverType(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) != 1 {
		return ""
	}
	typ := ast.Unparen(fd.Recv.List[0].Type)
	if st, ok := typ.(*ast.StarExpr); ok {
		typ = ast.Unparen(st.X)
	}
	if x, _, _, _, ok := goalparser.Index(typ); ok {
		typ = x
	}
	if id, ok := typ.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// declaredFunc returns the type of the given function or method of the package, or
// nil if it is not known. Its type parameters are only in that.
func (sc *typeScope) declaredFunc(fd *ast.FuncDecl) *types.Signature {
	if fd.Body == nil {
		return nil
	}
	var fun types.Object
	if fd.Recv == nil {
		fun = sc.lookup(fd.Name.Name)
	} else {
		tn, ok := sc.lookup(receiverType(fd)).(*types.TypeName)
		if !ok || tn.Type() == nil {
			return nil
		}
		fun, _, _ = types.LookupFieldOrMethod(tn.Type(), true, tn.Pkg(), fd.Name.Name)
	}
	fn, ok := fun.(*types.Func)
	if !ok {
		return nil
	}
	sig := fn.Signature()
	if sig.Recv() != nil { // that of the declaration, with the names of its type params
		sig = fn.Origin().Signature()
	}
	return sig
}

// declareSignature declares the receiver, params, results and type parameters of
// a function of the given type at the given depth.
func (sc *typeScope) declareSignature(sig *types.Signature, depth int) {
	for _, tps := range []*types.TypeParamList{sig.RecvTypeParams(), sig.TypeParams()} {
		for tp := range tps.TypeParams() {
			sc.declare(tp.Obj(), depth)
		}
	}
	if rv := sig.Recv(); rv != nil && rv.Name() != "" {
		sc.declare(rv, depth)
	}
	for _, tup := range []*types.Tuple{sig.Params(), sig.Results()} {
		for v := range tup.Variables() {
			if v.Name() != "" {
				sc.declare(v, depth)
			}
		}
	}
}

// mathType is the type of an expression of math mode.
type mathType struct {
	types.TypeAndValue

	// tensor is whether it is a tensor.
	tensor bool
}

// known returns whether the type is known.
func (mt mathType) known() bool {
	return mt.tensor || mt.Type != nil && mt.Type != types.Typ[types.Invalid]
}

// tensorType is a tensor, of any type.
var tensorType = mathType{tensor: true}

// typeOf returns the type of the given expression of math mode. It is that of
// Go, except for what has a tensor in math mode: an operator or an index with
// a tensor, one that Go does not have for the types, and the functions of
// math mode.
func (gn *generator) typeOf(ex ast.Expr) mathType {
	switch x := ex.(type) {
	case *goalparser.ArrayLit:
		return tensorType
	case *goalparser.MathExpr:
		if len(x.List) == 1 {
			return gn.typeOf(x.List[0])
		}
		return mathType{}
	case *goalparser.ShellExpr, *goalparser.RangeExpr:
		return mathType{}
	case *ast.ParenExpr:
		return gn.typeOf(x.X)
	case *ast.Ident:
		if gn.scopes.lookup(x.Name) == nil && gn.isConst(x.Name) {
			return tensorType
		}
	case *ast.BinaryExpr:
		if x.Op == goalparser.MatMul || x.Op == goalparser.Pow {
			return tensorType
		}
		if (x.Op == token.EQL || x.Op == token.NEQ) && (isNil(x.X) || isNil(x.Y)) {
			return mathType{TypeAndValue: types.TypeAndValue{Type: types.Typ[types.UntypedBool]}}
		}
		cp := *x
		return gn.typeOfOp(&cp, &cp.X, &cp.Y)
	case *ast.UnaryExpr:
		cp := *x
		if !isTensorUnary(x.Op) { // as in &x
			return gn.typeOfParts(&cp, &cp.X)
		}
		return gn.typeOfOp(&cp, &cp.X)
	case *ast.StarExpr:
		cp := *x
		return gn.typeOfParts(&cp, &cp.X)
	case *ast.TypeAssertExpr:
		cp := *x
		return gn.typeOfParts(&cp, &cp.X)
	case *ast.SelectorExpr:
		cp := *x
		if mt := gn.typeOfParts(&cp, &cp.X); mt.known() {
			return mt
		}
		if gn.typeOf(x.X).tensor && tensorNames()[x.Sel.Name] {
			return tensorType
		}
		return mathType{}
	case *ast.IndexExpr:
		xt := gn.typeOf(x.X)
		if xt.tensor || xt.IsValue() && (gn.isMathIndex(x.Index) || !canIndex(xt.Type)) {
			return tensorType
		}
		toInt := func(ex ast.Expr) ast.Expr { return ex }
		if isIntIndexed(xt.Type) { // see goIntIndex
			toInt = func(ex ast.Expr) ast.Expr {
				if ex != nil && gn.typeOf(ex).tensor {
					return &ast.BasicLit{Kind: token.INT, Value: "0"}
				}
				return ex
			}
		}
		if rng, ok := x.Index.(*goalparser.RangeExpr); ok {
			sl := &ast.SliceExpr{X: x.X, Low: toInt(rng.Low), High: toInt(rng.High)}
			return gn.typeOfParts(sl, &sl.X, &sl.Low, &sl.High)
		}
		cp := *x
		cp.Index = toInt(x.Index)
		return gn.typeOfParts(&cp, &cp.X, &cp.Index)
	case *ast.IndexListExpr:
		if gn.typeOf(x.X).IsValue() || gn.typeOf(x.X).tensor {
			return tensorType
		}
	case *ast.CallExpr:
		if gn.isMathCall(x) {
			return tensorType
		}
		cp := *x
		cp.Args = slices.Clone(x.Args)
		parts := []*ast.Expr{&cp.Fun}
		if _, ok := cp.Fun.(*ast.Ident); ok {
			parts = nil
		}
		for i := range cp.Args {
			parts = append(parts, &cp.Args[i])
		}
		if mt := gn.typeOfParts(&cp, parts...); mt.known() || mt.IsVoid() {
			return mt
		}
		// Math mode converts the args, so the result is what matters.
		ft := gn.typeOf(x.Fun)
		if ft.IsType() { // a conversion
			return mathType{TypeAndValue: types.TypeAndValue{Type: ft.Type}, tensor: gn.scopes.isTensor(ft.Type)}
		}
		if ft.IsBuiltin() {
			if x.Fun.(*ast.Ident).Name == "len" {
				return mathType{TypeAndValue: types.TypeAndValue{Type: types.Typ[types.Int]}}
			}
			if nm := x.Fun.(*ast.Ident).Name; nm == "max" || nm == "min" { // those of math mode
				return tensorType
			}
			for _, a := range x.Args {
				if gn.typeOf(a).tensor { // a function of math mode of the same name, as copy
					return tensorType
				}
			}
			return mathType{}
		}
		sig, ok := ft.Type.(*types.Signature)
		if !ok || sig.TypeParams() != nil {
			return mathType{}
		}
		if sig.Results().Len() != 1 {
			return mathType{TypeAndValue: types.TypeAndValue{Type: sig.Results()}}
		}
		typ := sig.Results().At(0).Type()
		return mathType{types.TypeAndValue{Type: typ}, gn.scopes.isTensor(typ)}
	case *ast.FuncLit:
		cp := *x
		cp.Body = &ast.BlockStmt{}
		return gn.goTypeOf(&cp)
	case *ast.CompositeLit:
		if x.Type == nil {
			return mathType{}
		}
		return gn.goTypeOf(&ast.CompositeLit{Type: x.Type})
	}
	return gn.goTypeOf(ex)
}

// isMathCall returns whether the given call is of a function of math mode that
// returns a tensor, as zeros(3) and a.sum().
func (gn *generator) isMathCall(x *ast.CallExpr) bool {
	switch f := x.Fun.(type) {
	case *ast.Ident:
		o := gn.scopes.lookup(f.Name)
		if _, ok := o.(*types.PkgName); ok { // as rand(3), when there is a rand package
			o = nil
		}
		return o == nil && types.Universe.Lookup(f.Name) == nil && gn.callIsTensor(x)
	case *ast.SelectorExpr:
		if id, ok := f.X.(*ast.Ident); ok && gn.scopes.lookup(id.Name) == nil {
			return gn.callIsTensor(x) // of a package that is only in math mode, as linalg
		}
		return gn.typeOf(f.X).tensor && !gn.typeOf(f).known() || gn.typeOf(f).tensor
	}
	return false
}

// isMathIndex returns whether the given index is one that only a tensor has.
func (gn *generator) isMathIndex(ex ast.Expr) bool {
	switch x := ex.(type) {
	case *goalparser.RangeExpr:
		return x.Step != nil || x.Low != nil && gn.isMathIndex(x.Low) || x.High != nil && gn.isMathIndex(x.High)
	case *ast.UnaryExpr:
		return x.Op == token.SUB
	}
	return false
}

// typeOfOp returns the type of the given operator, whose operands are the given
// parts of it: a tensor if any of them is, or if Go does not have it for their
// types, as for an int and a float64.
func (gn *generator) typeOfOp(ex ast.Expr, parts ...*ast.Expr) mathType {
	for _, p := range parts {
		pt := gn.typeOf(*p)
		if pt.tensor {
			return tensorType
		}
		if !pt.known() && !pt.IsNil() {
			return mathType{}
		}
	}
	if mt := gn.typeOfParts(ex, parts...); mt.known() {
		return mt
	}
	return tensorType
}

// typeOfParts returns the type of the given Go expression, after setting the
// given parts of it to variables of their types, or constants with their values,
// as they can have what only math mode has.
func (gn *generator) typeOfParts(ex ast.Expr, parts ...*ast.Expr) mathType {
	var extra []types.Object
	for i, p := range parts {
		if *p == nil {
			continue
		}
		if _, ok := (*p).(*ast.Ident); ok {
			continue
		}
		pt := gn.typeOf(*p)
		nm := "goal·" + strconv.Itoa(i)
		switch {
		case pt.IsType() || pt.IsNil() || pt.IsBuiltin():
			continue
		case pt.Value != nil:
			extra = append(extra, types.NewConst(token.NoPos, nil, nm, pt.Type, pt.Value))
		case pt.Type != nil:
			extra = append(extra, types.NewVar(token.NoPos, nil, nm, pt.Type))
		case pt.tensor && gn.scopes.tensor != nil:
			extra = append(extra, types.NewVar(token.NoPos, nil, nm, gn.scopes.tensor))
		default:
			return mathType{}
		}
		*p = ast.NewIdent(nm)
	}
	return gn.goTypeOf(ex, extra...)
}

// goTypeOf returns the type that the given expression has in Go.
func (gn *generator) goTypeOf(ex ast.Expr, extra ...types.Object) mathType {
	tv := gn.scopes.check(ex, extra...).Types[ex]
	return mathType{tv, tv.IsValue() && gn.scopes.isTensor(tv.Type)}
}

// ExprType is an expression of math mode with its type.
type ExprType struct {
	// Line is the line of the expression in the code, from 1.
	Line int

	// Text is the source of the expression.
	Text string

	// Tensor is whether it is a tensor.
	Tensor bool

	// Type is the type of the expression, or "" if it is not known.
	Type string
}

// logType calls [State.TypeLog] for the given expression.
func (gn *generator) logType(ex ast.Expr) {
	log := gn.state.TypeLog
	if gn.scopes == nil || log == nil || !gn.math || ex.Pos() == token.NoPos || isLiterals(ex) {
		return
	}
	switch x := ex.(type) {
	case *goalparser.RangeExpr: // not a value
		return
	case *ast.Ident:
		if _, ok := gn.scopes.lookup(x.Name).(*types.PkgName); ok {
			return
		}
	}
	mt := gn.typeOf(ex)
	if tp, ok := mt.Type.(*types.Tuple); ok && tp.Len() == 0 || mt.IsType() || mt.IsBuiltin() { // not a value
		return
	}
	et := ExprType{Line: gn.lineOf(offset(ex.Pos())) + 1, Text: gn.text(ex.Pos(), ex.End())}
	if mt.known() {
		et.Tensor, et.Type = mt.tensor, "tensor"
		if mt.Type != nil {
			et.Type = types.TypeString(mt.Type, func(p *types.Package) string { return p.Name() })
		}
	}
	log(et)
}
