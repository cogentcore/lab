// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package interpreter

import (
	"go/ast"
	"go/token"

	"cogentcore.org/lab/goal/transpile"
	"cogentcore.org/lab/mvmlab/tensortypes"
	"github.com/cogentcore/mvm/symbol"
)

// setTypes sets the types of the packages that the code can use without an
// import, for transpiling math mode as `goal build` does. Those that are not
// in [tensortypes], as those of the GUI, have no types, so math mode converts
// their values at run time.
func (in *Interpreter) setTypes() {
	tps := transpile.NewTypes("main", token.NewFileSet(), nil, &ast.File{}, tensortypes.Importer{})
	for name, sym := range in.Interp.Symbols {
		if sym.Kind == symbol.Pkg && token.IsIdentifier(name) {
			tps.Import(name, sym.PkgPath)
		}
	}
	in.Goal.TrState.Types = tps
}
