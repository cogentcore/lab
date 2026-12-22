// Copyright (c) 2023, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package tensorcore provides GUI Cogent Core widgets for tensor types.
package tensorcore

import (
	"fmt"
	"image"
	"strconv"
	"strings"

	"cogentcore.org/core/base/fileinfo"
	"cogentcore.org/core/base/fileinfo/mimedata"
	"cogentcore.org/core/base/fsx"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/styles/states"
	"cogentcore.org/core/styles/units"
	"cogentcore.org/core/text/textpos"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/tensor"
)

// TensorEditor provides a GUI widget for representing [tensor.Tensor] values.
type TensorEditor struct {
	core.ListBase

	// the tensor that we're a view of
	Tensor tensor.Tensor `set:"-"`

	// overall layout options for tensor display
	Layout Layout `set:"-"`

	// number of columns in table (as of last update)
	NCols int `edit:"-"`

	// headerWidths has number of characters in each header, per visfields
	headerWidths []int `copier:"-" display:"-" json:"-" xml:"-"`

	// colMaxWidths records maximum width in chars of string type fields
	colMaxWidths []int `set:"-" copier:"-" json:"-" xml:"-"`

	// ColumnWidths are the widths of the columns, in Dp, by column header,
	// for those whose widths are set, as the user does by dragging the
	// handles between the column headers, which sends a change event.
	// The other columns have automatic widths.
	ColumnWidths map[string]float32

	// blank values for out-of-range rows
	BlankString string
	BlankFloat  float64
}

// check for interface impl
var (
	_ core.Lister        = (*TensorEditor)(nil)
	_ core.ColumnWidther = (*TensorEditor)(nil)
)

func (tb *TensorEditor) Init() {
	tb.ListBase.Init()
	tb.Layout.OddRow = true
	tb.Makers.Normal[0] = func(p *tree.Plan) { // TODO: reduce redundancy with ListBase Maker
		svi := tb.This.(core.Lister)
		svi.UpdateSliceSize()

		scrollTo := -1
		if tb.InitSelectedIndex >= 0 {
			_, rows := tb.SliceRowSelection()
			tb.SetSliceRowSelection(tb.SliceRow(tb.InitSelectedIndex), rows)
			scrollTo = tb.InitSelectedIndex
			tb.InitSelectedIndex = -1
		}
		if scrollTo >= 0 {
			tb.ScrollToIndex(scrollTo)
		}

		tb.UpdateStartSliceRow()
		tb.UpdateMaxWidths()

		tb.Updater(func() {
			if tb.Tensor.NumDims() == 1 {
				tb.Layout.TopZero = true
			}
			tb.UpdateStartSliceRow()
		})

		tb.MakeHeader(p)
		tb.MakeGrid(p, func(p *tree.Plan) {
			for i := 0; i < tb.VisibleRows; i++ {
				svi.MakeRow(p, i)
			}
		})
	}
}

func (tb *TensorEditor) GridSliceRow(i int) (si, vi int, invis bool) {
	si = tb.StartSliceRow + i
	vi = si
	invis = si >= tb.SliceSize
	if !tb.Layout.TopZero {
		vi = (tb.SliceSize - 1) - si
	}
	return
}

// StyleValue performs additional value widget styling
func (tb *TensorEditor) StyleValue(w core.Widget, s *styles.Style, row, col int) {
	if tb.columnWidth(col) > 0 { // see [core.ColumnWidther]
		s.SetTextWrap(false)
		return
	}
	if col >= len(tb.headerWidths) {
		return
	}
	// the header button has padding, and the handle after it
	hw := float32(tb.headerWidths[col]) + 4
	if len(tb.colMaxWidths) > col {
		hw = max(float32(tb.colMaxWidths[col]), hw)
	}
	hv := units.Ch(hw)
	s.Min.X.Value = max(s.Min.X.Value, hv.Convert(s.Min.X.Unit, &s.UnitContext).Value)
	s.SetTextWrap(false)
}

// SetTensor sets the source tensor that we are viewing,
// and then configures the display.
func (tb *TensorEditor) SetTensor(et tensor.Tensor) *TensorEditor {
	if et == nil {
		return nil
	}

	tb.Tensor = et
	tb.This.(core.Lister).UpdateSliceSize()
	tb.SetSliceBase()
	tb.Update()
	return tb
}

