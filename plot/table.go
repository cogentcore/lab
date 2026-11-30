// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package plot

import (
	"fmt"
	"image"
	"reflect"
	"slices"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/base/metadata"
	"cogentcore.org/core/base/reflectx"
	"cogentcore.org/core/colors"
	"cogentcore.org/lab/stats/stats"
	"cogentcore.org/lab/table"
	"cogentcore.org/lab/tensor"
	"cogentcore.org/lab/tensorfs"
	"golang.org/x/exp/maps"
)

// TablePlotStyle returns the [PlotStyle] that the plot stylers of the
// columns of the given table set (see [GetStylers]), as for its plot by
// [NewTablePlot].
func TablePlotStyle(dt *table.Table) PlotStyle {
	var st Style
	st.Defaults()
	for _, cl := range dt.Columns.Values {
		if stl := GetStylers(cl); stl != nil {
			stl.Run(&st)
		}
	}
	return st.Plot
}

// NewTablePlot returns a new Plot with all configuration based on given
// [table.Table] set of columns and associated metadata, which must have
// [Stylers] functions set (e.g., [SetStylersTo]) that at least set basic
// table parameters, including:
//   - On: Set the main (typically Role = Y) column On to include in plot.
//   - Role: Set the appropriate [Roles] role for this column (Y, X, etc).
//   - Group: Multiple columns used for a given Plotter type must be grouped
//     together with a common name (typically the name of the main Y axis),
//     e.g., for Low, High error bars, Size, Color, etc. If only one On column,
//     then Group can be empty and all other such columns will be grouped.
//   - Plotter: Determines the type of Plotter element to use, which in turn
//     determines the additional Roles that can be used within a Group.
//     Another On column in the Group with a different Plotter set
//     makes another plotter with the data of the Group, which has
//     the color of the first one and no legend entry: e.g., a High
//     column with a Band or YErrorBars Plotter draws error bands or
//     bars around the XY line of the Y column of the Group.
//
// Returns nil if no valid plot elements were present.
func NewTablePlot(dt *table.Table) (*Plot, error) {
	nc := len(dt.Columns.Values)
	if nc == 0 {
		return nil, errors.New("plot.NewTablePlot: no columns in data table")
	}
	csty := make([]*Style, nc)
	gps := make(map[string][]int, nc)
	xi := -1 // get the _last_ role = X column -- most specific counter
	ti := -1 // the first column with the Title role
	var errs []error
	var pstySt Style // overall PlotStyle accumulator
	pstySt.Defaults()
	for ci, cl := range dt.Columns.Values {
		st := &Style{}
		st.Defaults()
		stl := GetStylers(cl)
		if stl != nil {
			stl.Run(st)
		}
		csty[ci] = st
		stl.Run(&pstySt)
		gps[st.Group] = append(gps[st.Group], ci)
		if st.Role == X {
			xi = ci
		}
		if st.Role == Title && ti < 0 {
			ti = ci
		}
	}
	psty := pstySt.Plot
	globalX := false
	xidxs := map[int]bool{} // map of all the _unique_ x indexes used
	if psty.XAxis.Column != "" {
		xc := dt.Columns.IndexByKey(psty.XAxis.Column)
		if xc >= 0 {
			xi = xc
			globalX = true
			xidxs[xi] = true
		} else {
			errs = append(errs, errors.New("XAxis.Column name not found: "+psty.XAxis.Column))
		}
	}

	type pitem struct {
		ptyp string
		pt   *PlotterType
		data Data
		lbl  string
		ci   int
		clr  image.Image // if set, set styler

		// main is the first plotter of the group of a secondary plotter,
		// whose color it shares.
		main *pitem
	}
	var ptrs []*pitem // accumulate in case of grouping

	// the plotters of each (non-empty) group, by plotter type: a group makes
	// a plotter for each different type of plotter of its On columns.
	doneGps := map[string]map[string]*pitem{}
	gpMain := map[string]*pitem{}
	var split *tensor.Rows
	nLegends := 0

	for ci := range dt.Columns.Values {
		cl := dt.ColumnByIndex(ci)
		cnm := dt.Columns.Keys[ci]
		st := csty[ci]
		if !st.On || st.Role == X || st.Role == Title {
			continue
		}
		if st.Role == Split {
			if split != nil {
				errs = append(errs, errors.New("NewTablePlot: Only 1 Split role can be defined, using the first one"))
				continue
			}
			split = cl
			continue
		}
		lbl := cnm
		if st.Label != "" {
			lbl = st.Label
		}
		gp := st.Group
		ptyp := string(st.PlotterOrDefault(cl.IsString(), &psty))
		var main *pitem
		if gp != "" && doneGps[gp] != nil {
			// another plotter for the group only for a column with
			// a different, explicitly set plotter (e.g., an error Band)
			if st.Plotter == "" || doneGps[gp][ptyp] != nil {
				continue
			}
			main = gpMain[gp]
		}
		pt, err := PlotterByType(ptyp)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		data := Data{st.Role: cl}
		gcols := gps[gp]
		gotReq := true
		gotX := -1
		if globalX {
			data[X] = dt.ColumnByIndex(xi)
			gotX = xi
		}
		for _, rl := range pt.Required {
			if rl == st.Role || (rl == X && globalX) {
				continue
			}
			got := false
			for _, gi := range gcols {
				gst := csty[gi]
				if gst.Role == rl {
					if rl == Y {
						if !gst.On {
							continue
						}
					}
					data[rl] = dt.ColumnByIndex(gi)
					got = true
					if rl == X {
						gotX = gi // fallthrough so we get the last X
					} else {
						break
					}
				}
			}
			if !got {
				if rl == X && xi >= 0 {
					gotX = xi
					data[rl] = dt.ColumnByIndex(xi)
				} else {
					err = fmt.Errorf("plot.NewTablePlot: Required Role %q not found in Group %q, Plotter %q not added for Column: %q", rl.String(), gp, ptyp, cnm)
					errs = append(errs, err)
					gotReq = false
				}
			}
		}
		if !gotReq {
			continue
		}
		for _, rl := range pt.Optional {
			if rl == st.Role || (rl == X && globalX) {
				continue
			}
			got := false
			for _, gi := range gcols {
				gst := csty[gi]
				if gst.Role == rl {
					data[rl] = dt.ColumnByIndex(gi)
					got = true
					if rl == X {
						gotX = gi // fallthrough so we get the last X
					} else {
						break
					}
				}
			}
			if !got && rl == X && xi >= 0 {
				gotX = xi
				data[rl] = dt.ColumnByIndex(xi)
			}
		}
		if gotX >= 0 {
			xidxs[gotX] = true
		}
		pi := &pitem{ptyp: ptyp, pt: pt, data: data, lbl: lbl, ci: ci, main: main}
		ptrs = append(ptrs, pi)
		if gp != "" {
			if doneGps[gp] == nil {
				doneGps[gp] = map[string]*pitem{}
				gpMain[gp] = pi
			}
			doneGps[gp][ptyp] = pi
		}
		if !st.NoLegend && main == nil {
			nLegends++
		}
	}

	if len(ptrs) == 0 {
		return nil, errors.Join(errs...)
	}

	plt := New()
	if ti >= 0 && dt.NumRows() > 0 { // a Plot.Title style overrides it
		plt.Title.Text = dt.ColumnByIndex(ti).StringRow(dt.NumRows()-1, 0)
	}

	// do splits here, make a new list of ptrs
	if split != nil {
		spnm := metadata.Name(split)
		if spnm == "" {
			spnm = "0"
		}

		dir := errors.Log1(tensorfs.NewDir("TablePlot"))
		err := stats.Groups(dir, split)
		if err != nil {
			errs = append(errs, err) // todo maybe bail here
		}
		sdir := dir.Dir("Groups").Dir(spnm)
		gps := errors.Log1(sdir.Values())

		// generate tensor.Rows indexed views of the original data
		// for each unique element in pt.data.* -- the x axis is shared
		// so we need a map to just do this once.
		// [gp][pt.data.*]sliced
		subd := make(map[tensor.Tensor]map[*tensor.Rows]*tensor.Rows)
		for _, gp := range gps {
			sv := make(map[*tensor.Rows]*tensor.Rows)
			idxs := slices.Clone(gp.(*tensor.Int).Values)
			for _, pt := range ptrs {
				for _, dd := range pt.data {
					dv := dd.(*tensor.Rows)
					rv, ok := sv[dv]
					if !ok {
						rv = tensor.NewRows(dv.Tensor, idxs...)
					}
					sv[dv] = rv
				}
			}
			subd[gp] = sv
		}

		// now go in plotter item order, then groups within, and make the new
		// plot items
		nptrs := make([]*pitem, 0, len(gps)*len(ptrs))
		nLegends = len(gps) * nLegends
		idx := 0
		// the colors of the main plotters in each split group,
		// which their secondary plotters share
		type mainGroup struct {
			main *pitem
			gp   tensor.Tensor
		}
		mainClr := map[mainGroup]image.Image{}
		nmain := 0
		for _, pt := range ptrs {
			if pt.main == nil {
				nmain++
			}
		}
		ncolor := len(gps) * nmain // the number of palette colors
		for _, pt := range ptrs {
			for _, gp := range gps {
				nd := Data{}
				for rl, dd := range pt.data {
					dv := dd.(*tensor.Rows)
					rv := subd[gp][dv]
					nd[rl] = rv
				}
				npt := *pt
				if pt.main != nil {
					npt.clr = mainClr[mainGroup{pt.main, gp}]
				} else {
					npt.clr = psty.Palette.Color(idx, ncolor)
					mainClr[mainGroup{pt, gp}] = npt.clr
					idx++
				}
				npt.data = nd
				npt.lbl = metadata.Name(gp) + " " + pt.lbl
				nptrs = append(nptrs, &npt)
			}
		}
		ptrs = nptrs
	}

	var barCols []int             // column indexes of bar plots
	var barPlots []int            // plotter indexes of bar plots
	// the index in the palette of the color of each main item that takes
	// one (as the plot gives them, see [PaletteUser]), and their number
	paletteIndex := map[*pitem]int{}
	npalette := 0
	for _, pt := range ptrs {
		st := csty[pt.ci]
		switch {
		case pt.main != nil || pt.clr != nil:
		case st.SameColor:
			paletteIndex[pt] = max(npalette-1, 0)
		case st.Line.Color == colors.Scheme.OnSurface:
			paletteIndex[pt] = npalette
			npalette++
		}
	}
	for _, pt := range ptrs {
		pl := pt.pt.New(plt, pt.data)
		if reflectx.IsNil(reflect.ValueOf(pl)) {
			err := fmt.Errorf("plot.NewTablePlot: error in creating plotter type: %q", pt.ptyp)
			errs = append(errs, err)
			continue
		}
		if pt.clr != nil {
			pl.Stylers().Add(func(s *Style) {
				// box lines (incl. the median) stay in contrast to the fill
				if !isBox(pt.ptyp) {
					s.Line.Color = pt.clr
				}
				if isBarLike(pt.ptyp) {
					s.Line.Fill = pt.clr
				}
				s.Point.Color = pt.clr
				s.Point.Fill = pt.clr
			})
		}
		if pt.main != nil && pt.clr == nil && csty[pt.ci].Line.Color == colors.Scheme.OnSurface {
			// a secondary plotter has the color of the main one of its group
			clr := csty[pt.main.ci].Line.Color
			if clr == colors.Scheme.OnSurface {
				clr = psty.Palette.Color(paletteIndex[pt.main], npalette)
			}
			pl.Stylers().Add(func(s *Style) {
				s.Line.Color = clr
				s.Point.Color = clr
			})
		}
		plt.Add(pl)
		st := csty[pt.ci]
		if !st.NoLegend && nLegends > 1 && pt.main == nil {
			if tn, ok := pl.(Thumbnailer); ok {
				plt.Legend.Add(pt.lbl, tn)
			}
		}
		if isBarLike(pt.ptyp) {
			barCols = append(barCols, pt.ci)
			barPlots = append(barPlots, len(plt.Plotters)-1)
		}
	}

	// Get XAxis label from actual x axis.
	// todo: probably range from here too.
	if psty.XAxis.Label == "" && len(xidxs) == 1 {
		xi := maps.Keys(xidxs)[0]
		lbl := dt.Columns.Keys[xi]
		if csty[xi].Label != "" {
			lbl = csty[xi].Label
		}
		if len(plt.Plotters) > 0 {
			pl0 := plt.Plotters[0]
			if pl0 != nil {
				if isHorizontal(ptrs[0].ptyp) {
					// the X column has the categories along the Y axis,
					// and the values are along the X axis
					vlbl := dt.Columns.Keys[ptrs[0].ci]
					if csty[ptrs[0].ci].Label != "" {
						vlbl = csty[ptrs[0].ci].Label
					}
					pl0.Stylers().Add(func(s *Style) {
						if s.Plot.YAxisLabel == "" {
							s.Plot.YAxisLabel = lbl
						}
						s.Plot.XAxis.Label = vlbl
					})
				} else {
					pl0.Stylers().Add(func(s *Style) {
						s.Plot.XAxis.Label = lbl
					})
				}
			}
		}
	}

	// Set bar spacing based on total number of bar-like plots present.
	nbar := len(barCols)
	if nbar > 1 {
		sz := BarSeriesWidth(nbar)
		for bi, bp := range barPlots {
			pl := plt.Plotters[bp]
			pl.Stylers().Add(func(s *Style) {
				s.Width.Stride = 1
				s.Width.Offset = BarPosition(0, bi, nbar)
				s.Width.Width *= sz // the BarWidth by default
				s.Width.TickOffset = 0.5*float64(nbar-1)*sz - float64(bi)*sz
			})
		}
	}
	return plt, errors.Join(errs...)
}

