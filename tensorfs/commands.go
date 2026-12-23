// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tensorfs

import (
	"fmt"
	"io"
	"io/fs"
	"path"
	"path/filepath"
	"strings"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/lab/tensor"
)

var (
	// CurDir is the current working directory.
	CurDir *Node

	// CurRoot is the current root tensorfs system.
	// A default root tensorfs is created at startup.
	CurRoot *Node

	// ListOutput is where to send the output of List commands,
	// if non-nil (otherwise os.Stdout).
	ListOutput io.Writer

	// dirStack is the stack of directories of [Pushd], which [Popd]
	// returns to.
	dirStack []*Node
)

func init() {
	CurRoot, _ = NewDir("data")
	CurDir = CurRoot
}

// Record saves the given tensor to the current directory with the given
// name. Other values, as of a variable that Goal math mode defines as the
// result of a Go function, are saved as a tensor if they can be converted to
// one (see [tensor.TryToTensor]), and otherwise not.
func Record(val any, name string) {
	if val == nil {
		return
	}
	tsr, err := tensor.TryToTensor(val)
	if err != nil {
		return
	}
	if CurDir == nil {
		CurDir = CurRoot
	}
	SetTensor(CurDir, tsr, name)
}

// PathString returns the path given to the commands (Chdir, Get, ...) as
// a Go string (see [tensor.ToString]): a string, or the first value of a
// tensor, as a string tensor in Goal math mode, where a path can be
// computed as a tensor (as in get(dir + "/x")).
func PathString(p any) string {
	return tensor.ToString(p)
}

// PwdTensor returns the path of the current working directory from the
// root as a string tensor (see [Pwd]), for the pwd() function of Goal math
// mode.
func PwdTensor() tensor.Tensor {
	return tensor.NewStringScalar(Pwd())
}

// ExistsTensor returns whether a node exists at the given path (see
// [Exists]) as a bool tensor, for the exists() function of Goal math mode.
func ExistsTensor(p any) tensor.Tensor {
	return tensor.NewBoolFromValues(Exists(p))
}

// JoinPath joins the given path elements, which are strings or string
// tensors (see [PathString]), into one path with [filepath.Join], as a
// string tensor, for the join() function of Goal math mode. It is for
// both the paths of tensorfs and those of files.
func JoinPath(elems ...any) tensor.Tensor {
	strs := make([]string, len(elems))
	for i, e := range elems {
		strs[i] = PathString(e)
	}
	return tensor.NewStringScalar(filepath.Join(strs...))
}

// resolve returns the directory that the given path of the commands
// (Chdir, Mkdir, Get, Set, ...) starts from, and the rest of the path,
// relative to it: a path starting with / is from the root of the current
// directory (normally [CurRoot]), and leading .. elements go up to the
// parent directories, so that the rest is a valid relative path (or "."
// for the directory itself).
func resolve(name string) (*Node, string, error) {
	if CurDir == nil {
		CurDir = CurRoot
	}
	dir := CurDir
	name = path.Clean(name)
	if strings.HasPrefix(name, "/") {
		for dir.Parent != nil {
			dir = dir.Parent
		}
		name = strings.TrimLeft(name, "/")
	}
	for name == ".." || strings.HasPrefix(name, "../") {
		if dir.Parent == nil {
			return nil, "", &fs.PathError{Op: "resolve", Path: name, Err: errors.New("no parent directory above the root")}
		}
		dir = dir.Parent
		name = strings.TrimPrefix(strings.TrimPrefix(name, ".."), "/")
	}
	if name == "" {
		name = "."
	}
	return dir, name, nil
}

// dirAt returns the directory at the given path of the commands
// (see [resolve]).
func dirAt(name string) (*Node, error) {
	dir, rel, err := resolve(name)
	if err != nil {
		return nil, err
	}
	if rel == "." {
		return dir, nil
	}
	return dir.DirAtPath(rel)
}

// nodeAt returns the node at the given path of the commands
// (see [resolve]).
func nodeAt(name string) (*Node, error) {
	dir, rel, err := resolve(name)
	if err != nil {
		return nil, err
	}
	if rel == "." {
		return dir, nil
	}
	return dir.NodeAtPath(rel)
}

// Chdir changes the current working tensorfs directory to the named
// directory: a path relative to the current directory, which can start
// with .. elements to go up, or from the root if it starts with /.
// An empty name goes to the root ([CurRoot]). The path is a string or a
// string tensor (see [PathString]), as are those of the other commands.
func Chdir(dirPath any) error {
	dir := PathString(dirPath)
	if CurDir == nil {
		CurDir = CurRoot
	}
	if dir == "" {
		CurDir = CurRoot
		return nil
	}
	ndir, err := dirAt(dir)
	if err != nil {
		return err
	}
	CurDir = ndir
	return nil
}

// Pushd changes the current working tensorfs directory to the named
// directory, as [Chdir] does, after saving the current directory on a
// stack, which [Popd] returns to. It makes the directory if it does not
// exist (as [Mkdir] does), so that code can work in a directory of its
// own, as in a function: pushd name ... popd in Goal math mode.
func Pushd(dirPath any) error {
	dir := PathString(dirPath)
	if CurDir == nil {
		CurDir = CurRoot
	}
	cur := CurDir
	if dir != "" && Mkdir(dir) == nil {
		return &fs.PathError{Op: "Pushd", Path: dir, Err: errors.New("cannot make the directory")}
	}
	if err := Chdir(dir); err != nil {
		return err
	}
	dirStack = append(dirStack, cur)
	return nil
}