func (tb *TensorEditor) UpdateSliceSize() int {
	tb.SliceSize, tb.NCols, _, _ = tensor.Projection2DShape(tb.Tensor.Shape(), tensor.OnedRows(tb.Layout.OddRow))
	return tb.SliceSize
}

func (tb *TensorEditor) UpdateMaxWidths() {
	if len(tb.headerWidths) != tb.NCols {
		tb.headerWidths = make([]int, tb.NCols)
		tb.colMaxWidths = make([]int, tb.NCols)
	}
	if tb.SliceSize == 0 {
		return
	}
	_, isstr := tb.Tensor.(*tensor.String)
	for fli := range tb.NCols {
		tb.colMaxWidths[fli] = 0
		if !isstr {
			continue
		}
		mxw := 0
		for si := range tb.SliceSize {
			if isstr {
				str := tensor.Projection2DString(tb.Tensor, tensor.OnedRows(tb.Layout.OddRow), si, fli)
				mxw = max(mxw, len(str))
			} else {
				fval := tensor.Projection2DValue(tb.Tensor, tensor.OnedRows(tb.Layout.OddRow), si, fli)
				mxw = max(mxw, len(fmt.Sprintf("%g", fval)))
			}
		}
		tb.colMaxWidths[fli] = mxw
	}
}

func (tb *TensorEditor) MakeHeader(p *tree.Plan) {
	tree.AddAt(p, "header", func(w *core.Frame) {
		core.ToolbarStyles(w)
		w.FinalStyler(func(s *styles.Style) {
			s.Padding.Zero()
			s.Grow.Set(0, 0)
			s.Gap.Zero() // the widths of the columns include the gaps (see SizeFinal)
		})
		w.Maker(func(p *tree.Plan) {
			if tb.ShowIndexes {
				tree.AddAt(p, "_head-index", func(w *core.Text) { // TODO: is not working
					w.SetType(core.TextBodyMedium)
					w.Styler(func(s *styles.Style) {
						s.Align.Self = styles.Center
					})
					w.SetText("Index")
				})
			}
			for fli := range tb.NCols {
				hdr := tb.ColumnHeader(fli)
				tree.AddAt(p, headerName(fli, hdr), func(w *core.Button) {
					w.SetType(core.ButtonAction)
					w.Styler(func(s *styles.Style) {
						s.Justify.Content = styles.Start
					})
					w.Updater(func() {
						hdr := tb.ColumnHeader(fli)
						w.SetText(hdr).SetTooltip(hdr)
						tb.headerWidths[fli] = len(hdr)
					})
				})
				makeColumnHandle(p, &tb.ListBase, &tb.ColumnWidths, fli, hdr)
			}
		})
	})
}

func (tb *TensorEditor) ColumnHeader(col int) string {
	_, cc := tensor.Projection2DCoords(tb.Tensor.Shape(), tensor.OnedRows(tb.Layout.OddRow), 0, col)
	var sitxt strings.Builder
	for i, ccc := range cc {
		fmt.Fprintf(&sitxt, "%03d", ccc)
		if i < len(cc)-1 {
			sitxt.WriteString(",")
		}
	}
	return sitxt.String()
}

// columnWidth returns the width of the given column, in Dp,
// if it is set, or else 0, for the automatic width.
func (tb *TensorEditor) columnWidth(col int) float32 {
	if tb.Tensor == nil || col < 0 || col >= tb.NCols {
		return 0
	}
	return tb.ColumnWidths[tb.ColumnHeader(col)]
}

// ColumnWidthDots returns the width of the given column in dots,
// or 0 if it is automatic (see [core.ColumnWidther]).
func (tb *TensorEditor) ColumnWidthDots(col int) float32 {
	return columnWidthDots(&tb.ListBase, tb.columnWidth(col))
}

// SliceHeader returns the Frame header for slice grid
func (tb *TensorEditor) SliceHeader() *core.Frame {
	return tb.Child(0).(*core.Frame)
}

// RowWidgetNs returns number of widgets per row and offset for index label
func (tb *TensorEditor) RowWidgetNs() (nWidgPerRow, idxOff int) {
	nWidgPerRow = 1 + tb.NCols
	idxOff = 1
	if !tb.ShowIndexes {
		nWidgPerRow -= 1
		idxOff = 0
	}
	return
}

