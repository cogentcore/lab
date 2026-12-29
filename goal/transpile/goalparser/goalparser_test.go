// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package goalparser

import (
	"bytes"
	"go/ast"
	goparser "go/parser"
	"go/token"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	tassert "github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// testConfig returns a config in which a line that starts with one of a few
// command names is a command.
func testConfig(math bool) Config {
	isCommand := func(line string) bool {
		name, _, _ := strings.Cut(strings.TrimSpace(line), " ")
		return name == "ls" || name == "cd" || name == "echo"
	}
	return Config{Math: math, Line: func(line string) (LineKind, int) {
		if isCommand(line) {
			return Shell, len(line)
		}
		return GoCode, len(line)
	}, MathCommand: isCommand}
}

// goConfig returns a config without any commands.
func goConfig(math bool) Config {
	return Config{Math: math, Line: func(line string) (LineKind, int) { return GoCode, len(line) },
		MathCommand: func(line string) bool { return false }}
}

// badStmts returns the errors of the statements of the given file.
func badStmts(f *File) []*SyntaxError {
	var errs []*SyntaxError
	var visit func(v reflect.Value)
	visit = func(v reflect.Value) {
		switch v.Kind() {
		case reflect.Interface:
			visit(v.Elem())
		case reflect.Pointer:
			if v.IsNil() || v.Type() == reflect.TypeFor[*ast.Object]() || v.Type() == reflect.TypeFor[*ast.Scope]() {
				return
			}
			if b, ok := v.Interface().(*BadStmt); ok {
				errs = append(errs, b.Err)
				for _, bl := range b.Blocks {
					visit(reflect.ValueOf(bl))
				}
				return
			}
			visit(v.Elem())
		case reflect.Slice:
			for i := range v.Len() {
				visit(v.Index(i))
			}
		case reflect.Struct:
			for i := range v.NumField() {
				if v.Type().Field(i).IsExported() {
					visit(v.Field(i))
				}
			}
		}
	}
	visit(reflect.ValueOf(f.Stmts))
	return errs
}

// dump returns the nodes of the given syntax tree, with their positions.
func dump(t *testing.T, x any) string {
	var b bytes.Buffer
	require.NoError(t, ast.Fprint(&b, nil, x, func(name string, v reflect.Value) bool {
		return name != "Obj" && name != "Doc" && name != "Comment" && ast.NotNilFilter(name, v)
	}))
	return b.String()
}

// TestGoStdlib tests that Go code of the standard library has the same
// syntax tree as with the Go parser, as statements, and that it has no
// errors in math mode.
func TestGoStdlib(t *testing.T) {
	n := 0
	for _, pkg := range []string{"go/parser", "go/types", "net/http", "reflect", "strconv", "slices", "text/template"} {
		files, err := filepath.Glob(filepath.Join(runtime.GOROOT(), "src", pkg, "*.go"))
		require.NoError(t, err)
		for _, fn := range files {
			src, err := os.ReadFile(fn)
			require.NoError(t, err)
			gf, err := goparser.ParseFile(token.NewFileSet(), "", src, goparser.SkipObjectResolution|goparser.ParseComments)
			require.NoError(t, err)
			start := int(gf.Name.End()) - 1
			conf := goConfig(false)
			conf.Start = start
			f := Parse(string(src), conf)
			require.Empty(t, badStmts(f), fn)
			require.Zero(t, f.Incomplete, fn)
			require.Len(t, f.Stmts, len(gf.Decls), fn)
			for i, d := range gf.Decls {
				st, ok := f.Stmts[i].(*ast.DeclStmt)
				require.True(t, ok, fn)
				if want, got := dump(t, d), dump(t, st.Decl); want != got {
					t.Fatalf("%s: declaration %d is not the same", fn, i)
				}
			}
			conf = goConfig(true)
			conf.Start = start
			for _, err := range badStmts(Parse(string(src), conf)) {
				t.Errorf("%s:%d: %s", fn, 1+strings.Count(string(src[:err.Pos-1]), "\n"), err.Msg)
			}
			n++
		}
	}
	tassert.Greater(t, n, 100)
}

// TestMathSyntax tests the syntax that math mode adds.
func TestMathSyntax(t *testing.T) {
	expr := func(src string) ast.Expr {
		f := Parse("x = "+src, goConfig(true))
		require.Empty(t, badStmts(f), src)
		return f.Stmts[0].(*ast.AssignStmt).Rhs[0]
	}
	al := expr("[[1, 2],\n\t[3, 4],\n]").(*ArrayLit)
	tassert.Len(t, al.Elts, 2)
	tassert.Len(t, al.Elts[0].(*ArrayLit).Elts, 2)
	tassert.IsType(t, &ast.CompositeLit{}, expr("[]int{1}"))
	for _, src := range []string{"[2]int{1}", "[2]*int{}", "[2][]int{{1}}", "[2][3]int{}", "[2]<-chan int{}"} {
		tassert.IsType(t, &ast.CompositeLit{}, expr(src), src)
	}
	tassert.IsType(t, &ast.BinaryExpr{}, expr("[2] * x"))
	tassert.IsType(t, &ast.IndexExpr{}, expr("[1, 2][0]"))

	tassert.Equal(t, MatMul, expr("a @ b").(*ast.BinaryExpr).Op)
	tassert.Equal(t, Pow, expr("a ** 2").(*ast.BinaryExpr).Op)
	tassert.Equal(t, token.MUL, expr("a * *p").(*ast.BinaryExpr).Op)

	ix := expr("a[1:n:2]").(*ast.IndexExpr).Index.(*RangeExpr)
	tassert.Equal(t, "1", ix.Low.(*ast.BasicLit).Value)
	tassert.Equal(t, "n", ix.High.(*ast.Ident).Name)
	tassert.Equal(t, "2", ix.Step.(*ast.BasicLit).Value)
	il := expr("a[..., :, ::2, 3]").(*ast.IndexListExpr)
	require.Len(t, il.Indices, 4)
	tassert.IsType(t, &ast.Ellipsis{}, il.Indices[0])
	all := il.Indices[1].(*RangeExpr)
	tassert.True(t, all.Low == nil && all.High == nil && all.Step == nil)
	tassert.Nil(t, il.Indices[2].(*RangeExpr).High)
}

// TestModes tests which statements are in math mode, and which are commands.
func TestModes(t *testing.T) {
	src := `x := 1
# y := x * 2
ls -l
##
z := x * 2
func() {
	a := x * 2
##
	ls {x} b
##
	b := x * 2
}()
##
s := $ls -l$ + "a"
v := #x * 2#
# f(func() {
	c := x * 2
}, x * 2)
`
	f := Parse(src, testConfig(false))
	require.Empty(t, badStmts(f))
	tassert.False(t, f.EndMath)
	var maths []bool
	for _, st := range f.Stmts {
		maths = append(maths, f.IsMath(st))
	}
	tassert.Equal(t, []bool{false, true, false, true, true, false, false, true}, maths)
	tassert.IsType(t, &ShellStmt{}, f.Stmts[2])
	body := f.Stmts[4].(*ast.ExprStmt).X.(*ast.CallExpr).Fun.(*ast.FuncLit).Body.List
	require.Len(t, body, 3)
	tassert.True(t, f.IsMath(body[0]))
	tassert.IsType(t, &ShellStmt{}, body[1])
	tassert.True(t, f.IsMath(body[2]))
	tassert.IsType(t, &ShellExpr{}, f.Stmts[5].(*ast.AssignStmt).Rhs[0].(*ast.BinaryExpr).X)
	tassert.IsType(t, &MathExpr{}, f.Stmts[6].(*ast.AssignStmt).Rhs[0])
	call := f.Stmts[7].(*ast.ExprStmt).X.(*ast.CallExpr)
	tassert.False(t, f.IsMath(call.Args[0].(*ast.FuncLit).Body.List[0]), "only the call is math")

	tassert.True(t, Parse("##", testConfig(false)).EndMath)
	tassert.False(t, Parse("##", testConfig(true)).EndMath)
}

// TestIncomplete tests which code continues on the next line.
func TestIncomplete(t *testing.T) {
	for _, src := range []string{"x := a +", "f(a,", "f(", "if x {", "func f(x int) {", "x := [2]int{", "for {\n\tx := 1",
		"x := `abc", "/* comment", "echo `abc", "x := 1\ny := x +", "type T struct {", "switch x {\ncase 1:", "##\nx := [1,"} {
		tassert.NotZero(t, Parse(src, testConfig(false)).Incomplete, src)
	}
	for _, src := range []string{"", "x := a", "f()", "if x {\n}", "x := )", "ls -l", "x := 1 // comment", "##", "# x := a * b", "/* comment */"} {
		tassert.Zero(t, Parse(src, testConfig(false)).Incomplete, src)
	}
}

// TestErrors tests that an error is only for the statement that it is in.
func TestErrors(t *testing.T) {
	tests := []struct {
		src, msg string
		line     int
		good     int // number of good statements
	}{
		{"a := 1\nx := 2 + / 3\nb := 2", "expected operand, found '/'", 2, 2},
		{"y := x[\nz := x * 2", "missing closing ]", 1, 1},
		{"y := f(x,\nif z {\n}\nz := 3", "missing closing )", 1, 2},
		{"x := \"abc\ny := 2", "string literal not terminated", 1, 1},
		{"if x {\n\ty := [1 2]\n}\nz := 3", "expected ']', found 2", 2, 2},
	}
	for _, test := range tests {
		f := Parse(test.src, testConfig(true))
		errs := badStmts(f)
		require.Len(t, errs, 1, test.src)
		tassert.Equal(t, test.msg, errs[0].Msg, test.src)
		tassert.Equal(t, test.line, 1+strings.Count(test.src[:errs[0].Pos-1], "\n"), test.src)
		good := 0
		for _, st := range f.Stmts {
			if _, bad := st.(*BadStmt); !bad {
				good++
			}
		}
		tassert.Equal(t, test.good, good, test.src)
	}
}
