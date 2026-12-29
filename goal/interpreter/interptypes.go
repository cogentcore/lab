// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package interpreter

import (
	"go/token"

	"github.com/cogentcore/mvm/symbol"
)

// setTypes sets the types of the packages that the code can use without an
// import, for transpiling math mode as `goal build` does.
func (in *Interpreter) setTypes() {
	pkgs := map[string]string{}
	for name, sym := range in.Interp.Symbols {
		if sym.Kind == symbol.Pkg && token.IsIdentifier(name) {
			pkgs[name] = sym.PkgPath
		}
	}
	in.Goal.TrState.UseTypes(pkgs)
}
