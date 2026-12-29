// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

// This file has the types of the declarations of code that is not a package, as
// that of a script or an interpreter: those of a package are in [NewTypes].

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"strconv"
	"strings"

	"cogentcore.org/lab/mvmlab/tensortypes"
)

// UseTypes sets the [State.Types] for code that is not a package, and that can
// use the given packages, by name with their import paths, without an import.
// Those that are not in [tensortypes], as those of the GUI, have no types, so
// math mode converts their values at run time.
//
// It is also called by the contentcode command of Cogent Core, which finds it by
// its name and type, as that works with versions of this package without it too.
func (st *State) UseTypes(pkgs map[string]string) {
	st.Types = NewTypes("main", token.NewFileSet(), nil, &ast.File{}, tensortypes.Importer{})
	for name, path := range pkgs {
		st.Types.Import(name, path)
	}
}

// declareDecls declares the imports, types, methods and generic functions of the
// code, which can use those after them, before the code that uses them.
func (gn *generator) declareDecls() {
	sc := gn.scopes
	if sc == nil || !gn.state.FuncToVar { // has those of the package
		return
	}
	sc.declared = map[string]bool{}
	var src strings.Builder
	var methods []*ast.FuncDecl
	for _, st := range gn.file.Stmts {
		ds, ok := st.(*ast.DeclStmt)
		if !ok {
			continue
		}
		switch x := ds.Decl.(type) {
		case *ast.GenDecl:
			switch x.Tok {
			case token.IMPORT:
				sc.declareImports(x)
			case token.TYPE:
				for _, sp := range x.Specs {
					if ts, ok := sp.(*ast.TypeSpec); ok {
						sc.declared[ts.Name.Name] = true
					}
				}
				src.WriteString(gn.text(x.Pos(), x.End()) + "\n")
			}
		case *ast.FuncDecl:
			switch {
			case x.Recv != nil:
				methods = append(methods, x)
			case x.Type.TypeParams != nil:
				sc.declared[x.Name.Name] = true
			default:
				continue
			}
			if x.Recv == nil || sc.declared[receiverType(x)] {
				src.WriteString(gn.text(x.Pos(), x.Type.End()) + " {}\n")
			}
		}
	}
	if len(sc.declared) > 0 {
		sc.declareFile(src.String())
	}
	for _, fd := range methods {
		if !sc.declared[receiverType(fd)] { // a type of code before this
			sc.declareMethod(fd)
		}
	}
}

// declareImports declares the packages of the given import declaration.
func (sc *typeScope) declareImports(gd *ast.GenDecl) {
	for _, sp := range gd.Specs {
		is, ok := sp.(*ast.ImportSpec)
		if !ok {
			continue
		}
		path, err := strconv.Unquote(is.Path.Value)
		if err != nil || is.Name != nil && (is.Name.Name == "_" || is.Name.Name == ".") {
			continue
		}
		if p := sc.importPackage(path); p != nil {
			name := p.Name()
			if is.Name != nil {
				name = is.Name.Name
			}
			sc.declare(types.NewPkgName(token.NoPos, sc.Package, name, p), 0)
		}
	}
}

// declareFile declares the types and functions of the given Go declarations.
func (sc *typeScope) declareFile(src string) {
	env := sc.newPackage()
	fset := token.NewFileSet()
	f, _ := parser.ParseFile(fset, "", "package "+env.Name()+"\n"+src, parser.SkipObjectResolution)
	if f == nil {
		return
	}
	ast.Inspect(f, func(n ast.Node) bool {
		if id, ok := n.(*ast.Ident); ok && !sc.declared[id.Name] {
			sc.addTo(env, id.Name)
		}
		return true
	})
	conf := &types.Config{IgnoreFuncBodies: true, Error: func(error) {}}
	types.NewChecker(conf, fset, env, nil).Files([]*ast.File{f})
	for name := range sc.declared {
		sc.declare(env.Scope().Lookup(name), 0)
	}
}

// declareMethod declares the given method of a type that is already declared.
func (sc *typeScope) declareMethod(fd *ast.FuncDecl) {
	tn, ok := sc.lookup(receiverType(fd)).(*types.TypeName)
	if !ok {
		return
	}
	named, ok := tn.Type().(*types.Named)
	if !ok || named.TypeParams() != nil {
		return
	}
	lit := &ast.FuncLit{Type: fd.Type, Body: &ast.BlockStmt{}}
	sig, ok := sc.check(lit).Types[lit].Type.(*types.Signature)
	if !ok {
		return
	}
	var rtyp types.Type = named
	if _, ok := ast.Unparen(fd.Recv.List[0].Type).(*ast.StarExpr); ok {
		rtyp = types.NewPointer(named)
	}
	rname := ""
	if nms := fd.Recv.List[0].Names; len(nms) > 0 {
		rname = nms[0].Name
	}
	recv := types.NewVar(token.NoPos, tn.Pkg(), rname, rtyp)
	sig = types.NewSignatureType(recv, nil, nil, sig.Params(), sig.Results(), sig.Variadic())
	for m := range named.Methods() {
		if m.Name() != fd.Name.Name {
			continue
		}
		if !types.Identical(m.Signature(), sig) {
			sc.forgetType(named)
		}
		return
	}
	named.AddMethod(types.NewFunc(token.NoPos, tn.Pkg(), fd.Name.Name, sig))
}

// forgetType makes the types that have the given one unknown, as a method of it
// was declared again with another type, which the type can not have.
func (sc *typeScope) forgetType(named *types.Named) {
	for i, o := range sc.objs {
		if hasType(o.Type(), named, map[types.Type]bool{}) {
			sc.objs[i].Object = types.NewVar(o.Pos(), o.Pkg(), o.Name(), types.Typ[types.Invalid])
		}
	}
}

// hasType returns whether the given type is or has the given named one.
func hasType(typ types.Type, named *types.Named, seen map[types.Type]bool) bool {
	if typ == named {
		return true
	}
	if typ == nil || seen[typ] {
		return false
	}
	seen[typ] = true
	has := func(typ types.Type) bool { return hasType(typ, named, seen) }
	switch t := typ.(type) {
	case *types.Named:
		if t.Obj().Pkg() == nil || t.Obj().Pkg().Path() != named.Obj().Pkg().Path() {
			return false
		}
		for m := range t.Methods() {
			if has(m.Type()) {
				return true
			}
		}
		return has(t.Underlying())
	case *types.Pointer:
		return has(t.Elem())
	case *types.Slice:
		return has(t.Elem())
	case *types.Array:
		return has(t.Elem())
	case *types.Chan:
		return has(t.Elem())
	case *types.Map:
		return has(t.Key()) || has(t.Elem())
	case *types.Struct:
		for f := range t.Fields() {
			if has(f.Type()) {
				return true
			}
		}
	case *types.Tuple:
		for v := range t.Variables() {
			if has(v.Type()) {
				return true
			}
		}
	case *types.Signature:
		return has(t.Params()) || has(t.Results())
	}
	return false
}
