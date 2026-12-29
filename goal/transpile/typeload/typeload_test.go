// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package typeload

import (
	"fmt"
	"go/ast"
	"go/parser"
	"go/types"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"cogentcore.org/lab/goal/transpile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// goalDirs returns the directories with .goal files in the given ones.
func goalDirs(t *testing.T, roots ...string) []string {
	var dirs []string
	for _, root := range roots {
		require.NoError(t, filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() && path != root && strings.HasPrefix(d.Name(), ".") {
				return fs.SkipDir
			}
			if filepath.Ext(path) == ".goal" {
				dirs = append(dirs, filepath.Dir(path))
			}
			return nil
		}))
	}
	slices.Sort(dirs)
	return slices.Compact(dirs)
}

// TestTypes checks that the types of the variables of math mode are those that
// they have in the Go code of the .goal files of this module, and of the
// directories of GOAL_TYPE_DIRS, a list as PATH. With -v, it logs where what
// math mode takes an expression to be is not its type.
func TestTypes(t *testing.T) {
	roots := []string{"../../.."}
	if dirs := os.Getenv("GOAL_TYPE_DIRS"); dirs != "" {
		roots = append(roots, filepath.SplitList(dirs)...)
	}
	total := map[string]int{}
	for _, dir := range goalDirs(t, roots...) {
		t.Run(dir, func(t *testing.T) { testTypes(t, dir, total) })
	}
	for _, k := range slices.Sorted(func(yield func(string) bool) {
		for k := range total {
			if !yield(k) {
				return
			}
		}
	}) {
		t.Logf("%-40s %d", k, total[k])
	}
}

// scriptImports are the imports of the scripts of the tests, as finding them is
// slow. A script that needs another one has expressions of unknown type.
var scriptImports = []string{
	`"errors"`, `"fmt"`, `"math"`, `"math/bits"`, `"os"`, `"slices"`, `"strconv"`, `"strings"`,
	`"cogentcore.org/lab/goal"`, `"cogentcore.org/lab/goal/goalib"`, `"cogentcore.org/lab/matrix"`,
	`"cogentcore.org/lab/stats/metric"`, `"cogentcore.org/lab/stats/stats"`, `"cogentcore.org/lab/table"`,
	`"cogentcore.org/lab/tensor"`, `"cogentcore.org/lab/tensor/tmath"`, `"cogentcore.org/lab/tensorfs"`,
}

func qualifier(p *types.Package) string { return p.Name() }

func testTypes(t *testing.T, dir string, total map[string]int) {
	pk, err := load(dir, transpile.GoOptions{Imports: scriptImports})
	require.NoError(t, err)
	files, err := filepath.Glob(filepath.Join(dir, "*.goal"))
	require.NoError(t, err)
	for _, fn := range files {
		src, err := os.ReadFile(fn)
		require.NoError(t, err)
		tps, err := pk.Types(fn)
		require.NoError(t, err)
		vars := goVars(pk, fn)

		st := transpile.NewState()
		st.Types = tps
		seen := map[string]bool{}
		st.TypeLog = func(g transpile.TypeGuess) {
			key := fmt.Sprintf("%s:%d: %s", filepath.Base(fn), g.Line, g.Text)
			if seen[key] {
				return
			}
			seen[key] = true
			if want := vars[varLine{g.Text, g.Line}]; len(want) > 0 {
				total["variables checked"]++
				assert.Contains(t, want, g.Type, key)
			}
			typ := "go"
			switch {
			case g.Type == "":
				typ = "unknown"
			case g.Tensor:
				typ = "tensor"
			}
			guess := g.Guess
			if guess == "" {
				guess = "either"
			}
			assert.NotEqual(t, "unknown", typ, key)
			total["taken to be "+guess+", is "+typ]++
			if guess != typ && guess != "either" {
				t.Logf("%s: taken to be %s %s, is %s %s", key, guess, g.GoType, typ, g.Type)
			}
		}
		st.FuncToVar = !strings.Contains("\n"+string(src), "\npackage ")
		st.TranspileCode(string(src))
	}
}

// varLine is a variable and a line that it is used on.
type varLine struct {
	name string
	line int
}

// goVars returns the types of the variables in the Go code of the given Goal
// file, for each line of the source that they are used on.
func goVars(pk *Package, fn string) map[varLine][]string {
	gofile := filepath.Base(goFile(fn))
	gc := pk.goCode[gofile]
	fset := pk.Fset
	f, _ := parser.ParseFile(fset, "", gc.Code, parser.SkipObjectResolution)
	files := append(pk.others(gofile), f)
	info := &types.Info{Uses: map[*ast.Ident]types.Object{}}
	conf := types.Config{Importer: pk.Importer, FakeImportC: true, Error: func(error) {}}
	conf.Check(pk.Path, fset, files, info)
	vars := map[varLine][]string{}
	for id, o := range info.Uses {
		if v, ok := o.(*types.Var); ok && !v.IsField() && fset.File(id.Pos()) == fset.File(f.FileStart) {
			vl := varLine{id.Name, fset.PositionFor(id.Pos(), false).Line - gc.Offset}
			vars[vl] = append(vars[vl], types.TypeString(v.Type(), qualifier))
		}
	}
	return vars
}

// noImporter has no packages.
type noImporter struct{}

func (noImporter) Import(path string) (*types.Package, error) {
	return nil, fmt.Errorf("no types for %q", path)
}

// TestTypesMissing checks that the .goal files are transpiled with no types of
// the packages that they import, and with a part of their code, as while it is
// edited, when many types are not known.
func TestTypesMissing(t *testing.T) {
	for _, dir := range goalDirs(t, "../testdata", "../../../physics") {
		pk, err := load(dir, transpile.GoOptions{Imports: scriptImports})
		require.NoError(t, err)
		files, err := filepath.Glob(filepath.Join(dir, "*.goal"))
		require.NoError(t, err)
		full := pk.Importer
		for _, imp := range []types.Importer{full, noImporter{}} {
			pk.Importer = imp
			for _, fn := range files {
				b, err := os.ReadFile(fn)
				require.NoError(t, err)
				tps, err := pk.Types(fn)
				require.NoError(t, err)
				for i := range 40 {
					src := string(b[:len(b)*(i+1)/40])
					want := transpile.NewState()
					want.TranspileCode(src)
					st := transpile.NewState()
					st.Types = tps
					st.TypeLog = func(g transpile.TypeGuess) {}
					st.TranspileCode(src)
					assert.Equal(t, want.Lines, st.Lines, fn)
				}
			}
		}
	}
}
