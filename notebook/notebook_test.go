// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"cogentcore.org/core/base/imagex"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/events/key"
	"cogentcore.org/core/keymap"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/styles/states"
	"cogentcore.org/core/styles/units"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/lab"
	"cogentcore.org/lab/tensorfs"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNotebook(t *testing.T) {
	b := core.NewBody()
	nb := NewNotebook(b)
	b.AddTopBar(func(bar *core.Frame) {
		core.NewToolbar(bar).Maker(nb.MakeToolbar)
	})
	b.Update()
	require.NoError(t, nb.Open("testdata/example.md"))
	core.AssertRender(t, b, "example")
}

// labWindow returns a new lab window for the tests of its image, with a
// fixed program in its terminal instead of the shell of the user, and a
// function that waits for the prompt of the program, for
// [core.AssertRender]. The output of a shell depends on the user, the
// directory, and the timing: it was starting while the window was rendered,
// and while the first layouts changed the size of the terminal, for which
// bash can draw its prompt over the line above it.
func labWindow(t *testing.T) (*core.Body, *lab.Basic, func()) {
	b, br := lab.NewBasicWindow(tensorfs.CurRoot, ".")
	br.Terminal.Func = func(in, out *os.File) error {
		fmt.Fprint(out, "goal> ")
		_, err := io.Copy(io.Discard, in) // until the terminal is closed
		return err
	}
	return b, br, func() {
		require.Eventually(t, func() bool {
			b.AsyncLock()
			defer b.AsyncUnlock()
			return strings.HasPrefix(br.Terminal.LinesView().Lines.String(), "goal>")
		}, 10*time.Second, 5*time.Millisecond, "the prompt of the terminal")
	}
}

func TestNotebookLab(t *testing.T) {
	b, br, waitPrompt := labWindow(t)
	nb := NewTab(br.Tabs, "example", "testdata/example.md")
	require.NotNil(t, nb)
	core.AssertRender(t, b, "lab", waitPrompt)
}

func TestNotebookOutput(t *testing.T) {
	b, br, waitPrompt := labWindow(t)
	nb := NewTab(br.Tabs, "example", "testdata/example.md")
	core.AssertRender(t, b, "output", waitPrompt, core.Locked(b, func() {
		nb.ShowOutput()
	}))
}

func TestNotebookSave(t *testing.T) {
	b := core.NewBody()
	nb := NewNotebook(b)
	b.Update()
	require.NoError(t, nb.Open("testdata/example.md"))
	fn := filepath.Join(t.TempDir(), "saved")
	require.NoError(t, nb.SaveAs(core.Filename(fn)))
	assert.Equal(t, fn+".md", string(nb.Pages[0].Filename))
	saved, err := os.ReadFile(fn + ".md")
	require.NoError(t, err)
	orig, err := os.ReadFile("testdata/example.md")
	require.NoError(t, err)
	assert.Equal(t, string(orig), string(saved))
}

// TestNotebookMenu tests the Notebook menu button of a toolbar: New makes
// a new notebook in a new tab each time, and OpenTab (of Open) opens a
// file in a tab labeled with its name.
func TestNotebookMenu(t *testing.T) {
	b := core.NewBody()
	ts := lab.NewTabs(b)
	b.AddTopBar(func(bar *core.Frame) {
		core.NewToolbar(bar).Maker(func(p *tree.Plan) {
			MakeMenuButton(p, ts)
		})
	})
	core.AssertRender(t, b, "menu", func() {
		bt := core.ButtonByText(b.Scene, "Notebook")
		require.NotNil(t, bt)
		require.NotNil(t, bt.Menu)
		m := core.NewScene()
		bt.Menu(m, image.Point{})
		nw := core.ButtonByText(m, "New")
		require.NotNil(t, nw)
		require.NotNil(t, core.ButtonByText(m, "Open"))
		nw.Send(events.Click)
		nw.Send(events.Click)
		assert.NotNil(t, ts.TabByName("Notebook"))
		assert.NotNil(t, ts.TabByName("Notebook 2"))
		nb := OpenTab(ts, "testdata/example.md")
		require.NotNil(t, nb)
		assert.NotNil(t, ts.TabByName("example"))
		assert.Equal(t, "testdata/example.md", string(nb.Pages[0].Filename))
	})
}

