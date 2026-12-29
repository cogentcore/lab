// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package interpreter

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestTypes tests that math mode in the interpreter uses the types of Go, as
// `goal build` does, for what the code before it declared.
func TestTypes(t *testing.T) {
	type input struct{ src, want string }
	tests := []struct {
		name   string
		inputs []input
	}{
		{"field", []input{
			{"type conf struct{ Count int }\nc := conf{3}", ""},
			{"##\nfmt.Println(c.Count / 2, float64(c.Count) / 2)\n##", "1 1.5\n"},
		}},
		{"len", []input{
			{"##\nn := len([1, 2, 3])\n##", ""},
			{"##\nfmt.Println(n / 2)\n##", "1\n"},
		}},
		{"new type of variable", []input{
			{"x := 5", ""},
			{"# fmt.Println(x / 2)", "2\n"},
			{"x, y := 5.0, 1", ""},
			{"# fmt.Println(x / 2)", "2.5\n"},
		}},
		{"types that use later ones", []input{
			{"type a struct{ b *b }\ntype b struct{ n int }\nv := a{&b{5}}", ""},
			{"# fmt.Println(v.b.n / 2)", "2\n"},
		}},
		{"methods", []input{
			{"type conf struct{ Count int }\nfunc (c *conf) twice() int { return 2 * c.n() }\nfunc (c *conf) n() int { return c.Count }\nc := &conf{3}", ""},
			{"# fmt.Println(c.twice() / 4)", "1\n"},
			{"func (c *conf) half() int {\n\t##\n\treturn c.n() / 2\n\t##\n}", ""},
			{"# fmt.Println(float64(c.half()) / 2)", "0.5\n"},
			// the type of the method changes
			{"func (c *conf) n() float64 { return 2.5 }", ""},
			{"# fmt.Println(c.n() / 2)", "1.25\n"},
		}},
		{"generic", []input{
			{"func half[T int | float64](x T) T {\n\t##\n\treturn x / 2\n\t##\n}", ""},
			{"# fmt.Println(half(5), half(5.0))", "2 2.5\n"},
		}},
		{"import", []input{
			{"import str \"strings\"", ""},
			{"# fmt.Println(str.Count(\"aaa\", \"a\") / 2)", "1\n"},
		}},
		// fileinfo has no types: the other fields and params do
		{"unknown package", []input{
			{"type conf struct {\n\tInfo *fileinfo.FileInfo\n\tCount int\n}\nc := conf{Count: 3}", ""},
			{"# fmt.Println(c.Count / 2)", "1\n"},
			{"f := func(fi *fileinfo.FileInfo, n int) {\n\t##\n\tfmt.Println(n / 2)\n\t##\n}\nf(nil, 5)", "2\n"},
		}},
		{"column", []input{
			{"dt := table.New()\ndt.AddFloat64Column(\"a\")\ndt.SetNumRows(2)", ""},
			{"##\ndt[\"a\"] = [1.0, 3.0]\nx := dt[\"a\"]\nfmt.Println(x.sum(), mean(dt[\"a\"]))\n##", "4 2\n"},
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out syncBuffer
			in := NewInterpreter(Options{Stdout: &out, Stderr: &out})
			all := ""
			for _, ip := range tt.inputs {
				_, _, err := in.EvalCode(ip.src)
				require.NoError(t, err, ip.src)
				all += ip.want
				assert.Equal(t, all, out.String(), ip.src)
			}
		})
	}
}
