// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build js || goscript

package interpreter

import (
	"errors"

	"cogentcore.org/lab/goal/transpile"
)

// loadTypes returns an error, as there is no go command on the web.
func loadTypes(files []string) (func(file string) (*transpile.Types, error), error) {
	return nil, errors.ErrUnsupported
}