func (tb *TensorEditor) MakeRow(p *tree.Plan, i int) {
	svi := tb.This.(core.Lister)
	si, _, invis := svi.GridSliceRow(i)
	itxt := strconv.Itoa(i)

	if tb.ShowIndexes {
		tb.MakeGridIndex(p, i, si, itxt, invis)
	}

	_, isstr := tb.Tensor.(*tensor.String)
	for fli := range tb.NCols {
		valnm := fmt.Sprintf("value-%v.%v", fli, itxt)

		fval := float64(0)
		str := ""
		tree.AddNew(p, valnm, func() core.Value {
			if isstr {
				return core.NewValue(&str, "")
			} else {
				return core.NewValue(&fval, "")
			}
		}, func(w core.Value) {
			wb := w.AsWidget()
			tb.MakeValue(w, i)
			w.AsTree().SetProperty(core.ListColProperty, fli)
			if !tb.IsReadOnly() {
				wb.OnChange(func(e events.Event) {
					_, vi, invis := svi.GridSliceRow(i)
					if !invis {
						if isstr {
							tensor.Projection2DSetString(tb.Tensor, tensor.OnedRows(tb.Layout.OddRow), vi, fli, str)
						} else {
							tensor.Projection2DSet(tb.Tensor, tensor.OnedRows(tb.Layout.OddRow), vi, fli, fval)
						}
					}
					tb.This.(core.Lister).UpdateMaxWidths()
					tb.SendChange()
				})
			}
			wb.Updater(func() {
				_, vi, invis := svi.GridSliceRow(i)
				if !invis {
					if isstr {
						str = tensor.Projection2DString(tb.Tensor, tensor.OnedRows(tb.Layout.OddRow), vi, fli)
						core.Bind(&str, w)
					} else {
						fval = tensor.Projection2DValue(tb.Tensor, tensor.OnedRows(tb.Layout.OddRow), vi, fli)
						core.Bind(&fval, w)
					}
				} else {
					if isstr {
						core.Bind(tb.BlankString, w)
					} else {
						core.Bind(tb.BlankFloat, w)
					}
				}
				wb.SetReadOnly(tb.IsReadOnly())
				wb.SetState(!invis, states.Displayable)
				if svi.HasStyler() {
					w.Style()
				}
				if invis {
					wb.SetSelected(false)
				}
			})
		})
	}
}

func (tb *TensorEditor) HasStyler() bool { return false }

func (tb *TensorEditor) StyleRow(w core.Widget, idx, fidx int) {}

// GridRowFirstVisWidget returns the first visible widget for given row (could be
// index or not) -- false if out of range
func (tb *TensorEditor) GridRowFirstVisWidget(row int) (*core.WidgetBase, bool) {
	if !tb.IsGridRowInBounds(row) {
		return nil, false
	}
	nWidgPerRow, idxOff := tb.RowWidgetNs()
	lg := tb.ListGrid
	w := lg.Children[row*nWidgPerRow].(core.Widget).AsWidget()
	if w.Geom.TotalBBox != (image.Rectangle{}) {
		return w, true
	}
	ridx := nWidgPerRow * row
	for fli := range tb.NCols {
		w := lg.Child(ridx + idxOff + fli).(core.Widget).AsWidget()
		if w.Geom.TotalBBox != (image.Rectangle{}) {
			return w, true
		}
	}
	return nil, false
}

// GridRowGrabFocus grabs the focus for the first focusable widget in given row --
// returns that element or nil if not successful -- note: grid must have
// already rendered for focus to be grabbed!
func (tb *TensorEditor) GridRowGrabFocus(row int) *core.WidgetBase {
	if !tb.IsGridRowInBounds(row) || tb.InFocusGrab { // range check
		return nil
	}
	nWidgPerRow, idxOff := tb.RowWidgetNs()
	ridx := nWidgPerRow * row
	lg := tb.ListGrid
	// first check if we already have focus
	for fli := range tb.NCols {
		w := lg.Child(ridx + idxOff + fli).(core.Widget).AsWidget()
		if w.StateIs(states.Focused) || w.ContainsFocus() {
			return w
		}
	}
	tb.InFocusGrab = true
	defer func() { tb.InFocusGrab = false }()
	for fli := range tb.NCols {
		w := lg.Child(ridx + idxOff + fli).(core.Widget).AsWidget()
		if w.CanFocus() {
			w.SetFocus()
			return w
		}
	}
	return nil
}

