// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Adapted from github.com/gonum/plot:
// Copyright ©2015 The Gonum Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package plot

//go:generate core generate -add-types

import (
	"image"
	"slices"
	"sync"

	"cogentcore.org/core/colors"
	"cogentcore.org/core/math32"
	"cogentcore.org/core/math32/minmax"
	"cogentcore.org/core/paint"
	"cogentcore.org/core/paint/render"
	_ "cogentcore.org/core/paint/renderers"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/styles/sides"
	"cogentcore.org/core/styles/units"
	"cogentcore.org/core/text/shaped"
	"cogentcore.org/core/text/text"
)

var (
	// plotShaper is a shared text shaper.
	plotShaper shaped.Shaper

	// mutex for sharing the plotShaper.
	shaperMu sync.Mutex
)

// XAxisStyle has overall plot level styling properties for the XAxis.
type XAxisStyle struct { //types:add -setters

	// Column specifies the column to use for the common X axis,
	// for [plot.NewTablePlot] [table.Table] driven plots.
	// If empty, standard Group-based role binding is used: the last column
	// within the same group with Role=X is used.
	Column string

	// Rotation is the rotation of the X Axis labels, in degrees.
	Rotation float32

	// Label is the optional label to use for the XAxis instead of the default.
	Label string

	// Range is the effective range of XAxis data to plot, where either end can be fixed.
	Range minmax.Range64 `display:"inline"`

	// Scale specifies how values are scaled along the X axis:
	// Linear, Log, Inverted
	Scale AxisScales
}

// GridStyle has the properties of the grid lines drawn behind the data
// at the major ticks of the X and (left) Y axes.
type GridStyle struct { //types:add -setters

	// X draws vertical grid lines at the major ticks of the X axis.
	X bool

	// Y draws horizontal grid lines at the major ticks of the Y axis.
	Y bool

	// Line has the style of the grid lines. The default is a thin line
	// of the [colors.Scheme.OutlineVariant] color.
	Line LineStyle
}

func (gs *GridStyle) Defaults() {
	gs.Line.Defaults()
	gs.Line.Color = colors.Scheme.OutlineVariant
	gs.Line.Width.Pt(0.5)
}

// PlotStyle has overall plot level styling properties.
// Some properties provide defaults for individual elements, which can
// then be overwritten by element-level properties.
type PlotStyle struct { //types:add -setters

	// Title is the overall title of the plot.
	Title string

	// TitleStyle is the text styling parameters for the title.
	TitleStyle TextStyle

	// Background is the background of the plot.
	// The default is [colors.Scheme.Surface].
	Background image.Image

	// Scale multiplies the size of the text of the plot, and of what is
	// sized to go with it: padding, tick marks, points, and the lengths of
	// dashes. It does not change the widths of lines, so it is not the same
	// as a different DPI, which scales everything.
	// Typically use larger numbers when generating plots for inclusion in
	// documents or other cases where the overall plot size will be small,
	// so that the text is still readable.
	Scale float32 `default:"1,2"`

	// SaveScale multiplies the Scale of the plot when it is saved with
	// [Plot.SaveImage] or [Plot.SaveSVG], which makes its text bigger
	// relative to its size, but not the widths of its lines, for an image
	// that is shrunk, as for a publication (2 is good for that).
	// The plot as shown, or in a PDF, is not changed.
	// 0 (the default) uses the global [SaveScale].
	SaveScale float32

	// Palette is the palette of the colors that the elements of the plot
	// take in turn, when their colors are not set, as one of the [Palettes]:
	// the [DefaultPalette] if empty.
	Palette Palette

	// paletteN is the number of colors of the palette that the elements
	// of the plot take, set when the plot is styled (see [PlotStyle.PaletteColor]).
	paletteN int

	// Legend has the styling properties for the Legend.
	Legend LegendStyle `display:"add-fields"`

	// Plotter is the default type of plotter for the columns of numbers in
	// [NewTablePlot] [table.Table] driven plots, used for those whose own
	// [Style.Plotter] is blank, so that it changes the type of plot of all
	// of them, e.g., from XY to Bar. Blank means XY. Columns of strings
	// default to Labels.
	Plotter PlotterName

	// Axis has the styling properties for the Axis associated with this Data.
	Axis AxisStyle `display:"add-fields"`

	// XAxis has plot-level properties specific to the XAxis.
	XAxis XAxisStyle `display:"add-fields"`

	// YAxisLabel is the optional label to use for the YAxis instead of the default.
	YAxisLabel string

	// Grid has the properties of the grid lines drawn behind the data
	// at the major ticks of the X and (left) Y axes.
	Grid GridStyle `display:"add-fields"`

	// SizeAxis has plot-level properties specific to the Size virtual axis.
	SizeAxis VirtualAxisStyle

	// ColorAxis has the properties of the color axis, which maps the
	// values of the Color data role to colors with a color map,
	// shown in a color bar.
	ColorAxis ColorAxisStyle `display:"add-fields"`

	// LinesOn determines whether lines are plotted by default at the overall,
	// Plot level, for elements that plot lines (e.g., plots.XY).
	LinesOn DefaultOffOn

	// LineWidth sets the default line width for data plotting lines at the
	// overall Plot level.
	LineWidth units.Value

	// PointsOn determines whether points are plotted by default at the
	// overall Plot level, for elements that plot points (e.g., plots.XY).
	PointsOn DefaultOffOn

	// NegativeX determines whether lines that connect points with a negative
	// X-axis direction are drawn by default at the overall Plot level, for
	// elements that plot lines (e.g., plots.XY); otherwise there is a break
	// in the line. It is off by default, so that repeated series of data
	// across the X axis are plotted separately. [LineStyle.NegativeX]
	// overrides it for an element.
	NegativeX bool

	// OutOfRange specifies how to handle out-of-range values, when a
	// range has been set with fixed Min or Max values that exclude some
	// data points.
	OutOfRange OutOfRange

	// PointSize sets the default point size at the overall Plot level.
	PointSize units.Value

	// LabelSize sets the default label text size at the overall Plot level.
	LabelSize units.Value

	// BarWidth for Bar plot sets the default width of the bars,
	// which should be less than the Stride (1 typically) to prevent
	// bar overlap. Defaults to .8.
	BarWidth float64

	// ShowErrors can be set to have Plot configuration errors reported.
	// This is particularly important for table-driven plots (e.g., [plotcore.Editor]),
	// but it is not on by default because often there are transitional states
	// with known errors that can lead to false alarms.
	ShowErrors bool
}

