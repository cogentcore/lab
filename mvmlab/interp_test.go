// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package mvmlab

import (
	"bytes"
	"regexp"
	"testing"

	"cogentcore.org/core/core"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/text/textcore"
	"cogentcore.org/lab/tensorfs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGoalInterpreter tests the Goal interpreter registered in
// mvmcore.Interpreters: Go code, Goal math, and widgets added to b.
func TestGoalInterpreter(t *testing.T) {
	f := mvmcore.Interpreters["Goal"]
	require.NotNil(t, f)
	var out bytes.Buffer
	in, err := f(&out)
	require.NoError(t, err)

	_, err = in.Eval(`fmt.Println("hi", 1+2)`)
	require.NoError(t, err)
	assert.Equal(t, "hi 3\n", out.String())
	assert.Nil(t, tensorfs.ListOutput) // restored after Eval

	out.Reset()
	_, err = in.Eval("##\nx := arange(4) * 2\n##\nfmt.Println(x.Float1D(3))")
	require.NoError(t, err)
	assert.Equal(t, "6\n", out.String())

	fr := core.NewFrame(core.NewBody())
	mvmcore.SetParent(fr)
	defer func() { core.ExternalParent = nil }()
	_, err = in.Eval(`core.NewButton(b).SetText("Hello")`)
	require.NoError(t, err)
	require.Equal(t, 1, fr.NumChildren())
	bt, ok := fr.Child(0).(*core.Button)
	require.True(t, ok)
	assert.Equal(t, "Hello", bt.Text)

	_, err = in.Eval(`undefinedName + 1`)
	assert.Error(t, err)
}

// TestBindTextEditor tests that the Goal code of a text editor runs when
// it is bound, with its output shown in the parent.
func TestBindTextEditor(t *testing.T) {
	mvmcore.ResetGoalInterpreter()
	defer mvmcore.ResetGoalInterpreter()
	b := core.NewBody()
	ed := textcore.NewEditor(b)
	ed.Lines.SetString(`fmt.Println("bound", 6*7)`)
	parent := core.NewFrame(b)
	BindTextEditor(ed, parent, "Goal")
	require.Equal(t, 1, parent.NumChildren())
	oed, ok := parent.Child(0).(*textcore.Editor)
	require.True(t, ok)
	assert.Equal(t, "bound 42\n", oed.Lines.String())
}

// TestBindTextEditorPanic tests that a panic of the Goal code of a text
// editor, as of a code block of the docs, does not crash the app: its
// message is shown below the output that the code printed before it, with its
// line and column, which are marked in the editor, and the code that runs
// after it works, with the variables made before the panic.
func TestBindTextEditorPanic(t *testing.T) {
	mvmcore.ResetGoalInterpreter()
	defer mvmcore.ResetGoalInterpreter()
	b := core.NewBody()
	ed := textcore.NewEditor(b)
	parent := core.NewFrame(b)
	ed.Lines.SetString("names := []string{\"a\", \"b\"}\nfmt.Println(\"before\")\n##\nx := strings.ToUpper(names + \"_c\")\n##\nfmt.Println(x)")
	require.NotPanics(t, func() { BindTextEditor(ed, parent, "Goal") })
	require.Equal(t, 2, parent.NumChildren())
	assert.Equal(t, "before\n", parent.Child(0).(*textcore.Editor).Lines.String())
	msg := "panic: tensor.ConcatString: a slice of type []string cannot be used in a Go string"
	errs := ed.CodeErrors()
	require.Len(t, errs, 1)
	assert.Equal(t, msg, errs[0].Msg)
	assert.Equal(t, 3, errs[0].Region.Start.Line) // from 0
	fr := parent.Child(1).(*core.Frame)
	require.Equal(t, 1, fr.NumChildren())
	assert.Regexp(t, `^4:\d+: `+regexp.QuoteMeta(msg)+`$`, fr.Child(0).(*core.Text).Text)

	// a panic in a thread of a tensor function
	ed2 := textcore.NewEditor(b)
	ed2.Lines.SetString("tensor.VectorizeOnThreads(4, tensor.NFirstLen, func(i int, tsr ...tensor.Tensor) {\n\tpanic(\"on a thread\")\n}, tensor.NewFloat64(1000))")
	require.NotPanics(t, func() { BindTextEditor(ed2, parent, "Goal") })
	errs = ed2.CodeErrors()
	require.Len(t, errs, 1)
	assert.Equal(t, "panic: on a thread", errs[0].Msg)
	assert.Equal(t, 1, errs[0].Region.Start.Line)

	ed3 := textcore.NewEditor(b)
	ed3.Lines.SetString("fmt.Println(\"after\", len(names))")
	BindTextEditor(ed3, parent, "Goal")
	assert.Empty(t, ed3.CodeErrors())
	assert.Equal(t, "after 2\n", parent.Child(0).(*textcore.Editor).Lines.String())
}

// TestFormatGoalErrors tests that FormatGoal keeps a missing final newline,
// and returns the source unchanged with an error for invalid code.
func TestFormatGoalErrors(t *testing.T) {
	res, err := FormatGoal("x:=1")
	assert.NoError(t, err)
	assert.Equal(t, "x := 1", res)

	res, err = FormatGoal("x:=1\n")
	assert.NoError(t, err)
	assert.Equal(t, "x := 1\n", res)

	src := "func {\n"
	res, err = FormatGoal(src)
	assert.Error(t, err)
	assert.Equal(t, src, res)
}

// TestTensorfsCommandsInterp tests the tensorfs commands of math mode in
// the interpreter, in a function that works in a directory of its own
// (pushd {name} ... popd), with paths up the tree and from the root,
// exists, pwd and join, paths computed as string tensors, and a range over
// strings, whose values are string tensors.
func TestTensorfsCommandsInterp(t *testing.T) {
	var out bytes.Buffer
	in, err := NewInterpreter(&out)
	require.NoError(t, err)
	root, _ := tensorfs.NewDir("data")
	oldRoot, oldDir := tensorfs.CurRoot, tensorfs.CurDir
	tensorfs.CurRoot, tensorfs.CurDir = root, root
	defer func() { tensorfs.CurRoot, tensorfs.CurDir = oldRoot, oldDir }()

	_, err = in.Eval(`func meanOf(x tensor.Tensor, name string) {
	##
	pushd {name + "/stats"}
	set("x", x)
	Mean := x.mean(1)
	popd
	##
}
func sumOf(names []string, dir string) tensor.Tensor {
	##
	pushd {dir}
	total := 0.
	for _, nm := range names {
		total += get(nm + "/stats/Mean").sum()
	}
	popd
	return total
	##
}
##
mkdir fig
cd fig
x := [[1., 3.], [5., 7.]]
##
meanOf(x, "a")
meanOf(# x * 2 #, "b")
##
figDir := join(pwd(), "..", "fig")
m := get("a/stats/Mean")
cd ..
total := sumOf([]string{"a", "b"}, figDir)
##
fmt.Println(m.Float1D(1), # bool(exists("/fig/a/stats/x")) #, # bool(exists("fig/nope")) #, # string(figDir) #, total.Float1D(0))`)
	require.NoError(t, err)
	assert.Equal(t, "6 true false /fig 24\n", out.String())
	assert.Same(t, root, tensorfs.CurDir)
	assert.NotNil(t, root.Dir("fig").Dir("b").Dir("stats").Value("Mean"))
}
