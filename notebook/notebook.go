// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package notebook provides a notebook of markdown text and Goal code cells,
// whose code runs as the code blocks of content pages do (as in the Cogent
// Lab docs), sharing its variables and data from one cell to the next, with
// what it makes, such as plots, shown below it. A notebook is saved as
// markdown content pages, which can be read as content, and made into a PDF.
package notebook

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	_ "cogentcore.org/lab/docs/translations" // of the text of lab

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/base/translate"
	"cogentcore.org/core/core"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/lab"
	_ "cogentcore.org/lab/mvmlab" // the Goal interpreter
	"cogentcore.org/lab/tensorfs"
)

// Notebook is a notebook of markdown text and Goal code cells, in one or
// more markdown files, each of which is a [Page] in a tab of the notebook,
// under its toolbar (with no tabs shown for one file). The code of all of
// its pages runs in one interpreter, so that the variables and data that
// the cells make can be used in the cells after them, in the order that the
// pages run (see [Meta]). The notebook of a directory has all of its
// markdown files, its data in tensorfs are in a directory named for it (see
// [Notebook.DataDir]), and the persistent data that it saves (see
// [SaveData]) are in its data directory, from which they are loaded before
// it runs, so that it is self-contained: it can be run anywhere, and shared
// as is or as a .tar.gz file of it (see [Export]). Its [Output] shows the
// whole notebook rendered as a content page, which can be saved as a PDF.
// In the tabs of a lab browser (see [NewTab]), the data of the cells, in
// tensorfs, is in its data tree, and the output is in another tab.
type Notebook struct {
	core.Frame

	// Pages are the pages of the notebook, one for each of its markdown
	// files, in the order of their tabs.
	Pages []*Page `set:"-"`

	// Dir is the directory of the files of the notebook.
	Dir string `set:"-"`

	// isDir is whether the notebook is that of its directory, with all of
	// its markdown files, which is named for it, and has its saved data.
	isDir bool

	// tabs has a tab for each page.
	tabs *core.Tabs

	// settingPages is whether the pages are being set (see setPages).
	settingPages bool

	// interp is the Goal interpreter that the cells share, made when a
	// cell first runs.
	interp mvmcore.Interpreter

	// out is the output of the interpreter, which is shown below each cell.
	out bytes.Buffer

	// tabber is the lab tabs that the notebook is in, if it is in lab
	// tabs (see [NewTab]), in which its output is in another tab.
	tabber lab.Tabber

	// output is the output of the notebook, if it has been shown.
	output *Output
}

func (nb *Notebook) Init() {
	nb.Frame.Init()
	nb.Styler(func(s *styles.Style) {
		s.Grow.Set(1, 1)
		s.Direction = styles.Column
	})
	tree.AddChildAt(nb, "tabs", func(w *core.Tabs) {
		nb.tabs = w
		w.Styler(func(s *styles.Style) {
			s.Grow.Set(1, 1)
		})
		w.Updater(func() {
			// no tabs are shown for one page
			if bar, ok := w.ChildByName("tabs").(*core.Frame); ok && bar.Property("notebook-styled") == nil {
				bar.SetProperty("notebook-styled", true)
				bar.Styler(func(s *styles.Style) {
					if len(nb.Pages) <= 1 {
						s.Display = styles.DisplayNone
					}
				})
			}
		})
	})
	nb.Updater(func() {
		if len(nb.Pages) == 0 && !nb.settingPages { // a new notebook
			nb.setPages([]string{""}, "")
		}
	})
}

// ensureTabs makes the tabs of the notebook, if they have not been made.
func (nb *Notebook) ensureTabs() {
	if nb.tabs == nil {
		nb.Update()
	}
}

// setPages sets the pages of the notebook to new pages for the given
// markdown files (or one without a file, for ""), in tabs labeled with
// their names, selecting that of the given file, if any.
func (nb *Notebook) setPages(files []string, sel string) {
	nb.settingPages = true
	defer func() { nb.settingPages = false }()
	nb.ensureTabs()
	for nb.tabs.NumTabs() > 0 {
		nb.tabs.DeleteTabIndex(0)
	}
	nb.Pages = nil
	for _, f := range files {
		label := "Notebook"
		if f != "" {
			label = pageName(f)
		}
		fr, _ := nb.tabs.NewTab(label)
		fr.Styler(func(s *styles.Style) {
			s.Grow.Set(1, 1)
		})
		pg := NewPage(fr)
		pg.notebook = nb
		if f != "" {
			pg.Filename = core.Filename(f)
		}
		nb.Pages = append(nb.Pages, pg)
	}
	selIndex := slices.IndexFunc(files, func(f string) bool { return f == sel })
	nb.tabs.SelectTabIndex(max(selIndex, 0))
	nb.Update()
}

