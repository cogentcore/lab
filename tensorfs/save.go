// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tensorfs

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"cogentcore.org/core/base/fsx"
	"cogentcore.org/lab/table"
	"cogentcore.org/lab/tensor"
)

// The data directory format of [Node.SaveDir] and [Node.LoadDir] is a
// directory of plain files that mirrors the structure of the tensorfs
// directories: each tensorfs directory is a directory of files, and its
// values are in tab-separated values (.tsv) tables, with a column for each
// value, as a [table.Table] saves them (with the type and cell shape of each
// column in its header). The values with the same number of rows (outer
// dimension) are in one table: values.tsv if all of the values of the
// directory have the same number of rows, and otherwise values_<rows>.tsv
// for each number of rows. The files can be read and compared as text, and
// a directory can be archived and shared as a .tar.gz file.

// SaveDir saves the values of this directory and its subdirectories into
// the data directory at the given filesystem path (see the format above),
// which it replaces: it is written to a new directory that then takes its
// place, so that it has no files of values that are no longer saved.
// The values saved are those for which include returns true, or those
// that are persistent ([Node.IsPersistent]) if include is nil. Directories
// with no values saved are not written.
func (dir *Node) SaveDir(path string, include func(nd *Node) bool) error {
	if err := dir.mustDir("SaveDir", path); err != nil {
		return err
	}
	if include == nil {
		include = (*Node).IsPersistent
	}
	path = filepath.Clean(path)
	tmp := path + ".saving"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(tmp, 0750); err != nil {
		return err
	}
	if _, err := dir.saveDir(tmp, include); err != nil {
		os.RemoveAll(tmp)
		return err
	}
	if err := os.RemoveAll(path); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// saveDir saves the values of this directory to the given filesystem
// directory, which exists, and those of its subdirectories to directories
// in it, returning whether it saved any.
func (dir *Node) saveDir(path string, include func(nd *Node) bool) (bool, error) {
	var errs []error
	saved := false
	var rows []int              // numbers of rows, in order
	groups := map[int][]*Node{} // values by number of rows
	for _, it := range dir.nodes.Values {
		if it.IsDir() {
			sub := filepath.Join(path, it.name)
			if err := os.MkdirAll(sub, 0750); err != nil {
				errs = append(errs, err)
				continue
			}
			ok, err := it.saveDir(sub, include)
			if err != nil {
				errs = append(errs, err)
			}
			if ok {
				saved = true
			} else {
				os.Remove(sub)
			}
			continue
		}
		if it.Tensor == nil || !include(it) {
			continue
		}
		nr := 1
		if it.Tensor.NumDims() > 0 {
			nr = it.Tensor.DimSize(0)
		}
		if _, ok := groups[nr]; !ok {
			rows = append(rows, nr)
		}
		groups[nr] = append(groups[nr], it)
	}
	for _, nr := range rows {
		dt := table.New()
		dt.SetNumRows(nr)
		for _, it := range groups[nr] {
			vals := it.Tensor.AsValues()
			if vals.NumDims() == 0 {
				vals = tensor.Reshape(vals, 1).AsValues()
			}
			if err := dt.AddColumn(it.name, vals); err != nil {
				errs = append(errs, fmt.Errorf("%s: %w", it.Path(), err))
			}
		}
		fname := "values.tsv"
		if len(rows) > 1 {
			fname = fmt.Sprintf("values_%d.tsv", nr)
		}
		if err := dt.SaveCSV(fsx.Filename(filepath.Join(path, fname)), tensor.Tab, table.Headers); err != nil {
			errs = append(errs, err)
			continue
		}
		saved = true
	}
	return saved, errors.Join(errs...)
}

// LoadDir loads the values of the data directory at the given filesystem
// path, as saved by [Node.SaveDir], into this directory and its
// subdirectories, making the directories as needed, and replacing any
// values of the same names. The values loaded are marked as persistent
// ([Node.SetPersist]), so that they are saved again by SaveDir.
func (dir *Node) LoadDir(path string) error {
	if err := dir.mustDir("LoadDir", path); err != nil {
		return err
	}
	ents, err := os.ReadDir(path)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range ents {
		name := e.Name()
		fpath := filepath.Join(path, name)
		if e.IsDir() {
			if err := dir.Dir(name).LoadDir(fpath); err != nil {
				errs = append(errs, err)
			}
			continue
		}
		if !strings.HasSuffix(name, ".tsv") {
			continue
		}
		dt := table.New()
		if err := dt.OpenCSV(fsx.Filename(fpath), tensor.Tab); err != nil {
			errs = append(errs, err)
			continue
		}
		DirFromTable(dir, dt)
		for _, cname := range dt.Columns.Keys {
			if nd := dir.Node(cname); nd != nil {
				nd.SetPersist(true)
			}
		}
	}
	return errors.Join(errs...)
}
