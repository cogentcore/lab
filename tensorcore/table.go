// Copyright (c) 2023, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

// Package tensorcore provides GUI Cogent Core widgets for tensor types.
package tensorcore

//go:generate core generate

import (
	"bytes"
	"encoding/csv"
	"fmt"
	"image"
	"log"
	"maps"
	"slices"
	"strconv"
	"strings"

	"cogentcore.org/core/base/errors"
	"cogentcore.org/core/base/fileinfo"
	"cogentcore.org/core/base/fileinfo/mimedata"
	"cogentcore.org/core/base/translate"
	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/icons"
	"cogentcore.org/core/styles"
	"cogentcore.org/core/styles/states"
	"cogentcore.org/core/styles/units"
	"cogentcore.org/core/text/textpos"
	"cogentcore.org/core/tree"
	"cogentcore.org/lab/table"
	"cogentcore.org/lab/tensor"
)

// Table provides a GUI widget for representing [table.Table] values.
type Table struct {
	core.ListBase

	// Table is the table that we're a view of.
	Table *table.Table `set:"-"`

	// GridStyle has global grid display styles. GridStylers on the Table
	// are applied to this on top of defaults.
	GridStyle GridStyle `set:"-"`

	// ColumnGridStyle has per column grid display styles.
	ColumnGridStyle map[int]*GridStyle `set:"-"`

	// sorts are the columns that the table is sorted by, the first first:
	// the rows with equal values in a column are sorted by the next one.
	sorts []tableSort

	// ColumnWidths are the widths of the columns, in Dp, by column name,
	// for those whose widths are set, as the user does by dragging the
	// handles between the column headers, which sends a change event.
	// The other columns have automatic widths.
	ColumnWidths map[string]float32

	// number of columns in table (as of last update).
	nCols int `edit:"-"`

	// headerWidths has number of characters in each header, per visfields.
	headerWidths []int `copier:"-" display:"-" json:"-" xml:"-"`

	// colMaxWidths records maximum width in chars of string type fields.
	colMaxWidths []int `set:"-" copier:"-" json:"-" xml:"-"`

	// blank values for out-of-range rows.
	blankString string
	blankFloat  float64

	// blankCells has per column blank tensor cells.
	blankCells map[int]*tensor.Float64 `set:"-"`
}

// check for interface impl
// tableSort is a column that a [Table] is sorted by.
type tableSort struct {
	// index is the index of the column.
	index int

	// down is whether it is sorted down (descending).
	down bool
}

var (
	_ core.Lister        = (*Table)(nil)
	_ core.ColumnWidther = (*Table)(nil)
)

