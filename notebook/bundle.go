// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"cogentcore.org/core/core"
	"cogentcore.org/core/mvmcore"
	"cogentcore.org/lab/mvmlab"
	"cogentcore.org/lab/tensorfs"
)

// The notebook of a directory (see [Notebook.Open]) has all of its markdown
// files, its data, and anything else that it makes, such as the images of
// its plots, so that it is self-contained: it can be run anywhere, and
// shared as is or as a .tar.gz file of it (see [Export]). A file that gets
// the results of simulations from simmer, which needs simmer (see the
// Requires of [Meta]), does not run where simmer is not available, and the
// files after it run on the data that it saved.
//
// The data directory of the notebook directory has the data that it saved
// (see [SaveData]), which are the persistent values of tensorfs (see
// tensorfs.Node.SetPersist, and persist in Goal math mode), in the format
// of tensorfs.Node.SaveDir. They are loaded before the notebook runs (see
// [Notebook.RunAll]).

// DataDirName is the name of the directory of the saved data of the
// notebook of a directory.
const DataDirName = "data"

// loadData loads the saved data of the notebook, if it is that of a
// directory with a data directory, into its data directory in tensorfs.
func (nb *Notebook) loadData() {
	if !nb.isDir {
		return
	}
	dd := filepath.Join(nb.Dir, DataDirName)
	if _, err := os.Stat(dd); err != nil {
		return
	}
	if err := nb.DataDir().LoadDir(dd); err != nil {
		core.ErrorSnackbar(nb, err)
	}
}

// missingIn returns the given packages that the given interpreter does not
// have, if it can tell.
func missingIn(in mvmcore.Interpreter, pkgs []string) []string {
	hp, ok := in.(interface{ HasPackage(pkg string) bool })
	if !ok {
		return nil
	}
	var missing []string
	for _, p := range pkgs {
		if !hp.HasPackage(p) {
			missing = append(missing, p)
		}
	}
	return missing
}

// Dir returns the directory of the notebook whose code is running, such as
// to save the images of its plots in it, or the current directory if no
// notebook is running.
func Dir() string {
	if running == nil || running.Dir == "" {
		wd, _ := os.Getwd()
		return wd
	}
	dir, _ := filepath.Abs(running.Dir)
	return dir
}

// SaveData saves the persistent data of the notebook whose code is running
// (see tensorfs.Node.SetPersist) in the data directory of its directory
// (see [Dir]), replacing what was there, so that they are loaded the next
// time that it runs, anywhere, as the notebook of its directory. It is
// typically called at the end of the file that makes the data, as one that
// gets them from simmer.
func SaveData() error {
	if running == nil {
		return errors.New("notebook.SaveData: no notebook is running")
	}
	return running.DataDir().SaveDir(filepath.Join(Dir(), DataDirName), nil)
}

// Export exports the notebook whose code is running as a self-contained
// notebook directory, to the directory at the given path, or a .tar.gz file
// of it if the path ends with .tar.gz, with its data saved in its data
// directory (see [SaveData]). For the notebook of a directory, it has all
// of the files of the directory (see [Dir]), such as the images of its
// plots, and otherwise the file of the notebook. If the path is the
// directory of the notebook, it only saves the data.
func Export(path string) error {
	if running == nil {
		return errors.New("notebook.Export: no notebook is running")
	}
	src := Dir()
	if strings.HasSuffix(path, ".tar.gz") {
		tmp, err := os.MkdirTemp("", "notebook-export-")
		if err != nil {
			return err
		}
		defer os.RemoveAll(tmp)
		name := strings.TrimSuffix(filepath.Base(path), ".tar.gz")
		if err := exportDir(src, filepath.Join(tmp, name)); err != nil {
			return err
		}
		return tarGz(path, tmp, name)
	}
	return exportDir(src, path)
}

// exportDir exports the running notebook, in the directory src, to the
// directory dst (see [Export]).
func exportDir(src, dst string) error {
	dst, err := filepath.Abs(dst)
	if err != nil {
		return err
	}
	if dst == src {
		return SaveData()
	}
	if err := os.MkdirAll(dst, 0750); err != nil {
		return err
	}
	if !running.isDir { // only its files
		for _, pg := range running.Pages {
			if pg.Filename == "" {
				continue
			}
			if err := copyFile(filepath.Join(dst, filepath.Base(string(pg.Filename))), string(pg.Filename)); err != nil {
				return err
			}
		}
		return running.DataDir().SaveDir(filepath.Join(dst, DataDirName), nil)
	}
	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, p)
		if rel == "." {
			return nil
		}
		if d.IsDir() {
			if rel == DataDirName || strings.HasSuffix(rel, ".saving") || strings.HasPrefix(d.Name(), ".") {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0750)
		}
		if !d.Type().IsRegular() || strings.HasPrefix(d.Name(), ".") {
			return nil
		}
		return copyFile(filepath.Join(dst, rel), p)
	})
	if err != nil {
		return err
	}
	return running.DataDir().SaveDir(filepath.Join(dst, DataDirName), nil)
}