// TestNotebookCells tests the operations on cells: moving, duplicating,
// deleting, and changing the kind, and the drops of dragged cells on the
// cells, which go before them, and on the end, with the menu of a cell.
func TestNotebookCells(t *testing.T) {
	b := core.NewBody()
	nb := NewNotebook(b)
	a, g, m := &Cell{Kind: Markdown, Source: "a"}, &Cell{Kind: Goal, Source: "x := 1"}, &Cell{Kind: Markdown, Source: "m"}
	nb.SetCells([]*Cell{a, g, m})
	pg := nb.Pages[0]
	sources := func() []string {
		var s []string
		for _, c := range pg.Cells {
			s = append(s, c.Source)
		}
		return s
	}
	drop := func(target core.Widget, c *Cell, mods key.Modifiers) {
		me := events.NewMouse(events.MouseUp, events.Left, image.Point{}, mods)
		de := events.NewDragDrop(events.Drop, me)
		de.DropMod = events.DropModFor(mods, pg.DragMovesDefault())
		de.Data = c
		target.AsWidget().HandleEvent(de)
	}
	core.RenderImage(b, core.Locked(b, func() {
		require.NotNil(t, g.view)
		assert.NotNil(t, g.view.output, "a Goal cell has an output")
		assert.Nil(t, a.view.output, "a markdown cell does not")

		pg.MoveCell(m, 0)
		assert.Equal(t, []string{"m", "a", "x := 1"}, sources())
		pg.MoveCell(m, 3)
		assert.Equal(t, []string{"a", "x := 1", "m"}, sources())

		drop(a.view, m, 0) // moves before a
		assert.Equal(t, []string{"m", "a", "x := 1"}, sources())
		eb := pg.ChildByName("end").(*endBar)
		drop(eb, m, 0) // moves to the end
		assert.Equal(t, []string{"a", "x := 1", "m"}, sources())
		var shift key.Modifiers
		shift.SetFlag(true, key.Shift)
		drop(a.view, g, shift) // copies before a
		assert.Equal(t, []string{"x := 1", "a", "x := 1", "m"}, sources())
		assert.NotSame(t, g, pg.Cells[0])

		pg.DeleteCell(pg.Cells[0])
		pg.DuplicateCell(a)
		assert.Equal(t, []string{"a", "a", "x := 1", "m"}, sources())
		pg.DeleteCell(pg.Cells[1])

		m.view.editor.Lines.SetString("# M") // an edit that is not yet stored
		pg.SetKind(m, Goal)
		assert.Equal(t, Goal, m.Kind)
		assert.Equal(t, "# M", m.Source)
		pg.Update()
		assert.NotNil(t, m.view.output)

		sp := a.view.ChildByName("separator").(*separator)
		menu := core.NewScene()
		a.view.makeMenu(menu)
		require.NotNil(t, core.ButtonByText(menu, "Insert Goal below"))
		core.ButtonByText(menu, "Insert Goal below").Send(events.Click)
		assert.Len(t, pg.Cells, 4)
		assert.Equal(t, Goal, pg.Cells[1].Kind)
		assert.Same(t, pg.Cells[1], pg.current)
		assert.NotNil(t, sp.ChildByName("menu"), "the menu button of the separator")

		assert.Equal(t, "a\n\n```Goal\n\n```\n\n```Goal\nx := 1\n```\n\n```Goal\n# M\n```\n", nb.Markdown())
	}))
}