func (tb *Table) Init() {
	tb.ListBase.Init()
	tb.GridStyle.Defaults()
	tb.ColumnGridStyle = map[int]*GridStyle{}
	tb.blankCells = map[int]*tensor.Float64{}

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

// GridSliceRow returns the row of the table shown in the given grid row,
// the index of the row in the table data (see [table.Table.RowIndex]),
// and whether the grid row is past the end, and so invisible.
func (tb *Table) GridSliceRow(i int) (si, vi int, invis bool) {
	si = tb.StartSliceRow + i
	vi = -1
	if si < tb.Table.NumRows() {
		vi = tb.Table.RowIndex(si)
	}
	invis = vi < 0
	return
}

// StyleValue performs additional value widget styling
func (tb *Table) StyleValue(w core.Widget, s *styles.Style, row, col int) {
	if tb.columnWidth(col) > 0 { // see [core.ColumnWidther]
		s.SetTextWrap(false)
		return
	}
	if col >= len(tb.headerWidths) {
		return
	}
	// the header button has padding, the space of the sort indicator,
	// and the handle after it
	hw := float32(tb.headerWidths[col]) + 7
	if len(tb.colMaxWidths) > col {
		hw = max(float32(tb.colMaxWidths[col]), hw)
	}
	hv := units.Ch(1.1 * hw) // 1.1 works
	s.Min.X.Value = max(s.Min.X.Value, hv.Convert(s.Min.X.Unit, &s.UnitContext).Value)
	s.SetTextWrap(false)
}

// SetTable sets the source table that we are viewing, using a sequential view,
// and then configures the display. If it is the table that is already
// viewed, as when its data are updated, the scroll position and the
// selection are kept.
func (tb *Table) SetTable(dt *table.Table) *Table {
	same := dt != nil && tb.Table != nil && tb.Table.Columns == dt.Columns
	start := tb.StartSliceRow
	selected, selection := tb.SliceRowSelection()
	selection = maps.Clone(selection)
	if dt == nil {
		tb.Table = nil
	} else {
		tb.Table = table.NewView(dt)
		tb.GridStyle.ApplyStylersFrom(tb.Table)
	}
	tb.This.(core.Lister).UpdateSliceSize()
	tb.SetSliceBase()
	if same {
		tb.StartSliceRow = start
		tb.SetSliceRowSelection(selected, selection)
	}
	tb.Update()
	return tb
}

// SetSlice sets the source table to a [table.NewSliceTable]
// from the given slice.
func (tb *Table) SetSlice(sl any) *Table {
	return tb.SetTable(errors.Log1(table.NewSliceTable(sl)))
}

// AsyncUpdateTable updates the display for asynchronous updating from
// other goroutines. Also updates indexview (calling Sequential).
func (tb *Table) AsyncUpdateTable() {
	tb.AsyncLock()
	tb.Table.Sequential()
	tb.ScrollToIndexNoUpdate(tb.SliceSize - 1)
	tb.Update()
	tb.AsyncUnlock()
}

func (tb *Table) UpdateSliceSize() int {
	tb.Table.ValidIndexes() // table could have changed
	if tb.Table.NumRows() == 0 {
		tb.Table.Sequential()
	}
	tb.SliceSize = tb.Table.NumRows()
	tb.nCols = tb.Table.NumColumns()
	return tb.SliceSize
}

func (tb *Table) UpdateMaxWidths() {
	if len(tb.headerWidths) != tb.nCols {
		tb.headerWidths = make([]int, tb.nCols)
		tb.colMaxWidths = make([]int, tb.nCols)
	}

	if tb.SliceSize == 0 {
		return
	}
	for fli := range tb.nCols {
		tb.colMaxWidths[fli] = 0
		col := tb.Table.Columns.Values[fli]
		stsr, isstr := col.(*tensor.String)

		if !isstr {
			continue
		}
		mxw := 0
		nr := tb.Table.NumRows()
		for r := range nr {
			sval := stsr.StringRow(r, 0)
			mxw = max(mxw, len(sval))
		}
		tb.colMaxWidths[fli] = mxw
	}
}

func (tb *Table) MakeHeader(p *tree.Plan) {
	tree.AddAt(p, "header", func(w *core.Frame) {
		core.ToolbarStyles(w)
		w.FinalStyler(func(s *styles.Style) {
			s.Display = styles.Flex // note: ToolbarStyles sets to None if no children, which can happen transiently in tables -- it doesn't recover from that.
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
			for fli := range tb.nCols {
				field := tb.Table.Columns.Keys[fli]
				tree.AddAt(p, headerName(fli, field), func(w *core.Button) {
					w.SetType(core.ButtonAction)
					w.Styler(func(s *styles.Style) {
						s.Justify.Content = styles.Start
					})
					w.OnClick(func(e events.Event) {
						if e.SelectMode() == events.SelectOne {
							tb.SortColumn(fli)
						} else { // shift or command (control) click
							tb.AddSortColumn(fli)
						}
					})
					if tb.Table.Columns.Values[fli].NumDims() > 1 {
						w.AddContextMenu(func(m *core.Scene, pos image.Point) {
							core.NewButton(m).SetText("Edit grid style").SetIcon(icons.Edit).
								OnClick(func(e events.Event) {
									tb.EditGridStyle(fli)
								})
						})
					}
					w.Updater(func() {
						field := tb.Table.Columns.Keys[fli]
						w.SetText(field).SetTooltip(translate.Mark("(click to sort by; shift / ctrl to add to sort)") + " " + field)
						tb.headerWidths[fli] = len(field)
						rank, down := tb.sortOf(fli)
						if rank >= 0 && len(tb.sorts) > 1 { // the order of the sort
							w.SetText(field + superscriptDigits(rank+1))
						}
						if rank >= 0 {
							if down {
								w.SetIndicator(icons.KeyboardArrowDown)
							} else {
								w.SetIndicator(icons.KeyboardArrowUp)
							}
						} else {
							w.SetIndicator(icons.Blank)
						}
					})
				})
				makeColumnHandle(p, &tb.ListBase, &tb.ColumnWidths, fli, field)
			}
		})
	})
}

// columnWidth returns the width of the given column, in Dp,
// if it is set, or else 0, for the automatic width.
func (tb *Table) columnWidth(col int) float32 {
	if tb.Table == nil || col < 0 || col >= tb.nCols {
		return 0
	}
	return tb.ColumnWidths[tb.Table.Columns.Keys[col]]
}

// ColumnWidthDots returns the width of the given column in dots,
// or 0 if it is automatic (see [core.ColumnWidther]).
func (tb *Table) ColumnWidthDots(col int) float32 {
	return columnWidthDots(&tb.ListBase, tb.columnWidth(col))
}

// SliceHeader returns the Frame header for slice grid
func (tb *Table) SliceHeader() *core.Frame {
	return tb.Child(0).(*core.Frame)
}

// RowWidgetNs returns number of widgets per row and offset for index label
func (tb *Table) RowWidgetNs() (nWidgPerRow, idxOff int) {
	nWidgPerRow = 1 + tb.nCols
	idxOff = 1
	if !tb.ShowIndexes {
		nWidgPerRow -= 1
		idxOff = 0
	}
	return
}

func (tb *Table) MakeRow(p *tree.Plan, i int) {
	svi := tb.This.(core.Lister)
	si, _, invis := svi.GridSliceRow(i)
	itxt := strconv.Itoa(i)

	if tb.ShowIndexes {
		tb.MakeGridIndex(p, i, si, itxt, invis)
	}

	for fli := range tb.nCols {
		col := tb.Table.Columns.Values[fli]
		valnm := fmt.Sprintf("value-%v.%v", fli, itxt)

		_, isstr := col.(*tensor.String)
		if col.NumDims() == 1 {
			str := ""
			fval := float64(0)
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
								col.SetString1D(str, vi)
							} else {
								col.SetFloat1D(fval, vi)
							}
						}
						tb.This.(core.Lister).UpdateMaxWidths()
						tb.SendChange()
					})
				}
				wb.Updater(func() {
					col := tb.Table.Columns.Values[fli]
					_, vi, invis := svi.GridSliceRow(i)
					if !invis {
						if isstr {
							str = col.String1D(vi)
							core.Bind(&str, w)
							wb.SetTooltip(str)
						} else {
							fval = col.Float1D(vi)
							wb.SetTooltip(fmt.Sprintf("%g", fval))
							core.Bind(&fval, w)
						}
					} else {
						wb.SetTooltip("")
						if isstr {
							core.Bind(tb.blankString, w)
						} else {
							core.Bind(tb.blankFloat, w)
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
		} else {
			tree.AddAt(p, valnm, func(w *TensorGrid) {
				w.SetReadOnly(tb.IsReadOnly())
				wb := w.AsWidget()
				w.SetProperty(core.ListRowProperty, i)
				w.SetProperty(core.ListColProperty, fli)
				w.Styler(func(s *styles.Style) {
					s.Grow.Set(0, 0)
				})
				wb.Updater(func() {
					si, vi, invis := svi.GridSliceRow(i)
					var cell tensor.Tensor
					if invis {
						cell = tb.blankCell(fli, col)
					} else {
						cell = col.RowTensor(vi)
					}
					wb.ValueTitle = tb.ValueTitle + "[" + strconv.Itoa(si) + "]"
					w.SetState(!invis, states.Displayable)
					w.SetTensor(cell)
					w.GridStyle = *tb.GetColumnGridStyle(fli)
				})
			})
		}
	}
}

// blankCell returns tensor blanks for given tensor col
func (tb *Table) blankCell(cidx int, col tensor.Tensor) *tensor.Float64 {
	if ctb, has := tb.blankCells[cidx]; has {
		return ctb
	}
	ctb := tensor.New[float64](col.ShapeSizes()[1:]...).(*tensor.Float64) // the shape of a cell
	tb.blankCells[cidx] = ctb
	return ctb
}

// GetColumnGridStyle gets grid style for given column.
func (tb *Table) GetColumnGridStyle(col int) *GridStyle {
	if ctd, has := tb.ColumnGridStyle[col]; has {
		return ctd
	}
	ctd := &GridStyle{}
	*ctd = tb.GridStyle
	if tb.Table != nil {
		cl := tb.Table.Columns.Values[col]
		ctd.ApplyStylersFrom(cl)
	}
	return ctd
}

// NewAt inserts a new blank element at given index in the slice -- -1
// means the end
func (tb *Table) NewAt(idx int) {
	tb.NewAtSelect(idx)

	tb.Table.InsertRows(idx, 1)

	tb.SelectIndexEvent(idx, events.SelectOne)
	tb.Update()
	tb.IndexGrabFocus(idx)
}

// DeleteAt deletes element at given index from slice
func (tb *Table) DeleteAt(idx int) {
	if idx < 0 || idx >= tb.SliceSize {
		return
	}
	tb.DeleteAtSelect(idx)
	tb.Table.DeleteRows(idx, 1)
	tb.Update()
}

// SortColumn sorts the table by the given column alone, as by clicking on
// its header: it goes through the cycle of up (ascending), down, and not
// sorted, in the original order of the rows. A column index of -1 is not
// sorted.
func (tb *Table) SortColumn(fldIndex int) {
	rank, down := tb.sortOf(fldIndex)
	tb.sorts = nil
	switch {
	case fldIndex < 0:
	case rank < 0:
		tb.sorts = []tableSort{{index: fldIndex}}
	case !down:
		tb.sorts = []tableSort{{index: fldIndex, down: true}}
	}
	tb.sortTable()
	tb.Update() // requires full update due to sort button icon
}

// AddSortColumn adds the given column to the columns that the table is
// sorted by, after them, as by shift (or command) clicking on its header,
// so that the rows with equal values in the other columns are sorted by
// it. If it is already sorted by, it goes through the cycle of up
// (ascending), down, and not sorted, in its place.
func (tb *Table) AddSortColumn(fldIndex int) {
	rank, down := tb.sortOf(fldIndex)
	switch {
	case fldIndex < 0:
		return
	case rank < 0:
		tb.sorts = append(tb.sorts, tableSort{index: fldIndex})
	case !down:
		tb.sorts[rank].down = true
	default:
		tb.sorts = slices.Delete(tb.sorts, rank, rank+1)
	}
	tb.sortTable()
	tb.Update()
}

// sortOf returns the rank of the given column in the sorting, from 0, or
// -1 if it is not sorted by, and whether it is sorted down.
func (tb *Table) sortOf(fldIndex int) (int, bool) {
	for i, st := range tb.sorts {
		if st.index == fldIndex {
			return i, st.down
		}
	}
	return -1, false
}

// sortTable sorts the indexes of the table by the sort columns, from the
// original order of the rows, so that rows that are equal in all of them
// are in that order (the rows that are filtered out stay out).
func (tb *Table) sortTable() {
	tb.sorts = slices.DeleteFunc(tb.sorts, func(st tableSort) bool {
		return st.index < 0 || st.index >= tb.Table.NumColumns()
	})
	tb.Table.SortIndexes()
	if len(tb.sorts) == 0 {
		return
	}
	// the columns, without the indexes (see [table.Table.SortColumnIndexes])
	cols := make([]tensor.Values, len(tb.sorts))
	for k, st := range tb.sorts {
		cols[k] = tb.Table.Columns.Values[st.index]
	}
	tb.Table.SortStableFunc(func(dt *table.Table, i, j int) int {
		for k, cl := range cols {
			up := tensor.SortOrder(!tb.sorts[k].down)
			var v int
			if cl.IsString() {
				v = tensor.CompareAscending(cl.StringRow(i, 0), cl.StringRow(j, 0), up)
			} else {
				v = tensor.CompareAscending(cl.FloatRow(i, 0), cl.FloatRow(j, 0), up)
			}
			if v != 0 {
				return v
			}
		}
		return 0
	})
}

// superscriptDigits returns the given number in superscript digits.
func superscriptDigits(n int) string {
	digits := []rune("⁰¹²³⁴⁵⁶⁷⁸⁹")
	var b strings.Builder
	for _, c := range strconv.Itoa(n) {
		b.WriteRune(digits[c-'0'])
	}
	return b.String()
}

// updateFrom runs the given function, which updates the given widget,
// from the event handling of the given other widget, as of a dialog. A
// dialog can be in a new window, whose event loop does not have the lock
// of the window of the widget: the function then runs with that lock in
// another goroutine, so that neither window waits on the other.
func updateFrom(w, from core.Widget, f func()) {
	wb, fb := w.AsWidget(), from.AsWidget()
	if wb.Scene == nil || fb.Scene == nil || wb.Scene.RenderWindow() == fb.Scene.RenderWindow() {
		f()
		return
	}
	go func() {
		if wb.AsyncLockIfShown() {
			defer wb.AsyncUnlock()
			f()
		}
	}()
}

// EditGridStyle shows an editor dialog for grid style for given column index.
func (tb *Table) EditGridStyle(col int) {
	ctd := tb.GetColumnGridStyle(col)
	d := core.NewBody("Tensor grid style")
	fm := core.NewForm(d).SetStruct(ctd)
	fm.OnChange(func(e events.Event) {
		updateFrom(tb, fm, func() {
			tb.ColumnGridStyle[col] = ctd
			tb.Update()
		})
	})
	core.NewButton(d).SetText("Edit global style").SetIcon(icons.Edit).
		OnClick(func(e events.Event) {
			tb.EditGlobalGridStyle()
		})
	d.RunWindowDialog(tb)
}

// EditGlobalGridStyle shows an editor dialog for global grid styles.
func (tb *Table) EditGlobalGridStyle() {
	d := core.NewBody("Tensor grid style")
	fm := core.NewForm(d).SetStruct(&tb.GridStyle)
	fm.OnChange(func(e events.Event) {
		updateFrom(tb, fm, tb.Update)
	})
	d.RunWindowDialog(tb)
}

func (tb *Table) HasStyler() bool { return false }

func (tb *Table) StyleRow(w core.Widget, idx, fidx int) {}

// SortFieldName returns the names of the columns that the table is sorted
// by, each with :up or :down for ascending or descending sorting, separated
// by commas, as "Name:up" or "Name:up,Value:down", or "" if it is not
// sorted.
func (tb *Table) SortFieldName() string {
	var names []string
	for _, st := range tb.sorts {
		if st.index < 0 || st.index >= tb.nCols {
			continue
		}
		nm := tb.Table.Columns.Keys[st.index]
		if st.down {
			nm += ":down"
		} else {
			nm += ":up"
		}
		names = append(names, nm)
	}
	return strings.Join(names, ",")
}

// SetSortFieldName sets the sorting, as from [Table.SortFieldName]: the
// names of columns, each optionally with :up (the default) or :down,
// separated by commas, and sorts the table. Columns that it does not have
// are ignored, and "" is no sorting.
func (tb *Table) SetSortFieldName(nm string) {
	tb.sorts = nil
	for _, f := range strings.Split(nm, ",") {
		name, dir, _ := strings.Cut(strings.TrimSpace(f), ":")
		for fli := range tb.nCols {
			if tb.Table.Columns.Keys[fli] == name {
				if rank, _ := tb.sortOf(fli); rank < 0 {
					tb.sorts = append(tb.sorts, tableSort{index: fli, down: dir == "down"})
				}
				break
			}
		}
	}
	tb.sortTable()
}

// GridRowFirstVisWidget returns the first visible widget for given row (could be
// index or not) -- false if out of range
func (tb *Table) GridRowFirstVisWidget(row int) (*core.WidgetBase, bool) {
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
	for fli := range tb.nCols {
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
func (tb *Table) GridRowGrabFocus(row int) *core.WidgetBase {
	if !tb.IsGridRowInBounds(row) || tb.InFocusGrab { // range check
		return nil
	}
	nWidgPerRow, idxOff := tb.RowWidgetNs()
	ridx := nWidgPerRow * row
	lg := tb.ListGrid
	// first check if we already have focus
	for fli := range tb.nCols {
		w := lg.Child(ridx + idxOff + fli).(core.Widget).AsWidget()
		if w.StateIs(states.Focused) || w.ContainsFocus() {
			return w
		}
	}
	tb.InFocusGrab = true
	defer func() { tb.InFocusGrab = false }()
	for fli := range tb.nCols {
		w := lg.Child(ridx + idxOff + fli).(core.Widget).AsWidget()
		if w.CanFocus() {
			w.SetFocus()
			return w
		}
	}
	return nil
}

//////// Header layout

func (tb *Table) SizeFinal() {
	tb.ListBase.SizeFinal()
	lg := tb.ListGrid
	sh := tb.SliceHeader()
	sizeHeader(&tb.ListBase, sh, tb.nCols)
	gsz := &lg.Geom.Size
	ksz := &sh.Geom.Size
	if gsz.Actual.Total.X > 0 {
		ksz.Actual.Total.X = gsz.Actual.Total.X
		ksz.Actual.Content.X = gsz.Actual.Content.X
		ksz.Alloc.Total.X = gsz.Alloc.Total.X
		ksz.Alloc.Content.X = gsz.Alloc.Content.X
	}
}

// SelectedColumnStrings returns the string values of given column name.
func (tb *Table) SelectedColumnStrings(colName string) []string {
	dt := tb.Table
	jis := tb.SelectedIndexes()
	if len(jis) == 0 || dt == nil {
		return nil
	}
	var s []string
	col := dt.Column(colName)
	for _, i := range jis {
		v := col.StringRow(i, 0)
		s = append(s, v)
	}
	return s
}

////////  Copy / Cut / Paste

func (tb *Table) MakeToolbar(p *tree.Plan) {
	if tb.Table == nil {
		return
	}
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(tb.Table.AddRows).SetIcon(icons.Add)
		w.SetAfterFunc(func() { tb.Update() })
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(tb.Table.SortColumns).SetText("Sort").SetIcon(icons.Sort)
		w.SetAfterFunc(func() { tb.Update() })
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(tb.Table.FilterString).SetText("Filter").SetIcon(icons.FilterAlt)
		w.SetAfterFunc(func() { tb.Update() })
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(tb.Table.Sequential).SetText("Unfilter").SetIcon(icons.FilterAltOff)
		w.SetAfterFunc(func() { tb.Update() })
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(tb.Table.OpenCSV).SetIcon(icons.Open)
		w.SetAfterFunc(func() { tb.Update() })
	})
	tree.Add(p, func(w *core.FuncButton) {
		w.SetFunc(tb.Table.SaveCSV).SetIcon(icons.Save)
		w.SetAfterFunc(func() { tb.Update() })
	})
}

func (tb *Table) MimeDataType() string {
	return fileinfo.DataCSV
}

// CopySelectToMime copies selected rows to mime data
func (tb *Table) CopySelectToMime() mimedata.Mimes {
	nitms := len(tb.SelectedIndexes())
	if nitms == 0 {
		return nil
	}
	ix := table.NewView(tb.Table)
	idx := tb.SelectedIndexes()
	iidx := make([]int, len(idx))
	for i, di := range idx {
		iidx[i] = tb.Table.RowIndex(di)
	}
	ix.Indexes = iidx
	var b bytes.Buffer
	ix.WriteCSV(&b, tensor.Tab, table.Headers)
	md := mimedata.NewTextBytes(b.Bytes())
	md[0].Type = fileinfo.DataCSV
	return md
}

// FromMimeData returns records from csv of mime data
func (tb *Table) FromMimeData(md mimedata.Mimes) [][]string {
	var recs [][]string
	for _, d := range md {
		if d.Type == fileinfo.DataCSV {
			b := bytes.NewBuffer(d.Data)
			cr := csv.NewReader(b)
			cr.Comma = tensor.Tab.Rune()
			rec, err := cr.ReadAll()
			if err != nil || len(rec) == 0 {
				log.Printf("Error reading CSV from clipboard: %s\n", err)
				return nil
			}
			recs = append(recs, rec...)
		}
	}
	return recs
}

// PasteAssign assigns mime data (only the first one!) to this idx
func (tb *Table) PasteAssign(md mimedata.Mimes, idx int) {
	recs := tb.FromMimeData(md)
	if len(recs) == 0 {
		return
	}
	tb.Table.ReadCSVRow(recs[1], tb.Table.RowIndex(idx))
	tb.UpdateChange()
}

// PasteAtIndex inserts object(s) from mime data at (before) given slice index
// adds to end of table
func (tb *Table) PasteAtIndex(md mimedata.Mimes, idx int) {
	recs := tb.FromMimeData(md)
	nr := len(recs) - 1
	if nr <= 0 {
		return
	}
	tb.Table.InsertRows(idx, nr)
	for ri := range nr {
		rec := recs[1+ri]
		rw := tb.Table.RowIndex(idx + ri)
		tb.Table.ReadCSVRow(rec, rw)
	}
	tb.SendChange()
	tb.SelectIndexEvent(idx, events.SelectOne)
	tb.Update()
}

//////// Search interface

// TextRunes returns any text content associated with the widget, to be used
// for Search for example. If this is nil, then it is excluded from search.
func (tb *Table) TextRunes() []rune {
	return nil
}

// Search returns text search results for this widget, searching for
// the find string with given case sensitivity. It is up to each widget
// to define the meaning of the Region line, char values for the matches.
// The bool return value indicates whether this widget handled the search,
// thereby excluding further searching within the elements under it.
func (tb *Table) Search(find string, useCase core.CaseSensitive) ([]textpos.Match, bool) {
	var results []textpos.Match
	nr := tb.Table.NumRows()
	for rw := range nr {
		for fli := range tb.nCols {
			str := tb.Table.Columns.Values[fli].StringRow(tb.Table.RowIndex(rw), 0) // the row of the view
			m := core.SearchRunes([]rune(str), find, useCase)
			if len(m) == 0 {
				continue
			}
			ln := rw*tb.nCols + fli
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
func (tb *Table) HighlightMatches(matches []textpos.Match) bool {
	nWidgPerRow, idxOff := tb.RowWidgetNs()
	lg := tb.ListGrid
	for i := range tb.VisibleRows {
		ridx := nWidgPerRow * i
		for fli := range tb.nCols {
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
		rw := ln / tb.nCols
		if rw < tb.StartSliceRow || rw >= tb.StartSliceRow+tb.VisibleRows {
			continue
		}
		ridx := nWidgPerRow * (rw - tb.StartSliceRow)
		fli := ln % tb.nCols
		w := lg.Child(ridx + idxOff + fli).(core.Widget)
		w.HighlightMatches([]textpos.Match{m})
	}
	return true
}

// SelectMatch selects match at given index from among those returned
// from the Search method. scroll = scroll widget into view.
// reset = clear selection instead of selecting.
func (tb *Table) SelectMatch(matches []textpos.Match, index int, scroll core.SelectionScroll, reset core.SelectionReset) {
	nWidgPerRow, idxOff := tb.RowWidgetNs()
	match := matches[index]
	lg := tb.ListGrid
	ln := match.Region.Start.Line
	rw := ln / tb.nCols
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
	fli := ln % tb.nCols
	w := lg.Child(ridx + idxOff + fli).(core.Widget)
	w.SelectMatch(matches, index, core.SelectNoScroll, reset)
}
