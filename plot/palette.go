// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package plot

import (
	"image"
	"image/color"

	"cogentcore.org/core/colors"
)

// Palette has the colors that the elements of a plot take in turn, when
// their colors are not set: each line, bar, etc. takes the next one (see
// [PaletteUser]). It is the standard "tab10" palette of matplotlib and
// many other plotting systems by default, which can be changed.
var Palette = []color.RGBA{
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

// The colors of the default [Palette], by name, for the colors of the
// elements of plots, as in s.Line.Color = plot.Gray.
var (
	Blue   = colors.Uniform(Palette[0])
	Orange = colors.Uniform(Palette[1])
	Green  = colors.Uniform(Palette[2])
	Red    = colors.Uniform(Palette[3])
	Purple = colors.Uniform(Palette[4])
	Brown  = colors.Uniform(Palette[5])
	Pink   = colors.Uniform(Palette[6])
	Gray   = colors.Uniform(Palette[7])
	Olive  = colors.Uniform(Palette[8])
	Cyan   = colors.Uniform(Palette[9])
)

// PaletteColor returns the color of the given index in the [Palette],
// wrapping around at its end, which is the color of the element of a plot
// with that index (see [PaletteUser]).
func PaletteColor(idx int) image.Image {
	return colors.Uniform(Palette[idx%len(Palette)])
}

// PaletteUses are the ways that the elements of a plot use the [Palette]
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
// next color of the [Palette] (see [PaletteUses]), so that, for example, a
// line and its error bars have the same color, and the next line the next
// one. As in matplotlib, an element whose colors are set in its style,
// given here with its stylers applied, does not take the next color, so
// that a gray reference line does not change the colors of the lines
// after it.
type PaletteUser interface {
	PaletteUse(st *Style) PaletteUses
}

// paletteIndexes returns the indexes in the [Palette] of the colors of the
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
// instead of taking the color of the [Palette] (see [PaletteUser]).
func (st *Style) HasLineColor() bool {
	return st.Line.Color != colors.Scheme.OnSurface
}