// copyFile copies the file src to dst.
func copyFile(dst, src string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// tarGz writes the directory name in the directory root to the .tar.gz
// file at the given path, with the paths of the files starting with name.
func tarGz(path, root, name string) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	err = filepath.WalkDir(filepath.Join(root, name), func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if d.IsDir() {
			hdr.Name += "/"
		}
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		in, err := os.Open(p)
		if err != nil {
			return err
		}
		defer in.Close()
		_, err = io.Copy(tw, in)
		return err
	})
	return errors.Join(err, tw.Close(), gz.Close(), f.Close())
}

// untarGz extracts the .tar.gz file at the given path into the directory
// dir, returning the name of its top directory.
func untarGz(path, dir string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return "", err
	}
	defer gz.Close()
	tr := tar.NewReader(gz)
	top := ""
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			return top, nil
		}
		if err != nil {
			return top, err
		}
		name := filepath.FromSlash(filepath.Clean(hdr.Name))
		if strings.HasPrefix(name, "..") || filepath.IsAbs(name) {
			return top, fmt.Errorf("%s: invalid path in the archive: %s", path, hdr.Name)
		}
		if top == "" {
			top = strings.Split(filepath.ToSlash(name), "/")[0]
		}
		p := filepath.Join(dir, name)
		if hdr.Typeflag == tar.TypeDir {
			if err := os.MkdirAll(p, 0750); err != nil {
				return top, err
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(p), 0750); err != nil {
			return top, err
		}
		out, err := os.Create(p)
		if err != nil {
			return top, err
		}
		_, err = io.Copy(out, tr)
		out.Close()
		if err != nil {
			return top, err
		}
	}
}

// Load loads the saved data of the notebook of the directory at the given
// path, or of a .tar.gz file of one (see [Export]), without running it,
// into the directory of tensorfs named for it, in its root
// (tensorfs.CurRoot), which it returns: for example, a notebook that
// compares the results of other notebooks can load their data, and use
// them as get("/name/...") in Goal math mode. See [Run] to run them.
func Load(path string) (*tensorfs.Node, error) {
	if strings.HasSuffix(path, ".tar.gz") {
		tmp, err := os.MkdirTemp("", "notebook-load-")
		if err != nil {
			return nil, err
		}
		defer os.RemoveAll(tmp)
		top, err := untarGz(path, tmp)
		if err != nil {
			return nil, err
		}
		path = filepath.Join(tmp, top)
	}
	path = filepath.Clean(path)
	dd := tensorfs.CurRoot.Dir(filepath.Base(path))
	return dd, dd.LoadDir(filepath.Join(path, DataDirName))
}

// Run runs the notebook of the given directory or markdown file (see
// [Notebook.Open]), in a tab of the lab tabs of the notebook whose code is
// running, if it is in some, and otherwise without a view, returning it.
// When it returns, the data of the notebook are in its data directory in
// tensorfs (see [Notebook.DataDir]), such as for a notebook that compares
// the results of other notebooks. See [Load] to only load its saved data.
func Run(path string) (*Notebook, error) {
	if running != nil && running.tabber != nil {
		nb := NewTab(running.labTabs(), notebookName(path), "")
		if nb == nil {
			return nil, fmt.Errorf("notebook.Run: cannot open %s", path)
		}
		return nb, nb.Open(core.Filename(path)) // (again, if the tab had it)
	}
	nb := NewNotebook(core.NewBody()) // not shown, but with a scene, as plots need
	return nb, nb.Open(core.Filename(path))
}

// notebookName returns the name of the notebook of the given directory or
// markdown file (see [Notebook.Open]), for its tab.
func notebookName(path string) string {
	files, _, isDir, err := notebookFiles(path)
	if err != nil || len(files) == 0 {
		return pageName(path)
	}
	if isDir {
		return filepath.Base(filepath.Dir(files[0]))
	}
	return pageName(files[0])
}

func init() {
	mvmlab.AddValues(map[string]map[string]reflect.Value{
		"cogentcore.org/lab/notebook": {
			"Dir":      reflect.ValueOf(Dir),
			"SaveData": reflect.ValueOf(SaveData),
			"Export":   reflect.ValueOf(Export),
			"Load":     reflect.ValueOf(Load),
			"Run":      reflect.ValueOf(Run),
		},
	})
}
