// Copyright (c) 2019, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// This is copied and modified directly from gonum to add better error-bar
// plotting for bar plots, along with multiple groups.

// Copyright ©2015 The Gonum Authors. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package plots

import (
	"fmt"
	"math"

	"cogentcore.org/core/math32"
	"cogentcore.org/core/math32/minmax"
	"cogentcore.org/lab/plot"
)

const (
	// BarType is used for specifying the type name of a vertical [Bar].
	BarType = "Bar"

	// XBarType is used for specifying the type name of a horizontal [Bar],
	// with the values along the X axis.
	XBarType = "XBar"
)

func init() {
	plot.RegisterPlotter(BarType, "A Bar presents ordinally-organized data with rectangular bars with lengths proportional to the data values, and an optional error bar at the top of the bar using the High data role, and the Low data role for a different error below the top.", []plot.Roles{plot.Y}, []plot.Roles{plot.High, plot.Low, plot.X}, func(plt *plot.Plot, data plot.Data) plot.Plotter {
		return NewBar(plt, data)
	})
	plot.RegisterPlotter(XBarType, "A horizontal Bar, with the values along the X axis: bars with lengths proportional to the data values, and an optional error bar at the end of the bar using the High data role, and the Low data role for a different error below the end.", []plot.Roles{plot.Y}, []plot.Roles{plot.High, plot.Low, plot.X}, func(plt *plot.Plot, data plot.Data) plot.Plotter {
		return NewXBar(plt, data)
	})
}

// A Bar presents ordinally-organized data with rectangular bars
// with lengths proportional to the data values, and an optional
// error bar ("handle") at the top of the bar using the High data role.
//
// Bars are plotted centered at integer multiples of Stride plus Start offset.
// Full data range also includes Pad value to extend range beyond edge bar centers.
// Bar Width is in data units, e.g., should be <= Stride.
// Defaults provide a unit-spaced plot.
type Bar struct {
	// copies of data: Y is the height of the bars, Err the error above
	// their tops (High data role), and ErrLow the optional error below
	// their tops (Low data role), as for [YErrorBars].
	// The error is only drawn above the bar if ErrLow is not set.
	Y, Err, ErrLow plot.Values

	// Base is the optional bottom of each bar, for floating bars
	// (e.g., ranges, a waterfall, or a Gantt chart); it is 0 if not set.
	// Bars stacked on this one start at the top of its bars.
	Base plot.Values

	// actual plotting X, Y values in data coordinates, taking into account stacking etc.
	X, Yp plot.Values

	// optional labels for X axis.
	XLabels plot.Labels

	// PX, PY are the actual pixel plotting coordinates for each XY value.
	PX, PY []float32

	// Style has the properties used to render the bars.
	Style plot.Style

	// Horizontal dictates whether the bars should be in the vertical
	// (default) or horizontal direction. If Horizontal is true, all
	// X locations and distances referred to here will actually be Y
	// locations and distances.
	Horizontal bool

	// stackedOn is the bar chart upon which this bar chart is stacked.
	StackedOn *Bar

	stylers plot.Stylers
}

// NewBar adds a new bar plotter with a single bar for each value, for given data
// which can either by a [plot.Valuer] (e.g., Tensor) with the Y values,
// or a [plot.Data] with roles, and values defined.
// The bars heights correspond to the values and their x locations correspond
// to the index of their value in the Valuer.
// Optional error-bar values can be provided using the High data role.
// Styler functions are obtained from the Y metadata if present.
func NewBar(plt *plot.Plot, data any) *Bar {
	bc := &Bar{}
	err := bc.SetData(data)
	if err != nil {
		return nil
	}
	bc.Defaults()
	plt.Add(bc)
	return bc
}

// NewXBar adds a new horizontal bar plotter, with the values along the
// X axis, as for [NewBar] with [Bar.Horizontal] set.
func NewXBar(plt *plot.Plot, data any) *Bar {
	bc := NewBar(plt, data)
	if bc != nil {
		bc.Horizontal = true
	}
	return bc
}