// BarSeriesWidth returns the width of each of the given number of series
// of bar-like plots (Bar, Box, etc) next to each other, as spaced by
// [NewTablePlot]: the width of a bar is this times the BarWidth style.
func BarSeriesWidth(nseries int) float64 {
	if nseries <= 1 {
		return 1
	}
	return 1.0 / (float64(nseries) + 0.5)
}

// BarPosition returns the position along the category axis of the
// bar-like plot (Bar, Box, etc) of the given category index,
// in the given series of the given number of series next to each other,
// as spaced by [NewTablePlot] (with the default [WidthStyle] for one
// series), e.g., to plot other elements at the same positions.
func BarPosition(category, series, nseries int) float64 {
	if nseries <= 1 {
		var ws WidthStyle
		ws.Defaults()
		return ws.Offset + float64(category)*ws.Stride
	}
	return float64(category) + float64(series)*BarSeriesWidth(nseries)
}

// isBarLike returns whether the given plotter type is positioned
// along the category axis as a Bar (Bar, XBar, Box, XBox), so that multiple
// such plots are spaced out next to each other, and filled with the
// group color for Split plots.
func isBarLike(ptyp string) bool {
	switch ptyp {
	case "Bar", "XBar", "Box", "XBox":
		return true
	}
	return false
}