/////// 	Header layout

func (tb *TensorEditor) SizeFinal() {
	tb.ListBase.SizeFinal()
	lg := tb.ListGrid
	sh := tb.SliceHeader()
	sizeHeader(&tb.ListBase, sh, tb.NCols)
	gsz := &lg.Geom.Size
	ksz := &sh.Geom.Size
	if gsz.Actual.Total.X > 0 {
		ksz.Actual.Total.X = gsz.Actual.Total.X
		ksz.Actual.Content.X = gsz.Actual.Content.X
		ksz.Alloc.Total.X = gsz.Alloc.Total.X
		ksz.Alloc.Content.X = gsz.Alloc.Content.X
	}
}

////////    Copy / Cut / Paste

// SaveCSV writes a tensor to a tab-separated-values (TSV) file.
// Outer-most dims are rows in the file, and inner-most is column --
// Reading just grabs all values and doesn't care about shape.
func (tb *TensorEditor) SaveCSV(filename core.Filename) error { //types:add
	return tensor.SaveCSV(tb.Tensor, fsx.Filename(filename), tensor.Tab)
}

// OpenCSV reads a tensor from a tab-separated-values (TSV) file.
// using the Go standard encoding/csv reader conforming
// to the official CSV standard.
// Reads all values and assigns as many as fit.
func (tb *TensorEditor) OpenCSV(filename core.Filename) error { //types:add
	return tensor.OpenCSV(tb.Tensor, fsx.Filename(filename), tensor.Tab)
}

func (tb *TensorEditor) MakeToolbar(p *tree.Plan) {
	if tb.Tensor == nil {
		return
	}
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(tb.OpenCSV).SetIcon(icons.Open)
		w.SetAfterFunc(func() { tb.Update() })
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(tb.SaveCSV).SetIcon(icons.Save)
		w.SetAfterFunc(func() { tb.Update() })
	})
}

func (tb *TensorEditor) MimeDataType() string {
	return fileinfo.DataCSV
}

// CopySelectToMime copies selected rows to mime data
func (tb *TensorEditor) CopySelectToMime() mimedata.Mimes {
	nitms := len(tb.SelectedIndexes())
	if nitms == 0 {
		return nil
	}
	// idx := tb.SelectedIndexesList(false) // ascending
	// var b bytes.Buffer
	// ix.WriteCSV(&b, tensor.Tab, table.Headers)
	// md := mimedata.NewTextBytes(b.Bytes())
	// md[0].Type = fileinfo.DataCsv
	// return md
	return nil
}

// FromMimeData returns records from csv of mime data
func (tb *TensorEditor) FromMimeData(md mimedata.Mimes) [][]string {
	var recs [][]string
	// for _, d := range md {
	// 	if d.Type == fileinfo.DataCSV {
	// 		b := bytes.NewBuffer(d.Data)
	// 		cr := csv.NewReader(b)
	// 		cr.Comma = tensor.Tab.Rune()
	// 		rec, err := cr.ReadAll()
	// 		if err != nil || len(rec) == 0 {
	// 			log.Printf("Error reading CSV from clipboard: %s\n", err)
	// 			return nil
	// 		}
	// 		recs = append(recs, rec...)
	// 	}
	// }
	return recs
}

// PasteAssign assigns mime data (only the first one!) to this idx
func (tb *TensorEditor) PasteAssign(md mimedata.Mimes, idx int) {
	// recs := tb.FromMimeData(md)
	// if len(recs) == 0 {
	// 	return
	// }
	// tb.Tensor.ReadCSVRow(recs[1], tb.Tensor.Indexes[idx])
	// tb.UpdateChange()
}

// PasteAtIndex inserts object(s) from mime data at (before) given slice index
// adds to end of table
func (tb *TensorEditor) PasteAtIndex(md mimedata.Mimes, idx int) {
	// recs := tb.FromMimeData(md)
	// nr := len(recs) - 1
	// if nr <= 0 {
	// 	return
	// }
	// tb.Tensor.InsertRows(idx, nr)
	// for ri := 0; ri < nr; ri++ {
	// 	rec := recs[1+ri]
	// 	rw := tb.Tensor.Indexes[idx+ri]
	// 	tb.Tensor.ReadCSVRow(rec, rw)
	// }
	// tb.SendChange()
	// tb.SelectIndexEvent(idx, events.SelectOne)
	// tb.Update()
}

