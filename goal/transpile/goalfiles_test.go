// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile_test

import (
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"cogentcore.org/lab/goal/transpile"
	"cogentcore.org/lab/goal/transpile/typeload"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/tools/imports"
)

// scriptImports are the imports of the scripts, before removing those that are not
// used, as finding them is slow: see TestGoFile for that.
var scriptImports = append([]string{
	`"errors"`, `"fmt"`, `"math"`, `"math/bits"`, `"os"`, `"slices"`, `"strconv"`, `"strings"`,
	`"cogentcore.org/lab/matrix"`, `"cogentcore.org/lab/stats/metric"`, `"cogentcore.org/lab/stats/stats"`,
	`"cogentcore.org/lab/table"`, `"cogentcore.org/lab/tensor/tmath"`, `"cogentcore.org/lab/tensorfs"`,
}, transpile.ScriptImports...)

// TestGoalFiles transpiles each testdata/*.goal file to Go, builds them,
// and runs each, checking that its output is that of testdata/*.want,
// if it exists. It is without the types of the package, as in the interpreter.
func TestGoalFiles(t *testing.T) { testGoalFiles(t, false) }

// TestGoalFilesTypes is TestGoalFiles with the types of the package, as in
// goal build, for the files that have other code with them.
func TestGoalFilesTypes(t *testing.T) { testGoalFiles(t, true) }

func testGoalFiles(t *testing.T, withTypes bool) {
	if testing.Short() {
		t.Skip("builds Go programs")
	}
	files, err := filepath.Glob("testdata/*.goal")
	assert.NoError(t, err)

	// The programs are built in the module, in testdata, for its dependencies.
	dir, err := os.MkdirTemp("testdata", "build")
	assert.NoError(t, err)
	defer os.RemoveAll(dir)
	var pk *typeload.Package
	opts := transpile.GoOptions{Imports: scriptImports}
	if withTypes {
		pk, err = typeload.Load("testdata", opts)
		require.NoError(t, err)
	}
	var names []string
	for _, f := range files {
		name := strings.TrimSuffix(filepath.Base(f), ".goal")
		src, err := os.ReadFile(f)
		require.NoError(t, err)
		code := transpile.TranspileGo(string(src), f, opts).Code
		if withTypes {
			prev := code
			opts := opts
			opts.Types, err = pk.Types(f)
			require.NoError(t, err)
			code = transpile.TranspileGo(string(src), f, opts).Code
			if code == prev {
				continue
			}
		}
		pdir := filepath.Join(dir, name)
		require.NoError(t, os.Mkdir(pdir, 0755))
		out := filepath.Join(pdir, "main.go")
		res, err := imports.Process(out, []byte(code), nil) // removes those that are not used
		require.NoError(t, err, name)
		require.NoError(t, os.WriteFile(out, res, 0666))
		names = append(names, name)
	}
	require.NotEmpty(t, names)

	bin := filepath.Join(dir, "bin") + string(filepath.Separator)
	built := buildGoalFiles(t, dir, bin, names)

	for _, name := range names {
		t.Run(name, func(t *testing.T) {
			if !built[name] {
				t.Skip("only builds with unused variables")
			}
			out, err := exec.Command(filepath.Join(bin, name)).CombinedOutput()
			assert.NoError(t, err, string(out))
			want, err := os.ReadFile(filepath.Join("testdata", name+".want"))
			if err != nil {
				return
			}
			assert.Equal(t, string(want), string(out))
		})
	}
}

// buildGoalFiles builds the transpiled programs of the given names in dir
// into bin, returning which ones were built. A program whose only compile
// errors are unused variables is not built, but is not an error: those are
// errors of Go, but not of the Goal interpreter, which can run it.
func buildGoalFiles(t *testing.T, dir, bin string, names []string) map[string]bool {
	pkg := func(name string) string { return "./" + filepath.ToSlash(filepath.Join(dir, name)) }
	build := func(names []string) (string, error) {
		args := []string{"build", "-o", bin}
		for _, name := range names {
			args = append(args, pkg(name))
		}
		out, err := exec.Command("go", args...).CombinedOutput()
		return string(out), err
	}
	built := map[string]bool{}
	out, err := build(names)
	if err != nil {
		// The compile errors of each program, which have a source position,
		// follow a "# package" line (as do linker warnings).
		errs := map[string][]string{}
		name := ""
		for ln := range strings.SplitSeq(strings.TrimSpace(out), "\n") {
			if pk, ok := strings.CutPrefix(ln, "# "); ok {
				name = path.Base(pk)
				continue
			}
			if strings.Contains(ln, ".goal:") || strings.Contains(ln, ".go:") {
				errs[name] = append(errs[name], ln)
			}
		}
		var ok []string
		for _, name := range names {
			lines, failed := errs[name]
			if !failed {
				ok = append(ok, name)
				continue
			}
			for _, ln := range lines {
				if !strings.Contains(ln, "declared and not used") {
					t.Errorf("building %s:\n%s", name, strings.Join(lines, "\n"))
					break
				}
			}
		}
		if len(ok) == 0 {
			return built
		}
		if out, err := build(ok); err != nil {
			t.Fatalf("building the transpiled programs: %v\n%s", err, out)
		}
		names = ok
	}
	for _, name := range names {
		built[name] = true
	}
	return built
}