// isHorizontal returns whether the given plotter type is a horizontal
// bar-like plot (XBar, XBox), with the categories along the Y axis.
func isHorizontal(ptyp string) bool {
	return ptyp == "XBar" || ptyp == "XBox"
}

// isBox returns whether the given plotter type is a Box or XBox.
func isBox(ptyp string) bool {
	return ptyp == "Box" || ptyp == "XBox"
}

// todo: bar chart rows, if needed
//
// netn := pl.table.NumRows() * stride
// xc := pl.table.ColumnByIndex(xi)
// vals := make([]string, netn)
// for i, dx := range pl.table.Indexes {
// 	pi := mid + i*stride
// 	if pi < netn && dx < xc.Len() {
// 		vals[pi] = xc.String1D(dx)
// 	}
// }
// plt.NominalX(vals...)

// todo:
// Use string labels for X axis if X is a string
// xc := pl.table.ColumnByIndex(xi)
// if xc.Tensor.IsString() {
// 	xcs := xc.Tensor.(*tensor.String)
// 	vals := make([]string, pl.table.NumRows())
// 	for i, dx := range pl.table.Indexes {
// 		vals[i] = xcs.Values[dx]
// 	}
// 	plt.NominalX(vals...)
// }

// SetPlotters sets the default type of plotter of the columns of the
// given table that hold numbers (not strings) to the given type, e.g., to
// switch a whole plot from XY to Bar: the [PlotStyle.Plotter], via a
// [Styler] added to each of them, which also clears their own
// [Style.Plotter] so that they use it. The [plotcore.Editor] has its own
// version that operates on its styles.
func SetPlotters(dt *table.Table, ptyp PlotterName) {
	for _, cl := range dt.Columns.Values {
		if cl.IsString() {
			continue
		}
		Styler(cl, func(s *Style) {
			s.Plot.Plotter = ptyp
			s.Plotter = ""
		})
	}
}

// SetXAxis sets the column of the given name in the given table to be
// the X axis of the plot, via [Styler] functions that set its [Style.Role]
// to [X] and the [XAxisStyle.Column] of the overall plot style to it.
// Any other column with the X role is changed to the Y role.
// Returns an error if the column is not found.
func SetXAxis(dt *table.Table, column string) error {
	ci := dt.Columns.IndexByKey(column)
	if ci < 0 {
		return fmt.Errorf("plot.SetXAxis: column %q not found", column)
	}
	for i, cl := range dt.Columns.Values {
		if i == ci {
			continue
		}
		st := NewStyle()
		if sty := GetStylers(cl); sty != nil {
			sty.Run(st)
		}
		if st.Role == X {
			Styler(cl, func(s *Style) {
				s.Role = Y
			})
		}
	}
	Styler(dt.Columns.Values[ci], func(s *Style) {
		s.Role = X
		s.Plot.XAxis.Column = column
	})
	return nil
}
