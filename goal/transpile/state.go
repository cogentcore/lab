// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"cmp"
	"errors"
	"fmt"
	"go/format"
	"go/token"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"cogentcore.org/core/base/logx"
	"cogentcore.org/core/base/stringsx"
	"golang.org/x/tools/imports"
)

// State holds the transpiling state
type State struct {
	// FuncToVar translates function definitions into variable definitions,
	// which is the default for interactive use of random code fragments
	// without the complete go formatting.
	// For pure transpiling of a complete codebase with full proper Go formatting
	// this should be turned off.
	FuncToVar bool

	// MathMode is on when math mode is turned on.
	MathMode bool

	// MathRecord is state of auto-recording of data into current directory
	// in math mode.
	MathRecord bool

	// Chunks of code lines that are accumulated during Transpile,
	// each of which should be evaluated separately, to avoid
	// issues with contextual effects from import, package etc.
	Chunks []string

	// ChunkSources are the source lines of each of the Chunks,
	// for mapping the errors of their Go code back to the source.
	ChunkSources [][]SourceLine

	// current stack of transpiled lines, that are accumulated into
	// code Chunks.
	Lines []string

	// SourceLines are the source lines of each of the Lines.
	SourceLines []SourceLine

	// stack of runtime errors.
	Errors []error

	// Types has the types of the package of the code, if known, for math mode
	// (see [NewTypes]). Without them, what is not known from the code is
	// converted at run time.
	Types *Types

	// TypeLog is called, if Types is set, for the expressions of math mode, with
	// their types.
	TypeLog func(t ExprType)

	// scopeObjects are the variables of the code so far, with their types.
	scopeObjects []scopeObject

	// math has what math mode knows about the variables of the code so far.
	math mathNames

	// code are the source lines that are not complete, as a statement or a
	// block in them continues on the next line. They are transpiled again
	// with each line that is added, after the first codeStart of the Lines.
	code      []string
	codeStart int

	// codeMath is whether the code starts in math mode.
	codeMath bool

	// open are the brackets that are open, and codeOpen those before the code.
	open, codeOpen []openBracket
}

// NewState returns a new transpiling state; mostly for testing
func NewState() *State {
	st := &State{FuncToVar: true}
	return st
}

// TranspileCode transpiles the given lines of code, adding the results to
// the Lines. Code that ends in the middle of a statement or a block continues
// with that of the next call, as in an interactive shell.
func (st *State) TranspileCode(code string) {
	if len(st.code) == 0 {
		st.codeStart, st.codeMath, st.codeOpen = len(st.Lines), st.MathMode, st.open
	}
	st.code = append(st.code, strings.Split(code, "\n")...)
	st.transpile(false)
}

// transpile transpiles the current code, which is the end of the code if isEnd
// is true. Otherwise, if it is not complete, it is kept, for the next lines.
func (st *State) transpile(isEnd bool) {
	names := st.math.clone()
	gn := newGenerator(st, strings.Join(st.code, "\n"), st.codeMath)
	gn.generate()
	bracketErrs := st.updateBrackets(gn)
	st.MathMode = gn.file.EndMath

	isEnd = isEnd || (gn.file.Incomplete == 0 && len(st.open) == 0)
	st.Lines, st.SourceLines = st.Lines[:st.codeStart], st.SourceLines[:st.codeStart]
	if !isEnd {
		for i, ln := range gn.lines {
			st.addLine(string(ln.code), SourceLine{Src: st.code[i], Cols: ln.cols})
		}
		st.math = names
		return
	}
	if gn.scopes != nil {
		st.scopeObjects = gn.scopes.objs
	}
	line := st.numLines()
	errs := append(gn.errs, bracketErrs...)
	slices.SortStableFunc(errs, func(a, b generatorError) int { return cmp.Compare(a.pos, b.pos) })
	for _, e := range errs {
		ln := gn.lineOf(offset(e.pos))
		st.AddError(&Error{Line: line + ln + 1, Col: offset(e.pos) - gn.starts[ln] + 1, Src: st.code[ln], Msg: e.msg})
	}
	for i, ln := range gn.lines {
		st.addLine(string(ln.code), SourceLine{Src: st.code[i], Cols: ln.cols})
		if slices.Contains(gn.breaks, i) {
			st.addChunk()
		}
	}
	st.code = nil
}

// endCode transpiles the code that is not complete as it is.
func (st *State) endCode() {
	if len(st.code) > 0 {
		st.transpile(true)
	}
}

// TranspileFile transpiles the given input goal file to the
// given output Go file. If no existing package declaration
// is found, then package main and func main declarations are
// added. This also affects how functions are interpreted.
func (st *State) TranspileFile(in string, out string) error {
	b, err := os.ReadFile(in)
	if err != nil {
		return err
	}
	res, err := st.GoFile(in, out, string(b))
	if err != nil {
		fmt.Println(err.Error())
	}
	werr := os.WriteFile(out, res, 0666)
	return errors.Join(err, werr)
}