func (ps *PlotStyle) Defaults() {
	ps.TitleStyle.Defaults()
	ps.TitleStyle.Size.Dp(24)
	ps.Background = colors.Scheme.Surface
	ps.Scale = 1
	ps.OutOfRange = Stretch
	ps.Legend.Defaults()
	ps.Axis.Defaults()
	ps.Grid.Defaults()
	ps.ColorAxis.Defaults()
	ps.LineWidth.Pt(1)
	ps.PointSize.Pt(3)
	ps.LabelSize.Dp(16)
	ps.BarWidth = .8
}

// SetElementStyle sets the properties for given element's style
// based on the global default settings in this PlotStyle.
func (ps *PlotStyle) SetElementStyle(es *Style) {
	if ps.LinesOn != Default {
		es.Line.On = ps.LinesOn
	}
	if ps.PointsOn != Default {
		es.Point.On = ps.PointsOn
	}
	es.Line.Width = ps.LineWidth
	es.Point.Size = ps.PointSize
	es.Width.Width = ps.BarWidth
	es.Text.Size = ps.LabelSize
}

// PanZoom provides post-styling pan and zoom range manipulation.
type PanZoom struct {

	// XOffset adds offset to X range (pan).
	XOffset float64

	// XScale multiplies X range (zoom).
	XScale float64

	// YOffset adds offset to Y range (pan).
	YOffset float64

	// YScale multiplies Y range (zoom).
	YScale float64
}

func (pz *PanZoom) Defaults() {
	pz.XScale = 1
	pz.YScale = 1
}

