// Copyright (c) 2024, Cogent Core. All rights reserved.
// Use of this source code is governed by a BSD-style
// license that can be found in the LICENSE file.

package transpile

import (
	"errors"
	"go/token"
	"maps"
	"slices"

	"cogentcore.org/lab/goal/transpile/goalparser"
)

// tensorfsCommands are the commands of math mode, with the function that
// generates each, given its args.
var tensorfsCommands map[string]func(gn *generator, args []execWord, pos token.Pos) error

func init() { // they use the parser, which uses their names
	tensorfsCommands = map[string]func(gn *generator, args []execWord, pos token.Pos) error{
		"cd":      cd,
		"mkdir":   mkdir,
		"ls":      ls,
		"pushd":   pushd,
		"popd":    popd,
		"persist": persist,
	}
}

// isTensorfsCommand returns whether the given line of math mode is a command
// of [tensorfsCommands], as opposed to Go code that uses a variable of
// the same name, as in ls := x or ls.Name.
func isTensorfsCommand(line string) bool {
	toks := TokensFromString(line)
	words, _ := ExecWords(line)
	if len(words) == 0 || len(toks) == 0 {
		return false
	}
	if _, ok := tensorfsCommands[words[0]]; !ok {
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

// mathCommand generates a command of math mode.
func (gn *generator) mathCommand(x *goalparser.MathCommand) {
	words, _, err := execWords(x.Text)
	name := words[0].text
	if err == nil {
		err = tensorfsCommands[name](gn, words[1:], x.From)
	}
	if err != nil {
		gn.addError(x.From, name+": "+err.Error())
	}
	gn.usedText(x.From, x.To)
}

// commandCall generates a call of the given function with the given args of
// a command at the given position in the source: its words, which are
// strings, and the Go expressions in braces, as in mkdir {name}.
func (gn *generator) commandCall(fun string, args []execWord, pos token.Pos) error {
	gn.emit(fun + "(")
	for i := 0; i < len(args); i++ {
		if i > 0 {
			gn.emit(", ")
		}
		w := args[i]
		gn.moveTo(pos + token.Pos(w.start))
		switch {
		case w.text != "{":
			if q := w.text[0]; q == '"' || q == '`' {
				gn.emit(w.text)
			} else {
				gn.emit(`"` + w.text + `"`)
			}
		case !isBraces(args[i:]):
			return errBraces
		default:
			gn.moveTo(pos + token.Pos(args[i+1].start))
			gn.embedded(pos+token.Pos(args[i+1].end), false)
			i += 2
		}
	}
	gn.emit(")")
	return nil
}

var errBraces = errors.New("a Go expression argument must be in braces, as in {name}")

// isBraces returns whether the given words of a command start with a Go
// expression in braces.
func isBraces(args []execWord) bool {
	return len(args) > 2 && args[0].text == "{" && args[2].text == "}"
}

// oneArg generates the call of the given function with the one argument of the
// command, which is required, or "" if there is none.
func (gn *generator) oneArg(fun string, args []execWord, pos token.Pos, required bool) error {
	switch {
	case len(args) == 0 && required:
		return errors.New("a directory name is required")
	case len(args) == 0:
		gn.emit(fun + `("")`)
		return nil
	case args[0].text == "{" && !isBraces(args):
		return errBraces
	case len(args) > 1 && (!isBraces(args) || len(args) > 3):
		return errors.New("only one directory can be given")
	}
	return gn.commandCall(fun, args, pos)
}

func cd(gn *generator, args []execWord, pos token.Pos) error {
	return gn.oneArg("tensorfs.Chdir", args, pos, false)
}

func mkdir(gn *generator, args []execWord, pos token.Pos) error {
	if len(args) == 0 {
		return errors.New("tensorfs mkdir requires a directory name")
	}
	return gn.oneArg("tensorfs.Mkdir", args, pos, true)
}

func pushd(gn *generator, args []execWord, pos token.Pos) error {
	return gn.oneArg("tensorfs.Pushd", args, pos, true)
}

func persist(gn *generator, args []execWord, pos token.Pos) error {
	return gn.oneArg("tensorfs.Persist", args, pos, false)
}

func popd(gn *generator, args []execWord, pos token.Pos) error {
	if len(args) > 0 {
		return errors.New("popd takes no arguments")
	}
	return gn.commandCall("tensorfs.Popd", nil, pos)
}

func ls(gn *generator, args []execWord, pos token.Pos) error {
	return gn.commandCall("tensorfs.List", args, pos)
}
