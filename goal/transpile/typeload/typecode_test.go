// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package typeload

import (
	"go/ast"
	"go/parser"
	"go/token"
	"strings"
	"testing"

	"cogentcore.org/lab/goal/transpile"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// typeCodeDecls are the declarations of the package of the code of
// TestTypeCode.
const typeCodeDecls = `package main

import (
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	"cogentcore.org/lab/table"
	"cogentcore.org/lab/tensor"
)

type item struct {
	Name  string
	Count int
	Small int32
	Rate  float64
	Act   *tensor.Float32
	Any   tensor.Tensor
	Vals  []float64
	Kids  []*item
	Opts  map[string]int
	Data  *table.Table
}

func (it *item) Total(scale float64) float64 { return scale }

func half(x float64) float64 { return x / 2 }
func count(n int) int { return n }
func named(s string) string { return s }
func isOK(b bool) bool { return b }
func take(a tensor.Tensor) tensor.Tensor { return a }
func size(it *item) int { return 0 }
`

// TestTypeCode tests the code of math mode for values of known types.
func TestTypeCode(t *testing.T) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", typeCodeDecls, 0)
	require.NoError(t, err)
	imp, err := NewImporter(".", fset, []string{"errors", "fmt", "io", "math", "strings", "time", "cogentcore.org/lab/table", "cogentcore.org/lab/tensor"})
	require.NoError(t, err)
	tps := transpile.NewTypes("main", fset, []*ast.File{f}, f, imp)

	tests := []struct{ in, want string }{
		// Go values are as in Go
		{"x := it.Count / 2", "x := it.Count / 2"},
		{"x := it.Rate / 2 + half(3)", "x := it.Rate / 2 + half(3)"},
		{"x := it.Vals[1:3]", "x := it.Vals[1:3]"},
		{"x := it.Vals[i] * 2", "x := it.Vals[i] * 2"},
		{"it.Count++", "it.Count++"},
		{"it.Count += 2", "it.Count += 2"},
		{"it.Opts[it.Name] = i + 1", "it.Opts[it.Name] = i + 1"},
		{"it.Kids = append(it.Kids, it)", "it.Kids = append(it.Kids, it)"},
		{"x := 2 * time.Second", "x := 2 * time.Second"},
		{`x := it.Opts["a"] / 2`, `x := it.Opts["a"] / 2`},

		// an index that Go does not have is one of math mode
		{`x := it.Data["a"]`, `x := tensor.Tensor(tensor.ColumnByName(it.Data, "a"))`},
		{`take(it.Data["a"])`, `take(tensor.ColumnByName(it.Data, "a"))`},
		{`it.Rate = it.Data["a"].sum()`, `tensor.SetVar(&it.Rate, stats.Reduce(tensor.ColumnByName(it.Data, "a"), stats.StatSum))`},
		{`it.Data["a"] = it.Data["b"]`, `tensor.SetColumnByName(it.Data, "a", tensor.ColumnByName(it.Data, "b"))`},
		{"if it.Name == \"a\" && it.Count > 2 {\n}", "if it.Name == \"a\" && it.Count > 2 {\n}"},
		{"if err == io.EOF {\n}", "if err == io.EOF {\n}"},
		{"for i, v := range it.Vals {\n}", "for i, v := range it.Vals {\n}"},
		{"x := size(it)", "x := size(it)"},
		{"x := v.(*item)", "x := v.(*item)"},

		// operators that Go does not have for the types
		{"x := it.Count * it.Rate", "x := tensor.Tensor(tmath.Mul(tensor.ToTensor(it.Count), tensor.ToTensor(it.Rate)))"},
		{"x := it.Vals * 2", "x := tensor.Tensor(tmath.Mul(tensor.ToTensor(it.Vals), tensor.NewIntScalar(2)))"},
		{"x := it.Vals[-1]", "x := tensor.Tensor(tensor.AnySlice(tensor.ToTensor(it.Vals), -1))"},

		// a tensor as the index of what cannot be a tensor
		{"x := it.Kids[n].Name[:n+1]", "x := it.Kids[tensor.ToInt(n)].Name[:tensor.ToInt(tmath.Add(n, tensor.NewIntScalar(1)))]"},
		{"x := it.Vals[n]", "x := tensor.Tensor(tensor.AnySlice(tensor.ToTensor(it.Vals), n))"},

		// tensors
		{"x := it.Act * it.Any", "x := tensor.Tensor(tmath.Mul(it.Act, it.Any))"},
		{"x := it.Any == it.Any", "x := tensor.Tensor(tmath.Equal(it.Any, it.Any))"},
		{"x := it.Any == nil", "x := it.Any == nil"},
		{"x := len(it.Act)", "x := it.Act.Len()"},
		{"x := it.Count / len(it.Act * 2)", "x := it.Count / tmath.Mul(it.Act, tensor.NewIntScalar(2)).Len()"},
		{"x := it.Act.Len() / 2", "x := it.Act.Len() / 2"},
		{"x := (it.Act * 2).Len()", "x := (tmath.Mul(it.Act, tensor.NewIntScalar(2))).Len()"},

		// conversions to the types of variables and params
		{"it.Rate = it.Act.sum()", "tensor.SetVar(&it.Rate, stats.Reduce(it.Act, stats.StatSum))"},
		{"it.Rate = it.Count", "it.Rate = tensor.ToFloat64(it.Count)"},
		{"it.Rate = 2", "it.Rate = 2"},
		{"it.Count = 2.5", "it.Count = 2.5"}, // an error of Go
		{"it.Any = it.Act + 1", "it.Any = tmath.Add(it.Act, tensor.NewIntScalar(1))"},
		{"it.Any = it.Count", "it.Any = tensor.ToTensor(it.Count)"},
		{"it.Act = it.Act + 1", "tensor.SetVar(&it.Act, tmath.Add(it.Act, tensor.NewIntScalar(1)))"},
		{"it.Rate *= it.Count", "tmath.MulAssignVar(&it.Rate, it.Count)"},
		{"x := half(it.Count) / 2", "x := half(tensor.ToFloat64(it.Count)) / 2"},
		{"x := half(it.Act.max()) / 2", "x := half(tensor.ToFloat64(stats.Reduce(it.Act, stats.StatMax))) / 2"},
		{"x := it.Total(it.Count)", "x := it.Total(tensor.ToFloat64(it.Count))"},
		{"x := count(it.Small)", "x := count(tensor.ToInt(it.Small))"},
		{"x := isOK(it.Act.max() > 1)", "x := isOK(tensor.ToBool(tmath.Greater(stats.Reduce(it.Act, stats.StatMax), tensor.NewIntScalar(1))))"},
		{"x := take(it.Count)", "x := take(tensor.ToTensor(it.Count))"},
		{"x := take(nil)", "x := take(nil)"},
		{"x := named(it.Name + \"_\" + it.Count)", "x := named(tensor.ConcatString(it.Name, \"_\", it.Count))"},
		{"x := zeros(it.Small, it.Count)", "x := tensor.Tensor(tensor.NewFloat64(tensor.ToInt(it.Small), it.Count))"},
		{"if it.Count {\n}", "if tensor.ToBool(it.Count) {\n}"},
		{"x := string(it.Count)", "x := tensor.ToString(it.Count)"},
		{"x := float64(it.Count) / 3", "x := float64(it.Count) / 3"},

		// a literal is what it is used as
		{"x := 3", "x := tensor.Tensor(tensor.NewIntScalar(3))"},
		{"fmt.Println(it.Act, it.Count/2)", "fmt.Println(it.Act, it.Count/2)"},
		{"s, err := fmt.Println(it.Act*2, it.Count)", "s, err := fmt.Println(tmath.Mul(it.Act, tensor.NewIntScalar(2)), it.Count)"},
		{"i, it.Rate = it.Act.max(), it.Count", "i, it.Rate = tensor.ToInt(stats.Reduce(it.Act, stats.StatMax)), tensor.ToFloat64(it.Count)"},
		{"fmt.Println(1/2)", "fmt.Println(tmath.Div(tensor.NewIntScalar(1), tensor.NewIntScalar(2)))"},
	}
	for _, test := range tests {
		st := transpile.NewState()
		st.FuncToVar = false
		st.Types = tps
		st.TranspileCode("func f(it *item, i int, n tensor.Tensor, v any, err error) {\n##\n" + test.in + "\n##\n}")
		st.AddChunk()
		assert.Empty(t, st.Errors, test.in)
		lns := strings.Split(strings.Join(st.Chunks, "\n"), "\n")
		got := strings.TrimSpace(strings.Join(lns[2:len(lns)-2], "\n"))
		assert.Equal(t, test.want, got, test.in)
	}
}