// SetData sets the plot data.
func (bc *Bar) SetData(data any) error {
	dt, err := plot.DataOrValuer(data, plot.Y)
	if err != nil {
		return err
	}
	if err := dt.CheckLengths(); err != nil {
		return err
	}
	bc.Y = plot.MustCopyRole(dt, plot.Y)
	if bc.Y == nil {
		return fmt.Errorf("nil Y data")
	}
	bc.XLabels = plot.CopyRoleLabels(dt, plot.X)
	bc.stylers = plot.GetStylersFromData(dt, plot.X, plot.Y)
	bc.Err = plot.CopyRole(dt, plot.High)
	bc.ErrLow = plot.CopyRole(dt, plot.Low)
	return nil
}

func (bc *Bar) Defaults() {
	bc.Style.Defaults()
}

func (bc *Bar) Styler(f func(s *plot.Style)) *Bar {
	bc.stylers.Add(f)
	return bc
}

// AddLegend adds the Bar to the legend of the plot with the given text,
// in its [plot.Style.Legend], with the other elements that have that text.
func (bc *Bar) AddLegend(text string) *Bar {
	return bc.Styler(func(s *plot.Style) { s.Legend = text })
}

func (bc *Bar) ApplyStyle(ps *plot.PlotStyle, idx int) {
	bc.Style.Line.SetPaletteFill(ps, idx)
	ps.SetElementStyle(&bc.Style)
	bc.stylers.Run(&bc.Style)
}

func (bc *Bar) Stylers() *plot.Stylers { return &bc.stylers }

func (bc *Bar) Data() (data plot.Data, pixX, pixY []float32) {
	pixX = bc.PX
	pixY = bc.PY
	data = plot.Data{}
	data[plot.X] = bc.X
	data[plot.Y] = bc.Y
	if bc.Err != nil {
		data[plot.High] = bc.Err
	}
	if bc.ErrLow != nil {
		data[plot.Low] = bc.ErrLow
	}
	return
}

// BarHeight returns the maximum y value of the
// ith bar, taking into account its Base and
// any bars upon which it is stacked.
func (bc *Bar) BarHeight(i int) float64 {
	if bc == nil {
		return 0
	}
	ht := bc.Bottom(i)
	if i >= 0 && i < len(bc.Y) {
		ht += bc.Y[i]
	}
	return ht
}

// Bottom returns the bottom y value of the ith bar: the top of any
// bar it is stacked on, plus its Base value if set.
func (bc *Bar) Bottom(i int) float64 {
	bt := bc.StackedOn.BarHeight(i) // nil safe
	if i >= 0 && i < len(bc.Base) {
		bt += bc.Base[i]
	}
	return bt
}

// StackOn stacks a bar chart on top of another,
// and sets the bar positioning options to that of the
// chart upon which it is being stacked.
func (bc *Bar) StackOn(on *Bar) {
	bc.Style.Width = on.Style.Width
	bc.StackedOn = on
}