// Plot is the basic type representing a plot.
// It renders into its own image.RGBA Pixels image,
// and can also save a corresponding SVG version.
type Plot struct {
	// Title of the plot
	Title Text

	// Style has the styling properties for the plot.
	// All end-user configuration should be put in here,
	// rather than modifying other fields directly on the plot.
	Style PlotStyle

	// standard text style with default options
	StandardTextStyle text.Style

	// X, Y, YR, and Z are the horizontal, vertical, right vertical, and depth axes
	// of the plot respectively. These are the actual compiled
	// state data and should not be used for styling: use Style.
	X, Y, YR, Z Axis

	// SizeAxis is a virtual axis for the Size data role.
	SizeAxis VirtualAxis

	// ColorAxis maps the values of the Color data role to colors.
	ColorAxis ColorAxis

	// Legend is the plot's legend.
	Legend Legend

	// Plotters are drawn by calling their Plot method after the axes are drawn.
	Plotters []Plotter

	// PanZoom provides post-styling pan and zoom range factors.
	PanZoom PanZoom

	// HighlightPlotter is the Plotter to highlight. Used for mouse hovering for example.
	// It is the responsibility of the Plotter Plot function to implement highlighting.
	HighlightPlotter Plotter

	// HighlightIndex is the index of the data point to highlight, for HighlightPlotter.
	HighlightIndex int

	// TextShaper for shaping text. Can set to a shared external one,
	// or else the shared plotShaper is used under a mutex lock during Render.
	TextShaper shaped.Shaper

	// PaintBox is the bounding box for the plot within the Paint.
	// For standalone, it is the size of the image.
	PaintBox image.Rectangle

	// Current local plot bounding box in image coordinates, for computing
	// plotting coordinates.
	PlotBox math32.Box2

	// Painter is the current painter being used,
	// which is only valid during rendering, and is set by Draw function.
	// It needs to be exported for different plot types in other packages.
	Painter *paint.Painter

	// unitContext is current unit context, only valid during rendering.
	unitContext *units.Context

	// saving is whether the plot is being saved, with [PlotStyle.SaveScale].
	saving bool

	// bounds is the stack of the boxes pushed with [Plot.PushBounds],
	// which are the boxes that the elements of the plot are laid out in.
	// They are clipped to the bounds that they are drawn in, which can
	// be smaller, as when the plot is partly scrolled out of view.
	bounds []image.Rectangle
}

// New returns a new plot with some reasonable default settings.
func New() *Plot {
	pt := &Plot{}
	pt.Defaults()
	return pt
}

// Defaults sets defaults
func (pt *Plot) Defaults() {
	pt.SetSize(image.Point{640, 480})
	pt.Style.Defaults()
	pt.Title.Defaults()
	pt.Title.Style.Size.Dp(24)
	pt.X.Defaults(math32.X)
	pt.Y.Defaults(math32.Y)
	pt.YR.Defaults(math32.Y)
	pt.YR.RightY = true
	pt.Legend.Defaults()
	pt.PanZoom.Defaults()
	pt.StandardTextStyle.Defaults()
	pt.StandardTextStyle.WhiteSpace = text.WrapNever
}

// SetSize sets the size of the plot, typically in terms
// of actual device pixels (dots).
func (pt *Plot) SetSize(sz image.Point) {
	pt.PaintBox.Max = sz
}

// SaveScale is the default [PlotStyle.SaveScale] for all plots, which
// multiplies the [PlotStyle.Scale] of a plot that is saved with
// [Plot.SaveImage] or [Plot.SaveSVG], which makes its text bigger
// relative to its size, but not the widths of its lines, for an image
// that is shrunk, as for a publication (2 is good for that).
// The plot as shown, or in a PDF, is not changed.
var SaveScale float32 = 1

// SetSaveScale sets the global [SaveScale].
func SetSaveScale(scale float32) {
	SaveScale = scale
}

// DefaultSize is the size of a plot that is saved (see [Plot.SaveImage])
// when it has no size, as when its widget has not been shown yet.
var DefaultSize = image.Point{1200, 900}

// SetTitle sets the title of the plot, in [PlotStyle.Title].
func (pt *Plot) SetTitle(title string) *Plot {
	pt.Style.Title = title
	return pt
}

// SetXLabel sets the label of the X axis, in [XAxisStyle.Label].
func (pt *Plot) SetXLabel(label string) *Plot {
	pt.Style.XAxis.Label = label
	return pt
}

// SetYLabel sets the label of the Y axis, in [PlotStyle.YAxisLabel].
func (pt *Plot) SetYLabel(label string) *Plot {
	pt.Style.YAxisLabel = label
	return pt
}

// SetXRange sets the fixed range of the X axis, in [XAxisStyle.Range].
func (pt *Plot) SetXRange(min, max float64) *Plot {
	pt.Style.XAxis.Range.SetMin(min).SetMax(max)
	return pt
}

