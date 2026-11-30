// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package plots

import (
	"image"
	"path/filepath"
	"testing"

	"cogentcore.org/core/base/iox/imagex"
	"cogentcore.org/core/colors"
	"cogentcore.org/core/colors/colormap"
	"cogentcore.org/lab/plot"
	"cogentcore.org/lab/tensor"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestPaletteLegend tests that the error bars of a line take its color
// from the palette, a reference line takes none, and the next line takes
// the next color, and that the legend has an entry for each AddLegend,
// with the elements of the same text in one entry, after those added with
// Legend.Add, which are kept when the plot is styled again.
func TestPaletteLegend(t *testing.T) {
	plt := plot.New()
	x := tensor.NewFloat64FromValues(1, 2, 3)
	y := tensor.NewFloat64FromValues(1, 3, 2)
	a := NewPointLine(plt, plot.Data{plot.X: x, plot.Y: y}).AddLegend("a")
	ea := NewYErrorBars(plt, plot.Data{plot.X: x, plot.Y: y, plot.High: y})
	NewHLine(plt, 2)
	b := NewLine(plt, plot.Data{plot.X: x, plot.Y: x}).AddLegend("b")
	b2 := NewScatter(plt, plot.Data{plot.X: x, plot.Y: x}).AddLegend("b")
	ref := NewLine(plt, plot.Data{plot.X: x, plot.Y: y}).Styler(func(s *plot.Style) {
		s.Line.Color = plot.Gray
		s.Line.Dashes = plot.Dashed
	})
	plt.Legend.Add("ref", ref)
	c := NewLine(plt, plot.Data{plot.X: x, plot.Y: y}).AddLegend("c")
	plt.SetTitle("Palette").SetXLabel("X").SetYLabel("Y")

	for range 2 { // styled again, as when the plot is drawn again
		img := plt.RenderImage()
		assert.NotNil(t, img)
		assert.Equal(t, plot.Blue, a.Style.Line.Color)
		assert.Equal(t, plot.Blue, a.Style.Point.Fill)
		assert.Equal(t, plot.Blue, ea.Style.Line.Color, "the error bars of the line")
		assert.Equal(t, plot.Orange, b.Style.Line.Color, "not counting the reference line")
		assert.Equal(t, plot.Green, b2.Style.Point.Color)
		assert.Equal(t, plot.Red, c.Style.Line.Color, "not counting the gray line")
		require.Len(t, plt.Legend.Entries, 4)
		assert.Equal(t, "ref", plt.Legend.Entries[0].Text)
		assert.Equal(t, "a", plt.Legend.Entries[1].Text)
		assert.Equal(t, "b", plt.Legend.Entries[2].Text)
		assert.Len(t, plt.Legend.Entries[2].Thumbs, 2, "both of the elements of b")
	}
	assert.Equal(t, "Palette", plt.Style.Title)
	assert.Equal(t, "X", plt.Style.XAxis.Label)
	assert.Equal(t, "Y", plt.Style.YAxisLabel)

	// saved at a given size, or the default size when it has none
	fn := filepath.Join(t.TempDir(), "plot.png")
	plt.SetSize(image.Point{})
	require.NoError(t, plt.SaveImage(fn, 300, 200))
	img, _, err := imagex.Open(fn)
	require.NoError(t, err)
	assert.Equal(t, image.Point{300, 200}, img.Bounds().Size())
	assert.Equal(t, image.Point{}, plt.PaintBox.Size(), "its size is restored")
	require.NoError(t, plt.SaveImage(fn))
	img, _, err = imagex.Open(fn)
	require.NoError(t, err)
	assert.Equal(t, plot.DefaultSize, img.Bounds().Size())
	imagex.Assert(t, plt.RenderImage(), "palette-legend")
}

// TestPaletteBand tests that an error band (with Center values) takes the
// color of the line before it, and a band of edges takes the next color.
func TestPaletteBand(t *testing.T) {
	plt := plot.New()
	x := tensor.NewFloat64FromValues(1, 2, 3)
	y := tensor.NewFloat64FromValues(1, 3, 2)
	se := tensor.NewFloat64FromValues(0.2, 0.3, 0.2)
	a := NewLine(plt, plot.Data{plot.X: x, plot.Y: y}).AddLegend("a")
	ba := NewBand(plt, plot.Data{plot.X: x, plot.Y: y, plot.High: se})
	b := NewLine(plt, plot.Data{plot.X: x, plot.Y: x}).AddLegend("b")
	bb := NewBand(plt, plot.Data{plot.X: x, plot.Y: x, plot.High: se})
	area := NewBand(plt, plot.Data{plot.X: x, plot.High: y})
	plt.RenderImage()
	assert.Equal(t, plot.Blue, a.Style.Line.Color)
	assert.Equal(t, plot.Blue, ba.Style.Line.Color, "the error band of a")
	assert.Equal(t, plot.Orange, b.Style.Line.Color)
	assert.Equal(t, plot.Orange, bb.Style.Line.Color, "the error band of b")
	assert.Equal(t, plot.Green, area.Style.Line.Color, "a band of edges")
	assert.Len(t, plt.Legend.Entries, 2)
}

// TestLegendInPlot tests that a legend with an offset larger than the
// plot is kept within it.
func TestLegendInPlot(t *testing.T) {
	plt := plot.New()
	x := tensor.NewFloat64FromValues(1, 2, 3)
	NewLine(plt, plot.Data{plot.X: x, plot.Y: x}).AddLegend("a line")
	plt.SetLegendLeft(true)
	plt.Style.Legend.Position.YOffs.Dp(5000)
	plt.SetSize(image.Point{300, 200})
	imagex.Assert(t, plt.RenderImage(), "legend-in-plot")
}

// TestLegendPercent tests that legend offsets in percent units are of the
// size of the plot (without its title), at different sizes.
func TestLegendPercent(t *testing.T) {
	plt := plot.New()
	x := tensor.NewFloat64FromValues(1, 2, 3)
	NewLine(plt, plot.Data{plot.X: x, plot.Y: x}).AddLegend("a line")
	plt.SetLegendLeft(true)
	plt.Style.Legend.Position.YOffs.Ph(50)
	plt.Style.Legend.Position.XOffs.Pw(10)
	for _, sz := range []image.Point{{300, 200}, {900, 600}} {
		plt.SetSize(sz)
		plt.RenderImage()
		// of the box of the legend, which is the plot without its title
		ptb := plt.PaintBox
		yo, xo := plt.Legend.Style.Position.YOffs.Dots, plt.Legend.Style.Position.XOffs.Dots
		assert.Greater(t, yo, 0.35*float32(ptb.Dy()))
		assert.LessOrEqual(t, yo, 0.5*float32(ptb.Dy()))
		assert.Greater(t, xo, 0.07*float32(ptb.Dx()))
		assert.LessOrEqual(t, xo, 0.1*float32(ptb.Dx()))
	}
}

// TestSaveScale tests that SaveScale scales a plot that is saved, and
// not one that is rendered after.
func TestSaveScale(t *testing.T) {
	plt := plot.New()
	x := tensor.NewFloat64FromValues(1, 2, 3)
	NewLine(plt, plot.Data{plot.X: x, plot.Y: x}).AddLegend("a line")
	plt.SetSize(image.Point{600, 400})
	thumb := func() float32 { return plt.Legend.Style.ThumbnailWidth.Dots }
	plt.RenderImage()
	base := thumb()
	defer func() { plot.SaveScale = 1 }()
	plot.SaveScale = 2
	fn := filepath.Join(t.TempDir(), "plot.png")
	require.NoError(t, plt.SaveImage(fn))
	assert.InDelta(t, 2*base, thumb(), 0.5, "saved at scale 2")
	plt.RenderImage()
	assert.InDelta(t, base, thumb(), 0.5, "rendered at scale 1 after")

	// a plot's own SaveScale overrides the global one
	plt.Plotters[0].Stylers().Add(func(s *plot.Style) { s.Plot.SaveScale = 3 })
	require.NoError(t, plt.SaveImage(fn))
	assert.InDelta(t, 3*base, thumb(), 0.5, "saved at its own scale 3")
}

// TestPalettes tests the palettes by name, the default palette, and a
// plot with its own palette.
func TestPalettes(t *testing.T) {
	names := plot.PaletteNames()
	assert.Contains(t, names, "Viridis", "a color map")
	assert.NotContains(t, names, "DarkLight", "no map that goes to white")
	assert.Equal(t, []string{"spaced", "tab10"}, names[len(names)-2:])
	assert.Equal(t, plot.Tab10Color(11, 0), plot.Palette("").Color(11, 0), "the default palette")
	assert.Equal(t, plot.Tab10Color(1, 0), plot.Palette("nonesuch").Color(1, 0))
	assert.Equal(t, plot.SpacedColor(12, 0), plot.Spaced.Color(12, 0))

	plot.Palettes["gray"] = func(idx, n int) image.Image { return plot.Gray }
	defer delete(plot.Palettes, "gray")
	assert.Equal(t, plot.Gray, plot.Palette("gray").Color(3, 0), "an added palette")

	plt := plot.New()
	x := tensor.NewFloat64FromValues(1, 2, 3)
	a := NewLine(plt, plot.Data{plot.X: x, plot.Y: x})
	b := NewLine(plt, plot.Data{plot.X: x, plot.Y: x})
	b.Styler(func(s *plot.Style) { s.Plot.Palette = plot.Spaced })
	plt.SetSize(image.Point{200, 100})
	plt.RenderImage()
	assert.Equal(t, plot.SpacedColor(0, 0), a.Style.Line.Color)
	assert.Equal(t, plot.SpacedColor(1, 0), b.Style.Line.Color)
}

// TestMapPalette tests that the colors of a color map palette are spread
// evenly over the map, for the number of elements that take them.
func TestMapPalette(t *testing.T) {
	vir := colormap.AvailableMaps["Viridis"]
	pal := plot.Palette("Viridis")
	assert.Equal(t, colors.Uniform(vir.Map(0)), pal.Color(0, 1), "one element")
	assert.Equal(t, colors.Uniform(vir.Map(1)), pal.Color(4, 5), "the last at the end")
	assert.Equal(t, colors.Uniform(vir.Map(0.25)), pal.Color(1, 5))

	plt := plot.New()
	x := tensor.NewFloat64FromValues(1, 2, 3)
	var lines []*XY
	for range 3 {
		lines = append(lines, NewLine(plt, plot.Data{plot.X: x, plot.Y: x}))
	}
	// a reference line takes no color, so there are 3 colors
	NewLine(plt, plot.Data{plot.X: x, plot.Y: x}).Styler(func(s *plot.Style) { s.Line.Color = plot.Gray })
	lines[0].Styler(func(s *plot.Style) { s.Plot.Palette = "Viridis" })
	plt.SetSize(image.Point{200, 100})
	plt.RenderImage()
	for i, v := range []float32{0, 0.5, 1} {
		assert.Equal(t, colors.Uniform(vir.Map(v)), lines[i].Style.Line.Color)
	}
}