// Popd returns to the current working tensorfs directory before the
// last [Pushd].
func Popd() error {
	n := len(dirStack)
	if n == 0 {
		return errors.New("tensorfs Popd: the directory stack is empty")
	}
	CurDir = dirStack[n-1]
	dirStack = dirStack[:n-1]
	return nil
}

// Mkdir creates a new directory with the specified name (or path) in the
// current directory, with any directories in its path that do not exist,
// and returns it. It returns an existing directory of the same name
// without error. The path can start with .. elements or /, as for [Chdir].
func Mkdir(dirPath any) *Node {
	dir := PathString(dirPath)
	if CurDir == nil {
		CurDir = CurRoot
	}
	if dir == "" {
		err := &fs.PathError{Op: "Mkdir", Path: dir, Err: errors.New("path must not be empty")}
		errors.Log(err)
		return nil
	}
	nd, rel, err := resolve(dir)
	if errors.Log(err) != nil {
		return nil
	}
	if rel == "." {
		return nd
	}
	for _, el := range strings.Split(rel, "/") {
		if nd = nd.Dir(el); nd == nil {
			return nil
		}
	}
	return nd
}

// Pwd returns the path of the current working directory from the root,
// starting with /, as can be given to [Chdir] or [Pushd] from any
// directory, such as to return to it in a function.
func Pwd() string {
	if CurDir == nil {
		CurDir = CurRoot
	}
	var els []string
	for d := CurDir; d.Parent != nil; d = d.Parent {
		els = append([]string{d.name}, els...)
	}
	return "/" + strings.Join(els, "/")
}

// Persist marks the node (a value or a directory) at the given path,
// relative to the current directory (see [Chdir] for paths), or the current
// directory itself if the path is empty, as persistent, so that it is saved
// in permanent storage, with everything in it for a directory (see
// [Node.SetPersist] and [Node.SaveDir]).
func Persist(p any) error {
	nd, err := nodeAt(PathString(p))
	if err != nil {
		return err
	}
	nd.SetPersist(true)
	return nil
}

// Exists returns whether a node (a value or a directory) exists at the
// given path relative to the current directory (see [Chdir] for paths),
// which can be a string or a string tensor (see [PathString]).
func Exists(p any) bool {
	name := PathString(p)
	if name == "" {
		return false
	}
	_, err := nodeAt(name)
	return err == nil
}

// List lists files using arguments (options and path) from the current
// directory, which are strings or string tensors (see [PathString]).
func List(args ...any) error {
	opts := make([]string, len(args))
	for i, a := range args {
		opts[i] = PathString(a)
	}
	if CurDir == nil {
		CurDir = CurRoot
	}

	long := false
	recursive := false
	if len(opts) > 0 && len(opts[0]) > 0 && opts[0][0] == '-' {
		op := opts[0]
		if strings.Contains(op, "l") {
			long = true
		}
		if strings.Contains(op, "r") {
			recursive = true
		}
		opts = opts[1:]
	}
	dir := CurDir
	if len(opts) > 0 {
		nd, err := dirAt(opts[0])
		if err == nil {
			dir = nd
		}
	}
	ls := dir.List(ListDetail(long), ListDepth(recursive))
	if ListOutput != nil {
		fmt.Fprintln(ListOutput, ls)
	} else {
		fmt.Println(ls)
	}
	return nil
}

// Get returns the tensor value at given path relative to the
// current working directory (a string or a string tensor; see [Chdir]).
// This is the direct pointer to the node, so changes
// to it will change the node. Clone the tensor to make
// a new copy disconnected from the original.
func Get(p any) tensor.Tensor {
	name := PathString(p)
	if CurDir == nil {
		CurDir = CurRoot
	}
	if name == "" {
		err := &fs.PathError{Op: "Get", Path: name, Err: errors.New("name must not be empty")}
		errors.Log(err)
		return nil
	}
	nd, err := nodeAt(name)
	if errors.Log(err) != nil {
		return nil
	}
	if nd.IsDir() {
		err := &fs.PathError{Op: "Get", Path: name, Err: errors.New("node is a directory, not a data node")}
		errors.Log(err)
		return nil
	}
	return nd.Tensor
}

// Set sets tensor to given name or path relative to the
// current working directory (a string or a string tensor; see [Chdir]).
// If the node already exists, its previous tensor is updated to the
// given one; if it doesn't, then a new node is created.
func Set(p any, tsr tensor.Tensor) error {
	name := PathString(p)
	if CurDir == nil {
		CurDir = CurRoot
	}
	if name == "" {
		err := &fs.PathError{Op: "Set", Path: name, Err: errors.New("name must not be empty")}
		return errors.Log(err)
	}
	itm, err := nodeAt(name)
	if err == nil {
		if itm.IsDir() {
			err := &fs.PathError{Op: "Set", Path: name, Err: errors.New("existing node is a directory, not a data node")}
			return errors.Log(err)
		}
		itm.Tensor = tsr
		return nil
	}
	cd := CurDir
	dir, name := path.Split(name)
	if dir != "" {
		d, err := dirAt(dir)
		if err != nil {
			return errors.Log(err)
		}
		cd = d
	}
	SetTensor(cd, tsr, name)
	return nil
}

// SetCopy sets tensor to given name or path relative to the
// current working directory.
// Unlike [Set], this version saves a [tensor.Clone] of the tensor,
// so future changes to the tensor do not affect this value.
func SetCopy(p any, tsr tensor.Tensor) error {
	return Set(p, tensor.Clone(tsr))
}