// lineFilename returns the name of the input goal file in for the //line
// directive of the output Go file out: relative to the directory of out,
// as the Go tools resolve relative //line names, so that the generated
// file is the same however the paths are given (e.g., absolute paths
// from an editor, or relative ones from goal build).
func lineFilename(in, out string) string {
	ain, err1 := filepath.Abs(in)
	aout, err2 := filepath.Abs(out)
	if err1 != nil || err2 != nil {
		return in
	}
	rel, err := filepath.Rel(filepath.Dir(aout), ain)
	if err != nil {
		return in
	}
	return filepath.ToSlash(rel)
}

// GoFile returns the Go code of the given code of the given input goal
// file, as [State.TranspileFile] writes it to the given output Go file,
// with any error, in which case the Go code is not formatted.
func (st *State) GoFile(in, out, code string) ([]byte, error) {
	lns := stringsx.SplitLines(code)
	hasPackage := false
	for _, ln := range lns {
		if strings.HasPrefix(ln, "package ") {
			hasPackage = true
			break
		}
	}
	if hasPackage {
		st.FuncToVar = false // use raw functions
	}
	st.TranspileCode(code)
	st.FuncToVar = true

	imps := ScriptImports
	if st.Types != nil {
		imps = addImports(imps, st.Types.ScriptImports)
	}
	hdr := strings.Join(scriptHeader(imps), "\n") + "\n"
	src := st.Code()
	gen := fmt.Sprintf("// Code generated by \"goal build\"; DO NOT EDIT.\n//line %s:1\n", lineFilename(in, out))
	var bsrc, res []byte
	var err error
	if hasPackage {
		bsrc = []byte(gen + src)
		res, err = format.Source(bsrc)
	} else {
		bsrc = []byte(gen + hdr + src + "\n}")
		res, err = imports.Process(out, bsrc, nil)
	}
	if err != nil {
		return bsrc, err
	}
	return res, st.DepthError()
}

// TotalDepth returns the number of brackets that are not closed, and at least
// 1 for a statement that continues on the next line.
func (st *State) TotalDepth() int {
	if len(st.code) > 0 {
		return max(len(st.open), 1)
	}
	return len(st.open)
}

// ResetCode resets the stack of transpiled code
func (st *State) ResetCode() {
	st.Chunks = nil
	st.ChunkSources = nil
	st.Lines = nil
	st.SourceLines = nil
	st.code = nil
	st.open = slices.Clone(st.open)
	for i := range st.open {
		st.open[i].line = 0
	}
}

// ResetDepth resets the open brackets and the statement that is not complete.
func (st *State) ResetDepth() {
	st.open = nil
	st.code = nil
}

// DepthError reports an error if any of the parsing depths are not zero,
// to be called at the end of transpiling a complete block of code.
func (st *State) DepthError() error {
	if st.TotalDepth() == 0 {
		return nil
	}
	str := ""
	for _, b := range []struct {
		tok  token.Token
		name string
	}{{token.LPAREN, "parentheses ()"}, {token.LBRACE, "braces {}"}, {token.LBRACK, "brackets []"}} {
		n := 0
		for _, ob := range st.open {
			if ob.tok == b.tok {
				n++
			}
		}
		if n > 0 {
			str += fmt.Sprintf("Incomplete %s, remaining depth: %d\n", b.name, n)
		}
	}
	if str != "" {
		slog.Error(str)
		return errors.New(str)
	}
	return nil
}

// addLine adds the given line of code, of the given source line.
func (st *State) addLine(ln string, src SourceLine) {
	st.Lines = append(st.Lines, ln)
	st.SourceLines = append(st.SourceLines, src)
}

// Code returns the current transpiled lines,
// split into chunks that should be compiled separately.
func (st *State) Code() string {
	st.AddChunk()
	if len(st.Chunks) == 0 {
		return ""
	}
	return strings.Join(st.Chunks, "\n")
}

// AddChunk adds current lines into a chunk of code
// that should be compiled separately.
func (st *State) AddChunk() {
	st.endCode()
	st.addChunk()
}

// addChunk adds the current lines into a chunk, as [State.AddChunk].
func (st *State) addChunk() {
	if len(st.Lines) == 0 {
		return
	}
	st.Chunks = append(st.Chunks, strings.Join(st.Lines, "\n"))
	st.ChunkSources = append(st.ChunkSources, st.SourceLines)
	st.Lines = nil
	st.SourceLines = nil
}

// AddError adds the given error to the error stack if it is non-nil,
// and calls the Cancel function if set, to stop execution.
// This is the main way that goal errors are handled.
// It also prints the error.
func (st *State) AddError(err error) error {
	if err == nil {
		return nil
	}
	st.Errors = append(st.Errors, err)
	logx.PrintlnError(err)
	return err
}

// numLines returns the number of lines since [State.ResetCode].
func (st *State) numLines() int {
	n := len(st.SourceLines)
	for _, ch := range st.ChunkSources {
		n += len(ch)
	}
	return n
}
