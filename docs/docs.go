// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package main

import (
	"embed"

	"cogentcore.org/core/content"
	"cogentcore.org/core/core"
	"cogentcore.org/core/htmlcore"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/text/csl"
	_ "cogentcore.org/core/text/tex" // include this to get math
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/physics/examples/balls"
	"cogentcore.org/lab/physics/examples/collide"
	"cogentcore.org/lab/physics/examples/virtroom"
)

// NOTE: you must make a symbolic link to the zotero CCNLab CSL file as ccnlab.json
// in this directory, to generate references and have the generated reference links
// use the official APA style. https://www.zotero.org/groups/340666/ccnlab
// Must configure using BetterBibTeX for zotero: https://retorque.re/zotero-better-bibtex/

//go:generate mdcite -vv -refs ./ccnlab.json -d ./content

//go:embed content citedrefs.json
var econtent embed.FS

//go:embed icon.svg
var icon string

func main() {
	b, _ := newDocs()
	b.RunMainWindow()
}

// newDocs returns the body and the content of the docs.
func newDocs() (*core.Body, *content.Content) {
	core.AppIcon = icon
	b := core.NewBody("Cogent Lab")
	ct := content.NewContent(b).SetContent(econtent)
	ctx := ct.Context
	content.OfflineURL = "https://cogentcore.org/lab"
	refs, err := csl.OpenFS(econtent, "citedrefs.json")
	if err == nil {
		ct.References = csl.NewKeyList(refs)
	}
	ctx.AddWikilinkHandler(htmlcore.GoDocWikilink("doc", "cogentcore.org/lab"))
	b.AddTopBar(func(bar *core.Frame) {
		tb := core.NewToolbar(bar)
		tb.Maker(ct.MakeToolbar)
		tb.Maker(func(p *tree.Plan) {
			tree.Add(p, func(w *core.Button) {
				ctx.LinkButton(w, "https://github.com/cogentcore/lab")
				w.SetText("GitHub").SetIcon(icons.GitHub)
			})
			tree.Add(p, func(w *core.Button) {
				ctx.LinkButton(w, "https://youtube.com/@CogentCore")
				w.SetText("Videos").SetIcon(icons.VideoLibrary)
			})
			tree.Add(p, func(w *core.Button) {
				ctx.LinkButton(w, "https://cogentcore.org")
				w.SetText("CogentCore.org").SetIcon(icons.CogentCore)
			})
		})
	})

	ctx.AddElementHandler("physics-balls", func(ctx *htmlcore.Context) bool {
		balls.Config(ctx.BlockParent())
		return true
	})

	ctx.AddElementHandler("physics-collide", func(ctx *htmlcore.Context) bool {
		collide.Config(ctx.BlockParent())
		return true
	})

	ctx.AddElementHandler("physics-virtroom", func(ctx *htmlcore.Context) bool {
		ev := &virtroom.Env{}
		ev.Defaults()
		ev.ConfigGUI(ctx.BlockParent())
		return true
	})

	return b, ct
}