// SetLegendLeft sets the legend to be at the left of the plot, instead of
// the right, in [LegendPosition.Left].
func (pt *Plot) SetLegendLeft(left bool) *Plot {
	pt.Style.Legend.Position.Left = left
	return pt
}

// SetLegendBottom sets the legend to be at the bottom of the plot, instead
// of the top, in [LegendPosition.Top].
func (pt *Plot) SetLegendBottom(bottom bool) *Plot {
	pt.Style.Legend.Position.Top = !bottom
	return pt
}

// withSize calls the given function with the plot at the given size
// (width, height), if given, or the [DefaultSize] if it has no size,
// restoring its size after.
func (pt *Plot) withSize(size []int, f func()) {
	box := pt.PaintBox
	switch {
	case len(size) >= 2:
		pt.PaintBox = image.Rectangle{Max: image.Point{size[0], size[1]}}
	case pt.PaintBox.Dx() <= 0 || pt.PaintBox.Dy() <= 0:
		pt.PaintBox = image.Rectangle{Max: DefaultSize}
	}
	defer func() { pt.PaintBox = box }()
	f()
}

// withSaveScale calls the given function with the plot scaled by
// its [PlotStyle.SaveScale], as for saving it.
func (pt *Plot) withSaveScale(f func()) {
	pt.saving = true
	pt.unitContext = nil
	defer func() {
		pt.saving = false
		pt.unitContext = nil
	}()
	f()
}

// UnitContext returns the [units.Context] to use for styling.
// This includes the scaling factor.
func (pt *Plot) UnitContext() *units.Context {
	if pt.unitContext != nil {
		return pt.unitContext
	}
	uc := &units.Context{}
	*uc = pt.Painter.UnitContext
	uc.DPI *= pt.Style.Scale
	if pt.saving {
		uc.DPI *= pt.Style.saveScale()
	}
	pt.unitContext = uc
	return uc
}

// saveScale returns the [PlotStyle.SaveScale], or the global [SaveScale]
// if it is 0.
func (ps *PlotStyle) saveScale() float32 {
	if ps.SaveScale > 0 {
		return ps.SaveScale
	}
	return SaveScale
}

// applyStyle applies all the style parameters
func (pt *Plot) applyStyle() {
	hasYright := false
	// first update the global plot style settings
	var st Style
	st.Defaults()
	st.Plot = pt.Style
	pstyles := make([]*Style, len(pt.Plotters))
	for i, plt := range pt.Plotters {
		stlr := plt.Stylers()
		stlr.Run(&st)

		pst := &Style{}
		pst.Defaults()
		stlr.Run(pst)
		pstyles[i] = pst
		if pst.RightY {
			hasYright = true
		}
		if pst.Label != "" {
			if pst.RightY {
				pt.YR.Label.Text = pst.Label
			} else {
				pt.Y.Label.Text = pst.Label
			}
		}
	}
	pt.Style = st.Plot
	if pt.Style.YAxisLabel != "" {
		pt.Y.Label.Text = pt.Style.YAxisLabel
	}
	// then apply to elements, with their colors from the palette
	pidxs, pn := paletteIndexes(pt.Plotters, pstyles)
	pt.Style.paletteN = pn
	for i, plt := range pt.Plotters {
		plt.ApplyStyle(&pt.Style, pidxs[i])
	}
	pt.Legend.setStyleEntries(pt.Plotters, pstyles)
	pt.Title.Style = pt.Style.TitleStyle
	if pt.Style.Title != "" {
		pt.Title.Text = pt.Style.Title
	}
	pt.Legend.Style = pt.Style.Legend
	pt.X.Style = pt.Style.Axis
	pt.X.Style.Scale = pt.Style.XAxis.Scale
	if pt.Style.XAxis.Label != "" {
		pt.X.Label.Text = pt.Style.XAxis.Label
	}
	pt.X.Label.Style = pt.Style.Axis.Text
	pt.X.TickText.Style = pt.Style.Axis.TickText
	pt.X.TickText.Style.Rotation = pt.Style.XAxis.Rotation

	pt.SizeAxis.Style = st.Plot.SizeAxis
	pt.ColorAxis.Style = pt.Style.ColorAxis

	pt.Y.Style = pt.Style.Axis
	pt.YR.Style = pt.Style.Axis
	pt.YR.Style.On = hasYright
	pt.Y.Label.Style = pt.Style.Axis.Text
	pt.YR.Label.Style = pt.Style.Axis.Text
	pt.Y.TickText.Style = pt.Style.Axis.TickText
	pt.YR.TickText.Style = pt.Style.Axis.TickText
	pt.Y.Label.Style.Rotation = -90
	pt.Y.Style.TickText.Align = styles.End
	pt.YR.Label.Style.Rotation = 90
	pt.YR.Style.TickText.Align = styles.Start
	pt.UpdateRange()
}

