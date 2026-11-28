// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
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

func TestNotebookLab(t *testing.T) {
	b, br := lab.NewBasicWindow(tensorfs.CurRoot, ".")
	nb := NewTab(br.Tabs, "example", "testdata/example.md")
	require.NotNil(t, nb)
	core.AssertRender(t, b, "lab")
}

func TestNotebookOutput(t *testing.T) {
	b, br := lab.NewBasicWindow(tensorfs.CurRoot, ".")
	nb := NewTab(br.Tabs, "example", "testdata/example.md")
	core.AssertRender(t, b, "output", func() {
		nb.ShowOutput()
	})
}

func TestNotebookSave(t *testing.T) {
	b := core.NewBody()
	nb := NewNotebook(b)
	b.Update()
	require.NoError(t, nb.Open("testdata/example.md"))
	fn := filepath.Join(t.TempDir(), "saved")
	require.NoError(t, nb.SaveAs(core.Filename(fn)))
	assert.Equal(t, fn+".md", string(nb.Filename))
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
		assert.Equal(t, "testdata/example.md", string(nb.Filename))
	})
}