// has returns whether the notebook has the given directory or markdown
// file: as its directory, for the notebook of a directory, or one of its
// files.
func (nb *Notebook) has(path string) bool {
	abs := func(p string) string { a, _ := filepath.Abs(p); return a }
	ap := abs(path)
	if nb.isDir && abs(nb.Dir) == ap {
		return true
	}
	for _, pg := range nb.Pages {
		if pg.Filename != "" && abs(string(pg.Filename)) == ap {
			return true
		}
	}
	return false
}

// CurrentPage returns the page of the selected tab.
func (nb *Notebook) CurrentPage() *Page {
	if nb.tabs == nil || len(nb.Pages) == 0 {
		return nil
	}
	_, idx := nb.tabs.CurrentTab()
	if idx < 0 || idx >= len(nb.Pages) {
		return nb.Pages[0]
	}
	return nb.Pages[idx]
}

// SetCells sets the cells of the notebook to the given cells, in one
// page without a file.
func (nb *Notebook) SetCells(cells []*Cell) *Notebook {
	nb.setPages([]string{""}, "")
	nb.Pages[0].SetCells(cells)
	nb.ResetInterpreter()
	return nb
}

// interpreter returns the Goal interpreter of the notebook, making it if
// it does not have one.
func (nb *Notebook) interpreter() (mvmcore.Interpreter, error) {
	if nb.interp != nil {
		return nb.interp, nil
	}
	in, err := mvmcore.Interpreters["Goal"](&nb.out)
	if err != nil {
		return nil, fmt.Errorf("making the Goal interpreter: %w", err)
	}
	nb.interp = in
	return in, nil
}

// ResetInterpreter makes the next cell that runs use a new interpreter,
// without the variables of the cells that ran before. [Notebook.RunAll]
// does this.
func (nb *Notebook) ResetInterpreter() {
	nb.interp = nil
}

// name returns the name of the notebook: the name of its directory, for
// the notebook of a directory, and otherwise that of its file, or Notebook.
func (nb *Notebook) name() string {
	if nb.isDir {
		return filepath.Base(nb.Dir)
	}
	if len(nb.Pages) > 0 {
		return nb.Pages[0].name()
	}
	return "Notebook"
}

// DataDir returns the directory of the data of the notebook in tensorfs,
// in its root (tensorfs.CurRoot), named as the notebook (its directory, for
// the notebook of a directory, and otherwise its file name, or Notebook),
// which is the current directory of each cell when it starts, so that the
// data that the cells make, as of the # x := ... definitions of Goal math,
// goes there, as in its subdirectories that the cells make (with mkdir and
// cd). [Notebook.RunAll] deletes all of it first.
func (nb *Notebook) DataDir() *tensorfs.Node {
	return tensorfs.CurRoot.Dir(nb.name())
}

// running is the notebook whose cell is running, if any, for the functions
// that the code of a cell calls, such as [Dir] and [SaveData].
var running *Notebook

// labTabs returns the lab tabs that the notebook is now in, or nil if it is
// not in any: its tabber, or the tabs of the window that its tab was dragged
// into (see [lab.Tabs]).
func (nb *Notebook) labTabs() *lab.Tabs {
	if nb.tabber == nil {
		return nil
	}
	if ts := tree.ParentByType[*lab.Tabs](nb); ts != nil {
		return ts
	}
	return nb.tabber.AsLab()
}