// Add adds Plotter element(s) to the plot.
// When drawing the plot, Plotters are drawn in the
// order in which they were added to the plot.
func (pt *Plot) Add(ps ...Plotter) {
	for _, p := range ps {
		// (a plotter is added once: the New functions of the plotters add
		// them, as NewTablePlot then also does)
		if !slices.Contains(pt.Plotters, p) {
			pt.Plotters = append(pt.Plotters, p)
		}
	}
}

// CurBounds returns the current box that the elements of the plot are
// laid out in, which is the last box pushed with [Plot.PushBounds], or
// the [Plot.PaintBox]. Drawing is clipped to it, and to the bounds that
// the plot is drawn in, so that it can be larger than what is drawn.
func (pt *Plot) CurBounds() image.Rectangle {
	if n := len(pt.bounds); n > 0 {
		return pt.bounds[n-1]
	}
	return pt.PaintBox
}

// PushBounds pushes the given box as the current box that the elements
// of the plot are laid out in ([Plot.CurBounds]), and clips drawing to it,
// within the current clip, until [Plot.PopBounds].
func (pt *Plot) PushBounds(tb image.Rectangle) {
	pt.pushBounds(nil, tb)
}

// pushBounds pushes the given box with the given paint style,
// as in [Plot.PushBounds].
func (pt *Plot) pushBounds(sty *styles.Paint, tb image.Rectangle) {
	pt.bounds = append(pt.bounds, tb)
	clip := tb.Intersect(pt.Painter.Context().Bounds.Rect.ToRect())
	pt.Painter.PushContext(sty, render.NewBoundsRect(clip, sides.Floats{}))
}

// PopBounds pops the box pushed with [Plot.PushBounds].
func (pt *Plot) PopBounds() {
	pt.bounds = pt.bounds[:len(pt.bounds)-1]
	pt.Painter.PopContext()
}

// DataBox returns a conservative (errs on side of smaller) estimate
// of the size of the data plotting region of the plot, based on the
// overall PaintBox size. This is used for extending the range for
// extra plot elements beyond those accounted for by the data.
func (pt *Plot) DataBox() image.Point {
	// todo: could improve estimate by looking at title, axes, etc.
	bsz := pt.PaintBox.Size()
	bsz.Y = int(0.75 * float64(bsz.Y))
	bsz.X = int(0.75 * float64(bsz.X))
	return bsz
}

// NominalX configures the plot to have a nominal X
// axis—an X axis with names instead of numbers.  The
// X location corresponding to each name are the integers,
// e.g., the x value 0 is centered above the first name and
// 1 is above the second name, etc.  Labels for x values
// that do not end up in range of the X axis will not have
// tick marks.
func (pt *Plot) NominalX(names ...string) {
	pt.X.Style.TickLine.Width.Pt(0)
	pt.X.Style.TickLength.Pt(0)
	pt.X.Style.Line.Width.Pt(0)
	// pt.Y.Padding.Pt(pt.X.Style.Tick.Label.Width(names[0]) / 2)
	ticks := make([]Tick, len(names))
	for i, name := range names {
		ticks[i] = Tick{float64(i), name}
	}
	pt.X.Ticker = ConstantTicks(ticks)
}

// HideX configures the X axis so that it will not be drawn.
func (pt *Plot) HideX() {
	pt.X.Style.TickLength.Pt(0)
	pt.X.Style.Line.Width.Pt(0)
	pt.X.Ticker = ConstantTicks([]Tick{})
}

// HideY configures the Y axis so that it will not be drawn.
func (pt *Plot) HideY() {
	pt.Y.Style.TickLength.Pt(0)
	pt.Y.Style.Line.Width.Pt(0)
	pt.Y.Ticker = ConstantTicks([]Tick{})
}

// HideYR configures the YR axis so that it will not be drawn.
func (pt *Plot) HideYR() {
	pt.YR.Style.TickLength.Pt(0)
	pt.YR.Style.Line.Width.Pt(0)
	pt.YR.Ticker = ConstantTicks([]Tick{})
}

