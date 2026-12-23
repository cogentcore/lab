// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package lab

import (
	"slices"
	"sync"
	"sync/atomic"
	"time"

	"cogentcore.org/core/core"
	"cogentcore.org/core/events"
	"cogentcore.org/core/tree"
)

// Tabs implements the [Tabber] interface.
//
// Its tabs can be dragged out into new windows, on desktop platforms, to see
// them side by side (see [core.Tabs.DragToWindow]), and between these windows.
// They remain tabs of the original tabs: they are found by their labels in
// all of the windows (as in [NewTab], [TabAt], and [Tabs.TabByName]), and are
// updated where they are, and the tabs of a window that is closed go back to
// the original tabs. The methods that use the index of a tab, or the current
// one, are only for the tabs in the same window.
//
// Each window has its own lock, and these methods get that of the window of the
// tab when called with the lock of the window of the original tabs, as in its
// event handling. Code that updates the data shown in the tabs from another
// goroutine must also have the locks of the other windows, with
// [Tabs.LockWindows]. The event handling of a widget in a tab must use the
// tabs that it is in, and not the original tabs, which can be in another window.
type Tabs struct {
	core.Tabs

	// main is the original tabs, for those of a window that a tab was
	// dragged into, and nil for the original tabs.
	main *Tabs

	// windows are the tabs of the other windows that tabs were dragged into,
	// for the original tabs, in the order that they were made, in which they
	// are locked. It is protected by windowsMu.
	windows []*Tabs

	windowsMu sync.Mutex

	// locked is whether the window of these tabs is locked by a method of the
	// original tabs, for the methods that it calls.
	locked atomic.Bool

	// closing is whether the window of these tabs closes with its tabs, as
	// the original tabs are gone.
	closing atomic.Bool
}

func (ts *Tabs) Init() {
	ts.Tabs.Init()
	ts.Type = core.FunctionalTabs
	ts.DragToWindow = ts.newWindow
	ts.MoveTabFunc = func(from int, to *core.Tabs, at int) {
		if ts.main != nil || to == &ts.Tabs || ts.NumTabs() > 0 {
			return
		}
		// A window whose last tab is dragged into another one is closed if
		// it has DragToWindow, but that of the original tabs has other things.
		ts.DragToWindow = nil
		ts.Defer(func() { ts.DragToWindow = ts.newWindow })
	}
}

func (ts *Tabs) AsLab() *Tabs {
	return ts
}

// Destroy closes the other windows of the original tabs.
func (ts *Tabs) Destroy() {
	if ts.main != nil {
		ts.main.windowsMu.Lock()
		ts.main.windows = slices.DeleteFunc(ts.main.windows, func(w *Tabs) bool { return w == ts })
		ts.main.windowsMu.Unlock()
	}
	for _, w := range ts.otherWindows() {
		w.closing.Store(true)
		go func() {
			if w.lockWindow() {
				w.Scene.Close()
				w.AsyncUnlock()
			}
		}()
	}
	ts.Tabs.Destroy()
}

// newWindow makes the tabs of a new window with the given body, into which a
// tab is dragged, for [core.Tabs.DragToWindow].
func (ts *Tabs) newWindow(b *core.Body) *core.Tabs {
	main := ts
	if ts.main != nil {
		main = ts.main
	}
	nt := NewTabs(b)
	nt.main = main
	nt.OnClose(nt.returnTabs)
	main.windowsMu.Lock()
	main.windows = append(main.windows, nt)
	main.windowsMu.Unlock()
	return &nt.Tabs
}

// returnTabs moves the tabs back to the original tabs when their window is
// closed, which then closes without them. This includes when the app is
// quitting, as the window of the original tabs can prompt to cancel that.
func (ts *Tabs) returnTabs(e events.Event) {
	if ts.NumTabs() == 0 || ts.closing.Load() {
		return
	}
	e.SetHandled() // closed below
	// (in another goroutine, as the window of the original tabs is always
	// locked before the others)
	go func() {
		main := ts.main
		if !main.lockWindow() {
			return // (it closes this window: see Destroy)
		}
		defer main.AsyncUnlock()
		if !ts.lockWindow() {
			return
		}
		for ts.NumTabs() > 0 {
			if ts.MoveTabTo(0, &main.Tabs, main.NumTabs()) < 0 {
				break
			}
		}
		ts.closing.Store(true)
		ts.Scene.Close()
		ts.AsyncUnlock()
	}()
}

