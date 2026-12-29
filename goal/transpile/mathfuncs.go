// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

// This file has the functions that math mode uses for the names of NumPy and for
// its operators.

import (
	"go/ast"
	"go/token"
	"reflect"
	"sync"

	"cogentcore.org/lab/goal/transpile/goalparser"
	"cogentcore.org/lab/tensor"
)

// assignFuncs are the names of the tmath functions of the assignment
// operators.
var assignFuncs = map[token.Token]string{
	token.ASSIGN:     "Assign",
	token.ADD_ASSIGN: "AddAssign",
	token.SUB_ASSIGN: "SubAssign",
	token.MUL_ASSIGN: "MulAssign",
	token.QUO_ASSIGN: "DivAssign",
	token.REM_ASSIGN: "ModAssign",
}

// funWrap is a function wrapper for simple numpy property / functions
type funWrap struct {
	fun  string // function to call on tensor
	wrap string // code for wrapping function for results of call
}

// nis: NewIntScalar, niv: NewIntFromValues, etc
var numpyProps = map[string]funWrap{
	"ndim":  {"NumDims()", "nis"},
	"len":   {"Len()", "nis"},
	"size":  {"Len()", "nis"},
	"shape": {"Shape().Sizes", "niv"},
	"T":     {"", "tensor.Transpose"},
}

// nofun = do not accept a function version, just a method
var numpyFuncs = map[string]funWrap{
	"array":    {"tensor.NewFromValues", ""},
	"zeros":    {"tensor.NewFloat64", ""},
	"full":     {"tensor.NewFloat64Full", ""},
	"ones":     {"tensor.NewFloat64Ones", ""},
	"rand":     {"tensor.NewFloat64Rand", ""},
	"arange":   {"tensor.NewIntRange", ""},
	"linspace": {"tensor.NewFloat64SpacedLinear", ""},
	"reshape":  {"tensor.Reshape", ""},
	"copy":     {"tensor.Clone", ""},
	"get":      {"tensorfs.Get", ""},
	"set":      {"tensorfs.Set", ""},
	"setcp":    {"tensorfs.SetCopy", ""},
	"exists":   {"tensorfs.ExistsTensor", ""},
	"pwd":      {"tensorfs.PwdTensor", ""},
	"join":     {"tensorfs.JoinPath", ""},
	"flatten":  {"tensor.Flatten", "nofun"},
	"squeeze":  {"tensor.Squeeze", "nofun"},

	"unique":        {"tensor.Unique", ""},
	"unique_counts": {"tensor.UniqueCounts", ""},
	"isin":          {"tmath.IsIn", ""},
	"where":         {"tmath.Where", ""},
	"argwhere":      {"tensor.ArgWhere", ""},
	"argmax":        {"tensor.ArgMax", ""},
	"argmin":        {"tensor.ArgMin", ""},
	"sort":          {"tensor.Sorted", ""},
	"argsort":       {"tensor.ArgSort", ""},

	"concatenate":  {"tensor.Concatenate", ""},
	"stack":        {"tensor.Stack", ""},
	"vstack":       {"tensor.VStack", ""},
	"hstack":       {"tensor.HStack", ""},
	"column_stack": {"tensor.ColumnStack", ""},
	"tile":         {"tensor.Tile", ""},
	"meshgrid":     {"tensor.Meshgrid", ""},

	"clip":    {"tmath.Clip", ""},
	"cumsum":  {"tmath.CumSum", ""},
	"cumprod": {"tmath.CumProd", ""},
	"diff":    {"tmath.Diff", ""},
	"maximum": {"tmath.Max", ""},
	"minimum": {"tmath.Min", ""},

	"eye":      {"matrix.Identity", ""},
	"identity": {"matrix.Identity", ""},
	"diag":     {"matrix.Diag", ""},
	"trace":    {"matrix.Trace", ""},
	"tri":      {"matrix.Tri", ""},
	"tril":     {"matrix.TriL", ""},
	"triu":     {"matrix.TriU", ""},
}