// HideAxes hides the X and Y axes.
func (pt *Plot) HideAxes() {
	pt.HideX()
	pt.HideY()
	pt.HideYR()
}

// NominalY is like NominalX, but for the Y axis.
func (pt *Plot) NominalY(names ...string) {
	pt.Y.Style.TickLine.Width.Pt(0)
	pt.Y.Style.TickLength.Pt(0)
	pt.Y.Style.Line.Width.Pt(0)
	// pt.X.Padding = pt.Y.Tick.Label.Height(names[0]) / 2
	ticks := make([]Tick, len(names))
	for i, name := range names {
		ticks[i] = Tick{float64(i), name}
	}
	pt.Y.Ticker = ConstantTicks(ticks)
}

// UpdateRange updates the axis range values based on current Plot values.
// This first resets the range so any fixed additional range values should
// be set after this point.
func (pt *Plot) UpdateRange() {
	pt.X.Range.SetInfinity()
	pt.Y.Range.SetInfinity()
	pt.YR.Range.SetInfinity()
	pt.Z.Range.SetInfinity()
	pt.SizeAxis.Range.SetInfinity()
	pt.ColorAxis.resetRange()
	if pt.Style.XAxis.Range.FixMin {
		pt.X.Range.Min = pt.Style.XAxis.Range.Min
	}
	if pt.Style.XAxis.Range.FixMax {
		pt.X.Range.Max = pt.Style.XAxis.Range.Max
	}
	for _, pl := range pt.Plotters {
		pl.UpdateRange(pt)
		// pl.UpdateRange(pt, &pt.X.Range, &pt.Y.Range, &pt.YR.Range, &pt.Z.Range, &pt.SizeAxis.Range)
	}
	pt.X.Range.Sanitize()
	pt.Y.Range.Sanitize()
	pt.YR.Range.Sanitize()
	pt.Z.Range.Sanitize()
	pt.ColorAxis.finalRange()

	pt.X.Range.Min *= pt.PanZoom.XScale
	pt.X.Range.Max *= pt.PanZoom.XScale
	pt.X.Range.Min += pt.PanZoom.XOffset
	pt.X.Range.Max += pt.PanZoom.XOffset

	pt.Y.Range.Min *= pt.PanZoom.YScale
	pt.Y.Range.Max *= pt.PanZoom.YScale
	pt.Y.Range.Min += pt.PanZoom.YOffset
	pt.Y.Range.Max += pt.PanZoom.YOffset

	pt.YR.Range.Min *= pt.PanZoom.YScale
	pt.YR.Range.Max *= pt.PanZoom.YScale
	pt.YR.Range.Min += pt.PanZoom.YOffset
	pt.YR.Range.Max += pt.PanZoom.YOffset
}

// PX returns the X-axis plotting coordinate for given raw data value
// using the current plot bounding region
func (pt *Plot) PX(v float64) float32 {
	return pt.PlotBox.ProjectX(float32(pt.X.Norm(v)))
}

// PY returns the Y-axis plotting coordinate for given raw data value
func (pt *Plot) PY(v float64) float32 {
	return pt.PlotBox.ProjectY(float32(1 - pt.Y.Norm(v)))
}

// PYR returns the Y-axis plotting coordinate for given raw data value
func (pt *Plot) PYR(v float64) float32 {
	return pt.PlotBox.ProjectY(float32(1 - pt.YR.Norm(v)))
}

// ClosestDataToPixel returns the Plotter data point closest to given pixel point,
// in the Pixels image.
func (pt *Plot) ClosestDataToPixel(px, py int) (plt Plotter, plotterIndex, pointIndex int, dist float32, pixel math32.Vector2, data Data, legend string) {
	tp := math32.Vec2(float32(px), float32(py))
	dist = float32(math32.MaxFloat32)
	for pi, pl := range pt.Plotters {
		dts, pxX, pxY := pl.Data()
		if len(pxY) != len(pxX) {
			continue
		}
		for i, ptx := range pxX {
			pty := pxY[i]
			pxy := math32.Vec2(ptx, pty)
			d := pxy.DistanceTo(tp)
			if d < dist {
				dist = d
				pixel = pxy
				plt = pl
				plotterIndex = pi
				pointIndex = i
				data = dts
				legend = pt.Legend.LegendForPlotter(pl)
			}
		}
	}
	return
}
