// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build ignore

// gen writes types.gz, with the types of the packages of its args.
package main

import (
	"compress/gzip"
	"go/token"
	"go/types"
	"os"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/lab/goal/transpile/typeload"
	"golang.org/x/tools/go/gcexportdata"
)

func main() {
	// for the go command, so that the types are the same on all platforms
	os.Setenv("GOOS", "linux")
	os.Setenv("GOARCH", "amd64")
	os.Setenv("CGO_ENABLED", "0")
	imp := errors.Must1(typeload.NewImporter(".", token.NewFileSet(), os.Args[1:]))
	var pkgs []*types.Package
	for _, path := range os.Args[1:] {
		pkgs = append(pkgs, errors.Must1(imp.Import(path)))
	}
	f := errors.Must1(os.Create("types.gz"))
	w := errors.Must1(gzip.NewWriterLevel(f, gzip.BestCompression))
	// without a file set, there are no positions in it, which are not needed
	errors.Must(gcexportdata.WriteBundle(w, nil, pkgs))
	errors.Must(w.Close())
	errors.Must(f.Close())
}
