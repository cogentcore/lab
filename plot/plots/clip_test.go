// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package plots

import (
	"image"
	"testing"

	"cogentcore.org/core/math32"
	"cogentcore.org/core/paint"
	"cogentcore.org/core/paint/render"
	"cogentcore.org/core/styles/sides"
	"cogentcore.org/lab/plot"
)

// TestClipped tests that a plot drawn within clip bounds that are smaller
// than its box, as when it is scrolled partly out of view, is laid out in
// its whole box, and that all of it, including the thumbnails of its
// legend, is clipped to those bounds.
func TestClipped(t *testing.T) {
	plt := plot.New()
	plt.Title.Text = "Test Clipped"
	ln := NewLine(plt, sinCosWrapData())
	ln.Style.Point.On = plot.On
	plt.Legend.Add("Sine", ln)
	plt.Legend.Add("Cos", ln)

	draw := func(clip image.Rectangle) *image.RGBA {
		sz := plt.PaintBox.Size()
		pc := paint.NewPainter(math32.FromPoint(sz))
		pc.PushContext(nil, render.NewBoundsRect(clip, sides.Floats{}))
		plt.Draw(pc)
		pc.PopContext()
		return paint.RenderToImage(pc).(*image.RGBA)
	}
	plt.RenderImage() // sets the PaintBox
	full := draw(plt.PaintBox)
	clip := plt.PaintBox
	clip.Min.Y = clip.Dy() / 2 // the legend is at the top
	clipped := draw(clip)
	for y := range full.Bounds().Dy() {
		for x := range full.Bounds().Dx() {
			p := image.Pt(x, y)
			got := clipped.RGBAAt(x, y)
			if !p.In(clip) {
				if got.A != 0 {
					t.Fatalf("drawn outside the clip at %v: %v", p, got)
				}
			} else if want := full.RGBAAt(x, y); got != want {
				t.Fatalf("different within the clip at %v: %v, not %v", p, got, want)
			}
		}
	}
}