// otherWindows returns the tabs of the other windows of the original tabs.
func (ts *Tabs) otherWindows() []*Tabs {
	ts.windowsMu.Lock()
	defer ts.windowsMu.Unlock()
	return slices.Clone(ts.windows)
}

// lockWindow locks the window of the tabs (see [core.WidgetBase.AsyncLock]),
// returning false, without locking, if it is not in one, as once it has been
// closed. It waits for a new window to be shown.
func (ts *Tabs) lockWindow() bool {
	for range 1000 {
		if ts.AsyncLockIfShown() {
			return true
		}
		if ts.Scene == nil || ts.Scene.RenderWindow() == nil {
			return false
		}
		time.Sleep(5 * time.Millisecond)
	}
	return false
}

// lockFrom locks the window of these tabs, for a method of the original tabs,
// unless it already is, returning the function that unlocks it.
func (ts *Tabs) lockFrom() func() {
	if ts.locked.Load() || !ts.lockWindow() {
		return func() {}
	}
	ts.locked.Store(true)
	return func() {
		ts.locked.Store(false)
		ts.AsyncUnlock()
	}
}

// LockWindows locks the other windows that tabs have been dragged into, and
// returns the function that unlocks them. It is for updating the data that is
// shown in the tabs from another goroutine, and it must be called with the lock
// of the window of these tabs (see [core.WidgetBase.AsyncLock]), which must be
// unlocked after them.
func (ts *Tabs) LockWindows() (unlock func()) {
	var unlocks []func()
	for _, w := range ts.otherWindows() {
		unlocks = append(unlocks, w.lockFrom())
	}
	return func() {
		for _, f := range slices.Backward(unlocks) {
			f()
		}
	}
}

// tabsWith returns the tabs that have the tab with the given label: these
// tabs, or, for the original tabs, those of another window. It returns these
// tabs if there is none, as that is where it is made.
func (ts *Tabs) tabsWith(label string) *Tabs {
	if ts.Tabs.TabByName(label) != nil {
		return ts
	}
	for _, w := range ts.otherWindows() {
		if w.Tabs.TabByName(label) != nil {
			return w
		}
	}
	return ts
}

// lockTab returns the tabs that have the tab with the given label (see
// [Tabs.tabsWith]), with their window locked if it is another one, and the
// function that unlocks it.
func (ts *Tabs) lockTab(label string) (in *Tabs, unlock func()) {
	in = ts.tabsWith(label)
	if in == ts {
		return in, func() {}
	}
	return in, in.lockFrom()
}

// windowOf returns the tabs that the given widget is now in: these tabs, or
// those of the window that its tab was dragged into.
func (ts *Tabs) windowOf(w core.Widget) *Tabs {
	if in := tree.ParentByType[*Tabs](w); in != nil {
		return in
	}
	return ts
}

// TabByName returns the frame of the tab with the given label, in any of the
// windows of the tabs, or nil if there is none.
func (ts *Tabs) TabByName(label string) *core.Frame {
	return ts.tabsWith(label).Tabs.TabByName(label)
}

// SelectTabByName selects the tab with the given label, in any of the windows
// of the tabs, and returns its frame, or nil if there is none.
func (ts *Tabs) SelectTabByName(label string) *core.Frame {
	in, unlock := ts.lockTab(label)
	defer unlock()
	return in.Tabs.SelectTabByName(label)
}

// ShowTab selects the tab with the given label, as [Tabs.SelectTabByName],
// and raises its window if it is another one.
func (ts *Tabs) ShowTab(label string) {
	in, unlock := ts.lockTab(label)
	defer unlock()
	if in.Tabs.SelectTabByName(label) != nil && in != ts {
		in.Scene.Show()
	}
}

// RecycleTab returns the frame of the tab with the given label, in any of the
// windows of the tabs, making a new one if there is none. It selects it if it
// is in these tabs, and otherwise leaves the selected tab of the other window.
func (ts *Tabs) RecycleTab(label string) *core.Frame {
	if in := ts.tabsWith(label); in != ts {
		return in.Tabs.TabByName(label)
	}
	return ts.Tabs.RecycleTab(label)
}

// DeleteTab deletes the tab with the given label, in any of the windows of
// the tabs, returning whether there was one.
func (ts *Tabs) DeleteTab(label string) bool {
	in, unlock := ts.lockTab(label)
	defer unlock()
	tab := in.Tabs.TabByName(label)
	if tab == nil {
		return false
	}
	return in.DeleteTabIndex(tab.IndexInParent())
}