// linalgFuncs are the functions of the linalg package of NumPy, called as
// linalg.inv(a) etc.
var linalgFuncs = map[string]string{
	"inv":         "matrix.Inverse",
	"pinv":        "matrix.PseudoInverse",
	"det":         "matrix.Det",
	"solve":       "matrix.Solve",
	"lstsq":       "matrix.Solve",
	"svd":         "matrix.SVDFactors",
	"eig":         "matrix.Eig",
	"eigh":        "matrix.EigSym",
	"cholesky":    "matrix.Cholesky",
	"qr":          "matrix.QR",
	"lu":          "matrix.LU",
	"matrix_rank": "matrix.Rank",
	"norm":        "matrix.Norm",
}

// reductions are the statistics of the NumPy style reductions of all the
// values of a tensor to one, as in max(a) or a.max(), or of the values along
// an axis, as in sum(a, 0) or a.max(0), with [stats.Reduce]. With two args,
// max and min are the element-wise tmath functions (maximum and minimum).
var reductions = map[string]string{
	"max":    "StatMax",
	"min":    "StatMin",
	"sum":    "StatSum",
	"prod":   "StatProd",
	"mean":   "StatMean",
	"std":    "StatStd",
	"sem":    "StatSem",
	"median": "StatMedian",
	"count":  "StatCount",
}

// isReduction returns the statistic of the reduction function of the given
// name, if it is one with the given number of args: the tensor, and an
// optional axis, except for max and min, whose two args are tensors.
func isReduction(name string, nargs int) (string, bool) {
	stat, ok := reductions[name]
	if !ok {
		return "", false
	}
	if nargs == 1 || (nargs == 2 && name != "max" && name != "min") {
		return stat, true
	}
	return "", false
}

// isLinalg returns the Go function of the given selector of the function
// of the linalg package of NumPy, as linalg.inv, if it is one.
func isLinalg(x *ast.SelectorExpr) (string, bool) {
	pkg, ok := x.X.(*ast.Ident)
	if !ok || pkg.Name != "linalg" {
		return "", false
	}
	lf, ok := linalgFuncs[x.Sel.Name]
	return lf, ok
}

// basic ident replacements
var consts = map[string]string{
	"newaxis": "tensor.NewAxis",
	"pi":      "tensor.NewFloat64Scalar(math.Pi)",
}

// isConst returns whether the given name is one of [consts], and not
// of a variable of the code.
func (gn *generator) isConst(name string) bool {
	_, ok := consts[name]
	return ok && !gn.names.isDeclared(name)
}

// opFuncs are the tmath functions of the binary operators.
var opFuncs = map[token.Token]string{
	token.ADD:         "tmath.Add",
	token.SUB:         "tmath.Sub",
	token.MUL:         "tmath.Mul",
	goalparser.Pow:    "tmath.Pow",
	goalparser.MatMul: "matrix.Mul",
	token.QUO:         "tmath.Div",
	token.REM:         "tmath.Mod",
	token.EQL:         "tmath.Equal",
	token.LSS:         "tmath.Less",
	token.GTR:         "tmath.Greater",
	token.NEQ:         "tmath.NotEqual",
	token.LEQ:         "tmath.LessEqual",
	token.GEQ:         "tmath.GreaterEqual",
	token.LOR:         "tmath.Or",
	token.LAND:        "tmath.And",
}

// tensorNames returns the names of the methods of tensors, and of the
// properties and methods that math mode adds: a selector of another name
// is that of a Go value that is not a tensor.
var tensorNames = sync.OnceValue(func() map[string]bool {
	names := map[string]bool{}
	for _, t := range []reflect.Type{
		reflect.TypeFor[tensor.Tensor](), reflect.TypeFor[tensor.Values](), reflect.TypeFor[*tensor.Float64](),
		reflect.TypeFor[*tensor.String](), reflect.TypeFor[*tensor.Bool](), reflect.TypeFor[*tensor.Sliced](),
		reflect.TypeFor[*tensor.Rows](), reflect.TypeFor[*tensor.Masked](), reflect.TypeFor[*tensor.Indexed](), reflect.TypeFor[*tensor.Reshaped](),
	} {
		for i := range t.NumMethod() {
			names[t.Method(i).Name] = true
		}
		if t.Kind() == reflect.Pointer && t.Elem().Kind() == reflect.Struct {
			for _, f := range reflect.VisibleFields(t.Elem()) {
				names[f.Name] = true
			}
		}
	}
	for nm := range numpyProps {
		names[nm] = true
	}
	for nm := range numpyFuncs {
		names[nm] = true
	}
	for nm := range reductions {
		names[nm] = true
	}
	return names
})