// beginRun prepares to run a cell of the notebook, with its output in the
// given parent widget (b in the code): the current directory of tensorfs is
// the data directory of the notebook, and it is the running notebook. It
// returns a function that restores what was before, after the cell runs, so
// that a cell can run other notebooks (see [Run]) and go on: the current
// directory of tensorfs is restored only then, and otherwise is where the
// cell left it.
func (nb *Notebook) beginRun(parent *core.Frame) func() {
	prevNB, prevDir, prevParent := running, tensorfs.CurDir, core.ExternalParent
	running = nb
	prevLab := lab.Lab
	if ts := nb.labTabs(); ts != nil && ts != nb.tabber.AsLab() {
		lab.Lab = ts // the tabs that it makes go in its window
	}
	tensorfs.CurDir = nb.DataDir()
	mvmcore.SetParent(parent)
	return func() {
		running = prevNB
		lab.Lab = prevLab
		if prevNB != nil { // a notebook run from a cell of another one
			tensorfs.CurDir = prevDir
		} // otherwise the current directory is where the cell left it
		if fr, ok := prevParent.(*core.Frame); ok && fr != nil {
			mvmcore.SetParent(fr)
		} else {
			core.ExternalParent = prevParent
		}
	}
}

// RunAll runs all of the Goal cells of all of the pages, in the order of
// the pages (see [Meta]), in a new interpreter, after deleting all of the
// data of the notebook (see [Notebook.DataDir]), and loading its saved
// data (see [SaveData]). A page whose Requires the interpreter does not
// have does not run, as shown at its top. It does not run if the After of
// the pages make a cycle.
func (nb *Notebook) RunAll() error { //types:add
	order, err := orderPages(nb.Pages)
	if err != nil {
		errors.Log(err)
		core.ErrorSnackbar(nb, err)
		return err
	}
	nb.ResetInterpreter()
	nb.resetData()
	in, err := nb.interpreter()
	if err != nil {
		core.ErrorSnackbar(nb, err)
		return err
	}
	for _, pg := range order {
		if why := pg.skipReason(in); why != "" {
			pg.setSkipped(why)
			continue
		}
		pg.setSkipped("")
		pg.runAll()
	}
	return nil
}

// resetData deletes all of the data of the notebook (see
// [Notebook.DataDir]), and loads its saved data (see [SaveData]), so
// that it runs from them.
func (nb *Notebook) resetData() {
	errors.Log(nb.DataDir().DeleteAll())
	nb.loadData()
}

// skipReason returns why the page does not run in the given interpreter,
// because it does not have the packages of its Requires (see [Meta]),
// or "" if it runs.
func (pg *Page) skipReason(in mvmcore.Interpreter) string {
	m, _ := pg.Meta()
	missing := missingIn(in, m.Requires)
	if len(missing) == 0 {
		return ""
	}
	return fmt.Sprintf("This file did not run, because it needs %s, which is not available here: its data are loaded from the saved data of the notebook.", strings.Join(missing, ", "))
}

// Open opens the notebook of the given directory or markdown file, and
// runs it (see [Notebook.RunAll]). The notebook of a directory has all of
// its markdown files, as pages, and a markdown file is opened as the
// notebook of its directory, with its page selected, if its directory is
// that of a notebook, with a data directory, or a markdown file with After
// or Requires in its front matter (see [Meta]).
func (nb *Notebook) Open(filename core.Filename) error { //types:add
	files, sel, isDir, err := notebookFiles(string(filename))
	if err != nil {
		return err
	}
	if len(files) == 0 {
		return fmt.Errorf("%s has no markdown files", filename)
	}
	nb.isDir = isDir
	nb.Dir = filepath.Dir(files[0])
	nb.setPages(files, sel)
	var errs []error
	for _, pg := range nb.Pages {
		errs = append(errs, pg.open(string(pg.Filename)))
	}
	if err := errors.Join(errs...); err != nil {
		return err
	}
	if order, err := orderPages(nb.Pages); err == nil && !slices.Equal(order, nb.Pages) {
		ofiles := make([]string, len(order))
		for i, pg := range order {
			ofiles[i] = string(pg.Filename)
		}
		nb.setPages(ofiles, sel) // the tabs in the order that the pages run
		for _, pg := range nb.Pages {
			errs = append(errs, pg.open(string(pg.Filename)))
		}
		if err := errors.Join(errs...); err != nil {
			return err
		}
	}
	return nb.RunAll()
}

