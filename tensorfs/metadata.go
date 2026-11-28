// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package tensorfs

import (
	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/base/metadata"
	"cogentcore.org/lab/tensor"
)

// This file provides standardized metadata options for frequent
// use cases, using codified key names to eliminate typos.

// SetMetaItems sets given metadata for Value items in given directory
// with given names.  Returns error for any items not found.
func (d *Node) SetMetaItems(key string, value any, names ...string) error {
	tsrs, err := d.Values(names...)
	for _, tsr := range tsrs {
		tsr.Metadata().Set(key, value)
	}
	return err
}

// CalcAll calls function set by [Node.SetCalcFunc] for all items
// in this directory and all of its subdirectories.
// Calls Calc on items from ValuesFunc(nil)
func (d *Node) CalcAll() error {
	var errs []error
	items := d.ValuesFunc(nil)
	for _, it := range items {
		err := tensor.Calc(it)
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// Metadata returns the metadata of the node: that of its tensor for a value
// node, and its own for a directory node, so that directories can have
// metadata too, such as [Node.SetPersist].
func (nd *Node) Metadata() *metadata.Data {
	if nd.Tensor != nil {
		return nd.Tensor.Metadata()
	}
	return &nd.meta
}

// PersistKey is the metadata key of the flag for the nodes that are saved
// in permanent storage (see [Node.SetPersist]).
const PersistKey = "Persist"

// SetPersist sets whether the node, a value or a directory, is saved in
// permanent storage, as by [Node.SaveDir]: a directory with the flag is
// saved with everything in it (see [Node.IsPersistent]).
func (nd *Node) SetPersist(on bool) {
	nd.Metadata().Set(PersistKey, on)
}

// IsPersistent returns whether the node is saved in permanent storage, as
// by [Node.SaveDir]: whether it, or any directory that it is in, has the
// persist flag set (see [Node.SetPersist]).
func (nd *Node) IsPersistent() bool {
	for n := nd; n != nil; n = n.Parent {
		if p, err := metadata.GetFromData[bool](*n.Metadata(), PersistKey); err == nil && p {
			return true
		}
	}
	return false
}

// hasPersistent returns whether the node is persistent or has any
// persistent node in it (for a directory).
func (nd *Node) hasPersistent() bool {
	if nd.IsPersistent() {
		return true
	}
	if !nd.IsDir() {
		return false
	}
	for _, it := range nd.nodes.Values {
		if it.hasPersistent() {
			return true
		}
	}
	return false
}
