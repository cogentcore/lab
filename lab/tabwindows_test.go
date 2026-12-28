// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lab

import (
	"testing"
	"time"

	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/system"
	"cogentcore.org/lab/plot"
	"cogentcore.org/lab/plotcore"
	"cogentcore.org/lab/table"
	"cogentcore.org/lab/tensor"
	"cogentcore.org/lab/tensorcore"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tabLabels returns the names of the tabs in the window of the given tabs.
func tabLabels(ts *Tabs) []string {
	var labels []string
	for i := range ts.NumTabs() {
		fr, _ := ts.TabAtIndex(i)
		labels = append(labels, fr.Name)
	}
	return labels
}

// runWindow runs a window of the given body, and waits until it is shown.
func runWindow(t *testing.T, b *core.Body) {
	t.Helper()
	b.NewWindow().Run()
	require.Eventually(t, func() bool {
		if !b.AsyncLockIfShown() {
			return false
		}
		b.AsyncUnlock()
		return true
	}, 5*time.Second, 5*time.Millisecond)
}

// dragOut moves the tab with the given label into a new window, as when it is
// dragged out of the window, and returns the tabs of the new window.
func dragOut(t *testing.T, ts *Tabs, label string) *Tabs {
	t.Helper()
	ts.AsyncLock()
	nb := core.NewBody(label)
	ct := ts.DragToWindow(nb)
	require.NotNil(t, ct)
	fr := ts.Tabs.TabByName(label)
	require.NotNil(t, fr)
	assert.Equal(t, 0, ts.MoveTabTo(fr.IndexInParent(), ct, 0))
	nb.NewWindow().Run()
	ts.AsyncUnlock()
	nt := ct.This.(*Tabs)
	require.True(t, nt.lockWindow(), "shown")
	nt.AsyncUnlock()
	return nt
}

// newWindowTabs returns tabs with a table, a plot, and a grid, in a window.
func newWindowTabs(t *testing.T) (*core.Body, *Tabs, *table.Table) {
	if core.TheApp.Platform() == system.Web {
		t.Skip("there is one window")
	}
	t.Cleanup(core.TrackWindows())
	b := core.NewBody("main")
	ts := NewTabs(b)
	dt := newTabsTable()
	plot.SetStyler(dt.Column("Y"), func(s *plot.Style) { s.On = true })
	ts.TensorTable("table", dt)
	ts.PlotTable("plot", dt)
	ts.TensorGrid("grid", tensor.NewFloat64(3, 3))
	runWindow(t, b)
	return b, ts, dt
}

// TestTabsWindow tests that a tab dragged into a new window is still found
// and updated by its label in the original tabs, and that it goes back to them
// when its window is closed.
func TestTabsWindow(t *testing.T) {
	b, ts, dt := newWindowTabs(t)
	pl := TabAt[*plotcore.Editor](ts, "plot")
	require.NotNil(t, pl)
	nt := dragOut(t, ts, "plot")
	assert.NotSame(t, b.Scene, nt.Scene)

	// from another goroutine, as a sim that is running
	assert.Same(t, pl, ts.GoUpdatePlot("plot"))

	core.Locked(b, func() {
		assert.Equal(t, []string{"table", "grid"}, tabLabels(ts))
		assert.Same(t, pl, TabAt[*plotcore.Editor](ts, "plot"))
		assert.Same(t, pl, ts.PlotTable("plot", dt), "recycled in its window")
		assert.Same(t, pl, ts.UpdatePlot("plot"))
		assert.NotNil(t, ts.TabUpdateRender("plot"))
		assert.NotNil(t, ts.SelectTabByName("plot"))
		assert.Equal(t, 2, ts.NumTabs(), "no other one")

		// with all of the windows locked, which the methods then do not
		unlock := ts.LockWindows()
		dt.SetNumRows(6)
		assert.Same(t, pl, ts.PlotTable("plot", dt))
		unlock()
		assert.False(t, nt.locked.Load())
	})()

	// the tabs of the new window only have their own
	core.Locked(nt, func() {
		assert.Equal(t, []string{"plot"}, tabLabels(nt))
		assert.Nil(t, nt.TabByName("table"))
		assert.Same(t, nt, ts.windowOf(pl))
		pl.PlotTableFunc("stats", dt) // as from its toolbar
		assert.Equal(t, []string{"plot", "stats"}, tabLabels(nt))
	})()

	core.Locked(nt, func() { assert.False(t, nt.Scene.Close(), "first returns its tabs") })()
	assert.Eventually(t, func() bool { return len(ts.otherWindows()) == 0 }, 5*time.Second, 10*time.Millisecond)
	core.Locked(b, func() {
		assert.Equal(t, []string{"table", "grid", "plot", "stats"}, tabLabels(ts))
		assert.Same(t, pl, TabAt[*plotcore.Editor](ts, "plot"))
		assert.Same(t, b.Scene, pl.Scene)
		assert.True(t, ts.DeleteTab("stats"))
		assert.False(t, ts.DeleteTab("stats"))
	})()
	assert.Same(t, pl, ts.GoUpdatePlot("plot"))
}

// TestTabsWindows tests several windows, one made from another, and that
// they are closed with the window of the original tabs.
func TestTabsWindows(t *testing.T) {
	b, ts, _ := newWindowTabs(t)
	w1 := dragOut(t, ts, "table")
	core.Locked(w1, func() { w1.TensorGrid("other", tensor.NewFloat64(2, 2)) })()
	w2 := dragOut(t, w1, "other")
	assert.Same(t, ts, w2.main)
	assert.Equal(t, []*Tabs{w1, w2}, ts.otherWindows())
	core.Locked(b, func() {
		assert.NotNil(t, TabAt[*tensorcore.TensorGrid](ts, "other"))
		assert.True(t, ts.DeleteTab("other"))
		assert.Nil(t, ts.TabByName("other"))
		assert.Equal(t, []string{"plot", "grid"}, tabLabels(ts))
		b.Close()
	})()
	closed := func(w *Tabs) bool {
		if w.lockWindow() {
			w.AsyncUnlock() // not closed yet, which needs the lock
			return false
		}
		return true
	}
	assert.Eventually(t, func() bool {
		return closed(w1) && closed(w2)
	}, 5*time.Second, 10*time.Millisecond, "closed with it")
}

// TestTabsWindowRunning tests updating the data of the tabs, from another
// goroutine, while tabs move between windows (run it with -race).
func TestTabsWindowRunning(t *testing.T) {
	b, ts, dt := newWindowTabs(t)
	stop, done := make(chan bool), make(chan bool)
	go func() {
		defer close(done)
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			b.AsyncLock()
			unlock := ts.LockWindows()
			dt.SetNumRows(4 + i%20)
			dt.Column("Y").SetFloat1D(float64(i), 0)
			unlock()
			b.AsyncUnlock()
			ts.GoUpdatePlot("plot")
			time.Sleep(time.Millisecond)
		}
	}()
	for range 5 {
		nt := dragOut(t, ts, "plot")
		time.Sleep(50 * time.Millisecond)
		core.Locked(nt, func() { nt.Scene.Close() })()
		require.Eventually(t, func() bool { return len(ts.otherWindows()) == 0 }, 5*time.Second, 5*time.Millisecond)
	}
	close(stop)
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the updates are stuck")
	}
	assert.NotNil(t, ts.Tabs.TabByName("plot"))
}

// TestTabsWindowLast tests that the window of the original tabs stays when
// their last tab is dragged into another window.
func TestTabsWindowLast(t *testing.T) {
	b, ts, _ := newWindowTabs(t)
	nt := dragOut(t, ts, "table")
	core.Locked(b, func() {
		ts.DeleteTab("grid")
		unlock := ts.LockWindows()
		defer unlock()
		assert.Equal(t, 1, ts.MoveTabTo(0, &nt.Tabs, 1))
		assert.Nil(t, ts.DragToWindow, "so that it is not closed")
	})()
	assert.Eventually(t, func() bool {
		b.AsyncLock()
		defer b.AsyncUnlock()
		return ts.DragToWindow != nil
	}, 5*time.Second, 10*time.Millisecond)
	core.Locked(nt, func() { nt.Send(events.Close) })() // (as Scene.Close)
	assert.Eventually(t, func() bool { return len(ts.otherWindows()) == 0 }, 5*time.Second, 10*time.Millisecond)
	core.Locked(b, func() { assert.Equal(t, []string{"table", "plot"}, tabLabels(ts)) })()
}