// notebookFiles returns the markdown files of the notebook of the given
// directory or markdown file (see [Notebook.Open]), the file to select, and
// whether it is the notebook of the directory.
func notebookFiles(path string) (files []string, sel string, isDir bool, err error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, "", false, err
	}
	dir := path
	if !st.IsDir() {
		dir = filepath.Dir(path)
		if !isNotebookDir(dir) {
			return []string{path}, path, false, nil
		}
		sel = path
	}
	md, err := filepath.Glob(filepath.Join(dir, "*.md"))
	if err != nil {
		return nil, "", false, err
	}
	slices.Sort(md)
	if sel != "" { // as found by the glob, for the selection
		sel = filepath.Join(dir, filepath.Base(sel))
	}
	return md, sel, true, nil
}

// isNotebookDir returns whether the given directory is that of a notebook:
// it has a data directory (see [SaveData]), or a markdown file with After
// or Requires in its front matter (see [Meta]).
func isNotebookDir(dir string) bool {
	if st, err := os.Stat(filepath.Join(dir, DataDirName)); err == nil && st.IsDir() {
		return true
	}
	md, _ := filepath.Glob(filepath.Join(dir, "*.md"))
	for _, f := range md {
		b, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if m, err := ParseMeta(string(b)); err == nil && (len(m.After) > 0 || len(m.Requires) > 0) {
			return true
		}
	}
	return false
}

// Save saves all of the pages of the notebook to their files, as markdown.
func (nb *Notebook) Save() error { //types:add
	var errs []error
	for _, pg := range nb.Pages {
		errs = append(errs, pg.Save())
	}
	return errors.Join(errs...)
}

// SaveAs saves the page of the selected tab to the given markdown file,
// which becomes its file.
func (nb *Notebook) SaveAs(filename core.Filename) error { //types:add
	pg := nb.CurrentPage()
	if pg == nil {
		return errors.New("the notebook has no pages")
	}
	fn := string(filename)
	if filepath.Ext(fn) == "" {
		fn += ".md"
	}
	pg.Filename = core.Filename(fn)
	if len(nb.Pages) == 1 {
		nb.Dir = filepath.Dir(fn)
	}
	return pg.Save()
}

// AddFile adds a new markdown file with the given name to the notebook,
// in its directory, as a new page after the others, which is saved with
// the notebook (see [Notebook.Save]). The notebook is then that of its
// directory.
func (nb *Notebook) AddFile(name string) error { //types:add
	if name == "" {
		return errors.New("notebook.AddFile: no name")
	}
	if filepath.Ext(name) == "" {
		name += ".md"
	}
	dir := nb.Dir
	if dir == "" {
		dir, _ = os.Getwd()
	}
	fn := filepath.Join(dir, filepath.Base(name))
	files := make([]string, 0, len(nb.Pages)+1)
	cells := make([][]*Cell, 0, len(nb.Pages)+1)
	for _, pg := range nb.Pages {
		pg.syncSources()
		files = append(files, string(pg.Filename))
		cells = append(cells, pg.Cells)
	}
	files = append(files, fn)
	cells = append(cells, []*Cell{{Kind: Markdown, Source: "# " + pageName(fn)}, {Kind: Goal}})
	nb.Dir = dir
	nb.isDir = true
	nb.setPages(files, fn)
	for i, pg := range nb.Pages {
		pg.SetCells(cells[i])
	}
	return nil
}

// AddMarkdown adds a new markdown cell after the cell last edited, in the
// page of the selected tab.
func (nb *Notebook) AddMarkdown() { //types:add
	if pg := nb.CurrentPage(); pg != nil {
		pg.AddCell(Markdown)
	}
}

// AddGoal adds a new Goal cell after the cell last edited, in the page of
// the selected tab.
func (nb *Notebook) AddGoal() { //types:add
	if pg := nb.CurrentPage(); pg != nil {
		pg.AddCell(Goal)
	}
}

// Markdown returns the markdown of the whole notebook, as a content page:
// those of its pages, in the order that they run, with the front matter of
// the first one only.
func (nb *Notebook) Markdown() string {
	return nb.markdown(nil)
}

