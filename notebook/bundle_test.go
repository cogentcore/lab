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

// TestMeta tests the front matter of the markdown files of a notebook.
func TestMeta(t *testing.T) {
	m, err := ParseMeta("+++\nTitle = \"Fetch\"\nRequires = [\"simmer\"]\nAfter = [\"helpers.md\"]\n+++\n\n# Fetch\n")
	require.NoError(t, err)
	assert.Equal(t, Meta{Title: "Fetch", Requires: []string{"simmer"}, After: []string{"helpers.md"}}, m)
	m, err = ParseMeta("# No front matter\n")
	require.NoError(t, err)
	assert.Equal(t, Meta{}, m)
	assert.Equal(t, "# Fetch\n", stripFrontMatter("+++\nTitle = \"Fetch\"\n+++\n\n# Fetch\n"))
}

// TestNotebookDir tests the notebook of a directory of three files: one
// with helper functions, one that makes data, marks them as persistent and
// saves them, and one that analyzes them with the helpers, which run in
// the order of the After of their front matter (not that of their names),
// in one interpreter, as pages of one notebook, sharing its data directory.
// When the file that makes the data needs a package that is not available,
// the others run, on the saved data. It also tests a cycle of After,
// Export to a .tar.gz file, and Load of it.
func TestNotebookDir(t *testing.T) {
	tmp := t.TempDir()
	dir := filepath.Join(tmp, "mynb")
	require.NoError(t, os.MkdirAll(dir, 0750))
	write := func(name, s string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(s), 0644))
	}
	write("zhelpers.md", "# Helpers\n\n```Goal\nfunc half(x float64) float64 { return x / 2 }\n```\n")
	write("make.md", "+++\nAfter = [\"zhelpers\"]\n+++\n\n# Make\n\n```Goal\n##\nmkdir jobs\ncd jobs\nx := [1., 2., 6.]\npersist\n##\nerrors.Log(notebook.SaveData())\n```\n")
	tarPath := filepath.Join(tmp, "out.tar.gz")
	write("analysis.md", "+++\nAfter = [\"make.md\", \"zhelpers.md\"]\n+++\n\n# Analysis\n\n```Goal\n##\nm := mean(get(\"jobs/x\"))\n##\ngoalib.WriteFile(filepath.Join(notebook.Dir(), \"result.txt\"), fmt.Sprint(half(m.Float1D(0))))\nerrors.Log(notebook.Export(\""+tarPath+"\"))\n```\n")

	clear := func() { tensorfs.CurRoot.Delete("mynb", "out") }
	defer clear()

	nb, err := Run(dir)
	require.NoError(t, err)
	require.Len(t, nb.Pages, 3, "a page for each file")
	var names []string
	for _, pg := range nb.Pages {
		names = append(names, pg.name())
	}
	assert.Equal(t, []string{"zhelpers", "make", "analysis"}, names, "in the order that they run")
	assert.Equal(t, "mynb", nb.DataDir().Name())
	assert.Equal(t, 6.0, nb.DataDir().Dir("jobs").Value("x").Float1D(2))
	assert.FileExists(t, filepath.Join(dir, DataDirName, "jobs", "values.tsv"), "saved by make.md")
	res, err := os.ReadFile(filepath.Join(dir, "result.txt"))
	require.NoError(t, err)
	assert.Equal(t, "1.5", string(res), "analysis.md used the data of make.md and the helper")

	// opening a file of the directory opens the notebook of the directory
	nb2, err := Run(filepath.Join(dir, "analysis.md"))
	require.NoError(t, err)
	assert.Len(t, nb2.Pages, 3)

	// make.md needs a package that is not available: the others run on the
	// saved data
	write("make.md", "+++\nAfter = [\"zhelpers\"]\nRequires = [\"nosuchpkg\"]\n+++\n\n```Goal\npanic(\"make.md must not run\")\n```\n")
	require.NoError(t, os.Remove(filepath.Join(dir, "result.txt")))
	clear()
	nb, err = Run(dir)
	require.NoError(t, err)
	res, err = os.ReadFile(filepath.Join(dir, "result.txt"))
	require.NoError(t, err)
	assert.Equal(t, "1.5", string(res), "analysis.md ran on the saved data")
	assert.Contains(t, nb.Pages[1].skipped, "nosuchpkg")

	// the export, loaded without running
	assert.FileExists(t, tarPath)
	ld, err := Load(tarPath)
	require.NoError(t, err)
	assert.Equal(t, "out", ld.Name())
	assert.Equal(t, 6.0, ld.Dir("jobs").Value("x").Float1D(2))
	assert.Nil(t, ld.Node("m"), "only the persistent data")

	// a cycle of After
	write("zhelpers.md", "+++\nAfter = [\"analysis\"]\n+++\n\n# Helpers\n")
	_, err = Run(dir)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "cycle")
}

// TestNotebookDirOutput tests that a page whose Requires are not available
// does not run in a window, in the output of the notebook, or when the
// window is closed, and that the code of the output runs as that of the
// notebook, in its data directory, with its saved data.
func TestNotebookDirOutput(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "outnb")
	require.NoError(t, os.MkdirAll(filepath.Join(dir, DataDirName, "jobs"), 0750))
	write := func(name, s string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(s), 0644))
	}
	write(filepath.Join(DataDirName, "jobs", "values.tsv"), "#x\n1\n2\n6\n")
	ran := filepath.Join(dir, "ran.txt")
	write("make.md", "+++\nRequires = [\"nosuchpkg\"]\n+++\n\n# Make\n\n```Goal\ngoalib.WriteFile(\""+ran+"\", \"ran\")\n```\n")
	write("analysis.md", "+++\nAfter = [\"make\"]\n+++\n\n# Analysis\n\n```Goal\n# m := mean(get(\"jobs/x\"))\ngoalib.WriteFile(filepath.Join(notebook.Dir(), \"result.txt\"), fmt.Sprint(m.Float1D(0)))\n```\n")
	defer tensorfs.CurRoot.Delete("outnb")

	b, br := lab.NewBasicWindow(tensorfs.CurRoot, ".")
	nb := OpenTab(br.Tabs, dir)
	require.NotNil(t, nb)
	result := filepath.Join(dir, "result.txt")
	// (not compared with an image: it shows the temporary directory)
	require.NotNil(t, core.RenderImage(b, func() {
		require.NoError(t, os.Remove(result)) // made by the notebook
		nb.ShowOutput()
	}))
	res, err := os.ReadFile(result)
	require.NoError(t, err, "made by the output")
	assert.Equal(t, "3", string(res))
	b.Close()
	assert.NoFileExists(t, ran, "make.md does not run")
}
