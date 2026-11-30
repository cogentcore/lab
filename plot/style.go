// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package plot

import (
	"cogentcore.org/core/base/metadata"
	"cogentcore.org/core/colors"
	"cogentcore.org/core/math32/minmax"
	"cogentcore.org/core/styles/units"
	"cogentcore.org/lab/table"
)

// Style contains the plot styling properties relevant across
// most plot types. These properties apply to individual plot elements
// while the Plot properties applies to the overall plot itself.
type Style struct { //types:add -setters

	// Plot has overall plot-level properties, which can be set by any
	// plot element, and are updated first, before applying element-wise styles.
	Plot PlotStyle `display:"-"`

	// On specifies whether to plot this item, for table-based plots.
	On bool

	// Plotter is the type of plotter to use in plotting this data,
	// for [plot.NewTablePlot] [table.Table] driven plots.
	// Blank means use the default: the [PlotStyle.Plotter] for numbers
	// (XY unless set there), and Labels for strings.
	Plotter PlotterName

	// Role specifies how a particular column of data should be used,
	// for [plot.NewTablePlot] [table.Table] driven plots. Note that
	// the X role is controlled by the [plot.PlotStyle] XAxis.Column
	// setting, and the Set X action (in [plotcore.Editor]) is the best
	// way to change it.
	Role Roles

	// Group specifies a group of related data items,
	// for [plot.NewTablePlot] [table.Table] driven plots,
	// where different columns of data within the same Group play different Roles.
	Group string

	// Range is the effective range of data to plot, where either end can be fixed.
	// See [OutofRange] for plotting behavior for data outside of fixed range.
	Range minmax.Range64 `display:"inline"`

	// Label provides an alternative label to use for axis, if set.
	Label string

	// Legend is the text of the entry of this element in the legend of the
	// plot, if it is not empty, with the elements that have the same text
	// in one entry. See [plots.XY.AddLegend] etc. It is not used for
	// [plot.NewTablePlot] [table.Table] driven plots, which make their
	// legends from their columns.
	Legend string

	// NoLegend excludes this item from the legend when it otherwise would be included,
	// for [plot.NewTablePlot] [table.Table] driven plots.
	// Role = Y values are included in the Legend by default.
	NoLegend bool

	// SameColor is whether this element takes the same color of the palette
	// as the element before it, instead of the next one, as the outliers of
	// a box do (see [PaletteUser]).
	SameColor bool

	// RightY specifies that this should use the right-side alternate Y axis.
	RightY bool

	// NTicks sets the desired number of ticks for the axis, if > 0.
	NTicks int

	// LabelSkip is the number of data points to skip between Labels.
	// 0 means plot the Label at every point.
	LabelSkip int

	// Line has style properties for drawing lines.
	Line LineStyle `display:"add-fields"`

	// Point has style properties for drawing points.
	Point PointStyle `display:"add-fields"`

	// Text has style properties for rendering text.
	Text TextStyle `display:"add-fields"`

	// Width has various plot width properties.
	Width WidthStyle `display:"inline"`

	// OutOfRangeMark has style properties for drawing points when out of range.
	OutOfRangeMark PointStyle `display:"add-fields"`
}

// NewStyle returns a new Style object with defaults applied.
func NewStyle() *Style {
	st := &Style{}
	st.Defaults()
	return st
}

func (st *Style) Defaults() {
	st.Plot.Defaults()
	st.Line.Defaults()
	st.Point.Defaults()
	st.Text.Defaults()
	st.Width.Defaults()
	st.OutOfRangeMark.Defaults()
	st.OutOfRangeMark.Color = colors.Scheme.Error.Base
	st.OutOfRangeMark.Shape = Cross
}

// WidthStyle contains various plot width properties relevant across
// different plot types.
type WidthStyle struct { //types:add -setters
	// Cap is the width of the caps drawn at the top of error bars.
	// The default is 10dp
	Cap units.Value

	// Offset for Bar plot is the offset added to each X axis value
	// relative to the Stride computed value (X = offset + index * Stride)
	// Defaults to 0.
	Offset float64

	// Stride for Bar plot is distance between bars. Defaults to 1.
	Stride float64

	// Width for Bar plot is the width of the bars, as a fraction of the Stride,
	// to prevent bar overlap. Defaults to .8.
	Width float64 `min:"0.01" max:"1" default:"0.8"`

	// Pad for Bar plot is additional space at start / end of data range,
	// to keep bars from overflowing ends. This amount is subtracted from Offset
	// and added to (len(Values)-1)*Stride -- no other accommodation for bar
	// width is provided, so that should be built into this value as well.
	// Defaults to 1.
	Pad float64

	// TickOffset is added to the positions of the category axis tick
	// labels of a Bar or Box plot, to center them on a group of such
	// plots next to each other, as set by [NewTablePlot] for multiple
	// such plots.
	TickOffset float64
}

