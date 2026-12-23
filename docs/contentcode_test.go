// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

//go:build !nointerp

//go:debug randseednop=0

package main

import (
	"bytes"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"regexp"
	"sort"
	"strings"
	"testing"
	"time"

	"cogentcore.org/core/base/fsx"
	"cogentcore.org/core/content"
	"cogentcore.org/core/core"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/text/textcore"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/mvmlab"
	"cogentcore.org/lab/tensor"
)

var goalFence = regexp.MustCompile("(?m)^(\\s*)```Goal\\s*\n((?:.*\n)*?)\\s*```")

// goalSources returns the Goal code blocks of the given page of the docs.
func goalSources(t *testing.T, file string) []string {
	b, err := fs.ReadFile(econtent, "content/"+file)
	if err != nil {
		t.Fatal(err)
	}
	var srcs []string
	for _, m := range goalFence.FindAllStringSubmatch(string(b), -1) {
		var lines []string
		for l := range strings.SplitSeq(strings.TrimSuffix(m[2], "\n"), "\n") {
			lines = append(lines, strings.TrimPrefix(l, m[1]))
		}
		srcs = append(srcs, strings.Join(lines, "\n")+"\n")
	}
	return srcs
}

// TestCompiledGoal runs the Goal code of every page of the docs that is
// compiled into the app (contentcode_gen.go), block by block in order, as
// the docs do when they show the page, and the same code in the mvm Goal
// interpreter, and compares what each block prints.
func TestCompiledGoal(t *testing.T) {
	content.Files = fsx.Sub(econtent, "content") // as the app sets it
	b := core.NewBody("code blocks")
	parent := core.NewFrame(b)
	var files []string
	for f := range content.CompiledGoal {
		files = append(files, f)
	}
	sort.Strings(files)
	nblocks, same := 0, 0
	for _, file := range files {
		pg := content.CompiledGoal[file]
		srcs := goalSources(t, file)
		if len(srcs) < len(pg.Keys) {
			t.Errorf("%s: %d compiled blocks, %d in the page", file, len(pg.Keys), len(srcs))
			continue
		}

		// compiled
		rand.Seed(1)
		var compiled []string
		next := pg.Start()
		for i, key := range pg.Keys {
			if content.CodeKey(srcs[i]) != key {
				t.Errorf("%s: block %d: key %s, page source %s", file, i, key, content.CodeKey(srcs[i]))
			}
			var out bytes.Buffer
			err := runTimeout(func() {
				parent.DeleteChildren()
				core.ExternalParent = parent
				next = next(parent, &out)
				parent.Update()
			})
			if err != nil {
				t.Errorf("%s: block %d: %v", file, i, err)
				break
			}
			compiled = append(compiled, out.String())
			nblocks++
		}

		// interpreted
		var interpOut bytes.Buffer
		in, err := mvmlab.NewInterpreter(&interpOut)
		if err != nil {
			t.Fatal(err)
		}
		rand.Seed(1)
		for i := range compiled {
			interpOut.Reset()
			err := runTimeout(func() {
				parent.DeleteChildren()
				mvmcore.SetParent(parent)
				_, err := in.Eval(srcs[i])
				if err != nil {
					panic(err)
				}
				parent.Update()
			})
			if err != nil {
				t.Logf("%s: block %d: interpreter: %v", file, i, err)
			}
			if got := interpOut.String(); got != compiled[i] {
				t.Errorf("%s: block %d: output differs:\ncompiled:\n%s\ninterpreted:\n%s", file, i, compiled[i], got)
			} else {
				same++
			}
		}
	}
	t.Logf("compiled Goal blocks: %d ran, %d with the same output as the interpreter, %d pages", nblocks, same, len(files))
}

// TestEditGoal checks that an edited Goal code block, which runs in the
// interpreter, sees the variables of the blocks of its page that ran
// compiled before it (content.GoalReplay), as content does when a reader
// edits a block: compression-tutorial.md block 6 uses compress (block 5),
// which uses a (block 4), which uses U and x (blocks 0, 2).
func TestEditGoal(t *testing.T) {
	srcs := goalSources(t, "compression-tutorial.md")
	b := core.NewBody("edit")
	parent := core.NewFrame(b)
	ed := textcore.NewEditor(b)
	ed.Lines.SetString("a3 := compress(3)\nfmt.Println(a3.Len())\n")
	mvmcore.ResetGoalInterpreter()
	content.GoalReplay = srcs[:6]
	err := runTimeout(func() { mvmcore.BindTextEditor(ed, parent, "Goal") })
	if err != nil {
		t.Fatal(err)
	}
	if content.GoalReplay != nil {
		t.Error("GoalReplay was not used")
	}
	if parent.NumChildren() == 0 {
		t.Fatal("no output")
	}
	out, ok := parent.Child(parent.NumChildren() - 1).(*textcore.Editor)
	if !ok {
		t.Fatalf("last child %T is not the output", parent.Child(parent.NumChildren()-1))
	}
	if got := strings.TrimSpace(out.Lines.String()); got != "8" {
		t.Errorf("output %q, want 8", got)
	}
}

// TestGoalPanic checks that a panic in a Goal code block does not crash the
// docs: compiled into the app, its message is shown below the code, and
// once it is edited, so that it runs in the interpreter, with its line too.
func TestGoalPanic(t *testing.T) {
	src := "x := tensor.NewFloat64(3)\nfmt.Println(x.Float1D(7))\n"
	key := "goal-panic-test"
	old := content.CompiledCode
	defer func() { content.CompiledCode = old }()
	content.CompiledCode = map[string]content.CodeFunc{content.CodeKey(key): func(b *core.Frame, out io.Writer) {
		fmt.Fprintln(out, tensor.NewFloat64(3).Float1D(7))
	}}
	errText := func(parent *core.Frame) string {
		s := ""
		parent.WalkDown(func(n tree.Node) bool {
			if x, ok := n.(*core.Text); ok {
				s += x.Text
			}
			return tree.Continue
		})
		return s
	}
	b := core.NewBody("panic")
	parent := core.NewFrame(b)
	ed := textcore.NewEditor(b)
	ed.Lines.SetString(key)
	content.BindCode(ed, parent, "Go")
	if got := errText(parent); !strings.HasPrefix(got, "panic: ") || !strings.Contains(got, "out of range") {
		t.Errorf("compiled: error shown is %q", got)
	}

	mvmcore.ResetGoalInterpreter()
	defer mvmcore.ResetGoalInterpreter()
	ed = textcore.NewEditor(b)
	ed.Lines.SetString(src)
	content.BindCode(ed, parent, "Goal")
	if got := errText(parent); !strings.HasPrefix(got, "2:") || !strings.Contains(got, "out of range") {
		t.Errorf("interpreted: error shown is %q", got)
	}
	if errs := ed.CodeErrors(); len(errs) != 1 || errs[0].Region.Start.Line != 1 {
		t.Errorf("interpreted: errors marked in the editor: %v", errs)
	}
}

// runTimeout runs f, and returns its panic as an error, or an error if it
// is still running after a time that only a hang takes: a block that makes
// a 3D scene (physics) can take over 10s on a busy CI machine.
func runTimeout(f func()) error {
	done := make(chan error, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- fmt.Errorf("panic: %v", r)
			}
		}()
		f()
		done <- nil
	}()
	select {
	case err := <-done:
		return err
	case <-time.After(2 * time.Minute):
		return fmt.Errorf("still running after 2m")
	}
}
