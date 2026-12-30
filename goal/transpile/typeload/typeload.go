// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package typeload loads the types of the package of a Goal file, for
// [transpile.State.Types], using the go command. It is separate from the
// transpile package, as that also runs where there is no go command, as on
// the web.
package typeload

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/importer"
	"go/parser"
	"go/token"
	"go/types"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"

	"cogentcore.org/lab/goal/transpile"
	"golang.org/x/sync/errgroup"
)

// Package has the Go code of the package of a directory with Goal files, and
// an importer for the packages that it imports.
type Package struct {
	// Path is the import path of the package.
	Path string

	// Importer imports the packages that the files import.
	Importer types.Importer

	// Fset has the positions of the files.
	Fset *token.FileSet

	// files are the syntax trees of the Go files, by name. Those of Goal files
	// are generated from the source, without types.
	files map[string]*ast.File

	// goCode is the Go code of the Goal files, by the names of their Go files.
	goCode map[string]*transpile.GoCode
}

// Load loads the package of the given directory, for transpiling the given
// Goal files in it, or all of them if there are none, with the given options for
// the imports of scripts.
func Load(dir string, opts transpile.GoOptions, goalfiles ...string) (*Package, error) {
	out, err := goList(dir, "-e", "-f", "{{.ImportPath}}\n{{range .GoFiles}}{{.}}\n{{end}}", ".")
	if err != nil {
		return nil, err
	}
	lns := strings.Fields(out)
	if len(lns) == 0 {
		return nil, fmt.Errorf("no package in %q", dir)
	}
	pk := &Package{Path: lns[0], Fset: token.NewFileSet(), files: map[string]*ast.File{}, goCode: map[string]*transpile.GoCode{}}
	goals, err := filepath.Glob(filepath.Join(dir, "*.goal"))
	if err != nil {
		return nil, err
	}
	srcs := map[string][]byte{}
	for _, fn := range lns[1:] {
		b, err := os.ReadFile(filepath.Join(dir, fn))
		if err != nil {
			return nil, err
		}
		srcs[fn] = b
	}
	codes := make([]*transpile.GoCode, len(goals))
	var gp errgroup.Group // finding the imports of scripts is slow
	gp.SetLimit(max(runtime.GOMAXPROCS(0)/2, 1))
	for i, fn := range goals {
		gp.Go(func() error {
			b, err := os.ReadFile(fn)
			if err != nil {
				return err
			}
			isUsed := len(goalfiles) == 0 || slices.ContainsFunc(goalfiles, func(gf string) bool { return filepath.Base(gf) == filepath.Base(fn) })
			if !isUsed && !strings.Contains("\n"+string(b), "\npackage ") {
				return nil // another script, which is a program of its own
			}
			codes[i] = transpile.TranspileGo(string(b), goFile(fn), opts)
			return nil
		})
	}
	if err := gp.Wait(); err != nil {
		return nil, err
	}
	for i, fn := range goals { // instead of its Go file, if any, which can be old
		gofile := filepath.Base(goFile(fn))
		if codes[i] == nil {
			delete(srcs, gofile)
			continue
		}
		pk.goCode[gofile] = codes[i]
		srcs[gofile] = []byte(codes[i].Code)
	}
	imps := []string{"cogentcore.org/lab/tensor"}
	for fn, src := range srcs {
		f, _ := parser.ParseFile(pk.Fset, filepath.Join(dir, fn), src, parser.SkipObjectResolution)
		if f == nil {
			continue
		}
		pk.files[fn] = f
		for _, is := range f.Imports {
			if p, err := strconv.Unquote(is.Path.Value); err == nil && p != "C" && p != "unsafe" {
				imps = append(imps, p)
			}
		}
	}
	slices.Sort(imps)
	pk.Importer, err = NewImporter(dir, pk.Fset, slices.Compact(imps))
	return pk, err
}

// goFile returns the name of the Go file of the given Goal file.
func goFile(goalfile string) string {
	return strings.TrimSuffix(goalfile, ".goal") + ".go"
}

// Types returns the types for the given Goal file of the package.
func (pk *Package) Types(goalfile string) (*transpile.Types, error) {
	fn := filepath.Base(goFile(goalfile))
	file := pk.files[fn]
	if file == nil {
		return nil, fmt.Errorf("%q is not in the package %s", goalfile, pk.Path)
	}
	tps := transpile.NewTypes(pk.Path, pk.Fset, append(pk.others(fn), file), file, pk.Importer)
	if gc := pk.goCode[fn]; gc != nil && !gc.HasPackage {
		tps.ScriptImports = gc.Imports
	}
	return tps, nil
}

// Transpile returns the Go code of the given source of the given Goal file of the
// package, as [transpile.TranspileGo] does, with the types of the package, in
// which it replaces that of the file. An import that the package did not have
// when it was loaded has no types.
func (pk *Package) Transpile(src, goalfile string, opts transpile.GoOptions) *transpile.GoCode {
	gofile := goFile(goalfile)
	gc := transpile.TranspileGo(src, gofile, opts)
	fn := filepath.Base(gofile)
	f, _ := parser.ParseFile(pk.Fset, gofile, gc.Code, parser.SkipObjectResolution)
	if f == nil {
		return gc
	}
	pk.files[fn], pk.goCode[fn] = f, gc
	tps, err := pk.Types(goalfile)
	if err != nil {
		return gc
	}
	opts.Types, opts.Imports = tps, gc.Imports
	return transpile.TranspileGo(src, gofile, opts)
}

// others returns the other files of the package of the Go file of the given
// name: none for that of a script, which is a program of its own.
func (pk *Package) others(gofile string) []*ast.File {
	if gc := pk.goCode[gofile]; gc != nil && !gc.HasPackage {
		return nil
	}
	var files []*ast.File
	for nm, f := range pk.files {
		if gc := pk.goCode[nm]; gc != nil && !gc.HasPackage {
			continue
		}
		if nm != gofile && f.Name.Name == pk.files[gofile].Name.Name {
			files = append(files, f)
		}
	}
	return files
}

// NewImporter returns an importer of the given packages, from the export data
// that the go command makes for them in the given directory, building them if
// needed.
func NewImporter(dir string, fset *token.FileSet, paths []string) (types.Importer, error) {
	args := append([]string{"-e", "-export", "-deps", "-f", "{{if .Export}}{{.ImportPath}}\t{{.Export}}{{end}}", "--"}, paths...)
	out, err := goList(dir, args...)
	if err != nil {
		return nil, err
	}
	exports := map[string]string{}
	for ln := range strings.Lines(out) {
		if path, file, ok := strings.Cut(strings.TrimSpace(ln), "\t"); ok {
			exports[path] = file
		}
	}
	return importer.ForCompiler(fset, "gc", func(path string) (io.ReadCloser, error) {
		file, ok := exports[path]
		if !ok {
			return nil, fmt.Errorf("no export data for %q", path)
		}
		return os.Open(file)
	}), nil
}

// goList returns the output of go list in the given directory.
func goList(dir string, args ...string) (string, error) {
	cmd := exec.Command("go", append([]string{"list"}, args...)...)
	cmd.Dir = dir
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return "", errors.Join(err, errors.New(stderr.String()))
	}
	return string(out), nil
}
