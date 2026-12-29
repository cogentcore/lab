// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package tensortypes has the types of the packages of
// [cogentcore.org/lab/mvmlab/tensorsymbols], and of the main ones of the
// standard library and of the base packages of Cogent Core, for transpiling Goal code where there is no go command to
// get them from, such as on the web (see [transpile.NewTypes]). They are not
// made from the symbols with reflect, which has other types on the web: see
// DESIGN.md of the transpile package.
//
// Run go generate after changing the exported declarations of the packages.
package tensortypes

//go:generate ./make

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"fmt"
	"go/token"
	"go/types"
	"sync"

	"golang.org/x/tools/go/gcexportdata"
)

// data is the compressed export data of the packages, as one bundle.
//
//go:embed types.gz
var data []byte

// Packages returns the packages, by import path. It loads them when it is
// first called.
var Packages = sync.OnceValues(func() (map[string]*types.Package, error) {
	r, err := gzip.NewReader(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	pkgs, err := gcexportdata.ReadBundle(r, token.NewFileSet(), map[string]*types.Package{})
	if err != nil {
		return nil, err
	}
	res := map[string]*types.Package{}
	for _, p := range pkgs {
		res[p.Path()] = p
	}
	return res, nil
})

// Importer is a [types.Importer] of the [Packages].
type Importer struct{}

func (Importer) Import(path string) (*types.Package, error) {
	pkgs, err := Packages()
	if err != nil {
		return nil, err
	}
	p := pkgs[path]
	if p == nil {
		return nil, fmt.Errorf("tensortypes: no types for %q", path)
	}
	return p, nil
}
