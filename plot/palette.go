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
)

// Palette is the name of a palette of colors in [Palettes], which the
// elements of a plot take in turn, when their colors are not set: each
// line, bar, etc. takes the next one (see [PaletteUser]). It is set in
// [PlotStyle.Palette], where empty is the [DefaultPalette].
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
// functions that return the color of a given index, starting at 0, for
// any index. Other palettes can be added.
var Palettes = map[string]func(idx int) image.Image{
	string(Tab10):  Tab10Color,
	string(Spaced): SpacedColor,
}

// PaletteNames returns the names of the [Palettes], sorted.
func PaletteNames() []string {
	return slices.Sorted(maps.Keys(Palettes))
}

// Color returns the color of the given index in the palette, which is
// the [DefaultPalette] if it is empty, and [Tab10] if it is not one of the
// [Palettes].
func (p Palette) Color(idx int) image.Image {
	if p == "" {
		p = DefaultPalette
	}
	if f, ok := Palettes[string(p)]; ok {
		return f(idx)
	}
	return Tab10Color(idx)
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
// wrapping around at its end.
func Tab10Color(idx int) image.Image {
	return colors.Uniform(Tab10Colors[idx%len(Tab10Colors)])
}

// SpacedColor returns the color of the given index in the [Spaced]
// palette ([colors.Spaced]).
func SpacedColor(idx int) image.Image {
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
// given plotters, with the given styles (see [PaletteUser]).
func paletteIndexes(plts []Plotter, styles []*Style) []int {
	idxs := make([]int, len(plts))
	ci := -1
	for i, p := range plts {
		use := PaletteNext
		if pu, ok := p.(PaletteUser); ok {
			use = pu.PaletteUse(styles[i])
		}
		switch use {
		case PaletteNext:
			ci++
			idxs[i] = ci
		default:
			idxs[i] = max(ci, 0)
		}
	}
	return idxs
}

// HasLineColor returns whether the color of the lines is set in the style,
// instead of taking the color of the palette (see [PaletteUser]).
func (st *Style) HasLineColor() bool {
	return st.Line.Color != colors.Scheme.OnSurface
}
