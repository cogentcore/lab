// Copyright (c) 2026, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package goalparser

import (
	"go/ast"
	"go/token"
)

// These are the nodes of the syntax tree for what only Goal has. All of
// the others are those of Go (see [ast]). A node has the interface of
// expressions or statements embedded, which is nil, as they can only be
// implemented in the ast package. [ast.Inspect] does not know these nodes.

// MatMul and Pow are the operators of math mode that Go does not have, @
// and **, in an [ast.BinaryExpr].
const (
	MatMul token.Token = 1000 + iota
	Pow
)

// ShellStmt is a statement that is a command, as in ls -l.
type ShellStmt struct {
	ast.Stmt
	From, To token.Pos
	Text     string
}

func (x *ShellStmt) Pos() token.Pos { return x.From }
func (x *ShellStmt) End() token.Pos { return x.To }

// CommandDef is the definition of a command, as in command name { body }.
type CommandDef struct {
	ast.Stmt
	Command token.Pos
	NamePos token.Pos
	Name    string
	Body    *ast.BlockStmt
}

func (x *CommandDef) Pos() token.Pos { return x.Command }
func (x *CommandDef) End() token.Pos { return x.Body.End() }

// GoLine is a line of Go code in braces, as in {go build()}, which is not
// that of a command.
type GoLine struct {
	ast.Stmt
	Lbrace token.Pos
	List   []ast.Stmt
	Rbrace token.Pos
}

func (x *GoLine) Pos() token.Pos { return x.Lbrace }
func (x *GoLine) End() token.Pos { return x.Rbrace + 1 }

// MathCommand is a command of math mode, on the tensorfs directories, as in
// cd data.
type MathCommand struct {
	ast.Stmt
	From, To token.Pos
	Text     string
}

func (x *MathCommand) Pos() token.Pos { return x.From }
func (x *MathCommand) End() token.Pos { return x.To }

// PackageClause is the package clause of a file.
type PackageClause struct {
	ast.Stmt
	Package token.Pos
	Name    *ast.Ident
}

func (x *PackageClause) Pos() token.Pos { return x.Package }
func (x *PackageClause) End() token.Pos { return x.Name.End() }

// StrayToken is a token that cannot start a statement, which is a closing
// bracket without an opening one.
type StrayToken struct {
	ast.Stmt
	From, To token.Pos
}

func (x *StrayToken) Pos() token.Pos { return x.From }
func (x *StrayToken) End() token.Pos { return x.To }

// BadStmt is a statement with a syntax error. The blocks of statements in it
// are parsed, so that an error only affects the lines that it is in.
type BadStmt struct {
	ast.Stmt
	From, To token.Pos
	Blocks   []*ast.BlockStmt

	// Err is the error.
	Err *SyntaxError
}

func (x *BadStmt) Pos() token.Pos { return x.From }
func (x *BadStmt) End() token.Pos { return x.To }

// SyntaxError is an error in the syntax of a statement.
type SyntaxError struct {
	Pos token.Pos
	Msg string

	// Go is whether it is an error in Go code, for which Go has errors too.
	Go bool

	// AtEnd is whether it is at the end of the source, so that more lines
	// can complete the statement.
	AtEnd bool
}

func (e *SyntaxError) Error() string { return e.Msg }

// ShellExpr is the output of a command, as in $ls -l$.
type ShellExpr struct {
	ast.Expr
	Dollar  token.Pos // of the first $
	Text    string
	Dollar2 token.Pos // of the last $
}

func (x *ShellExpr) Pos() token.Pos { return x.Dollar }
func (x *ShellExpr) End() token.Pos { return x.Dollar2 + 1 }

// MathExpr is an expression of math mode in Go code, or a list of them, as in
// #a * b#.
type MathExpr struct {
	ast.Expr
	Hash  token.Pos // of the first #
	List  []ast.Expr
	Hash2 token.Pos // of the last #
}

func (x *MathExpr) Pos() token.Pos { return x.Hash }
func (x *MathExpr) End() token.Pos { return x.Hash2 + 1 }

// ArrayLit is an array literal of math mode, as in [1, 2].
type ArrayLit struct {
	ast.Expr
	Lbrack token.Pos
	Elts   []ast.Expr
	Rbrack token.Pos
}

func (x *ArrayLit) Pos() token.Pos { return x.Lbrack }
func (x *ArrayLit) End() token.Pos { return x.Rbrack + 1 }

// RangeExpr is a range of indexes in an index expression of math mode, as in
// start:stop:step, each of which can be nil.
type RangeExpr struct {
	ast.Expr
	From, To        token.Pos
	Low, High, Step ast.Expr
}

func (x *RangeExpr) Pos() token.Pos { return x.From }
func (x *RangeExpr) End() token.Pos { return x.To }

// Index returns the indexed expression and the indexes of the given
// expression, and whether it is an index expression.
func Index(ex ast.Expr) (x ast.Expr, lbrack token.Pos, indexes []ast.Expr, rbrack token.Pos, ok bool) {
	switch ix := ex.(type) {
	case *ast.IndexExpr:
		return ix.X, ix.Lbrack, []ast.Expr{ix.Index}, ix.Rbrack, true
	case *ast.IndexListExpr:
		return ix.X, ix.Lbrack, ix.Indices, ix.Rbrack, true
	}
	return nil, 0, nil, 0, false
}

// Inspect calls the given function with the given node and those in it, in
// the order of the source, except for those in a node for which it returns
// false, as [ast.Inspect] for a syntax tree that has the nodes of Goal.
func Inspect(n ast.Node, fun func(n ast.Node) bool) {
	ast.Inspect(n, func(n ast.Node) bool {
		if n == nil || !fun(n) {
			return false
		}
		each := func(exs ...ast.Expr) {
			for _, ex := range exs {
				if ex != nil {
					Inspect(ex, fun)
				}
			}
		}
		switch x := n.(type) {
		case *ArrayLit:
			each(x.Elts...)
		case *RangeExpr:
			each(x.Low, x.High, x.Step)
		case *MathExpr:
			each(x.List...)
		case *CommandDef:
			Inspect(x.Body, fun)
		case *GoLine:
			for _, st := range x.List {
				Inspect(st, fun)
			}
		case *BadStmt:
			for _, b := range x.Blocks {
				Inspect(b, fun)
			}
		case *ShellStmt, *ShellExpr, *MathCommand, *PackageClause, *StrayToken:
		default:
			return true
		}
		return false
	})
}

// IsGoal returns whether the given node is one of Goal, which Go does not have.
func IsGoal(n ast.Node) bool {
	switch n.(type) {
	case *ShellStmt, *ShellExpr, *CommandDef, *GoLine, *MathCommand, *MathExpr, *ArrayLit, *RangeExpr,
		*PackageClause, *StrayToken, *BadStmt:
		return true
	}
	return false
}
