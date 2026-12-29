// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !js && !goscript

package interpreter

import (
	"cogentcore.org/lab/goal/transpile"
	"cogentcore.org/lab/goal/transpile/typeload"
)

// loadTypes returns a function that returns the types for transpiling each of
// the given Goal files in the current directory.
func loadTypes(files []string) (func(file string) (*transpile.Types, error), error) {
	pk, err := typeload.Load(".", transpile.GoOptions{FindImports: true}, files...)
	if err != nil {
		return nil, err
	}
	return pk.Types, nil
}
