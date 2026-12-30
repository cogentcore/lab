// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"cmp"
	"fmt"
	"go/token"
	"slices"
	"strings"
)

// bracketPairs maps each closing bracket to its opening one.
var bracketPairs = map[token.Token]token.Token{
	token.RPAREN: token.LPAREN,
	token.RBRACE: token.LBRACE,
	token.RBRACK: token.LBRACK,
}

// openBracket is an open bracket of the source code, at a 1-based line
// (of the code since [State.ResetCode]) and column.
type openBracket struct {
	tok       token.Token
	line, col int
	src       string
}

// updateBrackets updates the open brackets for the code of the given
// generator, returning an error for a closing bracket without an opening one,
// after which none are open, so that the code after it is not taken to be
// inside of brackets. The text of commands has no brackets.
func (st *State) updateBrackets(gn *generator) []generatorError {
	open := slices.Clone(st.codeOpen)
	line := st.codeStart + st.numLines() - len(st.SourceLines)
	var errs []generatorError
	scan := func(start, end int) {
		for _, t := range TokensFromString(gn.src[start:max(start, end)]) {
			at := start + offset(t.Pos)
			switch t.Tok {
			case token.LPAREN, token.LBRACE, token.LBRACK:
				ln := gn.lineOf(at)
				open = append(open, openBracket{tok: t.Tok, line: line + ln + 1, col: at - gn.starts[ln] + 1, src: st.code[ln]})
			case token.RPAREN, token.RBRACE, token.RBRACK:
				opener := bracketPairs[t.Tok]
				i := len(open) - 1
				for i >= 0 && open[i].tok != opener {
					i--
				}
				if i < 0 {
					errs = append(errs, generatorError{token.Pos(at + 1), fmt.Sprintf("%s without a matching %s", t.Tok, opener)})
					open = nil
					continue
				}
				open = slices.Delete(open, i, i+1)
			}
		}
	}
	text := slices.Concat(gn.commandText, gn.removed) // not Go
	slices.SortFunc(text, func(a, b [2]int) int { return cmp.Compare(a[0], b[0]) })
	at := 0
	for _, r := range text {
		scan(at, r[0])
		at = max(at, r[1])
	}
	scan(at, len(gn.src))
	st.open = open
	return errs
}

// UnclosedError returns an error for the last bracket of the code since
// [State.ResetCode] that is not closed, or nil if there is none: for
// complete code, such as that of a file, as opposed to the lines that
// an interactive shell transpiles one at a time, which can continue.
func (st *State) UnclosedError() error {
	if n := len(st.open); n > 0 && st.open[n-1].line > 0 {
		ob := st.open[n-1]
		closer := map[token.Token]string{token.LPAREN: ")", token.LBRACE: "}", token.LBRACK: "]"}[ob.tok]
		return &Error{Line: ob.line, Col: ob.col, Src: ob.src, Msg: fmt.Sprintf("%s is not closed: missing %s", ob.tok, closer)}
	}
	for i := len(st.code) - 1; i >= 0; i-- { // ends in an operator, or a raw string
		if src := strings.TrimRight(st.code[i], " \t"); src != "" {
			msg := "the code ends in the middle of a statement"
			if t := lastTok(TokensFromString(src)); t >= token.ADD && t <= token.DEFINE {
				msg = "missing operand after " + t.String()
			}
			return &Error{Line: st.numLines() - len(st.code) + i + 1, Col: len(src), Src: src, Msg: msg}
		}
	}
	return nil
}