func (ws *WidthStyle) Defaults() {
	ws.Cap.Dp(10)
	ws.Offset = 1
	ws.Stride = 1
	ws.Width = .8
	ws.Pad = 1
}

// Stylers is a list of styling functions that set Style properties.
// These are called in the order added.
type Stylers []func(s *Style)

// Add Adds a styling function to the list.
func (st *Stylers) Add(f func(s *Style)) {
	*st = append(*st, f)
}

// Run runs the list of styling functions on given [Style] object.
func (st *Stylers) Run(s *Style) {
	if st == nil {
		return
	}
	for _, f := range *st {
		f(s)
	}
}

// NewStyle returns a new Style object with styling functions applied
// on top of Style defaults.
func (st *Stylers) NewStyle(ps *PlotStyle) *Style {
	s := NewStyle()
	ps.SetElementStyle(s)
	st.Run(s)
	return s
}

// SetStyler sets the [Stylers] function(s) into given object's [metadata].
// This overwrites any existing styler functions. The [plotcore.Editor]
// depends on adding a styler function on top of any existing ones,
// so it is better to use [SetFirstStyle] if that is being used.
func SetStyler(obj any, st ...func(s *Style)) {
	metadata.Set(obj, "PlotStylers", Stylers(st))
}

// GetStylers returns [Stylers] functions from given object's [metadata].
// Returns nil if none or no metadata.
func GetStylers(obj any) Stylers {
	st, _ := metadata.Get[Stylers](obj, "PlotStylers")
	return st
}

// SetFirstStyler sets the [Styler] function into given object's [metadata],
// only if there are no other stylers present. This is important for cases
// where code may be run multiple times on the same object, and you don't want
// to add multiple redundant style functions (and [plotcore.Editor] is being used).
func SetFirstStyler(obj any, f func(s *Style)) {
	st := GetStylers(obj)
	if len(st) > 0 {
		return
	}
	metadata.Set(obj, "PlotStylers", Stylers{f})
}

// Styler adds the given [Styler] function into given object's [metadata].
func Styler(obj any, f func(s *Style)) {
	st := GetStylers(obj)
	st.Add(f)
	SetStyler(obj, st...)
}

// GetStylersFromData returns [Stylers] from given role
// in given [Data]. nil if not present. Mostly used internally
// for Plotters implementations.
func GetStylersFromData(data Data, role ...Roles) Stylers {
	var st Stylers
	for _, rl := range role {
		vr, ok := data[rl]
		if !ok {
			continue
		}
		s := GetStylers(vr)
		if s != nil {
			st = append(st, s...)
		}
	}
	return st
}

// BasicStylers returns a basic set of [Stylers] that can be used with
// functions like [Editor.SetSlice]. They make the first column the x-axis,
// and turn on the second column.
func BasicStylers() Stylers {
	return Stylers{
		func(s *Style) {
			s.Role = X
		},
		func(s *Style) {
			s.Role = Y
			s.On = true
		},
	}
}

// SetBasicStylers applies [BasicStylers] to the first two columns of the given
// table.
func SetBasicStylers(dt *table.Table) {
	bs := BasicStylers()
	Styler(dt.Columns.Values[0], bs[0])
	Styler(dt.Columns.Values[1], bs[1])
}

////////

// DefaultOffOn specifies whether to use the default value for a bool option,
// or to override the default and set Off or On.
type DefaultOffOn int32 //enums:enum

const (
	// Default means use the default value.
	Default DefaultOffOn = iota

	// Off means to override the default and turn Off.
	Off

	// On means to override the default and turn On.
	On
)

// OutOfRange specifies how to plot out-of-range values.
type OutOfRange int32 //enums:enum

const (
	// Stretch stretches the range to include all values,
	// avoiding the problem of out-of-range values entirely.
	Stretch OutOfRange = iota

	// Mark renders a marker for out-of-range values, but does not break
	// continuous line elements.
	Mark

	// Break breaks any continuous line elements, but does not render
	// a marker, for out-of-range values.
	Break

	// BreakMark breaks any continuous line elements and renders a marker
	// for out-of-range values
	BreakMark
)

func (or OutOfRange) HasMark() bool {
	return or == BreakMark || or == Mark
}

func (or OutOfRange) HasBreak() bool {
	return or == BreakMark || or == Break
}

// PlotterOrDefault returns the type of plotter to use for data with this
// style: its [Style.Plotter] if set, and otherwise Labels for strings,
// or the given plot style's [PlotStyle.Plotter] for numbers, or XY.
func (st *Style) PlotterOrDefault(isString bool, ps *PlotStyle) PlotterName {
	switch {
	case st.Plotter != "":
		return st.Plotter
	case isString:
		return "Labels"
	case ps != nil && ps.Plotter != "":
		return ps.Plotter
	}
	return "XY"
}
