// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tensortypes_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"go/types"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"

	"cogentcore.org/lab/goal/transpile"
	"cogentcore.org/lab/goal/transpile/typeload"
	"cogentcore.org/lab/mvmlab/tensorsymbols"
	. "cogentcore.org/lab/mvmlab/tensortypes"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// declarations returns the exported declarations of the given package.
func declarations(p *types.Package) []string {
	qual := func(p *types.Package) string { return p.Path() }
	var res []string
	for _, nm := range p.Scope().Names() {
		o := p.Scope().Lookup(nm)
		if !o.Exported() {
			continue
		}
		res = append(res, types.ObjectString(o, qual))
		if _, ok := o.(*types.TypeName); !ok {
			continue
		}
		for m := range types.NewMethodSet(types.NewPointer(o.Type())).Methods() {
			if m.Obj().Exported() {
				res = append(res, nm+": "+types.ObjectString(m.Obj(), qual))
			}
		}
	}
	slices.Sort(res)
	return res
}

// TestCurrent tests that the types are those of the current code of the
// packages of Cogent Lab, and that all those of tensorsymbols are there.
func TestCurrent(t *testing.T) {
	pkgs, err := Packages()
	require.NoError(t, err)
	tensorsymbols.Load()
	for path := range tensorsymbols.Values {
		assert.Contains(t, pkgs, path, "add it to make")
	}
	paths := slices.Sorted(maps.Keys(pkgs))
	imp, err := typeload.NewImporter(".", token.NewFileSet(), paths)
	require.NoError(t, err)
	for _, path := range paths {
		if !strings.HasPrefix(path, "cogentcore.org/") {
			continue // depends on the version of Go
		}
		p, err := imp.Import(path)
		require.NoError(t, err)
		assert.Equal(t, declarations(p), declarations(pkgs[path]), "%s has changed: run go generate in mvmlab/tensortypes", path)
	}
}

// TestTranspile tests that what math mode knows about the types of code is the
// same with these types as with those of the go command.
func TestTranspile(t *testing.T) {
	pkgs, err := Packages()
	require.NoError(t, err)
	paths := slices.Sorted(maps.Keys(pkgs))
	gocmd, err := typeload.NewImporter(".", token.NewFileSet(), paths)
	require.NoError(t, err)
	src := "package main\n"
	for _, path := range paths {
		src += "import " + strconv.Quote(path) + "\n"
	}
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, 0)
	require.NoError(t, err)
	files, err := filepath.Glob("../../goal/transpile/testdata/*.goal")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, fn := range files {
		code, err := os.ReadFile(fn)
		require.NoError(t, err)
		guesses := func(imp types.Importer) []transpile.ExprType {
			var res []transpile.ExprType
			st := transpile.NewState()
			st.Types = transpile.NewTypes("main", fset, []*ast.File{f}, f, imp)
			st.TypeLog = func(g transpile.ExprType) { res = append(res, g) }
			st.TranspileCode(string(code))
			return res
		}
		got := guesses(Importer{})
		assert.Equal(t, guesses(gocmd), got, fn)
		for _, g := range got {
			assert.NotEmpty(t, g.Type, "%s:%d: %s", fn, g.Line, g.Text)
		}
	}
}
