// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"go/scanner"
	"go/token"
	"log/slog"
	"slices"
	"strings"

	"cogentcore.org/core/base/logx"
)

// Token provides full data for one token
type Token struct {
	// Go token classification
	Tok token.Token

	// Literal string
	Str string

	// position in the original string.
	Pos token.Pos
}

// TokensFromString converts the string into tokens
func TokensFromString(ln string) Tokens {
	fset := token.NewFileSet()
	f := fset.AddFile("", fset.Base(), len(ln))
	var sc scanner.Scanner
	sc.Init(f, []byte(ln), errHandler, scanner.ScanComments|2) // 2 is non-exported dontInsertSemis
	// note to Go team: just export this stuff.  seriously.

	var toks Tokens
	for {
		pos, tok, lit := sc.Scan()
		if tok == token.EOF {
			break
		}
		// logx.PrintfDebug("	token: %s\t%s\t%q\n", fset.Position(pos), tok, lit)
		toks = append(toks, &Token{Tok: tok, Pos: pos, Str: lit})
	}
	return toks
}

func errHandler(pos token.Position, msg string) {
	logx.PrintlnDebug("Scan Error:", pos, msg)
}

// Tokens is a slice of Token
type Tokens []*Token

// String returns the string for the token
func (tk *Token) String() string {
	if tk.Str != "" {
		return tk.Str
	}
	return tk.Tok.String()
}

// IsGo returns true if the given token is a Go Keyword or Comment
func (tk *Token) IsGo() bool {
	if tk.Tok >= token.BREAK && tk.Tok <= token.VAR {
		return true
	}
	if tk.Tok == token.COMMENT {
		return true
	}
	return false
}

// Contains returns true if the token string contains any of the given token(s)
func (tk Tokens) Contains(toks ...token.Token) bool {
	if len(toks) == 0 {
		slog.Error("programmer error: tokens.Contains with no args")
		return false
	}
	for _, t := range tk {
		if slices.Contains(toks, t.Tok) {
			return true
		}
	}
	return false
}

// EscapeQuotes replaces any " with \"
func EscapeQuotes(str string) string {
	return strings.ReplaceAll(str, `"`, `\"`)
}

// RightMatching returns the position (or -1 if not found) for the
// right matching [paren, bracket, brace] given the left one that
// is at the 0 position of the current set of tokens.
func (tk Tokens) RightMatching() int {
	n := len(tk)
	if n == 0 {
		return -1
	}
	rb := token.RPAREN
	lb := tk[0].Tok
	switch lb {
	case token.LPAREN:
		rb = token.RPAREN
	case token.LBRACK:
		rb = token.RBRACK
	case token.LBRACE:
		rb = token.RBRACE
	}
	depth := 0
	for i := 1; i < n; i++ {
		tok := tk[i].Tok
		switch tok {
		case rb:
			if depth <= 0 {
				return i
			}
			depth--
		case lb:
			depth++
		}
	}
	return -1
}

// IsAssignExpr checks if the tokens are a Go assignment or definition:
// a list of operands (names, selectors, index expressions and derefs),
// followed by an assignment or define token. An = in a word of a command,
// as in --for=condition, has other tokens before it, such as the --.
func (tk Tokens) IsAssignExpr() bool {
	n := len(tk)
	if n == 0 {
		return false
	}
	for i := 0; i < n; i++ {
		tok := tk[i].Tok
		switch {
		case tok == token.ASSIGN || tok == token.DEFINE || (tok >= token.ADD_ASSIGN && tok <= token.AND_NOT_ASSIGN):
			return i > 0
		case tok == token.IDENT || tok == token.PERIOD || tok == token.COMMA || tok == token.MUL:
		case tok == token.LBRACK || tok == token.LPAREN:
			rp := tk[i:n].RightMatching()
			if rp < 0 {
				return false
			}
			i += rp
		default:
			return false
		}
	}
	return false
}