// markdown returns the markdown of the pages, as [Notebook.Markdown]. If
// in is not nil, the pages that do not run in it (see [Page.skipReason])
// have why at their top, and their Goal code is shown as Go code, which
// does not run, as for the output of the notebook (see [Output]).
func (nb *Notebook) markdown(in mvmcore.Interpreter) string {
	order, err := orderPages(nb.Pages)
	if err != nil {
		order = nb.Pages
	}
	var sb strings.Builder
	for i, pg := range order {
		md := pg.Markdown()
		if i > 0 {
			sb.WriteString("\n")
			md = stripFrontMatter(md)
		}
		if in != nil {
			if why := pg.skipReason(in); why != "" {
				md = skippedMarkdown(md, why)
			}
		}
		sb.WriteString(md)
	}
	return sb.String()
}

// skippedMarkdown returns the given markdown of a page that does not run,
// for the given reason, with it at the top (after any front matter), and
// its Goal code blocks shown as Go code, which does not run.
func skippedMarkdown(md, why string) string {
	fm := ""
	if f := frontMatter(md); f != "" {
		fm = "+++\n" + f + "\n+++\n\n"
		md = stripFrontMatter(md)
	}
	md = strings.ReplaceAll(md, "```Goal", "```go")
	md = strings.ReplaceAll(md, "```goal", "```go")
	return fm + "> " + why + "\n\n" + md
}

// MakeToolbar makes the toolbar of the notebook.
func (nb *Notebook) MakeToolbar(p *tree.Plan) {
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.Open).SetIcon(icons.Open)
		w.Args[0].SetValue(core.Filename(nb.Dir))
		w.SetTooltip("Open the notebook of a directory or markdown file")
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.Save).SetIcon(icons.Save).SetShortcut("Command+S")
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.SaveAs).SetIcon(icons.SaveAs)
		if pg := nb.CurrentPage(); pg != nil {
			w.Args[0].SetValue(pg.Filename)
		}
		w.Args[0].SetTag(`extension:".md"`)
	})
	tree.Add(p, func(w *core.Separator) {})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.RunAll).SetIcon(icons.PlayArrow)
	})
	tree.Add(p, func(w *core.Separator) {})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.AddMarkdown).SetText("Markdown").SetIcon(icons.Add)
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.AddGoal).SetText("Goal").SetIcon(icons.Add)
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.AddFile).SetText("File").SetIcon(icons.NoteAdd)
	})
	tree.Add(p, func(w *core.Separator) {})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.ShowOutput).SetText("Output").SetIcon(icons.Article)
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(nb.PDF).SetIcon(icons.PictureAsPdf)
	})
}

// ShowOutput shows the output of the notebook: in another tab of its lab
// tabs, if it is in lab tabs, and otherwise in a new window.
func (nb *Notebook) ShowOutput() *Output { //types:add
	if ts := nb.labTabs(); ts != nil {
		op := lab.NewTab(ts, "Output: "+nb.name(), func(tab *core.Frame) *Output {
			tb := core.NewToolbar(tab)
			op := NewOutput(tab).SetNotebook(nb)
			tb.Maker(op.MakeToolbar)
			return op
		})
		if op != nil {
			nb.output = op
			ts.SelectTabByName(translate.Sprintf("Output: %s", nb.name()))
			ts.Update() // makes the content of a new output
			op.Refresh()
		}
		return op
	}
	if nb.output != nil && nb.output.Scene != nil && nb.output.Scene.Stage != nil {
		nb.output.Refresh()
		return nb.output
	}
	b := core.NewBody(translate.Sprintf("Output: %s", nb.name()))
	op := NewOutput(b).SetNotebook(nb)
	b.AddTopBar(func(bar *core.Frame) {
		core.NewToolbar(bar).Maker(op.MakeToolbar)
	})
	nb.output = op
	b.RunWindow()
	return op
}

// PDF saves the output of the notebook as a PDF, in its directory, and
// opens it.
func (nb *Notebook) PDF() error { //types:add
	return nb.ShowOutput().PDF()
}

// dataChanged updates the data tree of the lab browser that the notebook
// is in, if any, after a cell runs, which can make data in tensorfs.
func (nb *Notebook) dataChanged() {
	br := lab.LabBrowser
	if nb.tabber == nil || br == nil || br.Files == nil || br.Tabs == nil {
		return
	}
	if br.Tabs.AsLab() == nb.tabber.AsLab() { // the notebook is in its tabs
		runInWindowOf(br.Tabs.AsLab(), nb, br.UpdateFiles)
	}
}