// Plot implements the plot.Plotter interface.
func (bc *Bar) Plot(plt *plot.Plot) {
	pc := plt.Painter
	bc.Style.Line.SetStroke(plt)
	pc.Fill.Color = bc.Style.Line.Fill
	bw := bc.Style.Width
	oor := plt.Style.OutOfRange

	nv := len(bc.Y)
	bc.X = make(plot.Values, nv)
	bc.Yp = make(plot.Values, nv)
	bc.PX = make([]float32, nv)
	bc.PY = make([]float32, nv)

	var minY, maxY float64
	py := plt.PY
	if bc.Horizontal {
		minY, maxY = plt.X.DataRange.Min, plt.X.DataRange.Max
	} else {
		if bc.Style.RightY {
			py = plt.PYR
			minY, maxY = plt.YR.DataRange.Min, plt.YR.DataRange.Max
		} else {
			minY, maxY = plt.Y.DataRange.Min, plt.Y.DataRange.Max
		}
	}

	hw := 0.5 * bw.Width
	ew := bw.Width / 3
	hasOORMarks := false
	for i, ht := range bc.Y {
		if math.IsNaN(ht) {
			continue
		}
		cat := bw.Offset + float64(i)*bw.Stride
		bottom := bc.Bottom(i)
		if math.IsNaN(bottom) {
			continue
		}
		val := bottom + ht
		if val < minY || val > maxY {
			if oor.HasMark() {
				hasOORMarks = true
			}
			continue
		}

		var catVal, catMin, catMax, valMin, valMax float32
		var box math32.Box2
		if bc.Horizontal {
			catVal = plt.PY(cat)
			catMin = plt.PY(cat - hw)
			catMax = plt.PY(cat + hw)
			valMin = plt.PX(bottom)
			valMax = plt.PX(val)
			bc.X[i] = val
			bc.Yp[i] = cat
			bc.PX[i] = valMax
			bc.PY[i] = catVal
			box.Min.Set(valMin, catMin)
			box.Max.Set(valMax, catMax)
		} else {
			catVal = plt.PX(cat)
			catMin = plt.PX(cat - hw)
			catMax = plt.PX(cat + hw)
			valMin = py(bottom)
			valMax = py(val)
			bc.X[i] = cat
			bc.Yp[i] = val
			bc.PX[i] = catVal
			bc.PY[i] = valMax
			box.Min.Set(catMin, valMin)
			box.Max.Set(catMax, valMax)
		}

		pc.Rectangle(box.Min.X, box.Min.Y, box.Size().X, box.Size().Y)
		pc.Draw()

		// error bar: from the top of the bar (or the top minus ErrLow)
		// to the top plus Err, with caps at the error ends.
		top := bottom + ht
		hi, lo := whisker(bc.Err, i), whisker(bc.ErrLow, i)
		if math.IsNaN(hi) {
			continue
		}
		ends := []float64{top + math.Abs(hi)}
		start := top
		if !math.IsNaN(lo) {
			start = top - math.Abs(lo)
			ends = append(ends, start)
		}
		pt := func(cat, val float64) (float32, float32) {
			if bc.Horizontal {
				return plt.PX(val), plt.PY(cat)
			}
			return plt.PX(cat), py(val)
		}
		x0, y0 := pt(cat, start)
		x1, y1 := pt(cat, ends[0])
		pc.MoveTo(x0, y0)
		pc.LineTo(x1, y1)
		for _, e := range ends {
			x0, y0 = pt(cat-ew, e)
			x1, y1 = pt(cat+ew, e)
			pc.MoveTo(x0, y0)
			pc.LineTo(x1, y1)
		}
		pc.Draw()
	}

	pc.Fill.Color = nil
	if hasOORMarks {
		bc.Style.OutOfRangeMark.SetStroke(plt)
		for i, ht := range bc.Y {
			if math.IsNaN(ht) {
				continue
			}
			bottom := bc.Bottom(i)
			if math.IsNaN(bottom) {
				continue
			}
			val := bottom + ht
			if val >= minY && val <= maxY {
				continue
			}
			val = max(val, minY)
			val = min(val, maxY)

			cat := bw.Offset + float64(i)*bw.Stride
			var ptx, pty float32
			if bc.Horizontal {
				ptx = plt.PX(val)
				pty = plt.PY(cat)
			} else {
				ptx = plt.PX(cat)
				pty = py(val)
			}
			bc.Style.OutOfRangeMark.DrawShape(pc, math32.Vec2(ptx, pty))
		}
	}
}