// TestNotebookDrag tests dragging the separator of a cell with the mouse,
// which moves the cell before the cell that it is dropped on.
func TestNotebookDrag(t *testing.T) {
	b := core.NewBody()
	b.Styler(func(s *styles.Style) { s.Min.Set(units.Dp(500), units.Dp(400)) })
	nb := NewNotebook(b)
	a, m, g := &Cell{Kind: Markdown, Source: "a"}, &Cell{Kind: Markdown, Source: "m"}, &Cell{Kind: Markdown, Source: "g"}
	nb.SetCells([]*Cell{a, m, g})
	imagex.UpdateTestImagesFor(t) // the image is not compared
	core.AssertRender(t, b, "drag", func() {
		src := b.Scene.RenderWindow().SystemWindow.Events()
		b.AsyncLock()
		fbb := g.view.ChildByName("separator").(core.Widget).AsWidget().Geom.TotalBBox
		tbb := a.view.Geom.TotalBBox
		b.AsyncUnlock()
		fp := image.Pt(fbb.Min.X+40, (fbb.Min.Y+fbb.Max.Y)/2)
		tp := image.Pt(tbb.Min.X+40, (tbb.Min.Y+tbb.Max.Y)/2)
		src.MouseButton(events.MouseDown, events.Left, fp, 0)
		for i := 1; i <= 10; i++ {
			src.MouseMove(fp.Add(tp.Sub(fp).Mul(i).Div(10)))
			time.Sleep(30 * time.Millisecond)
		}
		time.Sleep(200 * time.Millisecond)
		src.MouseButton(events.MouseUp, events.Left, tp, 0)
		time.Sleep(200 * time.Millisecond)
		b.AsyncLock()
		defer b.AsyncUnlock()
		assert.Equal(t, []*Cell{g, a, m}, nb.Pages[0].Cells)
	})
}

// TestNotebookKeys tests the keys of the editors of the cells:
// Command+Enter runs a Goal cell and goes to the next cell, and the insert
// keys (Control+I and Control+O) prompt for the kind of a new cell, which
// goes above or below the cell.
func TestNotebookKeys(t *testing.T) {
	b := core.NewBody()
	nb := NewNotebook(b)
	g, m := &Cell{Kind: Goal, Source: "fmt.Println(1 + 2)"}, &Cell{Kind: Markdown, Source: "m"}
	nb.SetCells([]*Cell{g, m})
	sendKey := func(w core.Widget, kf keymap.Functions) {
		r, code, mods, err := kf.Chord().Decode()
		require.NoError(t, err)
		w.AsWidget().HandleEvent(events.NewKey(events.KeyChord, r, code, mods))
	}
	core.AssertRender(t, b, "keys", func() {
		b.AsyncLock()
		g.view.editor.SetFocus()
		sendKey(g.view.editor, keymap.Accept)
		b.AsyncUnlock()
		time.Sleep(100 * time.Millisecond)
		b.AsyncLock()
		assert.Equal(t, "fmt.Println(1 + 2)", g.view.ran, "ran")
		assert.True(t, m.view.editor.StateIs(states.Focused), "the next cell is focused")
		assert.Equal(t, 1, g.view.output.NumChildren(), "the printed output")

		sendKey(m.view.editor, keymap.Insert)
		b.AsyncUnlock()
		var menu *core.Scene
		for range 100 {
			b.AsyncLock()
			if ps := core.Popups(b); len(ps) > 0 {
				menu = ps[len(ps)-1]
			}
			b.AsyncUnlock()
			if menu != nil {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		require.NotNil(t, menu, "the prompt for the kind")
		b.AsyncLock()
		bt := core.ButtonByText(menu, "Goal above")
		require.NotNil(t, bt)
		require.NotNil(t, core.ButtonByText(menu, "Markdown above"))
		bt.Send(events.Click)
		assert.Len(t, nb.Pages[0].Cells, 3)
		assert.Equal(t, Goal, nb.Pages[0].Cells[1].Kind, "inserted above the markdown cell")
		b.AsyncUnlock()
	})
}

// TestNotebookData tests the data directory of a notebook in tensorfs,
// which each cell starts in, so that it can run again, and which RunAll
// clears.
func TestNotebookData(t *testing.T) {
	b := core.NewBody()
	nb := NewNotebook(b)
	b.Update()
	core.RenderImage(b, core.Locked(b, func() {
		require.NoError(t, nb.Open("testdata/example.md"))
		dir := nb.DataDir()
		assert.Equal(t, "example", dir.Name())
		sine := dir.Node("sine")
		require.NotNil(t, sine, "the cell made sine")
		assert.NotNil(t, sine.Node("x"))
		assert.NotNil(t, sine.Node("y"))

		nb.Pages[0].Cells[1].view.edited(true) // runs again, in the data directory
		assert.Nil(t, sine.Node("sine"), "not in sine")
		assert.Same(t, dir, tensorfs.CurDir.Parent)

		dir.Float64("old", 1)
		nb.RunAll()
		assert.Nil(t, dir.Node("old"), "RunAll clears the data")
		assert.NotNil(t, dir.Node("sine").Node("x"))
	}))
}
