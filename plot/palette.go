// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package plot

import (
	"image"
	"image/color"
	"maps"
	"slices"

	"cogentcore.org/core/colors"
	"cogentcore.org/core/colors/colormap"
)

// Palette is the name of a palette of colors in [Palettes], which the
// elements of a plot take in turn, when their colors are not set: each
// line, bar, etc. takes the next one (see [PaletteUser]). It is set in
// [PlotStyle.Palette], where empty is the [DefaultPalette]. The color
// maps of [colormap.AvailableMaps] (other than those that go to white,
// which would not show on the background) are also palettes, by their
// names (e.g., "Viridis"), whose colors are spread evenly over the map.
type Palette string

const (
	// Tab10 is the standard "tab10" palette of matplotlib and many other
	// plotting systems, of 10 colors ([Tab10Colors]).
	Tab10 Palette = "tab10"

	// Spaced is a palette of colors spaced around the color wheel, in
	// lightness and saturation, without end ([colors.Spaced]), which is the
	// default of the plot editor, for plots of many columns.
	Spaced Palette = "spaced"
)

// DefaultPalette is the palette of the plots whose [PlotStyle.Palette]
// is empty.
var DefaultPalette = Tab10

// Palettes are the palettes that can be used for plots, by name, as
// functions that return the color of a given index, starting at 0, of
// the given number of elements that take colors from the palette, which
// a palette can use to spread its colors over them (as [MapPalette] does)
// or ignore (as [Tab10] and [Spaced] do). The index can be n or more,
// when n is not known. Other palettes can be added.
var Palettes = map[string]func(idx, n int) image.Image{
	string(Tab10):  Tab10Color,
	string(Spaced): SpacedColor,
}

// lightMaps are the color maps that go to white, which are not palettes.
var lightMaps = []string{"BlueWhiteRed", "DarkLight", "DarkLightDark", "LightDarkLight"}

func init() {
	for nm, cm := range colormap.AvailableMaps {
		if !slices.Contains(lightMaps, nm) {
			Palettes[nm] = MapPalette(cm)
		}
	}
}

// MapPalette returns a palette of the colors of the given color map,
// spread evenly over it: the color of index i of n is that of the map at
// i/(n-1), so that the first is at the start and the last at the end.
func MapPalette(cm *colormap.Map) func(idx, n int) image.Image {
	return func(idx, n int) image.Image {
		if n <= 1 {
			return colors.Uniform(cm.Map(0))
		}
		return colors.Uniform(cm.Map(float32(idx) / float32(n-1)))
	}
}

// PaletteNames returns the names of the [Palettes], sorted.
func PaletteNames() []string {
	return slices.Sorted(maps.Keys(Palettes))
}

// Color returns the color of the given index in the palette, of the
// given number of elements that take colors from it (see [Palettes]). The
// palette is the [DefaultPalette] if it is empty, and [Tab10] if it is
// not one of the [Palettes].
func (p Palette) Color(idx, n int) image.Image {
	if p == "" {
		p = DefaultPalette
	}
	if f, ok := Palettes[string(p)]; ok {
		return f(idx, n)
	}
	return Tab10Color(idx, n)
}

// Tab10Colors are the colors of the [Tab10] palette.
var Tab10Colors = []color.RGBA{
	{0x1f, 0x77, 0xb4, 0xff}, // blue
	{0xff, 0x7f, 0x0e, 0xff}, // orange
	{0x2c, 0xa0, 0x2c, 0xff}, // green
	{0xd6, 0x27, 0x28, 0xff}, // red
	{0x94, 0x67, 0xbd, 0xff}, // purple
	{0x8c, 0x56, 0x4b, 0xff}, // brown
	{0xe3, 0x77, 0xc2, 0xff}, // pink
	{0x7f, 0x7f, 0x7f, 0xff}, // gray
	{0xbc, 0xbd, 0x22, 0xff}, // olive
	{0x17, 0xbe, 0xcf, 0xff}, // cyan
}

// The colors of the [Tab10] palette, by name, for the colors of the
// elements of plots, as in s.Line.Color = plot.Gray.
var (
	Blue   = colors.Uniform(Tab10Colors[0])
	Orange = colors.Uniform(Tab10Colors[1])
	Green  = colors.Uniform(Tab10Colors[2])
	Red    = colors.Uniform(Tab10Colors[3])
	Purple = colors.Uniform(Tab10Colors[4])
	Brown  = colors.Uniform(Tab10Colors[5])
	Pink   = colors.Uniform(Tab10Colors[6])
	Gray   = colors.Uniform(Tab10Colors[7])
	Olive  = colors.Uniform(Tab10Colors[8])
	Cyan   = colors.Uniform(Tab10Colors[9])
)

// Tab10Color returns the color of the given index in the [Tab10] palette,
// wrapping around at its end, for any number of elements n.
func Tab10Color(idx, n int) image.Image {
	return colors.Uniform(Tab10Colors[idx%len(Tab10Colors)])
}

// SpacedColor returns the color of the given index in the [Spaced]
// palette ([colors.Spaced]), for any number of elements n.
func SpacedColor(idx, n int) image.Image {
	return colors.Uniform(colors.Spaced(idx))
}

// PaletteUses are the ways that the elements of a plot use the palette
// for their default colors (see [PaletteUser]).
type PaletteUses int32 //enums:enum

const (
	// PaletteNext is for an element that takes the next color of the
	// palette, such as a line or bars, which is the default.
	PaletteNext PaletteUses = iota

	// PaletteSame is for an element that takes the same color as the
	// element before it, which it goes with, such as the error bars or
	// the labels of a line.
	PaletteSame

	// PaletteNone is for an element that does not use the palette, such as
	// a reference line, so that the elements after it take the colors that
	// they would without it.
	PaletteNone
)

// PaletteUser is implemented by a [Plotter] that does not always take the
// next color of the palette (see [PaletteUses]), so that, for example, a
// line and its error bars have the same color, and the next line the next
// one. As in matplotlib, an element whose colors are set in its style,
// given here with its stylers applied, does not take the next color, so
// that a gray reference line does not change the colors of the lines
// after it.
type PaletteUser interface {
	PaletteUse(st *Style) PaletteUses
}

// paletteIndexes returns the indexes in the palette of the colors of the
// given plotters, with the given styles (see [PaletteUser]), and the number
// of colors that they take.
func paletteIndexes(plts []Plotter, styles []*Style) ([]int, int) {
	idxs := make([]int, len(plts))
	ci := -1
	for i, p := range plts {
		use := PaletteNext
		if pu, ok := p.(PaletteUser); ok {
			use = pu.PaletteUse(styles[i])
		}
		if styles[i].SameColor && use == PaletteNext {
			use = PaletteSame
		}
		switch use {
		case PaletteNext:
			ci++
			idxs[i] = ci
		default:
			idxs[i] = max(ci, 0)
		}
	}
	return idxs, ci + 1
}

// PaletteColor returns the color of the given index in the [PlotStyle.Palette],
// of the number of colors that the elements of the plot take, as set when
// the plot is styled, or of the index + 1 if that is more.
func (ps *PlotStyle) PaletteColor(idx int) image.Image {
	return ps.Palette.Color(idx, max(ps.paletteN, idx+1))
}

// HasLineColor returns whether the color of the lines is set in the style,
// instead of taking the color of the palette (see [PaletteUser]).
func (st *Style) HasLineColor() bool {
	return st.Line.Color != colors.Scheme.OnSurface
}