// UpdateRange updates the given ranges.
func (bc *Bar) UpdateRange(plt *plot.Plot) {
	bw := bc.Style.Width
	catMin := bw.Offset - bw.Pad
	catMax := bw.Offset + float64(len(bc.Y)-1)*bw.Stride + bw.Pad
	yax := &plt.Y
	if bc.Style.RightY {
		yax = &plt.YR
	}
	var ticks plot.ConstantTicks
	if bc.XLabels != nil {
		ticks = make(plot.ConstantTicks, len(bc.Y))
	}
	for i, val := range bc.Y {
		valBot := bc.Bottom(i)
		valTop := valBot + val
		if math.IsNaN(valBot) || math.IsNaN(valTop) {
			continue
		}
		if e := whisker(bc.Err, i); !math.IsNaN(e) {
			if el := whisker(bc.ErrLow, i); !math.IsNaN(el) {
				valBot = min(valBot, valTop-math.Abs(el))
			}
			valTop += math.Abs(e)
		}
		if bc.Horizontal {
			plt.X.Range.FitValInRange(valBot)
			plt.X.Range.FitValInRange(valTop)
		} else {
			yax.Range.FitValInRange(valBot)
			yax.Range.FitValInRange(valTop)
		}
		if bc.XLabels != nil {
			ticks[i].Value = bw.Offset + float64(i)*bw.Stride + bw.TickOffset
			if bc.XLabels.Len() > i {
				ticks[i].Label = bc.XLabels[i]
			} else {
				ticks[i].Label = fmt.Sprintf("%d", i)
			}
		}
	}
	if bc.Horizontal {
		yax.Range.FitInRange(minmax.F64{Min: catMin, Max: catMax})
		if ticks != nil {
			plt.Y.Ticker = ticks
		}
	} else {
		plt.X.Range.FitInRange(minmax.F64{Min: catMin, Max: catMax})
		if ticks != nil {
			plt.X.Ticker = ticks
		}
	}

	yFits := false
	if bc.Horizontal {
		yFits = plot.RangeLogic(plt.Style.OutOfRange, &plt.X.Range, &bc.Style.Range)
		plot.RangeLogic(plt.Style.OutOfRange, &yax.Range, &plt.Style.XAxis.Range)
	} else {
		plot.RangeLogic(plt.Style.OutOfRange, &plt.X.Range, &plt.Style.XAxis.Range)
		yFits = plot.RangeLogic(plt.Style.OutOfRange, &yax.Range, &bc.Style.Range)
	}
	plt.X.DataRange = plt.X.Range
	yax.DataRange = yax.Range

	bc.Style.OutOfRangeMark.IsOn(plt) // does dots
	if !plt.Style.OutOfRange.HasMark() || yFits {
		return
	}
	psz := bc.Style.OutOfRangeMark.Size.Dots
	bsz := plt.DataBox()
	dy := (float64(psz) / float64(bsz.Y)) * yax.Range.Range()
	yax.Range.Min -= dy
	yax.Range.Max += dy
	dx := (float64(psz) / float64(bsz.X)) * plt.X.Range.Range()
	plt.X.Range.Min -= dx
	plt.X.Range.Max += dx
}

// Thumbnail fulfills the plot.Thumbnailer interface.
func (bc *Bar) Thumbnail(plt *plot.Plot) {
	pc := plt.Painter
	bc.Style.Line.SetStroke(plt)
	pc.Fill.Color = bc.Style.Line.Fill
	ptb := plt.CurBounds()
	pc.Rectangle(float32(ptb.Min.X), float32(ptb.Min.Y), float32(ptb.Size().X), float32(ptb.Size().Y))
	pc.Draw()
	pc.Fill.Color = nil
}

// PaletteUse returns that the Bar takes the next color of the palette, unless its fill is set (see [plot.PaletteUser]).
func (bc *Bar) PaletteUse(st *plot.Style) plot.PaletteUses {
	if st.Line.Fill != nil {
		return plot.PaletteNone
	}
	return plot.PaletteNext
}
