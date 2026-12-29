// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"errors"
	"go/token"
	"maps"
	"slices"
)

var tensorfsCommands = map[string]func(mp *mathParse) error{
	"cd":      cd,
	"mkdir":   mkdir,
	"ls":      ls,
	"pushd":   pushd,
	"popd":    popd,
	"persist": persist,
}

// isTensorfsCommand returns whether the given words of a line in math mode,
// with the given tokens, are a command of [tensorfsCommands], as opposed to
// Go code that uses a variable of the same name, as in ls := x or ls.Name.
func isTensorfsCommand(ewords []string, toks Tokens) bool {
	if len(ewords) == 0 || len(toks) == 0 {
		return false
	}
	if _, ok := tensorfsCommands[ewords[0]]; !ok {
		return false
	}
	if len(toks) == 1 {
		return true
	}
	next := toks[1]
	switch t := next.Tok; {
	case t == token.DEFINE || t == token.ASSIGN || t == token.COMMA || t == token.INC || t == token.DEC || (t >= token.ADD_ASSIGN && t <= token.AND_NOT_ASSIGN):
		return false
	case t == token.PERIOD || t == token.LPAREN || t == token.LBRACK: // not after a space
		return int(next.Pos) > int(toks[0].Pos)+len(toks[0].Str)
	}
	return true
}

// TensorfsCommands returns the names of the commands that math mode runs
// on the tensorfs directories, such as ls and cd, sorted.
func TensorfsCommands() []string {
	return slices.Sorted(maps.Keys(tensorfsCommands))
}

// cmdArg is an argument of a tensorfs command: a word, which is a string,
// or a Go expression in braces, as in mkdir {name}.
type cmdArg struct {
	code string
	expr bool
}

// cmdArgs returns the arguments of the tensorfs command: its words after
// the command name, where a Go expression in braces ({name}) is one
// argument, as in shell mode.
func (mp *mathParse) cmdArgs() ([]cmdArg, error) {
	var args []cmdArg
	ew := mp.ewords
	for i := 1; i < len(ew); i++ {
		if ew[i] != "{" {
			args = append(args, cmdArg{code: ew[i]})
			continue
		}
		if i+2 >= len(ew) || ew[i+2] != "}" {
			return nil, errors.New("a Go expression argument must be in braces, as in {name}")
		}
		args = append(args, cmdArg{code: ew[i+1], expr: true})
		i += 2
	}
	return args, nil
}

// addCall adds a call of the given function with the given arguments:
// a Go string for a word, or the Go expression.
func (mp *mathParse) addCall(fun string, args []cmdArg) {
	mp.out.Add(token.IDENT, fun)
	mp.out.Add(token.LPAREN)
	for i, a := range args {
		if i > 0 {
			mp.out.Add(token.COMMA)
		}
		if a.expr {
			mp.out.Add(token.IDENT, a.code)
		} else {
			mp.out.Add(token.STRING, `"`+a.code+`"`)
		}
	}
	mp.out.Add(token.RPAREN)
}

// oneArg adds the call of the given function with the one argument of the
// command, which is required, or "" if there is none.
func (mp *mathParse) oneArg(fun string, required bool) error {
	args, err := mp.cmdArgs()
	if err != nil {
		return err
	}
	if len(args) > 1 {
		return errors.New("only one directory can be given")
	}
	if len(args) == 0 {
		if required {
			return errors.New("a directory name is required")
		}
		args = []cmdArg{{code: ""}}
	}
	mp.addCall(fun, args)
	return nil
}

func cd(mp *mathParse) error {
	return mp.oneArg("tensorfs.Chdir", false)
}

func mkdir(mp *mathParse) error {
	if len(mp.ewords) == 1 {
		return errors.New("tensorfs mkdir requires a directory name")
	}
	return mp.oneArg("tensorfs.Mkdir", true)
}

func pushd(mp *mathParse) error {
	return mp.oneArg("tensorfs.Pushd", true)
}

func persist(mp *mathParse) error {
	return mp.oneArg("tensorfs.Persist", false)
}

func popd(mp *mathParse) error {
	if len(mp.ewords) > 1 {
		return errors.New("popd takes no arguments")
	}
	mp.addCall("tensorfs.Popd", nil)
	return nil
}

func ls(mp *mathParse) error {
	args, err := mp.cmdArgs()
	if err != nil {
		return err
	}
	mp.addCall("tensorfs.List", args)
	return nil
}
