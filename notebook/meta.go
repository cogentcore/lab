// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package notebook

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"cogentcore.org/core/base/iox/tomlx"
)

// Meta is the metadata of a markdown file of a [Notebook], from the TOML
// front matter at its start, between +++ lines, as in the pages of content:
//
//	+++
//	Title = "Get the results of the jobs"
//	Requires = ["simmer"]
//	After = ["helpers.md"]
//	+++
//
// The front matter is part of the text of the first markdown cell of its
// [Page], where it is edited, and saved with it.
type Meta struct {

	// Title is the title of the file.
	Title string

	// Requires are the names (or import paths) of the packages of apps
	// that the code of the file needs, such as "simmer": the file runs
	// only if the interpreter has all of them. Otherwise, the data that it
	// makes are those saved in the notebook (see [SaveData]).
	Requires []string

	// After are the files of the notebook that run before this one, if
	// they are in it, by their names (with or without .md): the files run
	// in an order in which each one runs after those of its After, and
	// otherwise in the order of their names. A file that does not run,
	// because of its Requires, does not stop the files after it.
	After []string
}

// frontMatter returns the TOML front matter at the start of the given
// markdown, between +++ lines, if any.
func frontMatter(md string) string {
	md = strings.TrimLeft(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	if !strings.HasPrefix(md, "+++\n") {
		return ""
	}
	rest := md[4:]
	end := strings.Index(rest, "\n+++")
	if end < 0 {
		return ""
	}
	return rest[:end]
}

// ParseMeta returns the metadata of the given markdown, from its front
// matter (see [Meta]), which is empty if it has none.
func ParseMeta(md string) (Meta, error) {
	var m Meta
	fm := frontMatter(md)
	if fm == "" {
		return m, nil
	}
	err := tomlx.ReadBytes(&m, []byte(fm))
	return m, err
}

// stripFrontMatter returns the given markdown without its front matter.
func stripFrontMatter(md string) string {
	fm := frontMatter(md)
	if fm == "" {
		return md
	}
	md = strings.TrimLeft(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	return strings.TrimLeft(md[4+len(fm)+4:], "\n")
}

// pageName returns the name of a page for the After of [Meta]: the base
// name of its file, without .md.
func pageName(file string) string {
	return strings.TrimSuffix(filepath.Base(file), filepath.Ext(file))
}

// orderPages returns the given pages in the order that they run: each one
// after the pages of its After (see [Meta]), and otherwise in the order of
// their names. It returns an error naming the files of a cycle of After,
// in which case the pages cannot run, and an error for a page whose front
// matter cannot be parsed.
func orderPages(pages []*Page) ([]*Page, error) {
	byName := map[string]*Page{}
	sorted := slices.Clone(pages)
	slices.SortStableFunc(sorted, func(a, b *Page) int {
		return strings.Compare(pageName(string(a.Filename)), pageName(string(b.Filename)))
	})
	after := map[*Page][]*Page{}
	for _, pg := range sorted {
		byName[pageName(string(pg.Filename))] = pg
	}
	for _, pg := range sorted {
		m, err := pg.Meta()
		if err != nil {
			return pages, fmt.Errorf("%s: front matter: %w", filepath.Base(string(pg.Filename)), err)
		}
		for _, a := range m.After {
			if ap, ok := byName[pageName(a)]; ok && ap != pg {
				after[pg] = append(after[pg], ap)
			}
		}
	}
	const (
		unvisited = iota
		visiting
		done
	)
	state := map[*Page]int{}
	var order []*Page
	var stack []*Page
	var visit func(pg *Page) error
	visit = func(pg *Page) error {
		switch state[pg] {
		case done:
			return nil
		case visiting:
			i := slices.Index(stack, pg)
			var names []string
			for _, p := range append(stack[i:], pg) {
				names = append(names, filepath.Base(string(p.Filename)))
			}
			return fmt.Errorf("the After of the front matter of the files makes a cycle: %s", strings.Join(names, " → "))
		}
		state[pg] = visiting
		stack = append(stack, pg)
		for _, ap := range after[pg] {
			if err := visit(ap); err != nil {
				return err
			}
		}
		stack = stack[:len(stack)-1]
		state[pg] = done
		order = append(order, pg)
		return nil
	}
	for _, pg := range sorted {
		if err := visit(pg); err != nil {
			return pages, err
		}
	}
	return order, nil
}
