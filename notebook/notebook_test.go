// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"os"
	"path/filepath"
	"testing"

	"cogentcore.org/core/core"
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