//////// Search interface

// TextRunes returns any text content associated with the widget, to be used
// for Search for example. If this is nil, then it is excluded from search.
func (tb *TensorEditor) TextRunes() []rune {
	return nil
}

// Search returns text search results for this widget, searching for
// the find string with given case sensitivity. It is up to each widget
// to define the meaning of the Region line, char values for the matches.
// The bool return value indicates whether this widget handled the search,
// thereby excluding further searching within the elements under it.
func (tb *TensorEditor) Search(find string, useCase core.CaseSensitive) ([]textpos.Match, bool) {
	var results []textpos.Match
	_, isstr := tb.Tensor.(*tensor.String)
	for si := range tb.SliceSize { // the rows of the display
		rw := si
		if !tb.Layout.TopZero {
			rw = (tb.SliceSize - 1) - si
		}
		for fli := range tb.NCols {
			var str string
			if isstr {
				str = tensor.Projection2DString(tb.Tensor, tensor.OnedRows(tb.Layout.OddRow), rw, fli)
			} else {
				fval := tensor.Projection2DValue(tb.Tensor, tensor.OnedRows(tb.Layout.OddRow), rw, fli)
				str = fmt.Sprintf("%g", fval)
			}
			m := core.SearchRunes([]rune(str), find, useCase)
			if len(m) == 0 {
				continue
			}
			ln := si*tb.NCols + fli
			for i := range m {
				m[i].Region.Start.Line = ln
				m[i].Region.End.Line = ln
			}
			results = append(results, m...)
		}
	}
	return results, true
}

// HighlightMatches does highlighting of the given matches within this widget,
// where the matches are as returned from the Search method.
// Passing a nil causes matches to be reset.
// Any existing highlighting should always be reset first regardless.
// The bool return value indicates whether this widget handled the search,
// thereby excluding further searching within the elements under it.
func (tb *TensorEditor) HighlightMatches(matches []textpos.Match) bool {
	nWidgPerRow, idxOff := tb.RowWidgetNs()
	lg := tb.ListGrid
	for i := range tb.VisibleRows {
		ridx := nWidgPerRow * i
		for fli := range tb.NCols {
			w := lg.Child(ridx + idxOff + fli).(core.Widget)
			w.SelectMatch(matches, 0, core.SelectNoScroll, core.SelectReset)
			w.HighlightMatches(nil) // reset
		}
	}
	if matches == nil {
		return true
	}
	for _, m := range matches {
		ln := m.Region.Start.Line
		rw := ln / tb.NCols
		if rw < tb.StartSliceRow || rw >= tb.StartSliceRow+tb.VisibleRows {
			continue
		}
		ridx := nWidgPerRow * (rw - tb.StartSliceRow)
		fli := ln % tb.NCols
		w := lg.Child(ridx + idxOff + fli).(core.Widget)
		w.HighlightMatches([]textpos.Match{m})
	}
	return true
}

// SelectMatch selects match at given index from among those returned
// from the Search method. scroll = scroll widget into view.
// reset = clear selection instead of selecting.
func (tb *TensorEditor) SelectMatch(matches []textpos.Match, index int, scroll core.SelectionScroll, reset core.SelectionReset) {
	nWidgPerRow, idxOff := tb.RowWidgetNs()
	match := matches[index]
	lg := tb.ListGrid
	ln := match.Region.Start.Line
	rw := ln / tb.NCols
	if rw < tb.StartSliceRow || rw >= tb.StartSliceRow+tb.VisibleRows {
		if reset == core.SelectReset || scroll == core.SelectNoScroll {
			return
		}
		tb.ScrollToIndex(rw)
		tb.HighlightMatches(matches)
	}
	if rw < tb.StartSliceRow || rw >= tb.StartSliceRow+tb.VisibleRows { // shouldn't happen
		return
	}
	ridx := nWidgPerRow * (rw - tb.StartSliceRow)
	fli := ln % tb.NCols
	w := lg.Child(ridx + idxOff + fli).(core.Widget)
	w.SelectMatch(matches, index, core.SelectNoScroll, reset)
}
