// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package interpreter

import (
	"errors"
	"fmt"
	"math"
	"runtime"
	"slices"
	"strings"

	"cogentcore.org/lab/goal/transpile"
	"github.com/cogentcore/mvm/interp"
	"github.com/cogentcore/mvm/vm"
)

// codeChunk is a chunk of the code that ran (see [Interpreter.RunCode]),
// for the errors of its functions that run later.
type codeChunk struct {

	// start and end are the range of the indexes of its sources in
	// those of the mvm interpreter.
	start, end int

	// sources are the source lines of all of the chunks of its code, and
	// chunk is its index in them (see [transpile.SourceError]).
	sources [][]transpile.SourceLine
	chunk   int

	// callbackError is the function for the errors of its functions.
	callbackError func(err error)
}

// OnCallbackError sets the function that is called with the error of a
// function of the code that runs next (see [Interpreter.RunCode]) that
// panics after that code is done, when Go code calls the function, such as
// an event handler or styler of a widget, or a function of a timer, or when it
// runs on a goroutine. The function returns zero values to its caller.
// The error has its position in that code (see [transpile.SourceError]). fun
// can be called on any goroutine. If it is nil, the default, the panic goes to
// the Go code that called the function, which crashes the program if it
// does not recover it.
func (in *Interpreter) OnCallbackError(fun func(err error)) {
	in.chunksMu.Lock()
	in.callbackError = fun
	in.chunksMu.Unlock()
}

// startChunk adds a chunk of the code that runs next, and returns its index
// and a function to call when it is done.
func (in *Interpreter) startChunk(sources [][]transpile.SourceLine, chunk int) (int, func()) {
	in.chunksMu.Lock()
	defer in.chunksMu.Unlock()
	ci := len(in.chunks)
	in.chunks = append(in.chunks, codeChunk{start: len(in.Interp.Sources), end: math.MaxInt, sources: sources, chunk: chunk, callbackError: in.callbackError})
	return ci, func() {
		in.chunksMu.Lock()
		in.chunks[ci].end = len(in.Interp.Sources)
		in.chunksMu.Unlock()
	}
}

// panicFunc handles the error of a function of the code that ran after
// the code was done (see [interp.Interp.SetPanicFunc]), if there is a
// function for it (see [Interpreter.OnCallbackError]): that of the chunk of
// the outermost function of the calls that panicked.
func (in *Interpreter) panicFunc(err error) bool {
	if onTensorThread() {
		return false // raised again by the tensor function that has the threads
	}
	in.chunksMu.Lock()
	fun := in.callbackError
	ci := -1
	for _, p := range slices.Backward(in.Interp.PanicPositions(err)) {
		ci = in.chunkOf(p)
		if ci >= 0 {
			fun = in.chunks[ci].callbackError
			break
		}
	}
	in.chunksMu.Unlock()
	if fun == nil {
		return false
	}
	if ci >= 0 {
		err = in.sourceError(err, ci)
	}
	fun(err)
	return true
}

// chunkOf returns the index of the chunk that has the given position, or -1.
// The chunksMu must be locked.
func (in *Interpreter) chunkOf(p interp.Position) int {
	if p.Source != "goal" {
		return -1
	}
	return slices.IndexFunc(in.chunks, func(ch codeChunk) bool { return p.Index >= ch.start && p.Index < ch.end })
}

// sourceError returns the given error of running the Go code of the chunk
// with the given index as an error at its position in the Goal source code
// (see [transpile.SourceError]), if it has a position. That of a panic is the
// innermost of the calls that is in the chunk: if it is a call of a function
// of code that ran before, as that of another cell of a notebook, the
// message has the line of that code that panicked.
func (in *Interpreter) sourceError(err error, ci int) error {
	in.chunksMu.Lock()
	defer in.chunksMu.Unlock()
	d, ok := in.Interp.Diagnose(err)
	var le *LogError
	switch {
	case errors.As(err, &le): // logged by the Go code that the code called
		d.Msg = le.Error()
	case errors.Is(err, vm.ErrInterrupted): // by Ctrl-C
		d.Msg = "interrupted"
	}
	other := "" // the line of other code that panicked
	for _, p := range in.Interp.PanicPositions(err) {
		pi := in.chunkOf(p)
		if pi == ci {
			d.Source, d.Line, d.Col, ok = p.Source, p.Line, p.Col, true
			d.Msg += other
			break
		}
		if pi >= 0 && other == "" {
			ch := &in.chunks[pi]
			if lines := ch.sources[ch.chunk]; p.Line <= len(lines) {
				other = fmt.Sprintf(" (in code that ran before: %s)", strings.TrimSpace(lines[p.Line-1].Src))
			}
		}
	}
	if !ok || d.Source != "goal" {
		return err
	}
	ch := &in.chunks[ci]
	return transpile.SourceError(ch.sources, ch.chunk, d.Line, d.Col, d.Msg, err)
}

// onTensorThread returns whether the current goroutine is a thread of
// cogentcore.org/lab/tensor.VectorizeOnThreads.
func onTensorThread() bool {
	pcs := make([]uintptr, 256)
	n := runtime.Callers(2, pcs)
	frames := runtime.CallersFrames(pcs[:n])
	for {
		f, more := frames.Next()
		if strings.HasPrefix(f.Function, "cogentcore.org/lab/tensor.VectorizeOnThreads.") {
			return true
		}
		if !more {
			return false
		}
	}
}
